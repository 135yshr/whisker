package verify_test

import (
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
