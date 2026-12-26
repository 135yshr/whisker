package verify

import "testing"

// The model of a Go function is evaluated, on each input, in the steps the
// solver is given when they are more than its own: a larger -steps reaches the
// comparison with Go too. Fewer, the default included, leave the evaluation
// its own: the solver's are for a proof, and an evaluation that runs out of
// them is an error, never a proof.
func TestTheModelIsEvaluatedInTheMoreOfItsStepsAndTheSolvers(t *testing.T) {
	t.Parallel()
	for given, want := range map[uint32]uint32{
		0:             evalSteps,
		1:             evalSteps,
		2 * evalSteps: 2 * evalSteps,
	} {
		if got := (Limit{Steps: given}).atLeast(evalSteps).steps(mixedScript); got != want {
			t.Errorf("given %d steps: %d, want %d", given, got, want)
		}
	}
}
