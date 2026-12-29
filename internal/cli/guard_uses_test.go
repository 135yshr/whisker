package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
)

// A clause that reads the same promises less when what it uses changed, when
// its function takes fewer inputs, or when its parameters are others: each is
// reported.
func TestGuardReportsWhatAPromiseRestsOn(t *testing.T) {
	t.Parallel()
	const base = `limit := 100

fn small(n Int) Bool { within(n, limit) }

fn within(n Int, limit Int) Bool { n <= limit }

type Range struct { lo Int, hi Int }
  requires ordered(lo, hi)

fn ordered(a Int, b Int) Bool { a <= b }

type Box struct { r Range, tag Kind }

type Kind struct { Red, Blue }

fn clamp(x Int, y Int) Int
  requires y > 0
  ensures small(result) && len([result]) == 1
{
  if x > 100 { 100 } else { x }
}

fn width(b Box) Int
  ensures result == result
{
  1
}

fn free(n Int) Int { n }
`
	change := func(oldNew ...string) string {
		out := strings.NewReplacer(oldNew...).Replace(base)
		if out == base {
			t.Fatalf("nothing changed: %q", oldNew)
		}
		return out
	}
	for _, c := range []struct {
		name, new string
		want      []string
	}{
		{"unchanged", base, nil},
		{"laid out otherwise", change("fn small(n Int) Bool { within(n, limit) }", "// Small.\nfn small(n Int) Bool {\n  within(n, limit)\n}"), nil},
		{"a body no promise uses", change("if x > 100 { 100 } else { x }", "0", "{ n }", "{ n + 1 }"), nil},
		{"a function the clause calls", change("within(n, limit) }", "true }"),
			[]string{"f.wsk: small changed, which is used by the contract of clamp"}},
		{"a function reached through another", change("n <= limit }", "n <= limit || true }"),
			[]string{"f.wsk: within changed, which is used by the contract of clamp"}},
		{"a binding", change("limit := 100", "limit := 1000"),
			[]string{"f.wsk: limit changed, which is used by the contract of clamp"}},
		{"a function a type's clause calls", change("a <= b", "true"),
			[]string{"f.wsk: ordered changed, which is used by the clauses of Range"}},
		{"a builtin declared", base + "\nfn len(xs List[Int]) Int { 1 }\n",
			[]string{"f.wsk: len changed, which is used by the contract of clamp"}},
		{"requires added", change("  requires y > 0\n", "  requires y > 0\n  requires x > 0\n"),
			[]string{"f.wsk: clamp: requires added: x > 0"}},
		{"parameters swapped", change("clamp(x Int, y Int)", "clamp(y Int, x Int)"),
			[]string{"f.wsk: clamp: parameters reordered: x, y, now y, x, which its contract is about"}},
		{"a parameter's type", change("clamp(x Int,", "clamp(x Float,"),
			[]string{"f.wsk: clamp: the type of parameter x changed, which its contract is about"}},
		{"the result's type", change("y Int) Int\n", "y Int) Float\n"),
			[]string{"f.wsk: clamp: the type of its result changed, which its contract is about"}},
		{"a parameter added", change("clamp(x Int,", "clamp(x Int, z Int,"), nil},
		{"a clause added to a type inside a parameter's", change("  requires ordered(lo, hi)\n", "  requires ordered(lo, hi)\n  requires lo > 5\n"),
			[]string{"f.wsk: Range: requires added: lo > 5, which may leave fewer inputs to the contract of width"}},
		{"a variant removed", change("{ Red, Blue }", "{ Red }"),
			[]string{"f.wsk: Kind changed, which is used by the contract of width"}},
		{"a variant and a field added", change("{ Red, Blue }", "{ Red, Green, Blue }", "tag Kind }", "tag Kind, n Int }"), nil},
	} {
		got := guardCompare("f.wsk", parseGuard(t, base), parseGuard(t, c.new))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// A promise of a function that was renamed, of an invariant of a Go loop, and
// of a function declared at any depth inside another rest on what they use too.
func TestGuardReportsWhatOtherPromisesRestOn(t *testing.T) {
	t.Parallel()
	const small = "fn small(n Int) Bool { n <= 10 }\n"
	weak := strings.Replace(small, "10", "99", 1)
	const imp = "import go \"example.com/m/lib\"\n\n"
	fn := func(name string) string { return "fn " + name + "(x Int) Int\n  ensures small(result)\n{ 1 }\n" }
	inner := func(clause string) string {
		return "fn outer(x Int) Int {\n  if x > 0 {\n    fn in(y Int) Int\n      ensures " + clause + "\n    { 1 }\n    in(x)\n  } else { 1 }\n}\n"
	}
	for _, c := range []struct {
		name, old, new string
		want           []string
	}{
		{"renamed", small + fn("f"), weak + fn("g"), []string{"f.wsk: small changed, which is used by the contract of f"}},
		{"invariant", imp + small + "invariant lib.sum at \"lib/lib.go:5\" small(s)\n", imp + weak + "invariant lib.sum at \"lib/lib.go:5\" small(s)\n",
			[]string{"f.wsk: small changed, which is used by the invariant of lib.sum"}},
		{"inside a branch", small + inner("small(result)"), weak + inner("small(result)"),
			[]string{"f.wsk: small changed, which is used by the contract of outer.in"}},
		{"a clause inside a branch", inner("result > 0"), inner("true"),
			[]string{"f.wsk: outer.in: ensures removed or changed: result > 0"}},
		{"another package by the same name", "import go c \"a/x\"\nimport go d \"b/y\"\neffect fn f(n Int) Int\n  ensures c.ok(result)\n{ n }\n",
			"import go d \"a/x\"\nimport go c \"b/y\"\neffect fn f(n Int) Int\n  ensures c.ok(result)\n{ n }\n",
			[]string{"f.wsk: c changed, which is used by the contract of f"}},
	} {
		got := guardCompare("f.wsk", parseGuard(t, c.old), parseGuard(t, c.new))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// A clause that reads the same is about something else when a name it uses is
// bound otherwise, wherever it is bound; and says the same when only a type's
// name is another.
func TestGuardReportsWhatTheNamesOfAClauseAre(t *testing.T) {
	t.Parallel()
	outer := func(head, before, clause string) string {
		return "limit := 5\n" + head + " {\n" + before + "\n  fn in(y Int) Int\n    ensures " + clause + "\n  { 1 }\n  in(x)\n}\n"
	}
	const (
		two   = "fn f(x Int, limit Int) Int\n  ensures result <= limit\n{ 1 }\n"
		sized = "fn f(xs List[Int]) Int\n  ensures result <= len(xs)\n{ 0 }\n"
		pair  = "type R struct { lo Int, hi Int }\n"
		same  = "fn f(r R) R\n  ensures result == r\n{ r }\n"
		inR   = "fn f(r R) Bool\n  ensures result == ok(r)\n{ ok(r) }\nfn ok(r R) Bool { match r { R(a, b) => a <= b } }\n"
		lam   = "limit := 5\nfn f(x Int) Int\n  ensures good(result)\n{ 1 }\nfn good(n Int) Bool { any([n], fn(limit) { limit > 3 }) }\n"
		prop  = "fn near(a Int, b Int) Bool { a == b }\nfn propA(n Int) { assert(near(n, n)) }\n"
	)
	swap := func(s string, oldNew ...string) string { return strings.NewReplacer(oldNew...).Replace(s) }
	for _, c := range []struct {
		name, old, new string
		want           []string
	}{
		{"a parameter that is a binding now", two, "limit := 100\n" + swap(two, ", limit Int", ""),
			[]string{"f.wsk: f: limit is no longer a parameter, which its contract is about"}},
		{"a builtin that is a parameter now", sized, swap(sized, "xs List[Int])", "xs List[Int], len fn(List[Int]) Int)"),
			[]string{"f.wsk: f: len is a parameter now, which its contract is about"}},
		{"a field that is a binding now", pair + "  requires lo <= hi\n", "hi := 9\ntype R struct { lo Int }\n  requires lo <= hi\n",
			[]string{"f.wsk: R: hi is no longer a field, which its clauses are about"}},
		{"a field's type", pair + "  requires lo <= hi\n", "type R struct { lo Float, hi Int }\n  requires lo <= hi\n",
			[]string{"f.wsk: R: the type of field lo changed, which its clauses are about"}},
		{"a field no clause names", pair + "  requires lo > 0\n", "type R struct { lo Int }\n  requires lo > 0\n", nil},
		{"a binding around it", outer("fn out(x Int) Int", "  top := 10", "result < top"), outer("fn out(x Int) Int", "  top := 99", "result < top"),
			[]string{"f.wsk: top changed, which is used by the contract of out.in"}},
		{"a function around it", outer("fn out(x Int) Int", "  fn ok(n Int) Bool { n > 0 }", "ok(result)"), outer("fn out(x Int) Int", "  fn ok(n Int) Bool { true }", "ok(result)"),
			[]string{"f.wsk: ok changed, which is used by the contract of out.in"}},
		{"a binding around it that hides one", outer("fn out(x Int) Int", "", "result < limit"), outer("fn out(x Int) Int", "  limit := 9", "result < limit"),
			[]string{"f.wsk: limit changed, which is used by the contract of out.in"}},
		{"a parameter around it that hides one", outer("fn out(x Int) Int", "", "result < limit"), outer("fn out(x Int, limit Int) Int", "", "result < limit"),
			[]string{"f.wsk: limit changed, which is used by the contract of out.in"}},
		{"moved to where another is bound", outer("fn out(x Int) Int", "  top := 5", "result < top"), "limit := 5\nfn out(x Int) Int {\n  top := 5\n  if x > 0 {\n    top := 99\n    fn in(y Int) Int\n      ensures result < top\n    { 1 }\n    in(x)\n  } else { 1 }\n}\n",
			[]string{"f.wsk: top changed, which is used by the contract of out.in"}},
		{"moved past another binding", outer("fn out(x Int) Int", "  top := 5\n  low := 1", "result < top"), outer("fn out(x Int) Int", "  low := 1\n  top := 5", "result < top"), nil},
		{"another binding, where it is not seen", outer("fn out(x Int) Int", "  top := 5\n  if x > 0 { print(1) }", "result < top"),
			outer("fn out(x Int) Int", "  top := 5\n  if x > 0 { top := 99\n print(top) }", "result < top"), nil},
		{"what a function around it sees", outer("fn out(x Int) Int", "  top := 5\n  fn ok(n Int) Bool { n < top }", "ok(result)"),
			outer("fn out(x Int) Int", "  top := 99\n  fn ok(n Int) Bool { n < top }", "ok(result)"),
			[]string{"f.wsk: ok changed, which is used by the contract of out.in"}},
		{"what it reaches at the top level", outer("fn out(x Int) Int", "  fn ok(n Int) Bool { n < limit }", "ok(result)"),
			swap(outer("fn out(x Int) Int", "  fn ok(n Int) Bool { n < limit }", "ok(result)"), "limit := 5", "limit := 99"),
			[]string{"f.wsk: limit changed, which is used by the contract of out.in"}},
		{"a parameter with the name of its type", pair + "fn eq(R R, other R) Bool\n  ensures result == (R == other)\n{ R == other }\n",
			"type R struct { lo Int }\nfn eq(R R, other R) Bool\n  ensures result == (R == other)\n{ R == other }\n",
			[]string{"f.wsk: R changed, which is used by the contract of eq"}},
		{"a type renamed, and a parameter of its name not", "type A struct { n Int }\nfn low(A Int) Bool { A < 10 }\nfn f(x Int) Int\n  ensures low(result)\n{ 1 }\n",
			"type B struct { n Int }\nfn low(A Int) Bool { A < 10 }\nfn f(x Int) Int\n  ensures low(result)\n{ 1 }\n", nil},
		{"an alias that is the package's name", "import go \"a/x\"\neffect fn f(v x.T) Int\n  ensures result == v.n\n{ v.n }\n",
			"import go x \"a/x\"\neffect fn f(v x.T) Int\n  ensures result == v.n\n{ v.n }\n", nil},
		{"what it does not use around it", outer("fn out(x Int) Int", "  top := 10", "result < limit"), outer("fn out(x Int) Int", "  top := 99", "result < limit"), nil},
		{"a property renamed", prop, swap(prop, "propA", "propB", "a == b", "true"), nil},
		{"result, a binding", "result := 5\nfn f(x Int) Int\n  requires x > result\n{ x }\n", "result := 1\nfn f(x Int) Int\n  requires x > result\n{ x }\n",
			[]string{"f.wsk: result changed, which is used by the contract of f"}},
		{"true declared", "fn f(x Int) Bool\n  ensures result == true\n{ true }\n", "true := false\nfn f(x Int) Bool\n  ensures result == true\n{ true }\n",
			[]string{"f.wsk: true changed, which is used by the contract of f"}},
		{"a field == compares", pair + same, "type R struct { lo Int }\n" + same,
			[]string{"f.wsk: R changed, which is used by the contract of f"}},
		{"a type renamed", pair + inR, swap(pair+inR, "R struct", "Span struct", "r R", "r Span", "R(a", "Span(a"), nil},
		{"a type renamed and weakened", pair + inR, swap(pair+inR, "R struct", "Span struct", "r R", "r Span", "R(a", "Span(a", "a <= b", "true"),
			[]string{"f.wsk: ok changed, which is used by the contract of f"}},
		{"two types renamed, one inside the other", "type B struct { n Int }\ntype A struct { b B }\nfn f(a A) A\n  ensures result == a\n{ a }\n",
			"type BB struct { n Int }\ntype AA struct { b BB }\nfn f(a AA) AA\n  ensures result == a\n{ a }\n", nil},
		{"the values of a type", "type Level struct { Debug = 0, Info = 5 }\nfn f(x Int) Int\n  ensures levelFrom(result) != None\n{ 0 }\n",
			"type Level struct { Debug = 0, Info = 7 }\nfn f(x Int) Int\n  ensures levelFrom(result) != None\n{ 0 }\n",
			[]string{"f.wsk: Level changed, which is used by the contract of f"}},
		{"a type's package", "import go c \"a/x\"\nimport go d \"b/y\"\neffect fn f(v c.T) Int\n  ensures result == v.n\n{ v.n }\n",
			"import go d \"a/x\"\nimport go c \"b/y\"\neffect fn f(v c.T) Int\n  ensures result == v.n\n{ v.n }\n",
			[]string{"f.wsk: c changed, which is used by the contract of f"}},
		{"a constraint of a type", "type P[T ordered] struct { a T }\nfn f(p P[Int]) Bool\n  ensures result == (p == p)\n{ true }\n",
			"type P[T] struct { a T }\nfn f(p P[Int]) Bool\n  ensures result == (p == p)\n{ true }\n",
			[]string{"f.wsk: P changed, which is used by the contract of f"}},
		{"a requires on what a property takes", pair + "fn propA(r R) { assert(r == r) }\n", pair + "  requires lo > 5\nfn propA(r R) { assert(r == r) }\n",
			[]string{"f.wsk: R: requires added: lo > 5, which may leave fewer inputs to the property propA"}},
		{"its own body", "fn f(x Int) Int\n  ensures result == f(x)\n{ 1 }\n", "fn f(x Int) Int\n  ensures result == f(x)\n{ 2 }\n", nil},
		{"a constraint", "fn f[T ordered](x T) T\n  ensures result == x\n{ x }\n", "fn f[T](x T) T\n  ensures result == x\n{ x }\n",
			[]string{"f.wsk: f: its type parameters changed, which its contract is about"}},
		{"a binding a parameter hides", lam, swap(lam, "limit := 5", "limit := 6"), nil},
		{"a variant that is another type's now", "type A struct { Red, Blue }\nfn f(x Int) A\n  ensures result == Red\n{ Red }\n",
			"type A struct { Blue }\ntype B struct { Red }\nfn f(x Int) A\n  ensures result == Red\n{ Red }\n",
			[]string{"f.wsk: A changed, which is used by the contract of f", "f.wsk: Red changed, which is used by the contract of f"}},
	} {
		got := guardCompare("f.wsk", parseGuard(t, c.old), parseGuard(t, c.new))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// A function inside a value of the top level is not of the top level, so it is
// not taken for the one there of its name.
func TestGuardNamesAFunctionInsideABinding(t *testing.T) {
	t.Parallel()
	const src = "g := fn(x Int) {\n  fn f(y Int) Int\n    ensures result > 0\n  { 1 }\n  f(x)\n}\nfn f(y Int) Int\n  ensures result > 1\n{ 2 }\n"
	got := guardCompare("f.wsk", parseGuard(t, src), parseGuard(t, strings.Replace(src, "result > 0", "true", 1)))
	if want := []string{"f.wsk: g.f: ensures removed or changed: result > 0"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A program the checker has read holds the rest of a function once for each way
// of reading it, at each `?`: a function is found once, and in no time.
func TestAFunctionAfterManyTriesIsFoundOnce(t *testing.T) {
	t.Parallel()
	const n = 40
	var b strings.Builder
	b.WriteString("fn step(n Int) Result[Int, String] { if n < 0 { Err(\"low\") } else { Ok(n) } }\n\nfn all(x0 Int) Result[Int, String] {\n")
	for i := range n {
		fmt.Fprintf(&b, "  x%d := step(x%d)?\n", i+1, i)
	}
	fmt.Fprintf(&b, "  fn in(y Int) Int\n    ensures result == y\n  { y }\n  Ok(in(x%d))\n}\n", n)
	prog := parseGuard(t, b.String())
	if _, errs := checker.New().Check(prog); len(errs) > 0 {
		t.Fatal(errs)
	}
	if _, order := guardFuncs(prog); !slices.Equal(order, []string{"step", "all", "all.in"}) {
		t.Errorf("got %q", order)
	}
}

// A pattern names the files there were at the revision too: one removed, or
// moved with its contract weakened, is not passed over.
func TestGuardComparesFilesThatAreGone(t *testing.T) {
	t.Parallel()
	const src = "fn f(x Int) Int\n  ensures result == 1\n{ 1 }\n"
	for _, c := range []struct{ name, pattern, want string }{
		{"the whole tree", "/...", "f: removed, it had a contract"},
		{"its directory", "/sub", "f: removed, it had a contract"},
		{"another directory", "", "No declarations loosened"},
	} {
		dir := guardRepo(t, map[string]string{"sub/a.wsk": src, "sub/b.wsk": "x := 1\n", "c.wsk": "x := 1\n"})
		if err := os.Rename(filepath.Join(dir, "sub", "a.wsk"), filepath.Join(dir, "sub", "a.txt")); err != nil {
			t.Fatal(err)
		}
		out, errs, code := guardIn(t, dir, "-since", "HEAD", dir+c.pattern)
		if !strings.Contains(out, c.want) || (code == 0) != (c.pattern == "") {
			t.Errorf("%s: code %d\nstdout:\n%s\nstderr:\n%s", c.name, code, out, errs)
		}
	}
}

// With every file removed, check -allow-empty has something to compare.
func TestCheckComparesWhenEveryFileIsGone(t *testing.T) {
	t.Parallel()
	dir := guardRepo(t, map[string]string{"a.wsk": "fn f(x Int) Int\n  ensures result == 1\n{ 1 }\n"})
	if err := os.Rename(filepath.Join(dir, "a.wsk"), filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal(err)
	}
	out, errs, code := checkIn(t, "-allow-empty", "-since", "HEAD", dir+"/...")
	if code != 1 || !strings.Contains(out, "f: removed, it had a contract") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// What a test file's property and contracts use is compared with the file it
// tests read too, whichever of the two changed. The body of what a property
// tests is free to change; a helper the test file declares is not.
func TestGuardComparesWhatATestFileUses(t *testing.T) {
	t.Parallel()
	const source = "fn half(n Int) Int { n / 2 }\n\nfn small(n Int) Bool { n < 9 }\n"
	const tests = "fn near(a Int, b Int) Bool { a == b }\n\n" +
		"fn propHalf(n Int) { assert(near(half(n), n / 2)) }\n\n" +
		"fn one(n Int) Int\n  ensures small(result)\n{ 1 }\n"
	for _, c := range []struct {
		name, source, tests, want string
	}{
		{"the code tested", strings.Replace(source, "n / 2", "(n - n % 2) / 2", 1), tests, ""},
		{"a helper of the test file", source, strings.Replace(tests, "a == b", "true", 1),
			"a_test.wsk: near changed, which is used by the property propHalf"},
		{"a function a contract of the test file uses", strings.Replace(source, "n < 9", "true", 1), tests,
			"a_test.wsk: small changed, which is used by the contract of one"},
		{"a helper of a property renamed", source, strings.NewReplacer("a == b", "true", "propHalf", "propHalves").Replace(tests),
			"a_test.wsk: near changed, which is used by the property propHalf"},
	} {
		dir := guardRepo(t, map[string]string{"a.wsk": source, "a_test.wsk": tests})
		writeGuardFile(t, dir, "a.wsk", c.source)
		writeGuardFile(t, dir, "a_test.wsk", c.tests)
		out, errs, code := guardIn(t, dir, "-since", "HEAD")
		if c.want == "" && code == 0 {
			continue
		}
		if code != 1 || c.want == "" || strings.Count(out, "\n")-strings.Count(out, "renamed to") != 1 || !strings.Contains(out, c.want) {
			t.Errorf("%s: code %d, want %q\nstdout:\n%s\nstderr:\n%s", c.name, code, c.want, out, errs)
		}
	}
}

// A Go function that a contract calls says what the contract says, so a change
// of what it does, or of what it calls, is reported, and one of its comments
// or its place is not.
func TestGuardReportsAGoFunctionAContractUses(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	const lib = "package calc\n\nimport \"errors\"\n\nvar ErrBig = errors.New(\"big\")\n\nconst most = 100\n\n" +
		"func Small(n int) bool { return check(n) == nil }\n\n" +
		"func check(n int) error {\n\tif n > most {\n\t\treturn ErrBig\n\t}\n\treturn nil\n}\n"
	const prog = "import go \"example.com/app/calc\"\n\nfn clamp(n Int) Int\n  ensures calc.small(result)\n{\n  if n > 100 { 100 } else { n }\n}\n"
	const want = "main.wsk: Go calc.check changed since HEAD, which is used by the contract of clamp"
	for _, c := range []struct{ name, lib, want string }{
		{"laid out otherwise", strings.NewReplacer("func Small", "// Small says so.\nfunc Small", "package calc\n", "package calc\n\n// More.\n",
			"var ErrBig", "var ErrOther = errors.New(\"other\")\n\nvar ErrBig").Replace(lib), ""},
		{"a constant it reads", strings.Replace(lib, "most = 100", "most = 1000", 1), want},
		{"what it calls", strings.Replace(lib, "n > most", "n > most && n < 0", 1), want},
	} {
		dir := guardRepo(t, map[string]string{"go.mod": "module example.com/app\n\ngo 1.27\n", "calc/calc.go": lib, "main.wsk": prog})
		writeGuardFile(t, dir, "calc/calc.go", c.lib)
		out, errs, code := guardIn(t, dir, "-since", "HEAD")
		if c.want == "" && code != 0 || c.want != "" && (code != 1 || !strings.Contains(out, c.want)) {
			t.Errorf("%s: code %d, want %q\nstdout:\n%s\nstderr:\n%s", c.name, code, c.want, out, errs)
		}
	}
}

// A package variable that is read as what is written for it is part of what
// the function that reads it does: a contract that calls the function says
// something else when an element of it, or a number it holds, is another.
func TestGuardReportsAGoTableAContractReads(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	const lib = "package calc\n\nvar limits = [3]int{10, 20, 30}\n\nvar least = 1\n\n" +
		"func Fits(n int) bool { return within(n) }\n\n" +
		"func within(n int) bool {\n\tfor _, m := range limits {\n\t\tif n >= least && n < m {\n\t\t\treturn true\n\t\t}\n\t}\n\treturn false\n}\n"
	const prog = "import go \"example.com/app/calc\"\n\nfn five(n Int) Int\n  ensures calc.fits(result)\n{\n  5\n}\n"
	const want = "main.wsk: Go calc.within changed since HEAD, which is used by the contract of five"
	for _, c := range []struct{ name, from, to, want string }{
		{"laid out otherwise", "var limits = [3]int{10, 20, 30}", "// limits says so.\nvar limits = [...]int{\n\t10,\n\t20,\n\t30,\n}", ""},
		{"an element", "20, 30", "20, 40", want},
		{"a number", "least = 1", "least = 2", want},
	} {
		dir := guardRepo(t, map[string]string{"go.mod": "module example.com/app\n\ngo 1.27\n", "calc/calc.go": lib, "main.wsk": prog})
		writeGuardFile(t, dir, "calc/calc.go", strings.Replace(lib, c.from, c.to, 1))
		out, errs, code := guardIn(t, dir, "-since", "HEAD")
		if c.want == "" && code != 0 || c.want != "" && (code != 1 || !strings.Contains(out, c.want)) {
			t.Errorf("%s: code %d, want %q\nstdout:\n%s\nstderr:\n%s", c.name, code, c.want, out, errs)
		}
	}
}

// A type that a test file says again is one type: a field added to both is no
// change that a contract is about.
func TestGuardReadsATypeATestFileRepeatsOnce(t *testing.T) {
	t.Parallel()
	const was, now = "type T struct { n Int }\n", "type T struct { n Int, m Int }\n"
	const tests = "fn one(v T) Int\n  ensures result == v.n\n{ v.n }\n"
	if got := guardUses("a_test.wsk", parseGuard(t, was+tests), parseGuard(t, now+tests), parseGuard(t, was), parseGuard(t, now)); len(got) > 0 {
		t.Errorf("got %q", got)
	}
}

// A Go constant that a clause names is compared, and so is the Go that a
// contract of a test file reaches through the file it tests.
func TestGuardReportsTheGoAPromiseReaches(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	const lib = "package calc\n\nimport \"errors\"\n\nvar ErrBig = errors.New(\"big\")\n\nconst Most = 100\n\nfunc Fits(n int) bool { return n < 10 }\n\nfunc Small(n int) bool { return n <= 10 }\n"
	const main = "import go \"example.com/app/calc\"\n\nfn small(n Int) Bool { calc.small(n) }\n\nfn clamp(n Int) Int\n  ensures result <= calc.most\n{\n  if n > 100 { 100 } else { n }\n}\n"
	const tests = "fn one(n Int) Int\n  ensures small(result)\n{ 1 }\n"
	const more = "\nfn good(n Int) Bool { match n { 1 => calc.fits(n), _ => true } }\n\nfn g(n Int) Int\n  ensures good(result)\n{ 1 }\n\neffect fn h(n Int) String\n  ensures result != toString(calc.errBig)\n{ \"\" }\n"
	for _, c := range []struct{ name, lib, want string }{
		{"a constant", strings.Replace(lib, "Most = 100", "Most = 1000", 1), "main.wsk: Go calc.Most changed since HEAD, which is used by the contract of clamp"},
		{"through the file tested", strings.Replace(lib, "n <= 10", "true", 1), "main_test.wsk: Go calc.Small changed since HEAD, which is used by the contract of one"},
		{"in the last arm of a match", strings.Replace(lib, "n < 10", "n < 99", 1), "main.wsk: Go calc.Fits changed since HEAD, which is used by the contract of g"},
		{"a constant's type", strings.Replace(lib, "Most =", "Most float64 =", 1), "main.wsk: Go calc.Most changed"},
		{"a sentinel's message", strings.Replace(lib, "\"big\"", "\"large\"", 1), "main.wsk: Go calc.ErrBig changed since HEAD, which is used by the contract of h"},
		{"neither", lib + "\nconst Other = 1\n", ""},
	} {
		dir := guardRepo(t, map[string]string{"go.mod": "module example.com/app\n\ngo 1.27\n", "calc/calc.go": lib, "main.wsk": main + more, "main_test.wsk": tests})
		writeGuardFile(t, dir, "calc/calc.go", c.lib)
		out, errs, code := guardIn(t, dir, "-since", "HEAD")
		if c.want == "" && code != 0 || c.want != "" && (code != 1 || strings.Count(out, c.want) != 1) {
			t.Errorf("%s: code %d, want %q\nstdout:\n%s\nstderr:\n%s", c.name, code, c.want, out, errs)
		}
	}
}

// A package is known by the name before its major version; and Go that no
// promise used can go, with the import, though a clause names a field.
func TestGuardReadsOnlyTheGoAPromiseUses(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	const mod = "module example.com/app\n\ngo 1.27\n"
	const v2 = "package lib\n\nconst Most = 100\n"
	dir := guardRepo(t, map[string]string{"go.mod": mod, "lib/v2/lib.go": v2,
		"a.wsk": "import go \"example.com/app/lib/v2\"\neffect fn f(n Int) Int\n  ensures result <= lib.most\n{ 1 }\n"})
	writeGuardFile(t, dir, "lib/v2/lib.go", strings.Replace(v2, "100", "1000", 1))
	if out, errs, code := guardIn(t, dir, "-since", "HEAD"); code != 1 || !strings.Contains(out, "Most changed since HEAD, which is used by the contract of f") {
		t.Errorf("major version: code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}

	const rest = "type V struct { n Int }\nfn f(v V) Int\n  ensures result == v.n\n{ v.n }\n"
	dir = guardRepo(t, map[string]string{"go.mod": mod, "lib/lib.go": "package lib\n\nimport \"fmt\"\n\nfunc Dump(s string) { fmt.Println(s) }\n",
		"a.wsk": "import go \"example.com/app/lib\"\neffect fn dump(s String) { lib.dump(s) }\n" + rest})
	writeGuardFile(t, dir, "a.wsk", rest)
	if err := os.Rename(filepath.Join(dir, "lib", "lib.go"), filepath.Join(dir, "lib", "lib.txt")); err != nil {
		t.Fatal(err)
	}
	if out, errs, code := guardIn(t, dir, "-since", "HEAD"); code != 0 {
		t.Errorf("Go removed: code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A clause that calls a function is not asked of the solver, and does not stop
// guard (it used to, with a panic) when another clause changed.
func TestGuardAsksNothingOfAClauseThatCallsAFunction(t *testing.T) {
	t.Parallel()
	const small = "fn small(n Int) Bool { n <= 10 }\n"
	old := small + "fn f(x Int) Int\n  requires x > 0\n  ensures small(result)\n{ 1 }\n"
	lines, notes := guardProved(t, old, strings.Replace(old, "x > 0", "x > 0 && x > 5", 1))
	if len(lines) != 1 || !strings.Contains(lines[0], "f: requires removed or changed: x > 0") || len(notes) != 0 {
		t.Errorf("lines %q, notes %q", lines, notes)
	}
}

// A requires added that asks no more, by the clauses there were, is no
// loosening.
func TestGuardPassesARequiresThatAsksNoMore(t *testing.T) {
	t.Parallel()
	old := "fn f(x Int) Int\n  requires x > 5\n  ensures result > 0\n{ 1 }\n"
	lines, notes := guardProved(t, old, strings.Replace(old, "  requires x > 5\n", "  requires x > 5\n  requires x > 0\n", 1))
	if len(lines) != 0 || len(notes) != 1 {
		t.Errorf("lines %q, notes %q", lines, notes)
	}
}
