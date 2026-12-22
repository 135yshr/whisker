package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

const inWindowSrc = `fn inWindow(d Int, today Int) Bool
  ensures !result || d <= today
{
  d >= 0 && d <= today && d > today - 7
}

fn canApprove(verified Bool, d Int, today Int) Bool
  ensures !result || inWindow(d, today)
{
  verified && inWindow(d, today)
}
`

// A callee is a function of its arguments: two calls with the same arguments
// are the same value, so a partial contract is enough to prove that a function
// returns what its callee returns.
func TestTwoCallsWithTheSameArgumentsAreTheSameValue(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, inWindowSrc, "canApprove")
	if s := script(v); !strings.Contains(s, "(declare-fun inWindow_result_1 ((_ BitVec 64) (_ BitVec 64)) Bool)") {
		t.Errorf("the callee is not a function of its arguments:\n%s", s)
	}
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("canApprove should be proved: %+v", rep)
	}
}

// A callee that takes and returns a tuple is a function of every element, and
// two calls on equal arguments return equal tuples.
func TestACalleeOfTuplesIsAFunctionOfItsArguments(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn order(p (Int, Int)) (Int, Int)
  ensures result == p || result == swapped(p)
{
  (a, b) := p
  if a <= b { (a, b) } else { (b, a) }
}

fn swapped(p (Int, Int)) (Int, Int) {
  (a, b) := p
  (b, a)
}

fn twice(p (Int, Int)) Bool
  ensures result
{
  order(p) == order(p)
}
`, "twice")
	if s := script(v); !strings.Contains(s, "(declare-fun order_result.0_1 ((_ BitVec 64) (_ BitVec 64)) (_ BitVec 64))") {
		t.Errorf("a function per element is expected:\n%s", s)
	}
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("twice should be proved: %+v", rep)
	}
}

// Calls with different arguments are not the same value, and a partial contract
// still limits what is known of the result.
func TestAPartialContractStillLimitsWhatIsKnown(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"other arguments": `fn g(x Int) Bool
  ensures !result || x > 0
{
  x > 1
}

fn f(x Int, y Int) Bool
  ensures !result || g(y)
{
  g(x)
}
`,
		"more than the contract says": `fn g(x Int) Int
  ensures result >= 0
{
  x * x
}

fn f(x Int) Int
  ensures result == 5
{
  g(x)
}
`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := mustTranslate(t, src, "f")
			if rep := solveWith(t, v); rep.Status == verify.Proved {
				t.Errorf("must not be proved: %+v", rep)
			}
		})
	}
}
