package compiler_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
)

// result is the returned value of the function, not a binding called result
// somewhere else in the program.
func TestResultIsTheReturnedValueNotABindingCalledResult(t *testing.T) {
	got := bothAgree(t, `
result := 7
fn f() Int
  ensures result == 8
{
  8
}
fn g() Int
  ensures result == 7
{
  8
}
print(f())
print(assertViolates(fn() { g() }).clause)
print(assertViolates(fn() { g() }).values)
`)
	want := "8\nresult == 7\n{result: 8}\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A parameter or a global called result is left alone where the contract
// does not use the returned value: it must still compile and run.
func TestAParameterCalledResultSurvivesAPrecondition(t *testing.T) {
	got := bothAgree(t, `
result := true
fn flagged() Int
  requires result
{
  1
}
fn h(result Int) Int
  requires result > 0
{
  result
}
print(flagged())
print(h(5))
print(assertViolates(fn() { h(0) }).clause)
`)
	want := "1\n5\nresult > 0\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestResultInAFunctionWithNoValueIsRefusedEvenWithABindingCalledResult(t *testing.T) {
	prog := parseFor(t, "result := 1\nfn f()\n  ensures result > 0\n{\n  print(1)\n}\n")
	_, errs := checker.NewWithDialect(dialect.Whisker).Check(prog)
	var found bool
	for _, e := range errs {
		found = found || strings.Contains(e.Error(), "returns no value")
	}
	if !found {
		t.Errorf("errors: %v", errs)
	}
}
