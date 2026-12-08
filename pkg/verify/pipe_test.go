package verify_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker-site/pkg/verify"
)

// Each contract keeps its arithmetic away from the limits: an overflow is an
// obligation of its own, which is not what these tests are about.
const pipeIncMeow = `meow inc(x int) int
  beg x < 9223372036854775807
  vow prey == x + 1
{
  x + 1
}

`

// x |=| inc is the call inc(x).
func TestAPipeIntoANameIsACall(t *testing.T) {
	v := mustTranslate(t, pipeIncMeow+`meow piped(x int) int
  beg x < 9223372036854775807
  vow prey == x + 1
{
  x |=| inc
}
`, "piped")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("want proved, got %+v", rep)
	}
}

// A chain is two calls.
func TestAPipeChainIsTwoCalls(t *testing.T) {
	v := mustTranslate(t, pipeIncMeow+`meow twice(x int) int
  beg x < 9223372036854775806
  vow prey == x + 2
{
  x |=| inc |=| inc
}
`, "twice")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("want proved, got %+v", rep)
	}
}

const pipeSubMeow = `meow sub(a int, b int) int
  beg a >= 0 && b >= 0
  vow prey == a - b
{
  a - b
}

`

// The value on the left is the first argument: a |=| sub(b) is sub(a, b).
func TestAPipeIntoACallTakesTheFirstPlace(t *testing.T) {
	src := pipeSubMeow + `meow %s(a int, b int) int
  beg a >= 0 && b >= 0
  vow prey == a - b
{
  %s
}
`
	good := mustTranslate(t, fmt.Sprintf(src, "ok", "a |=| sub(b)"), "ok")
	if rep := solveWith(t, good); rep.Status != verify.Proved {
		t.Errorf("a |=| sub(b) is sub(a, b): %+v", rep)
	}
	bad := mustTranslate(t, fmt.Sprintf(src, "bad", "b |=| sub(a)"), "bad")
	if rep := solveWith(t, bad); rep.Status != verify.Counterexample {
		t.Errorf("b |=| sub(a) is sub(b, a), which breaks the contract: %+v", rep)
	}
}

// A pipe that breaks the callee's requires is a call obligation, named as
// the pipe was written.
func TestAPipeThatBreaksARequiresIsACounterexample(t *testing.T) {
	v := mustTranslate(t, `meow half(n int) int
  beg n >= 0
  vow prey <= n
{
  n / 2
}

meow bad(x int) int {
  x |=| half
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
	_, err := translate(t, pipeIncMeow+`meow f(xs litter[int]) litter[int]
  vow prey == xs
{
  xs |=| lick(inc)
}
`, "f")
	if err == nil {
		t.Fatal("want a refusal")
	}
}

// len on the right is len of the left.
func TestAPipeIntoLen(t *testing.T) {
	v := mustTranslate(t, `meow f(xs litter[int]) int
  vow prey == len(xs)
{
  xs |=| len
}
`, "f")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("want proved, got %+v", rep)
	}
}
