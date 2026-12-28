package linter

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/whisker"
)

func parse(t *testing.T, input string) *ast.Program {
	t.Helper()
	prog, errs := whisker.Parse(input, "test.wsk")
	if len(errs) > 0 {
		for _, e := range errs {
			t.Log(e)
		}
		t.Fatalf("parse errors")
	}
	return prog
}

func lint(t *testing.T, input string) []Diagnostic {
	t.Helper()
	prog := parse(t, input)
	return New().Lint(prog)
}

func findByRule(diags []Diagnostic, rule string) []Diagnostic {
	var result []Diagnostic
	for _, d := range diags {
		if d.Rule == rule {
			result = append(result, d)
		}
	}
	return result
}

// --- unused-var rule ---

func TestUnusedVarRule_Unused(t *testing.T) {
	t.Parallel()
	diags := lint(t, "x := 1\nprint(2)\n")
	found := findByRule(diags, "unused-var")
	if len(found) == 0 {
		t.Fatal("expected unused-var warning for x")
	}
}

// A file of declarations alone is imported, and what it declares used, by
// others. A test file is not.
func TestUnusedVarLeavesAFileToImportAlone(t *testing.T) {
	t.Parallel()
	const src = "rate := 1\nfn f() Int {\n  spare := 1\n  2\n}\n"
	for file, want := range map[string]int{"money.wsk": 1, "money_test.wsk": 2} {
		prog, errs := whisker.Parse(src, file)
		if len(errs) > 0 {
			t.Fatal(errs)
		}
		if found := findByRule(New().Lint(prog), "unused-var"); len(found) != want {
			t.Errorf("%s: %v, want %d findings", file, found, want)
		}
	}
	// Nor is one that does something.
	for _, src := range []string{
		"rate := 1\nspare := 2\n_ := print(rate)\n",
		"spare := print(1)\n",
		"effect fn f() Int { print(1)\n 1 }\nspare := 1 + f()\n",
		"effect fn show(a Int, b Int) Int {\n  print(a)\n  b\n}\nspare := 1 |> show(2)\n",
		"effect fn show(a Int, b Int) Int {\n  print(a)\n  b\n}\nspare := [1] |> map(show(1))\n",
		"effect fn show(a Int, b Int) Int {\n  print(a)\n  b\n}\nspare := show(1)(2)\n",
		"effect fn show(a Int, b Int) Int {\n  print(a)\n  b\n}\nlater := show(1)\nspare := later(2)\n",
		"effect fn show(a Int, b Int) Int {\n  print(a)\n  b\n}\nlater := 1 |> show\nspare := later(2)\n",
		"effect fn show(a Int, b Int) Int {\n  print(a)\n  b\n}\nspare := 2 |> (1 |> show)\n",
		"effect fn show(a Int, b Int, c Int) Int {\n  print(a)\n  b + c\n}\nspare := 3 |> (1 |> show(2))\n",
	} {
		if found := findByRule(lint(t, src), "unused-var"); len(found) != 1 {
			t.Errorf("%q: %v, want one finding", src, found)
		}
	}
	// A function that is only named does nothing.
	for _, src := range []string{
		"seed := 42\nrate := seed * 2\n",
		"show := fn(s String) { print(s) }\nrate := 2\n",
		"effect fn show(s String) { print(s) }\nhandlers := [show]\n",
		"effect fn show(a Int, b Int) Int {\n  print(a)\n  b\n}\nlater := show(1)\n",
		"effect fn show(a Int, b Int) Int {\n  print(a)\n  b\n}\nhandlers := [show(1)]\n",
		"effect fn show(a Int, b Int) Int {\n  print(a)\n  b\n}\nhandler := 1 |> show\n",
		"effect fn show(a Int, b Int, c Int) Int {\n  print(a)\n  b + c\n}\nhandler := 2 |> (1 |> show)\n",
		"effect fn show(a Int, b Int, c Int) Int {\n  print(a)\n  b + c\n}\nhandler := show(1)(2)\n",
	} {
		if found := findByRule(lint(t, src), "unused-var"); len(found) != 0 {
			t.Errorf("%q: %v, want none", src, found)
		}
	}
}

func TestUnusedVarRule_Used(t *testing.T) {
	t.Parallel()
	diags := lint(t, `x := 1
print(x)`)
	found := findByRule(diags, "unused-var")
	if len(found) != 0 {
		t.Fatalf("unexpected unused-var warning: %v", found)
	}
}

func TestUnusedVarRule_UnderscoreIgnored(t *testing.T) {
	t.Parallel()
	diags := lint(t, `_ := 1`)
	found := findByRule(diags, "unused-var")
	if len(found) != 0 {
		t.Fatalf("unexpected unused-var warning for _: %v", found)
	}
}

