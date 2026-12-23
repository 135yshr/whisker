package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/whisker"
)

func parseOnly(t *testing.T, src string) *ast.Program {
	t.Helper()
	prog, errs := whisker.Parse(src, "test.wsk")
	if len(errs) > 0 {
		t.Fatalf("parse errors: %v", errs)
	}
	return prog
}

// contractErrs checks a Whisker program and returns its errors as text.
func contractErrs(t *testing.T, src string) string {
	t.Helper()
	l := parseOnly(t, src)
	_, errs := checker.New().Check(l)
	var b strings.Builder
	for _, e := range errs {
		b.WriteString(e.Error() + "\n")
	}
	return b.String()
}

func TestContractMustBeBool(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, "fn f(x Int) Int\n  requires x + 1\n{\n  x\n}\n")
	if !strings.Contains(got, "A contract must be a bool, got Int") {
		t.Errorf("errors:\n%s", got)
	}
}

func TestContractIsHeldToPurity(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, "effect fn noisy(x Int) Bool {\n  print(x)\n  true\n}\nfn f(x Int) Int\n  requires noisy(x)\n  requires print(x) == print(x)\n{\n  x\n}\n")
	if !strings.Contains(got, "a contract clause must be pure, so it cannot call noisy") || !strings.Contains(got, "a contract clause must be pure, so it cannot call print") {
		t.Errorf("errors:\n%s", got)
	}
}

// Any function without effects may be called in a contract.
func TestContractMayCallAPureFunction(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, "fn positive(x Int) Bool {\n  x > 0\n}\nfn f(x Int) Int\n  requires positive(x)\n  ensures positive(result)\n{\n  x\n}\n")
	if got != "" {
		t.Errorf("errors:\n%s", got)
	}
}

func TestResultIsTheReturnType(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, "fn f(x Int) Int\n  ensures result >= 0\n{\n  x\n}\n")
	if got != "" {
		t.Errorf("errors:\n%s", got)
	}
	// result is an int, so using it as a string is a type error.
	got = contractErrs(t, "fn f(x Int) Int\n  ensures result + \"a\" == \"a\"\n{\n  x\n}\n")
	if got == "" {
		t.Error("result should be an int, so adding a string is an error")
	}
}

func TestResultOnlyInEnsures(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, "fn f(x Int) Int\n  requires result > 0\n{\n  x\n}\n")
	if !strings.Contains(got, "can only be used in an") {
		t.Errorf("errors:\n%s", got)
	}
}

func TestResultInAFunctionWithNoValue(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, "effect fn f(x Int)\n  ensures result > 0\n{\n  print(x)\n}\n")
	if !strings.Contains(got, "cannot be used in the ensures clause of a function that returns no value") {
		t.Errorf("errors:\n%s", got)
	}
	// An ensures that does not mention result is fine without a return value.
	if got := contractErrs(t, "effect fn f(x Int)\n  ensures x > 0\n{\n  print(x)\n}\n"); got != "" {
		t.Errorf("errors:\n%s", got)
	}
}

func TestParameterNamedResultClashes(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, "fn f(result Int) Int\n  ensures result >= 0\n{\n  result\n}\n")
	if !strings.Contains(got, "parameter result clashes with result in the ensures clause") {
		t.Errorf("errors:\n%s", got)
	}
	// With no ensures, a parameter called result is an ordinary parameter.
	if got := contractErrs(t, "fn f(result Int) Int\n  requires result > 0\n{\n  result\n}\n"); got != "" {
		t.Errorf("errors:\n%s", got)
	}
}

func TestContractSeesParametersAndTopLevelNames(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, "limit := 10\nfn f(x Int) Int\n  requires x < limit\n  ensures result <= limit\n{\n  x\n}\n")
	if got != "" {
		t.Errorf("errors:\n%s", got)
	}
}

func TestContractCannotSeeALocalOfTheBody(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, "fn f(x Int) Int\n  requires y > 0\n{\n  y := 1\n  x\n}\n")
	if !strings.Contains(got, "undefined variable y") {
		t.Errorf("errors:\n%s", got)
	}
}

func TestAFunctionThatIsNotPureMayCarryAContract(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, "effect fn f(x Int) Int\n  requires x > 0\n{\n  print(x)\n  x\n}\n")
	if got != "" {
		t.Errorf("errors:\n%s", got)
	}
}

func TestContractMessagesSpeakWhisker(t *testing.T) {
	t.Parallel()
	prog, perrs := whisker.Parse("effect fn f(x Int)\n  ensures result > 0\n{\n  print(x)\n}\nfn g(x Int) Int\n  requires result > 0\n{\n  x\n}\n", "t.wsk")
	if len(perrs) > 0 {
		t.Fatal(perrs)
	}
	_, errs := checker.New().Check(prog)
	var b strings.Builder
	for _, e := range errs {
		b.WriteString(e.Error() + "\n")
	}
	got := b.String()
	if !strings.Contains(got, "result cannot be used in the ensures clause of a function that returns no value") ||
		!strings.Contains(got, "result can only be used in an ensures clause") {
		t.Errorf("errors:\n%s", got)
	}
}
