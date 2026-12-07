package verify_test

import (
	"testing"

	"github.com/135yshr/whisker-site/pkg/verify"
)

const countMeow = `meow count(xs litter[int]) int
  vow prey >= 0
  vow prey <= len(xs)
{
  peek(xs) {
    [] => 0,
    [d, ..rest] => count(rest) + (sniff (d > 0) { 1 } scratch { 0 })
  }
}
`

const countWhisker = "fn count(xs List[Int]) Int\n  ensures result >= 0\n  ensures result <= len(xs)\n{\n  match xs {\n    [] => 0\n    [d, ..rest] => count(rest) + (if d > 0 { 1 } else { 0 })\n  }\n}\n"

// The length of a list is a recursive function over its datatype, a signed
// 64-bit number that no list in memory exceeds, so that a count bounded by it
// cannot wrap: the induction hypothesis bounds the count of the rest, and one
// more than that still fits.
func TestACountOverAListIsProvedAgainstItsLength(t *testing.T) {
	for name, src := range map[string]string{"meow": countMeow, "whisker": countWhisker} {
		t.Run(name, func(t *testing.T) {
			v := mustTranslate(t, src, "count")
			wantScript(t, v,
				"(define-fun-rec len_List_bv64 ((l List_bv64)) (_ BitVec 64) (ite ((_ is nil_List_bv64) l) (_ bv0 64) (bvadd (_ bv1 64) (len_List_bv64 (tl_List_bv64 l)))))",
				"(assert (and (bvsge (len_List_bv64 xs) (_ bv0 64)) (bvsle (len_List_bv64 xs) (_ bv4611686018427387904 64))))",
			)
			if rep := solveWith(t, v); rep.Status != verify.Proved {
				t.Errorf("count is at most the length: %+v", rep)
			}
		})
	}
}
