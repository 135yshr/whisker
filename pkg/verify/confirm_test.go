package verify_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/135yshr/whisker-site/pkg/verify"
)

// When the run does not break the contract, the solver's input rested on a
// callee doing what it never does, and the answer stays unknown, in the words it
// has always had.
func TestACounterexampleTheRunDoesNotShowStaysUnknown(t *testing.T) {
	v := mustTranslate(t, `meow g(x int) int
  vow prey >= 0
{
  x * 0 + 1
}

meow f(x int) int
  vow prey >= 1
{
  g(x)
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Unknown ||
		!strings.Contains(rep.Detail, "it relies on the contract of g and not on what it does, so this may not be a real counterexample") {
		t.Errorf("want unknown, got %+v", rep)
	}
}

// A call that hands a callee what breaks its requires, through the result of
// another callee, is confirmed the same way: the run stops at that requires.
func TestABrokenRequiresOfACalleeIsConfirmedByRunningIt(t *testing.T) {
	v := mustTranslate(t, `meow h(n int) int
  beg n > 0
  vow prey == n
{
  n
}

meow g(x int) int
  vow prey == x
{
  x
}

meow f(x int) int {
  h(g(x))
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Violates, "satisfies requires n > 0 of h") {
		t.Fatalf("want a counterexample of the call, got %+v", rep)
	}
	if !regexp.MustCompile(`^x = (0|-\d+)$`).MatchString(rep.Detail) {
		t.Errorf("x should be 0 or less: %+v", rep)
	}
}

// A callee that calls itself cannot be expanded, so a counterexample that rests
// on its contract is not confirmed and stays unknown.
func TestARecursiveCalleeKeepsTheAnswerUnknown(t *testing.T) {
	v := mustTranslate(t, `meow count(xs litter[int]) int
  vow prey >= 0
{
  peek(xs) {
    [] => 0,
    [_, ..rest] => count(rest)
  }
}

meow f(xs litter[int]) int
  vow prey >= 1
{
  count(xs)
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Unknown || !strings.Contains(rep.Detail, "it relies on the contract of count and not on what it does") {
		t.Errorf("want unknown, got %+v", rep)
	}
}

// A callee that calls another is expanded through it, and a callee's own
// requires, which a run would stop at first, is taken to hold.
func TestConfirmingExpandsCalleesThroughTheirCallees(t *testing.T) {
	v := mustTranslate(t, `meow inner(x int) int
  beg x > 0
  vow prey >= 0
{
  x - 1
}

meow outer(x int) int
  beg x > 0
  vow prey >= 0
{
  inner(x) + 1
}

meow f(x int) int
  beg x == 7
  vow prey < 5
{
  outer(x)
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || rep.Detail != "x = 7" {
		t.Errorf("want a counterexample x = 7, got %+v", rep)
	}
}

// The input is written back as literals of every kind a parameter can be: a
// list, a tuple and an unsigned number as well as an int.
func TestConfirmingRunsListTupleAndUnsignedInputs(t *testing.T) {
	v := mustTranslate(t, `meow g(x int) bool
  vow prey == (x > 0)
{
  x > 0
}

meow f(xs litter[int], p (int, bool), u uint) bool
  vow !prey || len(xs) > 5
{
  nyan (n, flag) = p
  flag && g(n)
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample ||
		!regexp.MustCompile(`^xs = \[[-\d, ]*\], p = \([1-9]\d*, true\), u = \d+$`).MatchString(rep.Detail) {
		t.Errorf("want a counterexample with the three inputs, got %+v", rep)
	}
}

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

// A division by zero through a callee stops the run at the division, before the
// ensures is reached, so what breaks is the divisor and not the ensures.
func TestADivisorThroughACalleeIsConfirmedAndNotTheEnsures(t *testing.T) {
	v := mustTranslate(t, `meow half(x int) int
  vow prey >= 0
{
  sniff (x < 0) { 0 } scratch { x / 2 }
}

meow via_callee(x int) int
  vow prey >= 0
{
  10 / half(x)
}
`, "via_callee")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || rep.Detail != "x = 0" ||
		!strings.Contains(rep.Violates, "the divisor in 10 / half(x) is not zero") {
		t.Errorf("want the divisor to break at x = 0, got %+v", rep)
	}
}

// An obligation met after a division of the function's own assumes the divisor
// was not zero: a run that divided by zero stopped there.
func TestAnEnsuresAssumesTheDivisorsBeforeItAreNotZero(t *testing.T) {
	v := mustTranslate(t, `meow g(d int) int
  vow d != 0
{
  10 / d
}
`, "g")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Violates, "the divisor in 10 / d is not zero") {
		t.Errorf("want only the divisor to break, got %+v", rep)
	}
}
