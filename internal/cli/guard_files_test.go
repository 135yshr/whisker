package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

const (
	guardedMoney = `type Price struct { amount Int }
  requires amount >= 0

rate := 10

fn small(n Int) Bool { n <= 1000 }

fn addTax(n Int) Int
  requires n >= 0
  requires n < 1000
  ensures result >= n
{
  n + n * rate / 100
}
`
	guardedOrder = `import m "lib/money"

limit := 5

fn total(n Int) Int
  requires n > 0
  requires n < limit
  ensures m.small(result)
{
  m.addTax(n)
}

fn worth(p m.Price) Int
  ensures result == p.amount
{
  p.amount
}

print(total(3))
`
	guardedTest = `fn propTotal(n Int) {
  x := n % 3 + 1
  assert(total(x) >= x)
}
`
)

// guardFilesIn runs guard on args in a repository of the files of old, changed
// to those of now ("" for one that is gone). DIR in args is where it is.
func guardFilesIn(t *testing.T, old, now map[string]string, args ...string) (out, errs string, code int) {
	t.Helper()
	dir := guardRepo(t, old)
	for name, text := range now {
		at := filepath.Join(dir, filepath.FromSlash(name))
		if text == "" {
			if err := os.Remove(at); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i, a := range args {
		args[i] = strings.ReplaceAll(a, "DIR", dir)
	}
	out, errs, code = guardIn(t, dir, args...)
	bare := func(text string) string {
		return strings.ReplaceAll(filepath.ToSlash(text), filepath.ToSlash(dir)+"/", "")
	}
	return bare(out), bare(errs), code
}

func TestGuardComparesAProgramOfSeveralFiles(t *testing.T) {
	t.Parallel()
	needGit(t)
	old := map[string]string{"order.wsk": guardedOrder, "order_test.wsk": guardedTest, "lib/money.wsk": guardedMoney}
	replace := func(text string, oldNew ...string) string {
		out := strings.NewReplacer(oldNew...).Replace(text)
		if out == text {
			t.Fatalf("nothing changed: %q", oldNew)
		}
		return out
	}
	moved := `import m "lib/money"
import "billing/total"

fn worth(p m.Price) Int
  ensures result == p.amount
{
  p.amount
}

print(total.total(3))
`
	total := `import cash "../lib/money"

limit := 5

fn total(n Int) Int
  requires n > 0
  requires n < limit
  ensures cash.small(result)
{
  cash.addTax(n)
}
`
	for name, c := range map[string]struct {
		now  map[string]string
		want []string // the lines, in any order
	}{
		"nothing": {nil, []string{"No declarations loosened since HEAD"}},
		"a body":  {map[string]string{"lib/money.wsk": replace(guardedMoney, "n + n * rate / 100", "n")}, []string{"No declarations loosened since HEAD"}},
		"a clause of the file imported": {
			map[string]string{"lib/money.wsk": replace(guardedMoney, "  ensures result >= n\n", "")},
			[]string{"lib/money.wsk: addTax: ensures removed or changed: result >= n"},
		},
		"what a clause of another file uses": {
			map[string]string{"lib/money.wsk": replace(guardedMoney, "n <= 1000", "true")},
			[]string{"order.wsk: m.small changed, which is used by the contract of total"},
		},
		"the clauses of a type of another file": {
			map[string]string{"lib/money.wsk": replace(guardedMoney, "requires amount >= 0", "requires amount >= 0\n  requires amount < 9")},
			[]string{"order.wsk: m.Price: requires added: amount < 9, which may leave fewer inputs to the contract of worth"},
		},
		"the name of the import": {
			map[string]string{"order.wsk": replace(guardedOrder, "import m ", "import cash ", "m.", "cash.")},
			[]string{"No declarations loosened since HEAD"},
		},
		"a function moved with its contract": {
			map[string]string{"order.wsk": moved, "billing/total.wsk": total, "order_test.wsk": "import \"billing/total\"\n" + replace(guardedTest, "total(x)", "total.total(x)")},
			[]string{
				"order.wsk: total: moved to billing/total.wsk",
				"No declarations loosened since HEAD",
			},
		},
		"a function moved and its contract loosened": {
			map[string]string{"order.wsk": moved, "order_test.wsk": "", "billing/total.wsk": replace(total, "  requires n > 0\n", "", "limit := 5", "limit := 50")},
			[]string{
				"order.wsk: total: moved to billing/total.wsk",
				"order.wsk: total.total: requires removed or changed: n > 0",
				"order.wsk: total.limit changed, which is used by the contract of total.total",
				"order_test.wsk: propTotal: removed, it was a property",
			},
		},
		"a type moved to a file that was there": {
			map[string]string{
				"order.wsk":     replace(guardedOrder, "m.Price", "t.Price", "limit := 5", "limit := 5\n") + "",
				"lib/money.wsk": replace(guardedMoney, "type Price struct { amount Int }\n  requires amount >= 0\n", ""),
				"types.wsk":     "type Price struct { amount Int }\n  requires amount >= 0\n",
			},
			nil,
		},
		"a function removed": {
			map[string]string{"lib/money.wsk": replace(guardedMoney, "addTax", "plus", "requires n < 1000", "requires n < 999"), "order.wsk": replace(guardedOrder, "addTax", "plus")},
			[]string{"lib/money.wsk: addTax: renamed to plus, and its contract was loosened: it had a contract that the new one does not keep"},
		},
	} {
		if name == "a type moved to a file that was there" {
			c.now["order.wsk"] = "import t \"types\"\n" + c.now["order.wsk"]
			c.want = []string{"lib/money.wsk: Price: moved to types.wsk", "No declarations loosened since HEAD"}
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, args := range [][]string{{"-since", "HEAD"}, {"-since", "HEAD", "DIR/..."}, {"-since", "HEAD", "DIR/order_test.wsk", "DIR/order.wsk"}} {
				out, errs, code := guardFilesIn(t, old, c.now, args...)
				got := strings.Split(strings.TrimSpace(out), "\n")
				if out == "" {
					got = nil
				}
				want := slices.Clone(c.want)
				slices.Sort(got)
				slices.Sort(want)
				if !slices.Equal(got, want) {
					t.Errorf("%q says\n%s\nand on stderr\n%s\nwant\n%s", args, strings.Join(got, "\n"), errs, strings.Join(want, "\n"))
				}
				if loose := !slices.Contains(want, "No declarations loosened since HEAD"); loose != (code == 1) {
					t.Errorf("%q: status %d", args, code)
				}
			}
		})
	}
}

// What could pass as nothing loosened, and is reported.
func TestGuardOfSeveralFilesIsNotFooled(t *testing.T) {
	t.Parallel()
	needGit(t)
	const (
		sized  = "fn size(n Int) Int\n  requires n > 0\n  ensures result > 0\n{ n }\n"
		other  = "fn width(n Int) Int\n  requires n > 0\n  ensures result > 0\n{ n }\n"
		callsA = "import \"a\"\nfn f(n Int) Int\n  ensures a.ok(result)\n{ n }\n"
	)
	for name, c := range map[string]struct {
		old, now map[string]string
		args     []string
		want     []string
	}{
		"a name imported from another file": {
			old:  map[string]string{"main.wsk": callsA, "a.wsk": "fn ok(n Int) Bool { n == n }\n", "b.wsk": "fn ok(n Int) Bool { true }\n"},
			now:  map[string]string{"main.wsk": strings.Replace(callsA, `import "a"`, `import a "b"`, 1)},
			want: []string{"main.wsk: a.ok changed, which is used by the contract of f", "main.wsk: f: ensures removed or changed: a.ok(result)"},
		},
		"a file moved to that is not verified": {
			old:  map[string]string{"main.wsk": sized},
			now:  map[string]string{"main.wsk": "x := 1\n", "a.wsk": sized},
			args: []string{"-since", "HEAD", "DIR/main.wsk"},
			want: []string{"main.wsk: size: removed, it had a contract"},
		},
		"a file no longer imported and gone": {
			old:  map[string]string{"main.wsk": "import \"a\"\nprint(a.size(1))\n", "a.wsk": sized},
			now:  map[string]string{"main.wsk": "print(1)\n", "a.wsk": ""},
			args: []string{"-since", "HEAD", "DIR/main.wsk"},
			want: []string{"a.wsk: size: removed, it had a contract"},
		},
		"a function moved in and one like it removed": {
			old:  map[string]string{"main.wsk": "import \"a\"\n" + sized, "a.wsk": other},
			now:  map[string]string{"main.wsk": "import \"a\"\nprint(a.size(1))\n", "a.wsk": sized},
			want: []string{"a.wsk: width: removed, it had a contract", "main.wsk: size: moved to a.wsk"},
		},
		"a function two files have now": {
			old:  map[string]string{"main.wsk": sized},
			now:  map[string]string{"main.wsk": "import \"a\"\nimport \"b\"\nprint(a.size(1), b.size(1))\n", "a.wsk": sized, "b.wsk": sized},
			want: []string{"main.wsk: size: removed, it had a contract"},
		},
		"through a file in between": {
			old:  map[string]string{"main.wsk": callsA, "a.wsk": "import \"b\"\nfn ok(n Int) Bool { b.ok(n) }\n", "b.wsk": "fn ok(n Int) Bool { n == n }\n"},
			now:  map[string]string{"b.wsk": "fn ok(n Int) Bool { true }\n"},
			want: []string{"main.wsk: b.ok changed, which is used by the contract of f"},
		},
		"a test of a file that did not change": {
			old:  map[string]string{"a.wsk": "x := 1\n", "a_test.wsk": "import \"b\"\nfn helper(n Int) Int\n  ensures b.ok(result)\n{ n }\n", "b.wsk": "fn ok(n Int) Bool { n == n }\n"},
			now:  map[string]string{"b.wsk": "fn ok(n Int) Bool { true }\n"},
			want: []string{"a_test.wsk: b.ok changed, which is used by the contract of helper"},
		},
		"a Go import that moved with what used it": {
			old:  map[string]string{"main.wsk": "import go \"strings\"\nfn up(s String) String { strings.toUpper(s) }\n"},
			now:  map[string]string{"main.wsk": "import \"a\"\nprint(a.up(\"x\"))\n", "a.wsk": "import go \"strings\"\nfn up(s String) String { strings.toUpper(s) }\n"},
			want: []string{"No declarations loosened since HEAD"},
		},
		"a Go import that is new": {
			old:  map[string]string{"main.wsk": "import go \"strings\"\nfn up(s String) String { strings.toUpper(s) }\n"},
			now:  map[string]string{"main.wsk": "import \"a\"\nprint(a.up(\"x\"))\n", "a.wsk": "import go \"os\"\nfn up(s String) String { s }\n"},
			want: []string{`a.wsk: go import added: "os"`},
		},
		"a contract tightened": {
			old:  map[string]string{"main.wsk": "import \"a\"\nfn f(n Int) Int\n  ensures result >= n\n{ a.size(n) }\n", "a.wsk": "fn size(n Int) Int { n }\n"},
			now:  map[string]string{"main.wsk": "import \"a\"\nfn f(n Int) Int\n  ensures result == n\n{ a.size(n) }\n"},
			want: []string{"main.wsk: f: contract tightened: the new requires and ensures were proved to ask no more and promise no less", "No declarations loosened since HEAD"},
		},
		"names that a test could have": {
			old:  map[string]string{"main.wsk": "import \"a\"\nimport \"b\"\nfn f(n Int) Int\n  ensures result < a.testLimit\n{ 1 }\nx := b.testLimit\n", "a.wsk": "testLimit := 5\n", "b.wsk": "testLimit := 500\n"},
			now:  map[string]string{"main.wsk": "import \"a\"\nimport \"b\"\nfn f(n Int) Int\n  ensures result < b.testLimit\n{ 1 }\nx := b.testLimit\n"},
			want: []string{"main.wsk: f: ensures removed or changed: result < a.testLimit"},
		},
		"a file that only a test not verified imports": {
			old:  map[string]string{"main.wsk": sized, "main_test.wsk": "y := 1\n"},
			now:  map[string]string{"main.wsk": "x := 1\n", "a.wsk": sized, "main_test.wsk": "import \"a\"\ny := a.size(1)\n"},
			args: []string{"-since", "HEAD", "DIR/main.wsk"},
			want: []string{"main.wsk: size: removed, it had a contract"},
		},
		"a file under another go.mod": {
			old:  map[string]string{"go.mod": "module ex.com/a\n", "main.wsk": sized},
			now:  map[string]string{"main.wsk": "x := 1\n", "sub/go.mod": "module ex.com/a\n", "sub/a.wsk": sized},
			want: []string{"main.wsk: size: removed, it had a contract"},
		},
		"an import that is gone, of a file that did not change": {
			old:  map[string]string{"main.wsk": callsA, "a.wsk": "fn ok(n Int) Bool { true }\n"},
			now:  map[string]string{"a.wsk": ""},
			want: nil,
		},
		"a proof file that is gone": {
			old:  map[string]string{"main.wsk": sized, "main.lean": "-- proofs\n"},
			now:  map[string]string{"main.wsk": "", "main.lean": "", "a.wsk": sized},
			want: []string{"main.wsk: size: moved to a.wsk", "main.wsk: size: moved to a.wsk, which has no proof file: check no longer checks the Lean proofs of main.lean"},
		},
		"a Go import beside something that moved": {
			old:  map[string]string{"main.wsk": "import go \"os\"\nlimit := 5\n", "a.wsk": "y := 1\n"},
			now:  map[string]string{"main.wsk": "import go \"os\"\n", "a.wsk": "import go \"os\"\ny := 1\nlimit := 5\neffect fn stop() { os.exit(3) }\n"},
			want: []string{`a.wsk: go import added: "os"`},
		},
		"a property that is no longer run": {
			old:  map[string]string{"a.wsk": "x := 1\n", "a_test.wsk": "fn propA(n Int) { assert(n == n) }\n"},
			now:  map[string]string{"a.wsk": "x := 1\nfn propA(n Int) { assert(n == n) }\n", "a_test.wsk": ""},
			want: []string{"a_test.wsk: propA: removed, it was a property"},
		},
		"a property moved to the test of what it is about": {
			old:  map[string]string{"a.wsk": "fn f(n Int) Int { n }\n", "b.wsk": "x := 1\n", "b_test.wsk": "import \"a\"\nfn propA(n Int) { assert(a.f(n) == n) }\n"},
			now:  map[string]string{"b_test.wsk": "y := 1\n", "a_test.wsk": "fn propA(n Int) { assert(f(n) == n) }\n"},
			want: []string{"No declarations loosened since HEAD", "b_test.wsk: propA: moved to a_test.wsk"},
		},
		"a type its test file repeats": {
			old:  map[string]string{"a.wsk": "type P struct { n Int }\n  requires n > 0\n", "a_test.wsk": "type P struct { n Int }\n  requires n > 0\nfn propA(p P) { assert(p.n > 0) }\n"},
			now:  map[string]string{"a.wsk": "x := 1\n", "b.wsk": "type P struct { n Int }\n  requires n > 0\n", "a_test.wsk": "import \"b\"\nfn propA(p b.P) { assert(p.n > 0) }\n"},
			want: []string{"No declarations loosened since HEAD", "a.wsk: P: moved to b.wsk"},
		},
		"a function named as a builtin": {
			old:  map[string]string{"main.wsk": "import \"a\"\nfn len(n Int) Int\n  ensures result >= n\n{ n }\nprint(a.x)\n", "a.wsk": "x := 1\n"},
			now:  map[string]string{"main.wsk": "import \"a\"\nfn len(n Int) Int\n  ensures result == n\n{ n }\nprint(a.x)\n"},
			want: []string{"main.wsk: len: contract tightened: the new requires and ensures were proved to ask no more and promise no less", "No declarations loosened since HEAD"},
		},
		"an import that cannot be read": {
			old:  map[string]string{"main.wsk": callsA, "a.wsk": "fn ok(n Int) Bool { true }\n"},
			now:  map[string]string{"a.wsk": "fn ok(n Int) Bool { true \n"},
			want: nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if strings.Contains(strings.Join(c.want, "\n"), "contract tightened") {
				needZ3(t) // it is a proof that tells a tightened contract
			}
			args := c.args
			if args == nil {
				args = []string{"-since", "HEAD"}
			}
			out, errs, code := guardFilesIn(t, c.old, c.now, args...)
			var got []string
			if out != "" {
				got = strings.Split(strings.TrimSpace(out), "\n")
			}
			slices.Sort(got)
			slices.Sort(c.want)
			if !slices.Equal(got, c.want) {
				t.Errorf("says\n%s\nand on stderr\n%s\nwant\n%s", strings.Join(got, "\n"), errs, strings.Join(c.want, "\n"))
			}
			if loose := !slices.Contains(c.want, "No declarations loosened since HEAD"); loose != (code == 1) {
				t.Errorf("status %d", code)
			}
		})
	}
}

