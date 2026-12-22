package leanexport_test

import (
	"strings"
	"testing"
)

// The bound hypothesis of a parameter named like a Lean keyword is quoted as a
// whole: «by»_lt would be a quoted name followed by a stray suffix.
func TestTheBoundOfAKeywordParameterIsQuotedWhole(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(by UInt) UInt\n  ensures result >= by\n{\n  by\n}\n", withTheorems)
	if strings.Contains(r.Source, "«by»_lt") {
		t.Errorf("the hypothesis name is broken:\n%s", r.Source)
	}
	if !strings.Contains(r.Source, "(by_lt : «by» < 2 ^ 64)") {
		t.Errorf("the name is built from the raw one:\n%s", r.Source)
	}
}

// A UInt inside a tuple or a list is bounded too, or the theorem would be
// about values a uint cannot hold.
func TestTheBoundReachesIntoTuplesAndLists(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(p (UInt, UInt)) UInt\n  ensures result >= 0u\n{\n  0u\n}\n", withTheorems)
	if !strings.Contains(r.Source, "(p_lt : p.1 < 2 ^ 64 ∧ p.2 < 2 ^ 64)") {
		t.Errorf("tuple:\n%s", r.Source)
	}
	r = export(t, "fn g(xs List[UInt]) UInt\n  ensures result >= 0u\n{\n  0u\n}\n", withTheorems)
	if !strings.Contains(r.Source, "(xs_lt : xs.length < 2 ^ 63 ∧ ∀ e ∈ xs, e < 2 ^ 64)") {
		t.Errorf("list:\n%s", r.Source)
	}
	r = export(t, "fn h(xs List[(UInt, Int)]) UInt\n  ensures result >= 0u\n{\n  0u\n}\n", withTheorems)
	if !strings.Contains(r.Source, "(xs_range : xs.length < 2 ^ 63 ∧ ∀ e ∈ xs, e.1 < 2 ^ 64 ∧ (-2 ^ 63 ≤ e.2 ∧ e.2 < 2 ^ 63))") {
		t.Errorf("list of pairs:\n%s", r.Source)
	}
}

func TestTheBoundOfNestedLists(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(e List[List[UInt]]) UInt\n  ensures result >= 0u\n{\n  0u\n}\n", withTheorems)
	if !strings.Contains(r.Source, "(e_lt : e.length < 2 ^ 63 ∧ ∀ e_ ∈ e, e_.length < 2 ^ 63 ∧ ∀ e_' ∈ e_, e_' < 2 ^ 64)") {
		t.Errorf("nested:\n%s", r.Source)
	}
}
