package leanexport_test

import (
	"strings"
	"testing"
)

// [#234] Each list a theorem speaks of is shorter than 2^63, as a Go slice
// is, wherever it sits in a parameter, under the name the parameter's other
// bounds have.
func TestATheoremBoundsTheLengthOfEachList(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t,
		"type Box struct {\n  items List[Bool]\n}\n\n"+
			"fn flags(xs List[Bool]) Bool\n  ensures result\n{\n  true\n}\n\n"+
			"fn nums(xss List[List[Int]]) Bool\n  ensures result\n{\n  true\n}\n\n"+
			"fn held(p (List[Bool], Int), o Option[List[Bool]], b Box) Bool\n  ensures result\n{\n  true\n}\n",
		"(xs_lt : xs.length < 2 ^ 63) : flags xs",
		"(xss_range : xss.length < 2 ^ 63 ∧ ∀ e ∈ xss, e.length < 2 ^ 63 ∧ ∀ e' ∈ e, -2 ^ 63 ≤ e' ∧ e' < 2 ^ 63) : nums xss",
		"(p_range : p.1.length < 2 ^ 63 ∧ (-2 ^ 63 ≤ p.2 ∧ p.2 < 2 ^ 63))",
		"(o_lt : ∀ e ∈ o, e.length < 2 ^ 63)",
		"(b_lt : b.items.length < 2 ^ 63)",
	)
	leanTakesWhole(t, r.Source)
}

// [#234 AC1] A contract that is true only because a list is shorter than
// 2^63 is proved in Lean.
func TestAContractThatNeedsAListsLengthIsProved(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t,
		"fn room(xs List[Int]) Int\n  ensures result >= 0\n{\n  9223372036854775807 - len(xs)\n}\n",
		"(xs_range : xs.length < 2 ^ 63 ∧ ∀ e ∈ xs, -2 ^ 63 ≤ e ∧ e < 2 ^ 63)")
	needsLean(t)
	proof := ":= by\n  have := xs_range.1\n  whisker [room]"
	proved := strings.Replace(r.Source, ":= by sorry", proof, 1)
	leanTakesWhole(t, proved)
}
