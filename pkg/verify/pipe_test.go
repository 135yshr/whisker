package verify_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// Each contract keeps its arithmetic away from the limits: an overflow is an
// obligation of its own, which is not what these tests are about.
const pipeInc = `fn inc(x Int) Int
  requires x < 9223372036854775807
  ensures result == x + 1
{
  x + 1
}

`

// x |> inc is the call inc(x).
func TestAPipeIntoANameIsACall(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, pipeInc+`fn piped(x Int) Int
  requires x < 9223372036854775807
  ensures result == x + 1
{
  x |> inc
}
`, "piped")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("want proved, got %+v", rep)
	}
}

// A chain is two calls.
func TestAPipeChainIsTwoCalls(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, pipeInc+`fn twice(x Int) Int
  requires x < 9223372036854775806
  ensures result == x + 2
{
  x |> inc |> inc
}
`, "twice")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("want proved, got %+v", rep)
	}
}

const pipeSub = `fn sub(a Int, b Int) Int
  requires a >= 0 && b >= 0
  ensures result == a - b
{
  a - b
}

`

// The value on the left is the first argument: a |> sub(b) is sub(a, b).
func TestAPipeIntoACallTakesTheFirstPlace(t *testing.T) {
	t.Parallel()
	src := pipeSub + `fn %s(a Int, b Int) Int
  requires a >= 0 && b >= 0
  ensures result == a - b
{
  %s
}
`
	good := mustTranslate(t, fmt.Sprintf(src, "ok", "a |> sub(b)"), "ok")
	if rep := solveWith(t, good); rep.Status != verify.Proved {
		t.Errorf("a |> sub(b) is sub(a, b): %+v", rep)
	}
	bad := mustTranslate(t, fmt.Sprintf(src, "bad", "b |> sub(a)"), "bad")
	if rep := solveWith(t, bad); rep.Status != verify.Counterexample {
		t.Errorf("b |> sub(a) is sub(b, a), which breaks the contract: %+v", rep)
	}
}

// A pipe that breaks the callee's requires is a call obligation, named as
// the pipe was written.
func TestAPipeThatBreaksARequiresIsACounterexample(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn half(n Int) Int
  requires n >= 0
  ensures result <= n
{
  n / 2
}

fn bad(x Int) Int {
  x |> half
}
`, "bad")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample {
		t.Fatalf("want a counterexample, got %+v", rep)
	}
	if !strings.Contains(rep.Violates, "x |> half") || !strings.Contains(rep.Violates, "requires") {
		t.Errorf("want the pipe as written in %q", rep.Violates)
	}
}

// A builtin on the right is refused as it is in a call.
func TestAPipeIntoABuiltinIsRefused(t *testing.T) {
	t.Parallel()
	_, err := translate(t, pipeInc+`fn f(xs List[Int]) List[Int]
  ensures result == xs
{
  xs |> reverse
}
`, "f")
	if err == nil {
		t.Fatal("want a refusal")
	}
}

// len on the right is len of the left.
func TestAPipeIntoLen(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn f(xs List[Int]) Int
  ensures result == len(xs)
{
  xs |> len
}
`, "f")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("want proved, got %+v", rep)
	}
}
