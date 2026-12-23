package checker_test

import (
	"strings"
	"testing"
)

// A contract cannot call a function with effects through a variable: the
// variable's type says it has them.
func TestAContractCannotCallThroughAVariable(t *testing.T) {
	t.Parallel()
	got := contractErrs(t, `effect fn noisy() Bool {
  print("side effect")
  true
}
predicate := noisy
fn f() Int
  requires predicate()
{
  1
}
`)
	if !strings.Contains(got, "cannot call predicate, which has side effects") {
		t.Errorf("errors:\n%s", got)
	}
	// A variable that takes a builtin's name is still a variable.
	got = contractErrs(t, `effect fn noisy() Bool {
  print("side effect")
  true
}
len := noisy
fn f() Int
  requires len()
{
  1
}
`)
	if !strings.Contains(got, "cannot call len, which has side effects") {
		t.Errorf("errors:\n%s", got)
	}
	// The builtin itself is still fine.
	if got := contractErrs(t, "fn f(s String) Int\n  requires len(s) > 0\n{\n  1\n}\n"); got != "" {
		t.Errorf("errors:\n%s", got)
	}
	// A pure function called by name is still fine.
	if got := contractErrs(t, "fn ok() Bool {\n  true\n}\nfn f() Int\n  requires ok()\n{\n  1\n}\n"); got != "" {
		t.Errorf("errors:\n%s", got)
	}
}
