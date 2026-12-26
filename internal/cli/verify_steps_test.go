package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/verify"
)

// slowOnLarge is skipped by verify, and makes far more steps than a run has on
// a large n, as one that counts Fibonacci numbers does.
const slowOnLarge = "fn fib(n Int) Int\n  ensures result >= 0\n{\n  t := toString(n)\n" +
	"  if n < 2 { if n < 0 { 0 } else { n } } else { fib(n - 1) + fib(n - 2) }\n}\n"

// With no -seed two runs try the same inputs, from seed 1, and an input the
// function does not end on in its steps is left out the same way each time.
func TestVerifyTriesTheSameInputsEachTime(t *testing.T) {
	t.Parallel()
	needTrial(t)
	first, code := verifyFile(t, dialect.Whisker, slowOnLarge)
	if code != 0 || !strings.Contains(first, "seed 1;") || !strings.Contains(first, "more did not end within the steps a run has") {
		t.Errorf("code %d:\n%s", code, first)
	}
	if again, _ := verifyFile(t, dialect.Whisker, slowOnLarge); again != first {
		t.Errorf("the second run differs:\n%s\nfrom\n%s", again, first)
	}
}

// A run stopped by the clock says nothing of the function: it is undecided,
// whatever it was before. Another error of a run leaves it as it is.
func TestAnInterruptedRunLeavesTheFunctionUndecided(t *testing.T) {
	t.Parallel()
	o := outcome{skipped: "it calls toString", rep: verify.Report{Func: "f"}}
	if o.interruptedBy(errors.New("does not build")) || o.skipped == "" {
		t.Errorf("after another error: %+v", o)
	}
	if !o.interruptedBy(fmt.Errorf("f: %w", verify.RunOutOfTime("the run", 5*time.Minute))) {
		t.Fatal("not seen as interrupted")
	}
	want := "the run was still running after 5m0s, so nothing was decided: run it again, on a machine less busy"
	if o.skipped != "" || o.rep.Func != "f" || o.rep.Status != verify.Undecided || o.rep.Detail != want {
		t.Errorf("got %+v", o)
	}
}