// The Go that a file imported reads is what a contract that uses it rests on.
func TestGuardFollowsTheGoOfAFileImported(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := guardRepo(t, map[string]string{
		"go.mod":         "module example.com/app\n\ngo 1.27\n",
		"calc/calc.go":   "package calc\n\nfunc Small(n int) bool { return n < 10 }\n",
		"lib/rules.wsk":  "import go \"example.com/app/calc\"\n\nfn small(n Int) Bool { calc.small(n) }\n",
		"main.wsk":       "import r \"lib/rules\"\n\nfn one() Int\n  ensures r.small(result)\n{ 1 }\n",
		"other/main.wsk": "fn f(n Int) Int\n  requires n > 0\n{ n }\n",
	})
	writeGuardFile(t, dir, "calc/calc.go", "package calc\n\nfunc Small(n int) bool { return n < 100 }\n")
	for _, args := range [][]string{{"-since", "HEAD"}, {"-since", "HEAD", filepath.Join(dir, "main.wsk")}} {
		out, errs, code := guardIn(t, dir, args...)
		if want := "main.wsk: Go calc.Small changed since HEAD, which is used by the contract of one"; code != 1 || !strings.Contains(out, want) {
			t.Errorf("%q: missing %q; code %d\nstdout:\n%s\nstderr:\n%s", args, want, code, out, errs)
		}
	}
}

