package verify_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// An input the solver found but could not confirm is kept as the arguments of
// a call, as a counterexample's are, so that a run of the function can decide
// it: here g's body cannot be expanded (it calls toString), so the solver
// only had g's contract to go on.
func TestAnUnconfirmedCounterexampleKeepsItsInput(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn g(n Int) Int
  ensures result == n
{
  t := toString(n)
  n
}

fn f(n Int) Int
  ensures result > n
{
  g(n)
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Unknown || len(rep.Args) != 1 || rep.Args[0] == "" {
		t.Errorf("want unknown with the solver's input, got %+v", rep)
	}
}
