package leanexport_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

// exportOne exports src and fails unless every function in it was exported.
func exportOne(t *testing.T, src string, opts leanexport.Options) string {
	t.Helper()
	r := export(t, src, opts)
	if len(r.Skipped) > 0 {
		t.Fatalf("skipped %v\n%s", r.Skipped, r.Source)
	}
	return r.Source
}

// wantDef checks that the file holds def, line for line.
func wantDef(t *testing.T, src, def string) {
	t.Helper()
	if !strings.Contains(src, def) {
		t.Errorf("want:\n%s\ngot:\n%s", def, src)
	}
}

// reasonFor answers why fn was left out, or "" when it was not.
func reasonFor(r *leanexport.Result, fn string) string {
	for _, s := range r.Skipped {
		if s.Func == fn {
			return s.Reason
		}
	}
	return ""
}

// A list is a Lean List, and a list pattern a Lean list pattern; a match on a
// parameter matches the parameter itself, so the recursion on the rest is
// structural and Lean sees that it ends.
func TestAListPatternIsALeanListPattern(t *testing.T) {
	t.Parallel()
	src := exportOne(t, `fn sum(xs List[Int]) Int {
  match xs {
    [] => 0,
    [x, ..rest] => x + sum(rest)
  }
}
`, leanexport.Options{})
	wantDef(t, src, "def sum (xs : List Int) : Except Whisker.Defect Int := do\n  match xs with\n  | [] => pure 0\n  | x :: rest => do\n      let __v1 : Int ← sum rest\n      if x + __v1 < -2 ^ 63 || x + __v1 >= 2 ^ 63 then .error .overflow\n      pure (x + __v1)\n")
}

// A pattern of an exact length is a list literal pattern, one whose rest is
// thrown away ends in _, and patterns nest.
func TestListPatternsOfEachShape(t *testing.T) {
	t.Parallel()
	src := exportOne(t, `fn shape(xs List[List[Int]]) Int {
  match xs {
    [] => 0,
    [[]] => 1,
    [[a, b]] => a + b,
    [[a, ..more], .._] => a,
    [_, ..others] => 9
  }
}
`, leanexport.Options{})
	wantDef(t, src, "def shape (xs : List (List Int)) : Except Whisker.Defect Int := do\n  match xs with\n  | [] => pure 0\n  | [[]] => pure 1\n  | [[a, b]] => do\n      if a + b < -2 ^ 63 || a + b >= 2 ^ 63 then .error .overflow\n      pure (a + b)\n  | (a :: more) :: _ => pure a\n  | _ :: others => pure 9\n")
}

// A literal in a list pattern is a Lean literal pattern.
func TestALiteralInAListPattern(t *testing.T) {
	t.Parallel()
	src := exportOne(t, `fn firstIsZero(xs List[Int]) Bool {
  match xs {
    [0, .._] => true,
    _ => false
  }
}
`, leanexport.Options{})
	wantDef(t, src, "  match xs with\n  | 0 :: _ => true\n  | _ => false\n")
}

// A tuple is a Lean product: its type, its value and its pattern.
func TestATupleIsALeanProduct(t *testing.T) {
	t.Parallel()
	src := exportOne(t, `fn swap(p (Int, Bool)) (Bool, Int) {
  match p {
    (a, b) => (b, a)
  }
}
`, leanexport.Options{})
	wantDef(t, src, "def swap (p : Int × Bool) : Bool × Int :=\n  match p with\n  | (a, b) => (b, a)\n")
}

// A tuple inside a tuple is parenthesised in its type, where × groups to the
// right.
func TestANestedTupleType(t *testing.T) {
	t.Parallel()
	src := exportOne(t, `fn inner(p ((Int, Int), Bool)) Int {
  match p {
    ((a, b), c) => a + b
  }
}
`, leanexport.Options{})
	wantDef(t, src, "def inner (p : (Int × Int) × Bool) : Except Whisker.Defect Int := do\n  match p with\n  | ((a, b), c) => do\n      if a + b < -2 ^ 63 || a + b >= 2 ^ 63 then .error .overflow\n      pure (a + b)\n")
}

// A binding that takes a tuple apart is a Lean pattern let.
func TestATupleBindingIsAPatternLet(t *testing.T) {
	t.Parallel()
	src := "fn pair(p (Int, Int)) Int {\n  (a, _) := p\n  (_, b) := p\n  a + b\n}\n"
	out := exportOne(t, src, leanexport.Options{})
	wantDef(t, out, "def pair (p : Int × Int) : Except Whisker.Defect Int := do\n  let (a, _) := p\n  let (_, b) := p\n  if a + b < -2 ^ 63 || a + b >= 2 ^ 63 then .error .overflow\n  pure (a + b)\n")
}

// A list literal is given its type, which Lean would otherwise take for a list
// of Nat. The checker leaves the elements of an empty list unknown, and Lean
// takes them from the function's result.
func TestAListLiteralHasItsType(t *testing.T) {
	t.Parallel()
	src := exportOne(t, `fn none() List[Int] {
  []
}
fn two() List[Int] {
  [1, 2]
}
`, leanexport.Options{})
	wantDef(t, src, "def none : List Int := []\n")
	wantDef(t, src, "def two : List Int := ([1, 2] : List Int)\n")
}