// An import that is another file now is compared, though no file of the program
// changed: through a symbolic link, or of a file that git leaves out.
func TestGuardFollowsAnImportThatIsAnotherFile(t *testing.T) {
	t.Parallel()
	const (
		uses   = "import \"a\"\nimport \"b\"\nfn f(n Int) Int\n  ensures b.ok(result)\n{ a.one }\n"
		strict = "one := 1\nfn ok(n Int) Bool { n == 1 }\n"
		loose  = "one := 1\nfn ok(n Int) Bool { true }\n"
	)
	link := func(t *testing.T, dir, to, from string) {
		t.Helper()
		from = filepath.Join(dir, from)
		if err := os.Remove(from); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.Symlink(to, from); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
	}
	said := func(t *testing.T, dir, want string) {
		t.Helper()
		for _, args := range [][]string{{"-since", "HEAD"}, {"-since", "HEAD", filepath.Join(dir, "main.wsk")}} {
			out, errs, code := guardIn(t, dir, args...)
			if code != 1 || !strings.Contains(out+errs, want) {
				t.Errorf("%q: missing %q; code %d\nstdout:\n%s\nstderr:\n%s", args, want, code, out, errs)
			}
		}
	}
	t.Run("a link to another file", func(t *testing.T) {
		t.Parallel()
		// The files the program reads are the same two after it.
		dir := guardRepo(t, map[string]string{"main.wsk": uses, "x.wsk": strict, "y.wsk": loose})
		link(t, dir, "y.wsk", "a.wsk")
		link(t, dir, "x.wsk", "b.wsk")
		gitRun(t, dir, "add", "a.wsk", "b.wsk")
		gitRun(t, dir, "commit", "-q", "-m", "links")
		link(t, dir, "x.wsk", "a.wsk")
		link(t, dir, "y.wsk", "b.wsk")
		said(t, dir, "main.wsk: f: ensures removed or changed")
	})
	t.Run("a file git leaves out", func(t *testing.T) {
		t.Parallel()
		dir := guardRepo(t, map[string]string{".gitignore": "a.wsk\n", "main.wsk": "import \"a\"\nfn f(n Int) Int\n  ensures a.ok(result)\n{ 1 }\n"})
		writeGuardFile(t, dir, "a.wsk", loose)
		said(t, dir, "a.wsk")
	})
}

