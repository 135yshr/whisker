package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/whisker"
)

// testFileErrs checks src as a test file and joins the errors.
func testFileErrs(t *testing.T, src string) string {
	t.Helper()
	prog, perrs := whisker.Parse(src, "t_test.wsk")
	if len(perrs) > 0 {
		t.Fatalf("parse: %v\n%s", perrs, src)
	}
	_, errs := checker.New(checker.WithTestFile()).Check(prog)
	var b strings.Builder
	for _, e := range errs {
		b.WriteString(e.Error() + "\n")
	}
	return b.String()
}

// A test function states what it checks with assert and gives nothing back,
// so a type written for its result is refused.
func TestATestFunctionMayNotWriteAReturnType(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"prop", "fn propSmall(n Int) Bool {\n  n != n\n}\n", "property function propSmall returns nothing: state what it checks with assert"},
		{"fuzz", "fn fuzzX(n Int) Bool {\n  n != n\n}\n", "fuzz function fuzzX returns nothing: state what it checks with assert"},
		{"example", "fn exampleX() Bool {\n  true\n}\n", "example function exampleX returns nothing: state what it checks with assert"},
		// Unit is a type written for the result too.
		{"Unit", "fn exampleU() Unit {\n  assert(true)\n}\n", "example function exampleU returns nothing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := testFileErrs(t, tt.src)
			if !strings.Contains(got, tt.want) {
				t.Errorf("errors %q, want %q", got, tt.want)
			}
			if strings.Count(got, "returns nothing") != 1 {
				t.Errorf("errors %q, want the one mistake reported once", got)
			}
		})
	}
}

// In Whisker a test is a value, so a testXxx is refused once, for being a
// function, whatever its result type says.
func TestAWhiskerTestFunctionIsRefusedOnce(t *testing.T) {
	t.Parallel()
	got := testFileErrs(t, "fn testEq() Bool {\n  1 == 2\n}\n")
	want := `testEq is no longer run as a test: write eq := test("testEq", fn() { ... })`
	if !strings.Contains(got, want) || strings.Contains(got, "returns nothing") {
		t.Errorf("errors %q, want only %q", got, want)
	}
}

// When what follows test is not a name, as in test5Pins, the message keeps
// the function's own name, and what it suggests is accepted as written.
func TestARetiredTestNameThatStartsWithADigit(t *testing.T) {
	t.Parallel()
	got := testFileErrs(t, "fn test5Pins() {\n  assert(true)\n}\n")
	want := `test5Pins is no longer run as a test: write test5Pins := test("test5Pins", fn() { ... })`
	if !strings.Contains(got, want) {
		t.Errorf("errors %q, want %q", got, want)
	}
	if got := testFileErrs(t, "test5Pins := test(\"test5Pins\", fn() { assert(true) })\n"); got != "" {
		t.Errorf("the suggestion gives errors %q, want none", got)
	}
}

// The error is at the return type.
func TestTheReturnTypeIsWhereTheErrorPoints(t *testing.T) {
	t.Parallel()
	got := testFileErrs(t, "fn exampleEq() Bool {\n  1 == 2\n}\n")
	if !strings.Contains(got, ":1:16:") {
		t.Errorf("errors %q, want the position of Bool (1:16)", got)
	}
}

// Only a test function is held to it: a name that merely begins like one is
// not, nor is a test-named function in a program that is not a test file.
func TestOtherFunctionsMayWriteAReturnType(t *testing.T) {
	t.Parallel()
	if got := testFileErrs(t, "fn testimony() Bool {\n  true\n}\nfn tester() Int {\n  1\n}\n"); got != "" {
		t.Errorf("errors %q, want none", got)
	}
	if got := testFileErrs(t, "fn helper() Bool {\n  true\n}\nfn tests() Int {\n  1\n}\n"); got != "" {
		t.Errorf("errors %q, want none", got)
	}
	if got := checkErrors(t, "fn exampleEq() Bool {\n  true\n}\n"); got != "" {
		t.Errorf("outside a test file: errors %q, want none", got)
	}
}

// Without a written type, a last value that is not used is found as before.
func TestATestFunctionWithoutAReturnTypeKeepsTheUnusedValueError(t *testing.T) {
	t.Parallel()
	got := testFileErrs(t, "fn exampleEq() {\n  1 == 2\n}\n")
	if !strings.Contains(got, "this Bool is never used") || strings.Contains(got, "returns nothing") {
		t.Errorf("errors %q, want only the unused-value error", got)
	}
	if got := testFileErrs(t, "fn exampleOk() {\n  assert(1 == 1)\n}\n"); got != "" {
		t.Errorf("errors %q, want none", got)
	}
}
