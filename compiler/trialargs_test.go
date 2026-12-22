package compiler_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
)

// The arguments a trial reports make the call that failed again: each kind of
// value a trial generates is written as source that stands for it.
func TestTheArgumentsOfATrialRunAgain(t *testing.T) {
	t.Parallel()
	const source = `type Color struct {
  Red
  Green(shade Int)
}

type Point struct {
  x Int
  y String
}

fn all(n Int, u UInt, f Float, b Bool, r Rune, s String, xs List[Int], t (Int, String), c Color, p Point, o Option[Int], d Dict[Int]) Int
  ensures result == 1
{
  0
}

fn low(n Int) Int
  requires n < -9223372036854775807
  ensures result > 0
{
  n
}

fn full(s String, xs List[Color], d Dict[Point], o Option[Color]) Int
  requires len(s) > 0 && len(xs) > 0 && len(d) > 0 && o != None
  ensures result == 0
{
  len(xs)
}

fn small(n Int) Int
  ensures result > 0
{
  n
}
`
	c := compiler.New(nil)
	trials, err := c.TryContracts("f.wsk", []byte(source), []string{"all", "small", "low", "full"}, 7, 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range []string{"all", "small", "low", "full"} {
		trial := trials.Trials[fn]
		if len(trial.Argv) == 0 {
			t.Fatalf("%s: no arguments to run again: %+v %v", fn, trial, trials.NotTried)
		}
		raw := map[string]string{}
		for k, v := range trial.Raw {
			raw[k] = string(v)
		}
		said, err := c.RunCall("f.wsk", []byte(source), fn, trial.Argv, raw, nil)
		if err != nil {
			t.Fatalf("%s(%s): %v", fn, strings.Join(trial.Argv, ", "), err)
		}
		if !strings.Contains(said, "contract violated: "+fn+" ensures ") {
			t.Errorf("%s(%s) said %q", fn, strings.Join(trial.Argv, ", "), said)
		}
	}
	if got := trials.Trials["small"].Argv; !slices.Equal(got, []string{"0"}) {
		t.Errorf("small: %q", got)
	}
}
