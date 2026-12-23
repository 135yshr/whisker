package leanexport_test

import (
	"strings"
	"testing"
)

const passwordIDs = `fn check(n Int) Bool
  requires "PASSWORD-1": n > 0
  ensures "PASSWORD-2": result
  ensures result || n > 0
{
  n > 0
}
`

// A clause with a requirement ID gives its theorem a name made from the ID,
// and the comment above it, which says the theorem in English, starts with
// "requirement ID:" and the ID.
func TestATheoremIsNamedAfterItsRequirementID(t *testing.T) {
	t.Parallel()
	r := export(t, passwordIDs, withTheorems)
	want := "-- requirement ID: PASSWORD-2: For every n such that n is greater than 0: check(n) returns without stopping, and its result is true.\nprotected theorem PASSWORD_2 (n : Int) (n_range : -2 ^ 63 ≤ n ∧ n < 2 ^ 63) (h1 : n > 0) : check n := by sorry\n"
	if !strings.Contains(r.Source, want) {
		t.Errorf("want %q in:\n%s", want, r.Source)
	}
	// A clause with no ID is named by its position, as before.
	if !strings.Contains(r.Source, "theorem check_ensures_2 ") {
		t.Errorf("want check_ensures_2 in:\n%s", r.Source)
	}
	leanAccepts(t, r.Source)
}

// Swapping two clauses that have IDs leaves their theorems' names as they were.
func TestSwappingClausesWithIDsKeepsTheirNames(t *testing.T) {
	t.Parallel()
	a := export(t, `fn f(x Int) Int
  ensures "F-1": result >= x
  ensures "F-2": result > x
{
  x + 1
}
`, withTheorems)
	b := export(t, `fn f(x Int) Int
  ensures "F-2": result > x
  ensures "F-1": result >= x
{
  x + 1
}
`, withTheorems)
	for _, src := range []string{a.Source, b.Source} {
		for _, want := range []string{
			"-- requirement ID: F-1: For every x: f(x) returns without stopping, and its result is at least x.\nprotected theorem F_1 (x : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) : match f x with | .ok result => (result >= x) | .error _ => False := by sorry\n",
			"-- requirement ID: F-2: For every x: f(x) returns without stopping, and its result is greater than x.\nprotected theorem F_2 (x : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) : match f x with | .ok result => (result > x) | .error _ => False := by sorry\n",
		} {
			if !strings.Contains(src, want) {
				t.Errorf("want %q in:\n%s", want, src)
			}
		}
	}
}

// A Lean name cannot start with a digit, so an ID that does is named req_.
func TestAnIDThatStartsWithADigitIsNamedReq(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(x Int) Int\n  ensures \"1-2\": result >= x\n{\n  x\n}\n", withTheorems)
	if want := "-- requirement ID: 1-2: For every x: f(x) returns without stopping, and its result is at least x.\nprotected theorem req_1_2 (x : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) : f x >= x := by sorry\n"; !strings.Contains(r.Source, want) {
		t.Errorf("want %q in:\n%s", want, r.Source)
	}
	leanAccepts(t, r.Source)
}

// A name Lean reserves is quoted, as a definition's is.
func TestAnIDLeanReservesIsQuoted(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(x Int) Int\n  ensures \"sorry\": result >= x\n{\n  x\n}\n", withTheorems)
	if want := "-- requirement ID: sorry: For every x: f(x) returns without stopping, and its result is at least x.\nprotected theorem «sorry» (x : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) : f x >= x := by sorry\n"; !strings.Contains(r.Source, want) {
		t.Errorf("want %q in:\n%s", want, r.Source)
	}
	leanAccepts(t, r.Source)
}

// A clause with no ID keeps its position's name, even when it is the name an
// ID gives another theorem: the theorem named after an ID is never renamed.
func TestAPositionNameGivesWayToAnID(t *testing.T) {
	t.Parallel()
	r := export(t, `fn f(x Int) Int
  ensures result >= x
{
  x
}

fn g(x Int) Int
  ensures "f_ensures_1": result >= x
{
  x
}
`, withTheorems)
	for _, want := range []string{"theorem f_ensures_1_ (x", "-- requirement ID: f_ensures_1: For every x: g(x) returns without stopping, and its result is at least x.\nprotected theorem f_ensures_1 (x"} {
		if !strings.Contains(r.Source, want) {
			t.Errorf("want %q in:\n%s", want, r.Source)
		}
	}
	leanAccepts(t, r.Source)
}