// What moved out of a file that is gone is written after the file it is in.
func TestGuardWritesWhatMovedAsItIsCalled(t *testing.T) {
	t.Parallel()
	const size = "fn size(n Int) Int\n  requires n > 0\n  ensures size(n) == n\n{ n }\n"
	for want, now := range map[string]map[string]string{
		"requires removed or changed: n > 0": {"b.v2.wsk": strings.Replace(size, "  requires n > 0\n", "", 1)},
		// A clause that is new can use a file that is new.
		"a.wsk: b.size: requires added: -c.d.val(n) < 0": {
			"b.wsk":       "import c \"lib/c.d\"\n" + strings.Replace(size, "n > 0", "n > 0\n  requires -c.val(n) < 0", 1),
			"lib/c.d.wsk": "fn val(n Int) Int { n }\n",
		},
	} {
		now["a.wsk"] = ""
		out, errs, code := guardFilesIn(t, map[string]string{"a.wsk": size}, now, "-since", "HEAD")
		if code != 1 || !strings.Contains(out, want) || strings.ContainsAny(out, "\x00"+dialect.LabelSep) {
			t.Errorf("missing %q; code %d\nstdout:\n%q\nstderr:\n%s", want, code, out, errs)
		}
	}
}

// The Go that a function that moved uses is compared where the function is.
func TestGuardFollowsTheGoOfAFunctionThatMoved(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	const one = "import go \"example.com/app/calc\"\nfn one() Int\n  ensures calc.small(result)\n{ 1 }\n"
	out, errs, code := guardFilesIn(t, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"calc/calc.go": "package calc\n\nfunc Small(n int) bool { return n < 10 }\n",
		"order.wsk":    one,
	}, map[string]string{
		"calc/calc.go": "package calc\n\nfunc Small(n int) bool { return n < 100 }\n", "order.wsk": "", "billing.wsk": one,
	}, "-since", "HEAD")
	if want := "order.wsk: Go calc.Small changed since HEAD, which is used by the contract of one"; code != 1 || !strings.Contains(out, want) {
		t.Errorf("missing %q; code %d\nstdout:\n%s\nstderr:\n%s", want, code, out, errs)
	}
}

// With no files named check verifies those under the working directory, and what
// moved out of it is verified by nothing.
func TestGuardFromADirectoryRefusesWhatMovedOutOfIt(t *testing.T) {
	t.Parallel()
	needGit(t)
	const size = "fn size(n Int) Int\n  requires n > 0\n  ensures result > 0\n{ n }\n"
	dir := guardRepo(t, map[string]string{"app/order.wsk": size, "app/z.wsk": "x := 1\n"})
	writeGuardFile(t, dir, "app/order.wsk", "x := 1\n")
	if err := os.MkdirAll(filepath.Join(dir, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeGuardFile(t, dir, "tools/x.wsk", size)
	out, _, code := guardIn(t, filepath.Join(dir, "app"), "-since", "HEAD")
	if want := "app/order.wsk: size: removed, it had a contract"; code != 1 || !strings.Contains(out, want) {
		t.Errorf("code %d, said %q, want %q", code, out, want)
	}
}
