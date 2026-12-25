package cli

import (
	"slices"
	"strings"
	"testing"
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
			[]string{"f.wsk: Kind: changed, which may leave fewer inputs to the contract of width"}},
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
	} {
		dir := guardRepo(t, map[string]string{"a.wsk": source, "a_test.wsk": tests})
		writeGuardFile(t, dir, "a.wsk", c.source)
		writeGuardFile(t, dir, "a_test.wsk", c.tests)
		out, errs, code := guardIn(t, dir, "-since", "HEAD")
		if c.want == "" && code == 0 {
			continue
		}
		if code != 1 || c.want == "" || strings.Count(out, "\n") != 1 || !strings.Contains(out, c.want) {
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