// An ID that is the name of a definition is not renamed either: the contract
// is left out, and the export says why.
func TestAnIDThatADefinitionHasLeavesTheContractOut(t *testing.T) {
	t.Parallel()
	r := export(t, `fn f(x Int) Int
  ensures "f": result >= x
{
  x
}
`, withTheorems)
	if strings.Contains(r.Source, "theorem") {
		t.Errorf("no theorem should be written:\n%s", r.Source)
	}
	if len(r.Skipped) != 1 || !strings.Contains(r.Skipped[0].Reason, `requirement ID "f"`) {
		t.Errorf("skipped = %+v", r.Skipped)
	}
}

// So is one that is the name of a definition Lean reserves, which both write
// in «».
func TestAnIDThatAReservedDefinitionHasLeavesTheContractOut(t *testing.T) {
	t.Parallel()
	r := export(t, `fn at(x Int) Int { x }

fn f(x Int) Int
  ensures "at": result >= x
{
  x
}
`, withTheorems)
	if strings.Contains(r.Source, "theorem") {
		t.Errorf("no theorem should be written:\n%s", r.Source)
	}
	if len(r.Skipped) != 1 || !strings.Contains(r.Skipped[0].Reason, "the name «at», which a definition has") {
		t.Errorf("skipped = %+v", r.Skipped)
	}
}

// A line break in an ID stays in its comment, which is one line.
func TestAnIDWithALineBreakStaysInItsComment(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(x Int) Int\n  ensures \"A\\nB\": result >= x\n{\n  x\n}\n", withTheorems)
	if want := "-- requirement ID: A\\nB: For every x: f(x) returns without stopping, and its result is at least x.\nprotected theorem A_B (x"; !strings.Contains(r.Source, want) {
		t.Errorf("want %q in:\n%s", want, r.Source)
	}
}

// An ID's theorem is protected, so that its name never hides a name of Lean's
// that the statements after it use: a theorem Int in the namespace would
// otherwise be what a later binder (n : Int) names.
func TestAnIDThatIsALeanNameHidesNothing(t *testing.T) {
	t.Parallel()
	r := export(t, `fn f(n Int) Bool
  ensures "Int": result
  ensures "Bool": result || n <= 0
  ensures "List": result || n < 1
{
  n > 0
}

fn g(n Int) Bool
  ensures "Option": result == (n > 0)
{
  n > 0
}
`, withTheorems)
	for _, want := range []string{
		"-- requirement ID: Int: For every n: f(n) returns without stopping, and its result is true.\nprotected theorem Int (n : Int)",
		"-- requirement ID: Bool: For every n: f(n) returns without stopping, and its result is true or n is at most 0.\nprotected theorem Bool (n : Int)",
		"-- requirement ID: Option: For every n: g(n) returns without stopping, and its result is equal to (n is greater than 0).\nprotected theorem Option (n : Int)",
	} {
		if !strings.Contains(r.Source, want) {
			t.Errorf("want %q in:\n%s", want, r.Source)
		}
	}
	leanAccepts(t, r.Source)
}

// An ID made only of characters a Lean name does not take is named req_, as
// `_` alone is no name in Lean.
func TestAnIDOfNoNameCharacterIsNamedReq(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(x Int) Int\n  ensures \"-\": result >= x\n{\n  x\n}\n", withTheorems)
	if want := "-- requirement ID: -: For every x: f(x) returns without stopping, and its result is at least x.\nprotected theorem req__ (x : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) : f x >= x := by sorry\n"; !strings.Contains(r.Source, want) {
		t.Errorf("want %q in:\n%s", want, r.Source)
	}
	leanAccepts(t, r.Source)
}

// A clause with an ID on a function that can stop is named after the ID, and
// states, as any clause of such a function does, that the function does not
// stop.
func TestAnIDOnAFunctionThatCanStopNamesItsTheorem(t *testing.T) {
	t.Parallel()
	r := export(t, "fn half(x Int, y Int) Int\n  requires y != 0\n  ensures \"HALF-1\": result <= x || x < 0\n{\n  x / y\n}\n", withTheorems)
	if !strings.Contains(r.Source, "-- requirement ID: HALF-1: For every x and y such that y is not equal to 0: half(x, y) returns without stopping, and its result is at most x or x is less than 0.\nprotected theorem HALF_1 ") {
		t.Errorf("want the theorem named after HALF-1 in:\n%s", r.Source)
	}
	if !strings.Contains(r.Source, "| .error _ => False") {
		t.Errorf("want the theorem to say half does not stop in:\n%s", r.Source)
	}
	leanAccepts(t, r.Source)
}
