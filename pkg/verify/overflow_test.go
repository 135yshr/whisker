package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// An Int does not wrap in a program: an overflow ends it. So each arithmetic
// operation is something to prove cannot happen, and a function that adds one
// to its parameter has a counterexample at the largest Int, even though the
// wrapped value would break nothing it promises.
func TestAnAdditionThatCanOverflowIsACounterexample(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "fn next(x Int) Int\n  ensures result > x\n{\n  x + 1\n}\n", "next")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || rep.Detail != "x = 9223372036854775807" || rep.Violates != "x + 1 does not overflow" {
		t.Errorf("want the overflow of x + 1 at the largest Int, got %+v", rep)
	}
}

// What comes after an obligation on a path assumes it held, so the contract is
// not broken by a value that wrapped: with the overflow ruled out, x + 1 > x.
func TestTheEnsuresAssumesThatNothingOverflowed(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "fn next(x Int) Int\n  requires x < 9223372036854775807\n  ensures result > x\n{\n  x + 1\n}\n", "next")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("want proved, got %+v", rep)
	}
}

func TestEachArithmeticOperationThatCanOverflowIsAnObligation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, src, fn, detail, violates string
	}{
		{"subtraction", "fn f(x Int) Int\n  ensures result < x\n{\n  x - 1\n}\n", "f", "x = -9223372036854775808", "x - 1 does not overflow"},
		{"multiplication", "fn f(x Int) Int\n  ensures result == x * 2\n{\n  x * 2\n}\n", "f", "x = -9223372036854775808", "x * 2 does not overflow"},
		{"negation", "fn f(x Int) Int\n  ensures result == -x\n{\n  -x\n}\n", "f", "x = -9223372036854775808", "-x does not overflow"},
		{"division", "fn f(x Int, y Int) Int\n  requires y != 0\n  ensures result == result\n{\n  x / y\n}\n", "f", "x = -9223372036854775808, y = -1", "x / y does not overflow"},
		{"remainder", "fn f(x Int, y Int) Int\n  requires y != 0\n  ensures result == result\n{\n  x % y\n}\n", "f", "x = -9223372036854775808, y = -1", "x % y does not overflow"},
		{"unsigned addition", "fn f(x UInt) UInt\n  ensures result > x\n{\n  x + 1u\n}\n", "f", "x = 18446744073709551615", "x + 1u does not overflow"},
		{"unsigned subtraction", "fn f(x UInt, y UInt) UInt\n  ensures result <= x\n{\n  x - y\n}\n", "f", "", "x - y does not overflow"},
		{"unsigned multiplication", "fn f(x UInt) UInt\n  ensures result >= x\n{\n  x * 2u\n}\n", "f", "", "x * 2u does not overflow"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rep := solveWith(t, mustTranslate(t, tc.src, tc.fn))
			if rep.Status != verify.Counterexample || rep.Violates != tc.violates || (tc.detail != "" && rep.Detail != tc.detail) {
				t.Errorf("want a counterexample of %q (%s), got %+v", tc.violates, tc.detail, rep)
			}
		})
	}
}

// Unsigned division and remainder cannot overflow, and a negative literal is a
// constant: neither is an obligation.
func TestNoObligationWhereNothingCanOverflow(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"fn f(x UInt, y UInt) UInt\n  requires y != 0u\n  ensures result <= x\n{\n  x / y\n}\n",
		"fn f(x UInt, y UInt) UInt\n  requires y != 0u\n  ensures result <= x\n{\n  x % y\n}\n",
		"fn f(x Int) Int\n  ensures result == -5\n{\n  -5\n}\n",
	} {
		v := mustTranslate(t, src, "f")
		for _, o := range v.Obligations {
			if o.Kind == "overflow" {
				t.Errorf("unexpected obligation %q in\n%s", o.Description, src)
			}
		}
	}
}

// The arithmetic in a callee's contract is only read, not run, so the caller
// has no overflow to prove for it.
func TestACalleesContractAddsNoOverflowObligation(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn g(n Int) Int
  requires n > -50 && n < 50
  ensures result == n + n
{
  n + n
}

fn f(a Int) Int
  requires a > -50 && a < 50
  ensures result == result
{
  g(a)
}
`, "f")
	for _, o := range v.Obligations {
		if o.Kind == "overflow" {
			t.Errorf("unexpected obligation %q", o.Description)
		}
	}
}

// An overflow that rests on what a callee promises is confirmed by running the
// callee: g gives back its argument, so g(x) + 1 overflows at the largest Int.
func TestAnOverflowThatRestsOnACalleeIsConfirmedByRunningIt(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn g(n Int) Int
  ensures result == n
{
  n
}

fn f(x Int) Int
  ensures result == result
{
  g(x) + 1
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || rep.Detail != "x = 9223372036854775807" || !strings.Contains(rep.Violates, "does not overflow") {
		t.Errorf("want a confirmed overflow, got %+v", rep)
	}
}

// A callee that is run overflows where it is, which stops the run there: that
// is not the overflow of the caller's own arithmetic after it.
func TestAnOverflowInACalleeIsNotTheCallersWhenItIsRun(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn g(n Int) Int
  ensures result > n
{
  n + 1
}

fn f(x Int) Int
  ensures result == result
{
  g(x) + 1
}
`, "f")
	if rep := solveWith(t, v); rep.Status == verify.Proved {
		t.Errorf("g(x) + 1 can overflow, got %+v", rep)
	}
}
