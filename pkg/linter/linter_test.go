package linter

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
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
	return NewWithDialect(dialect.Whisker).Lint(prog)
}

// lintAll runs every rule, the snake_case one among them, which NewWithDialect
// leaves out for Whisker, whose names the checker already holds to camelCase.
func lintAll(t *testing.T, input string) []Diagnostic {
	t.Helper()
	return New().Lint(parse(t, input))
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

// --- snake_case rule ---
//
// Whisker is camelCase and its linter does not run this rule, so these run the
// rule on a parsed program directly, through lintAll.

func TestSnakeCaseRule_BadVar(t *testing.T) {
	diags := lintAll(t, `myVar := 1`)
	found := findByRule(diags, "snake-case")
	if len(found) == 0 {
		t.Fatal("expected snake-case warning for myVar")
	}
}

func TestSnakeCaseRule_GoodVar(t *testing.T) {
	diags := lintAll(t, `my_var := 1`)
	found := findByRule(diags, "snake-case")
	if len(found) != 0 {
		t.Fatalf("unexpected snake-case warning: %v", found)
	}
}

func TestSnakeCaseRule_BadFunc(t *testing.T) {
	diags := lintAll(t, `fn myFunc() { }`)
	found := findByRule(diags, "snake-case")
	if len(found) == 0 {
		t.Fatal("expected snake-case warning for myFunc")
	}
}

func TestSnakeCaseRule_GoodFunc(t *testing.T) {
	diags := lintAll(t, `fn my_func() {
  print(1)
}`)
	found := findByRule(diags, "snake-case")
	if len(found) != 0 {
		t.Fatalf("unexpected snake-case warning: %v", found)
	}
}

func TestSnakeCaseRule_Underscore(t *testing.T) {
	diags := lintAll(t, `_ := 1`)
	found := findByRule(diags, "snake-case")
	if len(found) != 0 {
		t.Fatalf("unexpected snake-case warning for _: %v", found)
	}
}

// --- unused-var rule ---

func TestUnusedVarRule_Unused(t *testing.T) {
	diags := lint(t, `x := 1`)
	found := findByRule(diags, "unused-var")
	if len(found) == 0 {
		t.Fatal("expected unused-var warning for x")
	}
}

func TestUnusedVarRule_Used(t *testing.T) {
	diags := lint(t, `x := 1
print(x)`)
	found := findByRule(diags, "unused-var")
	if len(found) != 0 {
		t.Fatalf("unexpected unused-var warning: %v", found)
	}
}

func TestUnusedVarRule_UnderscoreIgnored(t *testing.T) {
	diags := lint(t, `_ := 1`)
	found := findByRule(diags, "unused-var")
	if len(found) != 0 {
		t.Fatalf("unexpected unused-var warning for _: %v", found)
	}
}

func TestUnusedVarRule_FuncParamIgnored(t *testing.T) {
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
	diags := lint(t, `fn f() { }`)
	found := findByRule(diags, "empty-block")
	if len(found) == 0 {
		t.Fatal("expected empty-block warning for empty function")
	}
}

func TestEmptyBlockRule_NonEmptyFunc(t *testing.T) {
	diags := lint(t, `fn f() {
  print(1)
}`)
	found := findByRule(diags, "empty-block")
	if len(found) != 0 {
		t.Fatalf("unexpected empty-block warning: %v", found)
	}
}

func TestEmptyBlockRule_EmptyElseOk(t *testing.T) {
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
	got := findByRule(lint(t, "fn f() Int {\n  (a, b) := (1, 2)\n  a\n}\n"), "unused-var")
	if len(got) != 1 || !strings.Contains(got[0].Message, `"b"`) {
		t.Errorf("want b reported unused, got %v", got)
	}
	if got := findByRule(lint(t, "fn f() Int {\n  (a, _) := (1, 2)\n  a\n}\n"), "unused-var"); len(got) != 0 {
		t.Errorf("_ is for what is not wanted, got %v", got)
	}
	if got := findByRule(lintAll(t, "(oneThing, b) := (1, 2)\nprint(oneThing, b)\n"), "snake-case"); len(got) != 1 {
		t.Errorf("want oneThing flagged, got %v", got)
	}
}

func TestSnakeCaseRule_WhiskerCamelCase(t *testing.T) {
	diags := lint(t, "fn checkedClamp(someValue Int) Int {\n  innerName := someValue\n  innerName\n}\nfn testAbsOfANegative() {\n  assert(true)\n}\n")
	if found := findByRule(diags, "snake-case"); len(found) != 0 {
		t.Fatalf("snake-case flagged Whisker camelCase names: %v", found)
	}
}
