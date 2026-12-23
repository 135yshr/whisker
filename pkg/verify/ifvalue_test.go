package verify_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// An `if` used as a value, here an operand inside a match arm, is an ite over
// its two branches.
func TestAnIfAsAnOperandInAMatchArm(t *testing.T) {
	t.Parallel()
	src := "fn b2(dates List[Int]) Int\n  ensures result >= 0\n{\n  match dates {\n    [] => 0\n    [d, ..rest] => b2(rest) + (if d > 0 { 1 } else { 0 })\n  }\n}\n"
	v := mustTranslate(t, src, "b2")
	wantScript(t, v, "(ite (bvsgt (hd_List_bv64 dates) (_ bv0 64)) (_ bv1 64) (_ bv0 64))")
	// Nothing bounds the count, so the +1 can wrap: this is not proved,
	// and the solver says so rather than the translation refusing.
	if rep := solveWith(t, v); rep.Status == verify.Proved {
		t.Errorf("an unbounded count wraps, it cannot be proved: %+v", rep)
	}
}

// A match arm written as a block, with a local and an `if` that gives its value,
// is translated as a function's body is.
func TestABlockMatchArmWithALocalAndATailIf(t *testing.T) {
	t.Parallel()
	src := "fn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  match xs {\n    [] => 0\n    [d, ..rest] => {\n      n := f(rest)\n      if d > 0 { n } else { 0 }\n    }\n  }\n}\n"
	v := mustTranslate(t, src, "f")
	wantScript(t, v,
		"(define-fun n_1 () (_ BitVec 64) (f_result_1 (tl_List_bv64 xs)))",
		"(ite (bvsgt (hd_List_bv64 xs) (_ bv0 64)) n_1 (_ bv0 64))",
	)
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("the count is never negative: %+v", rep)
	}
}

// An `if` as a binding's value and as an argument is the ite, and a contract
// that needs it is proved by it; a wrong one has a counterexample.
func TestAnIfAsABindingValueAndAnArgument(t *testing.T) {
	t.Parallel()
	src := func(clause string) string {
		return fmt.Sprintf(`fn f(c Bool) Int
  ensures %s
{
  x := if c { 1 } else { 2 }
  g(if c { x } else { 5 })
}

fn g(n Int) Int
  ensures result == n
{
  n
}
`, clause)
	}
	v := mustTranslate(t, src("result >= 1"), "f")
	wantScript(t, v, "(define-fun x_1 () (_ BitVec 64) (ite c (_ bv1 64) (_ bv2 64)))")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("both branches are at least 1: %+v", rep)
	}
	// A wrong contract is disproved on a function with no callee, so that the
	// answer is the solver's and not a call's.
	v = mustTranslate(t, `fn f(c Bool) Int
  ensures result >= 2
{
  x := if c { 1 } else { 2 }
  x + (if c { 0 } else { 5 })
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Detail, "c = true") {
		t.Errorf("c = true gives 1, below 2: %+v", rep)
	}
}

// A division in a branch of an `if` that is a value is an obligation only where
// that branch runs, so a guard in the condition is enough.
func TestADivisionInAnIfBranchIsGuardedByTheCondition(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn f(x Int, y Int) Int
  requires x >= 0
  ensures result == result
{
  0 + (if y != 0 { x / y } else { 0 })
}
`, "f")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("the division only runs when y != 0: %+v", rep)
	}
	v = mustTranslate(t, `fn f(x Int, y Int) Int
  requires x >= 0
  ensures result == result
{
  0 + (if y != 1 { x / y } else { 0 })
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Detail, "y = 0") || !strings.Contains(rep.Violates, "divisor") {
		t.Errorf("a guard on something else leaves the division open: %+v", rep)
	}
}
