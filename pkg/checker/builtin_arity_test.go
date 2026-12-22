package checker_test

import (
	"strings"
	"testing"
)

// Calling a builtin with the wrong number of arguments used to be nobody's
// error in Whisker: the CLI spliced the arguments into a Go call and let the Go
// compiler refuse it — naming `rt.Lower` at a line of generated code — while
// the playground's interpreter counted them itself and answered with a
// Failure. The same program was a build failure on one backend and a
// recoverable value on the other (#155). The count is the checker's to report,
// so that both backends are handed a program whose builtin calls already add
// up.
func TestCallingABuiltinWithTooFewArgumentsIsReportedHere(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `print(lower())`)
	if len(errs) != 1 {
		t.Fatalf("expected one error, got %d: %v", len(errs), errs)
	}
	want := "lower requires 1 argument(s), got 0"
	if !strings.Contains(errs[0].Message, want) {
		t.Errorf("expected %q, got %q", want, errs[0].Message)
	}
}

// The wording is the one the runtime already uses for a builtin held as a
// value, so a program is told the same thing wherever the count is noticed.
func TestTheArityErrorIsWordedAsTheRuntimeWordsIt(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `print(replace("a", "b"))`)
	if len(errs) != 1 {
		t.Fatalf("expected one error, got %d: %v", len(errs), errs)
	}
	want := "replace requires 3 argument(s), got 2"
	if !strings.Contains(errs[0].Message, want) {
		t.Errorf("expected %q, got %q", want, errs[0].Message)
	}
}

func TestCallingABuiltinWithTooManyArgumentsIsReportedHere(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `print(len([1, 2], 3))`)
	if len(errs) != 1 {
		t.Fatalf("expected one error, got %d: %v", len(errs), errs)
	}
	want := "len requires 1 argument(s), got 2"
	if !strings.Contains(errs[0].Message, want) {
		t.Errorf("expected %q, got %q", want, errs[0].Message)
	}
}

// The error carries the position of the call that is wrong, which is the whole
// point of reporting it here rather than letting `go build` name a line of
// generated Go.
func TestTheArityErrorCarriesThePositionOfTheCall(t *testing.T) {
	t.Parallel()
	_, errs := check(t, "xs := [1, 2]\nprint(len())")
	if len(errs) != 1 {
		t.Fatalf("expected one error, got %d: %v", len(errs), errs)
	}
	if errs[0].Pos.Line != 2 {
		t.Errorf("expected the error on line 2, got line %d (%s)", errs[0].Pos.Line, errs[0])
	}
}

// A builtin that takes what it is given has no count to be wrong about.
func TestAVariadicBuiltinTakesAnyNumberOfArguments(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		`print()`,
		`print(1)`,
		`print(1, 2, 3)`,
	} {
		if _, errs := check(t, src); len(errs) > 0 {
			t.Errorf("%s: unexpected errors: %v", src, errs)
		}
	}
}

// A pipe hands the builtin on its right the value on its left, so that value
// counts towards the arity. Counting only the written arguments would refuse
// the form the tutorial teaches.
func TestAPipeSuppliesAnArgumentToTheCallOnItsRight(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		`print([1, 2, 3] |> map(fn(x) { x * 2 }))`,
		`print([3, 1, 2] |> sort)`,
		`print("  a  " |> trim |> upper)`,
		`print([1, 2, 3] |> print)`,
	} {
		if _, errs := check(t, src); len(errs) > 0 {
			t.Errorf("%s: unexpected errors: %v", src, errs)
		}
	}
}

// And a pipe into a builtin that wants more than the one value it is handed is
// still the wrong count. This is the form that used to reach `go build` as
// "not enough arguments in call to rt.Replace".
func TestAPipeIntoABuiltinWantingMoreIsStillWrong(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `print("a-b" |> replace)`)
	if len(errs) != 1 {
		t.Fatalf("expected one error, got %d: %v", len(errs), errs)
	}
	want := "replace requires 3 argument(s), got 1"
	if !strings.Contains(errs[0].Message, want) {
		t.Errorf("expected %q, got %q", want, errs[0].Message)
	}
}

// A binding of a builtin's name is called by the binding's own shape, not the
// builtin's, wherever the call reaches the binding rather than the builtin.
// Today a call always reaches the builtin (#154), so a binding is not a way
// out of the count — but a *read* of the name is the binding, and calling
// through that read is the binding's arity. The builtin's must not be imposed
// on it.
func TestABuiltinsArityIsNotImposedOnAValueHoldingSomethingElse(t *testing.T) {
	t.Parallel()
	src := `f := fn(a, b) { a + b }
print(f(1, 2))`
	if _, errs := check(t, src); len(errs) > 0 {
		t.Errorf("unexpected errors: %v", errs)
	}
}

// The count is reported once for each call that is wrong, wherever the call is
// written. Some expressions are walked more than the once that is obvious — a
// match arm's pattern is inferred as a reference as well as matched — and a
// count reported per walk would say the same thing twice about one call.
func TestAWrongCountIsReportedOncePerCall(t *testing.T) {
	t.Parallel()
	src := `fn inAFunction() String { lower() }
fn inAPureFunction() Int { len() }
inALambda := fn() { upper() }
effect fn inAnEffect() Int {
  print(trim())
  1
}
inAnArm := match 1 {
  1 => sort(),
  _ => []
}`
	_, errs := check(t, src)
	if len(errs) != 5 {
		t.Fatalf("expected one error for each of the five calls, got %d: %v", len(errs), errs)
	}
	seen := make(map[string]int)
	for _, e := range errs {
		seen[e.Message]++
	}
	for _, name := range []string{"lower", "len", "upper", "trim", "sort"} {
		want := name + " requires 1 argument(s), got 0"
		if seen[want] != 1 {
			t.Errorf("%q reported %d times, want once (all: %v)", want, seen[want], errs)
		}
	}
}
