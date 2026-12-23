package rttesting_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

func pass() *rt.Func {
	return rt.NewFunc("body", func(...rt.Value) rt.Value { return rt.NewUnit() })
}

func failWith(msg string) *rt.Func {
	return rt.NewFunc("body", func(...rt.Value) rt.Value {
		return rttesting.Assert(rt.NewBool(false), rt.NewString(msg))
	})
}

func named(name string, body *rt.Func) rt.Value {
	return rttesting.NewTest(rt.NewString(name), body)
}

func group(name string, tests ...rt.Value) rt.Value {
	return rttesting.Describe(rt.NewString(name), rt.NewList(tests...))
}

// lines are the lines RunTests printed, without the color codes Reset leaves
// off for a buffer.
func lines(out string) []string {
	return strings.Split(strings.TrimRight(out, "\n"), "\n")
}

// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestRunTestsRunsTheTestsInOrderAndPassesOverOtherValues(t *testing.T) {
	out, _ := setup(t)
	rttesting.RunTests(
		named("first", pass()),
		rt.NewInt(1),
		group("group", named("inner", pass()), group("deeper", named("leaf", failWith("no")))),
		named("last", pass()),
	)
	want := []string{
		"  PASS: first",
		"  PASS: group / inner",
		"  FAIL: group / deeper / leaf - no",
		"  PASS: last",
	}
	if got := lines(out.String()); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A name two tests share is numbered from the second on, and a number another
// test's name already has is skipped.
// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestRunTestsNumbersAShownNameThatRepeats(t *testing.T) {
	out, _ := setup(t)
	rttesting.RunTests(
		named("foo", pass()),
		named("foo #2", pass()),
		named("foo", pass()),
		named("foo", pass()),
	)
	want := []string{"  PASS: foo", "  PASS: foo #2", "  PASS: foo #3", "  PASS: foo #4"}
	if got := lines(out.String()); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A name keeps to one line, and an empty one fails its test.
// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestRunTestsWritesControlCharactersAndFailsAnEmptyName(t *testing.T) {
	out, _ := setup(t)
	rttesting.RunTests(named("a\nb\tc", pass()), named("", pass()), group("", named("x", pass())))
	want := []string{
		`  PASS: a\nb\tc`,
		"  FAIL:  - test name is empty",
		"  FAIL:  / x - test name is empty",
	}
	if got := lines(out.String()); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A body made as a lambda gives back the Err a ? met, which fails the test.
// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestABodyThatGivesBackAnErrFails(t *testing.T) {
	out, _ := setup(t)
	body := rt.NewFunc("body", func(...rt.Value) rt.Value { return rt.Err(rt.NewString("bad")) })
	rttesting.RunTests(named("t", body))
	if got := out.String(); !strings.Contains(got, "FAIL: t - ") || !strings.Contains(got, "bad") {
		t.Errorf("got %q", got)
	}
}

func TestTestNameJoinsItsPieces(t *testing.T) {
	t.Parallel()
	got := rttesting.TestName(rt.NewString("pin "), rt.NewInt(5), rt.NewString(" of "), rt.NewString("太郎"))
	if s := got.(*rt.String).Val; s != "pin 5 of 太郎" {
		t.Errorf("got %q", s)
	}
}

func TestATestPrintsAsItsName(t *testing.T) {
	t.Parallel()
	if got := named("ガター", pass()).String(); got != `test "ガター"` {
		t.Errorf("got %q", got)
	}
}
