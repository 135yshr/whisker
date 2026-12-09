package meowtest_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/meowrt"
	meowtest "github.com/135yshr/whisker/runtime/testing"
)

func pass() *meowrt.Func {
	return meowrt.NewFunc("body", func(...meowrt.Value) meowrt.Value { return meowrt.NewUnit() })
}

func failWith(msg string) *meowrt.Func {
	return meowrt.NewFunc("body", func(...meowrt.Value) meowrt.Value {
		return meowtest.Judge(meowrt.NewBool(false), meowrt.NewString(msg))
	})
}

func named(name string, body *meowrt.Func) meowrt.Value {
	return meowtest.NewTest(meowrt.NewString(name), body)
}

func group(name string, tests ...meowrt.Value) meowrt.Value {
	return meowtest.Describe(meowrt.NewString(name), meowrt.NewList(tests...))
}

// lines are the lines RunTests printed, without the colour codes Reset leaves
// off for a buffer.
func lines(out string) []string {
	return strings.Split(strings.TrimRight(out, "\n"), "\n")
}

func TestRunTestsRunsTheTestsInOrderAndPassesOverOtherValues(t *testing.T) {
	out, _ := setup(t)
	meowtest.RunTests(
		named("first", pass()),
		meowrt.NewInt(1),
		group("group", named("inner", pass()), group("deeper", named("leaf", failWith("no")))),
		named("last", pass()),
	)
	want := []string{
		"  PASS: first",
		"  PASS: group / inner",
		"  FAIL: group / deeper / leaf - " + meowrt.Say("no"),
		"  PASS: last",
	}
	if got := lines(out.String()); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A name two tests share is numbered from the second on, and a number another
// test's name already has is skipped.
func TestRunTestsNumbersAShownNameThatRepeats(t *testing.T) {
	out, _ := setup(t)
	meowtest.RunTests(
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
func TestRunTestsWritesControlCharactersAndFailsAnEmptyName(t *testing.T) {
	out, _ := setup(t)
	meowtest.RunTests(named("a\nb\tc", pass()), named("", pass()), group("", named("x", pass())))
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
func TestABodyThatGivesBackAnErrFails(t *testing.T) {
	out, _ := setup(t)
	body := meowrt.NewFunc("body", func(...meowrt.Value) meowrt.Value { return meowrt.Err(meowrt.NewString("bad")) })
	meowtest.RunTests(named("t", body))
	if got := out.String(); !strings.Contains(got, "FAIL: t - ") || !strings.Contains(got, "bad") {
		t.Errorf("got %q", got)
	}
}

func TestTestNameJoinsItsPieces(t *testing.T) {
	got := meowtest.TestName(meowrt.NewString("pin "), meowrt.NewInt(5), meowrt.NewString(" of "), meowrt.NewString("太郎"))
	if s := got.(*meowrt.String).Val; s != "pin 5 of 太郎" {
		t.Errorf("got %q", s)
	}
}

func TestATestPrintsAsItsName(t *testing.T) {
	if got := named("ガター", pass()).String(); got != `test "ガター"` {
		t.Errorf("got %q", got)
	}
}
