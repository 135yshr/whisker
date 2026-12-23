package verify_test

import (
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/verify"
)

// The model of a Go function is evaluated, on each input, in the time the
// solver is given when that is longer than its own: a -timeout given for a
// busy machine reaches the comparison with Go too.
func TestTheModelIsEvaluatedInTheSolversTimeWhenThatIsLonger(t *testing.T) {
	t.Parallel()
	if got := verify.EvalTimeout(120 * time.Second); got != 120*time.Second {
		t.Errorf("EvalTimeout(120s) = %s, want 120s", got)
	}
}

// A shorter time for the solver, the default included, leaves the evaluation
// its own 30 seconds: the solver's time is for a proof, and an evaluation that
// runs out of time is an error, never a proof.
func TestTheModelKeepsItsOwnTimeWhenTheSolversIsShorter(t *testing.T) {
	t.Parallel()
	for _, timeout := range []time.Duration{0, verify.DefaultTimeout, 30 * time.Second} {
		if got := verify.EvalTimeout(timeout); got != 30*time.Second {
			t.Errorf("EvalTimeout(%s) = %s, want 30s", timeout, got)
		}
	}
}
