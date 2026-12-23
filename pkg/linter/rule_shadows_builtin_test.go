package linter

import (
	"strings"
	"testing"
)

// only returns the diagnostics this rule raised, so that a program written to
// trip it does not have to avoid tripping every other rule as well.
func only(diags []Diagnostic, rule string) []Diagnostic {
	var kept []Diagnostic
	for _, d := range diags {
		if d.Rule == rule {
			kept = append(kept, d)
		}
	}
	return kept
}

// A binding takes a builtin's name for as long as it is in scope, wherever the
// name is written (#154). That is the ordinary rule, and it means an accident
// nothing else can report: the program is correct, it just no longer has the
// builtin. Said at the binding, the reader sees both names at once.
func TestABindingOverABuiltinIsReported(t *testing.T) {
	t.Parallel()
	diags := only(lint(t, `xs := [3, 1, 2]
len := len(xs)
print(len)`), "shadows-builtin")
	if len(diags) != 1 {
		t.Fatalf("expected one diagnostic, got %d: %v", len(diags), diags)
	}
	want := `binding "len" shadows the builtin len; calls to len in this scope reach the binding`
	if got := diags[0].Message; got != want {
		t.Errorf("says %q, want %q", got, want)
	}
	if diags[0].Pos.Line != 2 {
		t.Errorf("reported on line %d, want line 2 — where the name is taken", diags[0].Pos.Line)
	}
	if diags[0].Severity != Warning {
		t.Errorf("severity is %v, want a warning: the program is correct", diags[0].Severity)
	}
}

// A parameter is a binding too, and the one most likely to be written without
// noticing: `indexOf`, `len` and `sort` are ordinary names for an argument.
func TestAParameterOverABuiltinIsReported(t *testing.T) {
	t.Parallel()
	diags := only(lint(t, `fn summary(indexOf Int, xs List) String {
  toString(indexOf)
}
print(summary(1, [1, 2]))`), "shadows-builtin")
	if len(diags) != 1 {
		t.Fatalf("expected one diagnostic, got %d: %v", len(diags), diags)
	}
	if got := diags[0].Message; !strings.Contains(got, `parameter "indexOf" shadows the builtin indexOf`) {
		t.Errorf("says %q, want it to name the parameter", got)
	}
}

func TestALambdaParameterOverABuiltinIsReported(t *testing.T) {
	t.Parallel()
	diags := only(lint(t, `f := fn(sort) { sort }
print(f(1))`), "shadows-builtin")
	if len(diags) != 1 {
		t.Fatalf("expected one diagnostic, got %d: %v", len(diags), diags)
	}
	if got := diags[0].Message; !strings.Contains(got, `parameter "sort"`) {
		t.Errorf("says %q, want it to name the lambda's parameter", got)
	}
}

// A struct or alias constructor is taken over by the same rule, so it is worth
// the same warning — and the declaration may be written after the binding.
func TestABindingOverAConstructorIsReported(t *testing.T) {
	t.Parallel()
	diags := only(lint(t, `Point := fn(n) { n }
type Point struct {
  x Int
}
type Age Int
Age := fn(n) { n }
print(Point(1))
print(Age(1))`), "shadows-builtin")
	if len(diags) != 2 {
		t.Fatalf("expected two diagnostics, got %d: %v", len(diags), diags)
	}
	if got := diags[0].Message; !strings.Contains(got, `shadows the struct Point`) {
		t.Errorf("says %q, want it to name the struct", got)
	}
	if got := diags[1].Message; !strings.Contains(got, `shadows the new type Age`) {
		t.Errorf("says %q, want it to name the new type", got)
	}
}

// A name that is nobody else's is not reported, which is nearly every name.
func TestAnOrdinaryBindingIsNotReported(t *testing.T) {
	t.Parallel()
	diags := only(lint(t, `total := 1
names := ["a"]
fn add(a Int, b Int) Int { a + b }
print(add(total, 1))
print(names)`), "shadows-builtin")
	if len(diags) != 0 {
		t.Errorf("expected no diagnostics, got %v", diags)
	}
}

// Reading a builtin as a value is not shadowing it — nothing is bound.
func TestNamingABuiltinAsAValueIsNotReported(t *testing.T) {
	t.Parallel()
	diags := only(lint(t, `f := upper
print(f("hi"))
print(map(["a"], upper))`), "shadows-builtin")
	if len(diags) != 0 {
		t.Errorf("expected no diagnostics, got %v", diags)
	}
}

// A binding written inside a body is reported there, where it takes the name.
func TestABindingInsideABodyIsReportedThere(t *testing.T) {
	t.Parallel()
	diags := only(lint(t, `fn scoped(s String) String {
  trim := fn(x) { x }
  trim(s)
}
print(scoped("a"))`), "shadows-builtin")
	if len(diags) != 1 {
		t.Fatalf("expected one diagnostic, got %d: %v", len(diags), diags)
	}
	if diags[0].Pos.Line != 2 {
		t.Errorf("reported on line %d, want line 2", diags[0].Pos.Line)
	}
}

// A top-level function named after a builtin takes the name as surely as a binding
// does, and used to be unreachable instead.
func TestAFunctionNamedAfterABuiltinIsReported(t *testing.T) {
	t.Parallel()
	diags := only(lint(t, `fn sort(a Int, b Int) Int { a + b }
print(sort(1, 2))`), "shadows-builtin")
	if len(diags) != 1 {
		t.Fatalf("expected one diagnostic, got %d: %v", len(diags), diags)
	}
	if got := diags[0].Message; !strings.Contains(got, `function "sort" shadows the builtin sort`) {
		t.Errorf("says %q, want it to name the function", got)
	}
}

// The warning points at the identifier that takes the name, not at the start
// of the statement that declares it.
func TestShadowWarningPointsAtTheIdentifier(t *testing.T) {
	t.Parallel()
	diags := only(lint(t, "fn shadow(len Int) Int {\n  len\n}\ng := fn(head) { head }\nprint(shadow(1))"), "shadows-builtin")
	if len(diags) < 2 {
		t.Fatalf("expected two diagnostics, got %v", diags)
	}
	if p := diags[0].Pos; p.Line != 1 || p.Column != 11 {
		t.Errorf("parameter reported at %d:%d, want 1:11", p.Line, p.Column)
	}
	if p := diags[1].Pos; p.Line != 4 || p.Column != 9 {
		t.Errorf("lambda parameter reported at %d:%d, want 4:9", p.Line, p.Column)
	}
}

// err is no builtin any more, so a name bound as err shadows nothing.
func TestAnErrNameShadowsNothing(t *testing.T) {
	t.Parallel()
	src := "fn g(err Int) Int {\n  err\n}\n"
	if diags := only(lint(t, src), "shadows-builtin"); len(diags) != 0 {
		t.Errorf("unexpected diagnostics: %v", diags)
	}
}
