package verify_test

import (
	"strings"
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

// Without the bound by the length the same count cannot be proved: the rest's
// count could be the largest number, and one more wraps. This is why the bound
// is needed, and that no general "nothing overflows" is assumed.
func TestACountWithoutTheLengthBoundWraps(t *testing.T) {
	v := mustTranslate(t, `meow count(xs litter[int]) int
  vow prey >= 0
{
  peek(xs) {
    [] => 0,
    [d, ..rest] => count(rest) + (sniff (d > 0) { 1 } scratch { 0 })
  }
}
`, "count")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample {
		t.Errorf("want a counterexample, got %+v", rep)
	}
}

// len works in a requires clause and in a body as it does in an ensures.
func TestLenInARequiresAndABody(t *testing.T) {
	v := mustTranslate(t, `meow size(xs litter[int]) int
  beg len(xs) > 0
  vow prey == len(xs)
  vow prey >= 1
{
  nyan n = len(xs)
  n
}
`, "size")
	wantScript(t, v, "define-fun-rec len_")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("size is the length, and the list is not empty: %+v", rep)
	}
}

// len in the contract of a function that is called is read with the argument it
// was called with.
func TestLenInACalleesContract(t *testing.T) {
	v := mustTranslate(t, `meow size(xs litter[int]) int
  vow prey == len(xs)
{
  len(xs)
}

meow twice(xs litter[int]) int
  vow prey == len(xs)
{
  size(xs)
}
`, "twice")
	wantScript(t, v, "define-fun-rec len_")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("twice returns what size promises: %+v", rep)
	}
}

// A function the program declares under the name len is that function and not
// the builtin: it is looked through by its contract, and no list length is
// defined.
func TestAUserFunctionNamedLenIsNotTheBuiltin(t *testing.T) {
	v := mustTranslate(t, `meow len(xs litter[int]) int
  vow prey == 7
{
  7
}

meow f(xs litter[int]) int
  vow prey == 7
{
  len(xs)
}
`, "f")
	if s := script(v); strings.Contains(s, "define-fun-rec") {
		t.Errorf("the builtin was used:\n%s", s)
	}
	if len(v.Calls) != 1 || v.Calls[0] != "len" {
		t.Errorf("calls %v", v.Calls)
	}
}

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
