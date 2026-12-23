package leanprove

import (
	"context"
	"strings"
	"testing"
)

// takes checks that Lean takes src, but for the sorry of each theorem with no
// proof in it.
func takes(t *testing.T, f *File, p Proofs, unproved ...string) {
	t.Helper()
	src := f.Assemble(p)
	v, err := f.Check(context.Background(), src, realLean(t))
	if err != nil {
		t.Fatal(err)
	}
	said, other := f.sortProblems(src, v.Problems)
	for _, o := range other {
		t.Errorf("%s\n%s", o.where(), v.Output)
	}
	for _, name := range f.Theorems {
		bad := len(said[name]) > 0
		want := false
		for _, u := range unproved {
			want = want || u == name
		}
		if bad != want {
			t.Errorf("%s: proved %t, want %t: %q\n%s", name, !bad, !want, said[name], src)
		}
	}
}

const inReqSrc = "fn inReq(n Int) Int\n  requires n == 0\n{\n  n\n}\n\n"

// A function that breaks the requires of what it calls stops in the model, so
// the tactic does not prove its theorem, which Lean proves false.
func TestATheoremOfACallThatBreaksARequiresIsFalse(t *testing.T) {
	t.Parallel()
	f := exportWhisker(t, inReqSrc+"fn callsReq(n Int) Int\n  ensures result == n\n{\n  inReq(n)\n}\n")
	takes(t, f, Proofs{Theorems: map[string]string{"callsReq_ensures_1": "whisker [callsReq, inReq, inReq.requires]"}}, "callsReq_ensures_1")

	statement := "match callsReq n with | .ok result => (result == n) | .error _ => False"
	if !strings.Contains(f.Source, " : "+statement+" := by sorry") {
		t.Fatalf("the statement is not the one expected:\n%s", f.Source)
	}
	lemma := "theorem callsReq_stops : ¬ ∀ n : Int, (-2 ^ 63 ≤ n ∧ n < 2 ^ 63) → " + statement +
		" := fun h => h 1 (by omega)\n"
	src := f.Assemble(Proofs{Lemmas: lemma})
	v, err := f.Check(context.Background(), src, realLean(t))
	if err != nil {
		t.Fatal(err)
	}
	said, other := f.sortProblems(src, v.Problems)
	if len(other) > 0 || len(said["callsReq_ensures_1"]) == 0 {
		t.Errorf("Lean did not take that the theorem is false: %v %q\n%s", other, said, v.Output)
	}
}

// A caller that keeps the requires of what it calls, by a condition around the
// call or by requires of its own, is proved by the tactic.
func TestACallerThatKeepsTheRequiresIsProved(t *testing.T) {
	t.Parallel()
	f := exportWhisker(t, inReqSrc+
		"fn guarded(n Int) Int\n  ensures result == 0\n{\n  if n == 0 { inReq(n) } else { 0 }\n}\n\n"+
		"fn implied(n Int) Int\n  requires n == 0\n  ensures result == 0\n{\n  inReq(n)\n}\n\n"+
		"fn mapped(n Int) List[Int]\n  requires n == 0\n  ensures len(result) == 1\n{\n  map([n], inReq)\n}\n\n"+
		"fn clause(n Int) Int\n  requires n == 0\n  ensures inReq(result) == 0\n{\n  n\n}\n\n"+
		"fn pos(n Int) Int\n  requires n > 0\n  requires 10 / n >= 0\n{\n  n\n}\n\n"+
		"fn callsPos(n Int) Int\n  requires n == 5\n  ensures result == 5\n{\n  pos(n)\n}\n")
	takes(t, f, Proofs{Theorems: map[string]string{
		"guarded_ensures_1":  "whisker [guarded, inReq, inReq.requires]",
		"implied_ensures_1":  "whisker [implied, inReq, inReq.requires]",
		"mapped_ensures_1":   "have h : n = 0 := by simpa using h1\nsubst h\nrfl",
		"clause_ensures_1":   "whisker [clause, inReq, inReq.requires]",
		"callsPos_ensures_1": "have h : n = 5 := by simpa using h1\nsubst h\nrfl",
	}})
}

// A function that calls itself checks the requires of each inner call, and
// the proof that it ends has that the check passed: countdown, whose requires
// cannot stop, and one whose requires can.
func TestARecursiveCallWithRequiresIsProved(t *testing.T) {
	t.Parallel()
	f := exportWhisker(t, "fn countdown(n Int) Int\n  requires n >= 0\n  ensures result == 0\n{\n  if n == 0 { 0 } else { countdown(n - 1) }\n}\n\n"+
		"fn halt(n Int) Int\n  requires n >= 0\n  requires 10 / (n + 1) >= 0\n  ensures result == 0\n{\n  if n == 0 { 0 } else { halt(n - 1) }\n}\n")
	takes(t, f, Proofs{
		Termination: map[string]string{
			"countdown": "termination_by n.toNat\ndecreasing_by\n  simp [countdown.requires] at *\n  omega",
			// The requires are unfolded to the check that bounds n.
			"halt": "termination_by n.toNat\ndecreasing_by\n  simp [halt.requires, bind, Except.bind] at __h\n  have : ¬ n < 1 := by\n    intro c\n    simp [c] at __h\n  omega",
		},
		Lemmas: `theorem countdown_ok (k : Nat) : ∀ m : Int, m.toNat = k → 0 ≤ m → m < 2 ^ 63 → countdown m = .ok 0 := by
  induction k with
  | zero =>
    intro m hk h0 _
    have h : m = 0 := by omega
    subst h
    unfold countdown
    rfl
  | succ k ih =>
    intro m hk h0 hlt
    have h : ¬ m = 0 := by omega
    have h1 : ¬ (m - 1 < -9223372036854775808 ∨ 9223372036854775808 ≤ m - 1) := by omega
    have h2 : 0 ≤ m - 1 := by omega
    have r := ih (m - 1) (by omega) h2 (by omega)
    rw [countdown]
    whisker [countdown.requires]
`,
		Theorems: map[string]string{
			"countdown_ensures_1": "rw [countdown_ok n.toNat n rfl (by simpa using h1) (by omega)]\nrfl",
		},
	}, "halt_ensures_1")
}