func TestUnusedVarRule_FuncParamIgnored(t *testing.T) {
	t.Parallel()
	diags := lint(t, `fn f(x Int) {
  print(1)
}`)
	found := findByRule(diags, "unused-var")
	if len(found) != 0 {
		t.Fatalf("unexpected unused-var warning for function param: %v", found)
	}
}

// --- empty-block rule ---

func TestEmptyBlockRule_EmptyFunc(t *testing.T) {
	t.Parallel()
	diags := lint(t, `fn f() { }`)
	found := findByRule(diags, "empty-block")
	if len(found) == 0 {
		t.Fatal("expected empty-block warning for empty function")
	}
}

func TestEmptyBlockRule_NonEmptyFunc(t *testing.T) {
	t.Parallel()
	diags := lint(t, `fn f() {
  print(1)
}`)
	found := findByRule(diags, "empty-block")
	if len(found) != 0 {
		t.Fatalf("unexpected empty-block warning: %v", found)
	}
}

func TestEmptyBlockRule_EmptyElseOk(t *testing.T) {
	t.Parallel()
	diags := lint(t, `if true {
  print(1)
}`)
	found := findByRule(diags, "empty-block")
	if len(found) != 0 {
		t.Fatalf("unexpected empty-block warning for missing else: %v", found)
	}
}

// --- integration ---

func TestLintCleanCode(t *testing.T) {
	t.Parallel()
	diags := lint(t, `fn fib(n Int) Int {
  if n <= 1 {
    n
  } else {
    fib(n - 1) + fib(n - 2)
  }
}

each(range(0, 10), fn(i Int) { print(fib(i)) })`)
	if len(diags) != 0 {
		for _, d := range diags {
			t.Log(d)
		}
		t.Fatalf("expected no diagnostics for clean code, got %d", len(diags))
	}
}

func TestVariableUsedOnlyInAGuardIsUsed(t *testing.T) {
	t.Parallel()
	diags := lint(t, `type Option struct { Some(value), None }
fn f(o Option) Int {
  limit := 3
  match o { Some(v) if v > limit => v, _ => 0 }
}
print(f(Some(5)))`)
	for _, d := range diags {
		if d.Rule == "unused-var" {
			t.Errorf("unexpected diagnostic: %v", d)
		}
	}
}

func TestPatternBindingShadowingABuiltinIsReported(t *testing.T) {
	t.Parallel()
	diags := lint(t, `type Option struct { Some(value), None }
print(match Some("a") { Some(upper) => upper, None => "" })`)
	found := false
	for _, d := range diags {
		if d.Rule == "shadows-builtin" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected a shadows-builtin warning, got %v", diags)
	}
}

func TestPatternBindingDoesNotUseTheOuterVariable(t *testing.T) {
	t.Parallel()
	diags := lint(t, `type Option struct { Some(value), None }
fn f(o Option) Int {
  v := 99
  match o { Some(v) if v > 0 => 1, _ => 0 }
}
print(f(Some(5)))`)
	for _, d := range diags {
		if d.Rule == "unused-var" && strings.Contains(d.Message, "v") {
			return
		}
	}
	t.Errorf("the outer v is never used, got %v", diags)
}

func TestPatternBindingTakesItsNameWhereItIsWritten(t *testing.T) {
	t.Parallel()
	// same(x) is written before the arm binds x, so it uses the outer one.
	diags := lint(t, `type Pair struct { P(first, second) }
fn same(n Int) Int { n }
fn f(p Pair) Int {
  x := 1
  match p { P(same(x), x) => x, _ => 0 }
}
print(f(P(1, 1)))`)
	for _, d := range diags {
		if d.Rule == "unused-var" {
			t.Errorf("the outer x is used by same(x), got %v", d)
		}
	}
}

func TestTupleBindingsAreLinted(t *testing.T) {
	t.Parallel()
	got := findByRule(lint(t, "fn f() Int {\n  (a, b) := (1, 2)\n  a\n}\n"), "unused-var")
	if len(got) != 1 || !strings.Contains(got[0].Message, `"b"`) {
		t.Errorf("want b reported unused, got %v", got)
	}
	if got := findByRule(lint(t, "fn f() Int {\n  (a, _) := (1, 2)\n  a\n}\n"), "unused-var"); len(got) != 0 {
		t.Errorf("_ is for what is not wanted, got %v", got)
	}
}

func TestSnakeCaseRule_WhiskerCamelCase(t *testing.T) {
	t.Parallel()
	diags := lint(t, "fn checkedClamp(someValue Int) Int {\n  innerName := someValue\n  innerName\n}\nfn testAbsOfANegative() {\n  assert(true)\n}\n")
	if found := findByRule(diags, "snake-case"); len(found) != 0 {
		t.Fatalf("snake-case flagged Whisker camelCase names: %v", found)
	}
}
