package verify_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker-site/pkg/verify"
)

// An `if` used as a value, here an operand inside a match arm, is an ite over
// its two branches.
func TestAnIfAsAnOperandInAMatchArm(t *testing.T) {
	for name, src := range map[string]string{
		"meow": `meow b2(dates litter[int]) int
  vow prey >= 0
{
  peek(dates) {
    [] => 0,
    [d, ..rest] => b2(rest) + (sniff (d > 0) { 1 } scratch { 0 })
  }
}
`,
		"whisker": "fn b2(dates List[Int]) Int\n  ensures result >= 0\n{\n  match dates {\n    [] => 0\n    [d, ..rest] => b2(rest) + (if d > 0 { 1 } else { 0 })\n  }\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			v := mustTranslate(t, src, "b2")
			wantScript(t, v, "(ite (bvsgt (hd_List_bv64 dates) (_ bv0 64)) (_ bv1 64) (_ bv0 64))")
			// Nothing bounds the count, so the +1 can wrap: this is not proved,
			// and the solver says so rather than the translation refusing.
			if rep := solveWith(t, v); rep.Status == verify.Proved {
				t.Errorf("an unbounded count wraps, it cannot be proved: %+v", rep)
			}
		})
	}
}

// A match arm written as a block, with a local and an `if` that gives its value,
// is translated as a function's body is.
func TestABlockMatchArmWithALocalAndATailIf(t *testing.T) {
	for name, src := range map[string]string{
		"meow": `meow f(xs litter[int]) int
  vow prey >= 0
{
  peek(xs) {
    [] => 0,
    [d, ..rest] => {
      nyan n = f(rest)
      sniff (d > 0) { n } scratch { 0 }
    }
  }
}
`,
		"whisker": "fn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  match xs {\n    [] => 0\n    [d, ..rest] => {\n      n := f(rest)\n      if d > 0 { n } else { 0 }\n    }\n  }\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			v := mustTranslate(t, src, "f")
			wantScript(t, v,
				"(define-fun n_1 () (_ BitVec 64) (f_result_1 (tl_List_bv64 xs)))",
				"(ite (bvsgt (hd_List_bv64 xs) (_ bv0 64)) n_1 (_ bv0 64))",
			)
			if rep := solveWith(t, v); rep.Status != verify.Proved {
				t.Errorf("the count is never negative: %+v", rep)
			}
		})
	}
}

// An `if` as a binding's value and as an argument is the ite, and a contract
// that needs it is proved by it; a wrong one has a counterexample.
func TestAnIfAsABindingValueAndAnArgument(t *testing.T) {
	src := func(clause string) string {
		return fmt.Sprintf(`meow f(c bool) int
  vow %s
{
  nyan x = sniff (c) { 1 } scratch { 2 }
  g(sniff (c) { x } scratch { 5 })
}

meow g(n int) int
  vow prey == n
{
  n
}
`, clause)
	}
	v := mustTranslate(t, src("prey >= 1"), "f")
	wantScript(t, v, "(define-fun x_1 () (_ BitVec 64) (ite c (_ bv1 64) (_ bv2 64)))")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("both branches are at least 1: %+v", rep)
	}
	// A wrong contract is disproved on a function with no callee, so that the
	// answer is the solver's and not a call's.
	v = mustTranslate(t, `meow f(c bool) int
  vow prey >= 2
{
  nyan x = sniff (c) { 1 } scratch { 2 }
  x + (sniff (c) { 0 } scratch { 5 })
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
	v := mustTranslate(t, `meow f(x int, y int) int
  beg x >= 0
  vow prey == prey
{
  0 + (sniff (y != 0) { x / y } scratch { 0 })
}
`, "f")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("the division only runs when y != 0: %+v", rep)
	}
	v = mustTranslate(t, `meow f(x int, y int) int
  beg x >= 0
  vow prey == prey
{
  0 + (sniff (y != 1) { x / y } scratch { 0 })
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Detail, "y = 0") || !strings.Contains(rep.Violates, "divisor") {
		t.Errorf("a guard on something else leaves the division open: %+v", rep)
	}
}
