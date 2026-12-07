package verify_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/135yshr/whisker-site/pkg/verify"
)

// A counterexample that rests on what a callee promises is run to see whether
// it is real. When the run breaks the contract it is one, whatever it relied on.
func TestACounterexampleThroughACalleeIsConfirmedByRunningIt(t *testing.T) {
	v := mustTranslate(t, `meow g(x int) bool
  vow prey == (x > 0)
{
  x > 0
}

meow f(x int) bool
  vow !prey || x > 5
{
  g(x)
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || !regexp.MustCompile(`^x = [1-5]$`).MatchString(rep.Detail) {
		t.Fatalf("want a counterexample x = 1..5, got %+v", rep)
	}
	if !strings.Contains(rep.Violates, "ensures") {
		t.Errorf("violates %q", rep.Violates)
	}
}
