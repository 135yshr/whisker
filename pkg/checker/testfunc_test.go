package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/parser"
	"github.com/135yshr/whisker/pkg/whisker"
)

// testFileErrs checks src as a test file of the dialect and joins the errors.
func testFileErrs(t *testing.T, d *dialect.Dialect, src string) string {
	t.Helper()
	var errs []*checker.TypeError
	if d == dialect.Whisker {
		prog, perrs := whisker.Parse(src, "t_test.wsk")
		if len(perrs) > 0 {
			t.Fatalf("parse: %v\n%s", perrs, src)
		}
		_, errs = checker.NewWithDialect(d, checker.WithTestFile()).Check(prog)
	} else {
		prog, perrs := parser.New(lexer.New(src, "t_test.nyan").Tokens()).Parse()
		if len(perrs) > 0 {
			t.Fatalf("parse: %v\n%s", perrs, src)
		}
		_, errs = checker.NewWithDialect(d, checker.WithTestFile()).Check(prog)
	}
	var b strings.Builder
	for _, e := range errs {
		b.WriteString(e.Error() + "\n")
	}
	return b.String()
}

// A test function states what it checks with judge (assert) and gives nothing
// back, so a type written for its result is refused.
func TestATestFunctionMayNotWriteAReturnType(t *testing.T) {
	tests := []struct {
		name string
		d    *dialect.Dialect
		src  string
		want string
	}{
		{"test", dialect.Meow, "meow test_eq() bool {\n  1 == 2\n}\n", "test function test_eq returns nothing: state what it checks with judge, nya~"},
		{"prop", dialect.Meow, "meow prop_small(n int) bool {\n  n != n\n}\n", "property function prop_small returns nothing: state what it checks with judge, nya~"},
		{"fuzz", dialect.Meow, "meow fuzz_x(n int) bool {\n  n != n\n}\n", "fuzz function fuzz_x returns nothing: state what it checks with judge, nya~"},
		{"catwalk", dialect.Meow, "meow catwalk_x() bool {\n  yarn\n}\n", "catwalk function catwalk_x returns nothing: state what it checks with judge, nya~"},
		{"prop", dialect.Whisker, "fn propSmall(n Int) Bool {\n  n != n\n}\n", "property function propSmall returns nothing: state what it checks with assert"},
		{"fuzz", dialect.Whisker, "fn fuzzX(n Int) Bool {\n  n != n\n}\n", "fuzz function fuzzX returns nothing: state what it checks with assert"},
		{"example", dialect.Whisker, "fn exampleX() Bool {\n  true\n}\n", "example function exampleX returns nothing: state what it checks with assert"},
		// Unit is a type written for the result too.
		{"unit", dialect.Meow, "meow test_u() unit {\n  judge(yarn)\n}\n", "test function test_u returns nothing"},
		{"Unit", dialect.Whisker, "fn exampleU() Unit {\n  assert(true)\n}\n", "example function exampleU returns nothing"},
	}
	for _, tt := range tests {
		t.Run(tt.d.Name+"/"+tt.name, func(t *testing.T) {
			got := testFileErrs(t, tt.d, tt.src)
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
	got := testFileErrs(t, dialect.Whisker, "fn testEq() Bool {\n  1 == 2\n}\n")
	want := `testEq is no longer run as a test: write eq := test("testEq", fn() { ... })`
	if !strings.Contains(got, want) || strings.Contains(got, "returns nothing") {
		t.Errorf("errors %q, want only %q", got, want)
	}
}

// When what follows test is not a name, as in test5Pins, the message keeps
// the function's own name, and what it suggests is accepted as written.
func TestARetiredTestNameThatStartsWithADigit(t *testing.T) {
	got := testFileErrs(t, dialect.Whisker, "fn test5Pins() {\n  assert(true)\n}\n")
	want := `test5Pins is no longer run as a test: write test5Pins := test("test5Pins", fn() { ... })`
	if !strings.Contains(got, want) {
		t.Errorf("errors %q, want %q", got, want)
	}
	if got := testFileErrs(t, dialect.Whisker, "test5Pins := test(\"test5Pins\", fn() { assert(true) })\n"); got != "" {
		t.Errorf("the suggestion gives errors %q, want none", got)
	}
}

// The error is at the return type.
func TestTheReturnTypeIsWhereTheErrorPoints(t *testing.T) {
	got := testFileErrs(t, dialect.Meow, "meow test_eq() bool {\n  1 == 2\n}\n")
	if !strings.Contains(got, ":1:16:") {
		t.Errorf("errors %q, want the position of bool (1:16)", got)
	}
}

// Only a test function is held to it: a name that merely begins like one is
// not, nor is a test-named function in a program that is not a test file.
func TestOtherFunctionsMayWriteAReturnType(t *testing.T) {
	if got := testFileErrs(t, dialect.Whisker, "fn testimony() Bool {\n  true\n}\nfn tester() Int {\n  1\n}\n"); got != "" {
		t.Errorf("whisker: errors %q, want none", got)
	}
	if got := testFileErrs(t, dialect.Meow, "meow helper() bool {\n  yarn\n}\nmeow tests() int {\n  1\n}\n"); got != "" {
		t.Errorf("meow: errors %q, want none", got)
	}
	if got := checkErrors(t, "meow test_eq() bool {\n  yarn\n}\n"); got != "" {
		t.Errorf("outside a test file: errors %q, want none", got)
	}
}

// Without a written type, a last value that is not used is found as before.
func TestATestFunctionWithoutAReturnTypeKeepsTheUnusedValueError(t *testing.T) {
	got := testFileErrs(t, dialect.Meow, "meow test_eq() {\n  1 == 2\n}\n")
	if !strings.Contains(got, "this bool is never used") || strings.Contains(got, "returns nothing") {
		t.Errorf("errors %q, want only the unused-value error", got)
	}
	got = testFileErrs(t, dialect.Whisker, "fn exampleEq() {\n  1 == 2\n}\n")
	if !strings.Contains(got, "this Bool is never used") || strings.Contains(got, "returns nothing") {
		t.Errorf("errors %q, want only the unused-value error", got)
	}
	if got := testFileErrs(t, dialect.Meow, "meow test_ok() {\n  judge(1 == 1)\n}\n"); got != "" {
		t.Errorf("errors %q, want none", got)
	}
}