// A guard is not a Lean pattern: the arm tests it, and when it fails the arms
// after it are tried in a match of their own. An arm that the guarded one
// covers is left out of the outer match, where Lean would call it redundant,
// and tried there.
func TestAGuardFallsThroughToTheArmsAfterIt(t *testing.T) {
	t.Parallel()
	src := "fn lead(xs List[Int]) Int {\n  match xs {\n    [x, .._] if x > 0 => x,\n    [x, .._] => 0 - x,\n    [] => 0\n  }\n}\n"
	out := exportOne(t, src, leanexport.Options{})
	wantDef(t, out, "def lead (xs : List Int) : Except Whisker.Defect Int := do\n"+
		"  match xs with\n"+
		"  | x :: _ => if x > 0 then pure x else (match xs with\n"+
		"    | x :: _ => do\n"+
		"        if 0 - x < -2 ^ 63 || 0 - x >= 2 ^ 63 then .error .overflow\n"+
		"        pure (0 - x)\n"+
		"    | [] => pure 0)\n"+
		"  | [] => pure 0\n")
}

// The arms before a guarded one that cannot match are tried again after it, so
// that Lean sees the inner match cover every value.
func TestAGuardsFallbackKeepsTheEarlierArms(t *testing.T) {
	t.Parallel()
	src := exportOne(t, `fn f(xs List[Int]) Int {
  match xs {
    [] => 0,
    [x, .._] if x > 0 => x,
    [_, .._] => 1
  }
}
`, leanexport.Options{})
	wantDef(t, src, "  match xs with\n"+
		"  | [] => 0\n"+
		"  | x :: _ => if x > 0 then x else (match xs with\n"+
		"    | [] => 0\n"+
		"    | _ :: _ => 1)\n")
}

// A guarded arm whose pattern binds the name of the subject would hide it from
// the arms tried after it, so the subject is bound to a name of its own.
func TestAGuardThatHidesTheSubject(t *testing.T) {
	t.Parallel()
	src := exportOne(t, `fn f(xs List[List[Int]]) Int {
  match xs {
    [xs, .._] if xs == [] => 0,
    _ => 1
  }
}
`, leanexport.Options{})
	wantDef(t, src, "  let __s := xs\n  match __s with\n  | xs :: _ => if xs == [] then 0 else (match __s with\n    | _ => 1)\n  | _ => 1\n")
}

// A subject that is not a name is bound to one, as it is for a match over
// numbers.
func TestASubjectThatIsNotANameIsBound(t *testing.T) {
	t.Parallel()
	src := exportOne(t, `fn f(a Int, b Int) Int {
  match (a, b) {
    (0, y) => y,
    (x, _) => x
  }
}
`, leanexport.Options{})
	wantDef(t, src, "  let __s := (a, b)\n  match __s with\n  | (0, y) => y\n  | (x, _) => x\n")
}

// An arm that an earlier one already covers can never be taken; Lean refuses
// it as redundant, so it is left out.
func TestAnArmThatCannotBeReachedIsLeftOut(t *testing.T) {
	t.Parallel()
	src := exportOne(t, `fn f(xs List[Int]) Int {
  match xs {
    _ => 0,
    [] => 1
  }
}
`, leanexport.Options{})
	wantDef(t, src, "  match xs with\n  | _ => 0\n")
	if strings.Contains(src, "| [] => 1") {
		t.Errorf("the unreachable arm was written:\n%s", src)
	}
}

// A range is not a Lean pattern, and inside a list or a tuple it cannot be
// tested as a guard is, so the function is left out with the reason. (A match
// that does not cover every value without its guards never gets here: the
// checker refuses it.)
func TestARangeInsideAListPatternIsLeftOut(t *testing.T) {
	t.Parallel()
	r := export(t, `fn ranged(xs List[Int]) Int {
  match xs {
    [1..9, .._] => 1,
    _ => 0
  }
}
fn fine(xs List[Int]) Int {
  match xs {
    [] => 0,
    _ => 1
  }
}
`, leanexport.Options{})
	if got := reasonFor(r, "ranged"); !strings.Contains(got, "a range inside a list or tuple pattern") {
		t.Errorf("reason %q", got)
	}
	if len(r.Exported) != 1 || r.Exported[0] != "fine" {
		t.Errorf("exported %v", r.Exported)
	}
}

// A list whose elements Lean cannot say is still refused, and says it is a
// list.
func TestAListOfWhatLeanCannotSay(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(xs List[Dict[Int]]) Int {\n  0\n}\n", leanexport.Options{})
	if got := reasonFor(r, "f"); !strings.Contains(got, "list") || !strings.Contains(got, "dict") {
		t.Errorf("reason %q", got)
	}
}

// A contract over a list or a tuple is a theorem like any other.
func TestATheoremOverAListAndATuple(t *testing.T) {
	t.Parallel()
	src := exportOne(t, `fn count(xs List[Int]) Int
  ensures result >= 0
{
  match xs {
    [] => 0,
    [_, ..rest] => 1 + count(rest)
  }
}
fn fst(p (Int, Int)) Int
  ensures result == fst(p)
{
  (a, _) := p
  a
}
`, leanexport.Options{Theorems: true})
	wantDef(t, src, "theorem count_ensures_1 (xs : List Int) (xs_range : xs.length < 2 ^ 63 ∧ ∀ e ∈ xs, -2 ^ 63 ≤ e ∧ e < 2 ^ 63) : match count xs with | .ok result => (result >= 0) | .error _ => False := by sorry\n")
	wantDef(t, src, "theorem fst_ensures_1 (p : Int × Int) (p_range : (-2 ^ 63 ≤ p.1 ∧ p.1 < 2 ^ 63) ∧ (-2 ^ 63 ≤ p.2 ∧ p.2 < 2 ^ 63)) : fst p == fst p := by sorry\n")
}
