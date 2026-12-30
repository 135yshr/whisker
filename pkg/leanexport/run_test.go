package leanexport_test

import (
	"strings"
	"testing"
)

// runLib holds Go functions that are written as definitions of a Run: loops
// inside a loop with only a condition, three deep, calls in a loop of the
// function the loop is in, directly and through another, and what calls them.
const runLib = `// Nest has three levels, each with its own way out.
func Nest(n int) int {
	s := 0
	for n > 0 {
		for i := 0; i < n; i++ {
			j := i
			for j > 0 {
				j--
				if j == 7 {
					continue
				}
				if j == 2 {
					break
				}
				s++
			}
			if i == 5 {
				break
			}
			if i == 1 {
				continue
			}
			if s > 100 {
				return -s
			}
			s += 1
		}
		n--
		if n == 3 {
			continue
		}
		if s > 50 {
			break
		}
	}
	return s
}

// Stuck never ends where n is negative.
func Stuck(n int) int {
	c := 0
	for n != 0 {
		for i := 0; i < 1; i++ {
			c = 0
		}
		if n > 0 {
			n--
		}
	}
	return c
}

// Rec calls itself in a loop.
func Rec(n int) int {
	s := 1
	for i := 0; i < n; i++ {
		s += Rec(i)
	}
	return s
}

func Even(n int) bool {
	for i := 0; i < n; i++ {
		return Odd(n - 1)
	}
	return true
}

func Odd(n int) bool {
	for n > 0 {
		return Even(n - 1)
	}
	return false
}

func Sum(xs []int) (int, bool) {
	s := 0
	for _, x := range xs {
		if x < 0 {
			return s, false
		}
		s += x
	}
	return s, true
}

func Search(xs []int, t int) int {
	seen := 0
	for i := 0; i < len(xs); i++ {
		if xs[i] == t {
			return seen
		}
		seen += xs[i]
	}
	return -seen
}

func Uses(n int) int { return Stuck(n) + 1 }
`

const runMain = `fn nest(n Int) Int
  requires n >= 0 && n < 100
  ensures result >= -1000
{
  lib.nest(n)
}

fn stuck(n Int) Int
  ensures result == 0
{
  lib.stuck(n)
}

fn stuckPos(n Int) Int
  requires n >= 0
  ensures result == 0
{
  lib.stuck(n)
}

fn rec(n Int) Int { lib.rec(n) }

fn even(n Int) Bool { lib.even(n) }

fn search(xs List[Int], t Int) Int { lib.search(xs, t) }

fn uses(n Int) Int
  requires n >= 0 && n < 10
  ensures stuck(n) == 0
{
  lib.uses(n)
}

fn after(n Int) Int
  requires uses(n) == 1
  ensures result == uses(n)
{
  uses(n)
}

fn calls(n Int) Int
  requires n >= 0 && n < 3
  ensures result == 1
{
  after(n)
}

`

// runProofLib holds what the proofs below are about: nested loops, a
// function that calls itself in its loop, and a loop that does not end where
// its argument is negative.
const runProofLib = `func Drain(n int) int {
	for n > 0 {
		m := n
		for m > 0 {
			m--
		}
		n += m - 1
	}
	return n
}

func Depth(n int) int {
	r := 0
	for i := 0; i < n; i++ {
		r = Depth(i)
	}
	return r
}

func Stuck(n int) int {
	for n != 0 {
		for n > 0 {
			n--
		}
	}
	return n
}
`

const runProofMain = `fn drain(n Int) Int
  requires n >= 0
  ensures result == 0
{
  lib.drain(n)
}

fn depth(n Int) Int
  ensures result == 0
{
  lib.depth(n)
}

fn stuck(n Int) Int
  ensures result == 0
{
  lib.stuck(n)
}

fn stuckPos(n Int) Int
  requires n >= 0
  ensures result == 0
{
  lib.stuck(n)
}
`

// runProofs are proofs about runProofLib: each loop by induction on a measure
// that says it ends, and the loop that does not end by the fixpoint induction
// of its partial_fixpoint.
const runProofs = `theorem drain_inner : ∀ (k : Nat) (m : Int64), 0 ≤ m.toInt → m.toInt.toNat = k → Run.Ends (lib.Drain.loop2 m) (fun r => r = 0) := by
  intro k
  induction k with
  | zero =>
    intro m h e
    have h0 : m = 0 := Int64.toInt_inj.mp (by simp; omega)
    subst h0
    rw [lib.Drain.loop2.eq_def]
    exact Run.Ends.pure rfl
  | succ k ih =>
    intro m h e
    rw [lib.Drain.loop2.eq_def]
    have hp : m > 0 := Int64.lt_iff_toInt_lt.mpr (by simp; omega)
    rw [if_pos hp]
    have hs : (m - 1).toInt = m.toInt - 1 := by
      have := m.toInt_lt
      rw [Int64.toInt_sub, Int.bmod_eq_of_le] <;> simp <;> omega
    exact ih (m - 1) (by omega) (by omega)

theorem drain_outer : ∀ (k : Nat) (n : Int64), 0 ≤ n.toInt → n.toInt.toNat = k → Run.Ends (lib.Drain.loop1 n) (fun r => r = 0) := by
  intro k
  induction k with
  | zero =>
    intro n h e
    have h0 : n = 0 := Int64.toInt_inj.mp (by simp; omega)
    subst h0
    rw [lib.Drain.loop1.eq_def]
    exact Run.Ends.pure rfl
  | succ k ih =>
    intro n h e
    rw [lib.Drain.loop1.eq_def]
    have hp : n > 0 := Int64.lt_iff_toInt_lt.mpr (by simp; omega)
    rw [if_pos hp]
    refine Run.Ends.bind (drain_inner _ n h rfl) (fun v hv => ?_)
    have hs : (n + (v - 1)).toInt = n.toInt - 1 := by
      subst hv
      have := n.toInt_lt
      have h1 : ((0 : Int64) - 1).toInt = -1 := by decide
      rw [Int64.toInt_add, h1, Int.bmod_eq_of_le] <;> omega
    exact ih _ (by omega) (by omega)

theorem depth_all : ∀ (k : Nat) (n : Int64), n.toInt.toNat ≤ k → Run.Ends (lib.Depth n) (fun r => r = 0) := by
  intro k
  induction k using Nat.strongRecOn with
  | ind k ih =>
    intro n hn
    have inner : ∀ (d : Nat) (j : Int), 0 ≤ j → (n.toInt - j).toNat = d → Run.Ends (lib.Depth.loop1 n.toInt j 0) (fun r => r = 0) := by
      intro d
      induction d with
      | zero =>
        intro j _ e
        rw [lib.Depth.loop1.eq_def]
        rw [if_neg (by omega)]
        exact Run.Ends.pure rfl
      | succ d ihd =>
        intro j h0 e
        rw [lib.Depth.loop1.eq_def]
        rw [if_pos (by omega)]
        have hj : (Int64.ofInt j).toInt = j := by
          have := n.toInt_lt
          exact Int64.toInt_ofInt_of_le (by omega) (by omega)
        refine Run.Ends.bind (ih j.toNat (by omega) (Int64.ofInt j) (by omega)) (fun v hv => ?_)
        subst hv
        exact ihd (j + 1) (by omega) (by omega)
    rw [lib.Depth.eq_def]
    exact inner _ 0 (by omega) rfl

theorem stuck_neg : ∀ (n : Int64) (r : Except Defect Int64), lib.Stuck.loop1 n = (some r : Option (Except Defect Int64)) → 0 ≤ n.toInt := by
  refine lib.Stuck.loop1.fixpoint_induct (fun f => ∀ n r, f n = (some r : Option (Except Defect Int64)) → 0 ≤ n.toInt) ?_ ?_
  · refine Lean.Order.admissible_pi_apply (fun (n : Int64) (x : Option (Except Defect Int64)) => ∀ r, x = some r → 0 ≤ n.toInt) (fun n => ?_)
    refine Lean.Order.admissible_pi _ (fun r => ?_)
    exact Lean.Order.Option.admissible_eq_some _ _
  · intro loop1 ih n r h
    by_cases hn : n.toInt < 0
    · have h2 : lib.Stuck.loop2 n = (pure n : Run Int64) := by
        rw [lib.Stuck.loop2.eq_def]
        have : ¬ n > 0 := fun c => by have := Int64.lt_iff_toInt_lt.mp c; simp at this; omega
        simp only [this, if_false]
      have hne : (n != 0) = true := by
        simp only [bne_iff_ne, ne_eq]
        intro c; subst c; simp at hn
      dsimp only at h
      rw [if_pos hne, h2] at h
      exact ih n r h
    · omega
`

// defOfRun is the text of the definition name in src, to the blank line that
// ends it.
func defOfRun(t *testing.T, src, name string) string {
	t.Helper()
	_, after, found := strings.Cut(src, "\ndef "+name+" ")
	if !found {
		t.Fatalf("no definition %s in:\n%s", name, src)
	}
	body, _, _ := strings.Cut(after, "\n\n")
	return body
}

// A loop inside a loop with only a condition is written, to any depth: each is
// a definition of Run ending in partial_fixpoint, with break, continue and
// return at each level as Go runs them.
func TestAGoLoopInsideALoopWithOnlyAConditionIsARun(t *testing.T) {
	t.Parallel()
	r := exportGo(t, runLib, runMain)
	wants(t, r,
		"import Whisker.Run\n",
		"def lib.Nest.loop3 (j : Int64) (s : Int64) : Whisker.Run (Int64 × Int64) := do\n",
		"def lib.Nest.loop2 (hi : Int) (k : Int) (s : Int64) : Whisker.Run (Sum Int64 Int64) := do\n",
		"def lib.Nest.loop1 (s : Int64) (n : Int64) : Whisker.Run (Sum Int64 (Int64 × Int64)) := do\n",
		"def lib.Nest (n : Int64) : Whisker.Run Int64 := do\n",
	)
	for _, name := range []string{"lib.Nest.loop1", "lib.Nest.loop2", "lib.Nest.loop3"} {
		if body := defOfRun(t, r.Source, name); !strings.HasSuffix(body, "\npartial_fixpoint") {
			t.Errorf("%s:\n%s", name, body)
		}
	}
	// The values are Go's.
	leanEvals(t, r.Source,
		[2]string{"(lib.Nest 0).run", "some (Except.ok 0)"},
		[2]string{"(lib.Nest 3).run", "some (Except.ok 8)"},
		[2]string{"(lib.Nest 12).run", "some (Except.ok 60)"},
		[2]string{"(lib.Nest 40).run", "some (Except.ok 60)"},
	)
}

// A call in a loop of the function the loop is in, directly or through
// another, puts the loop and the functions in a mutual block, each a
// partial_fixpoint.
func TestAGoFunctionThatCallsItselfThroughALoopIsARun(t *testing.T) {
	t.Parallel()
	r := exportGo(t, runLib, runMain)
	wants(t, r,
		"mutual\ndef lib.Rec.loop1 (hi : Int) (k : Int) (s : Int64) : Whisker.Run Int64 := do\n",
		"mutual\ndef lib.Even.loop1 ",
		"def lib.Odd.loop1 ",
		"partial_fixpoint\nend\n",
	)
	for _, name := range []string{"lib.Rec", "lib.Rec.loop1", "lib.Even", "lib.Even.loop1", "lib.Odd", "lib.Odd.loop1"} {
		if body := defOfRun(t, r.Source, name); !strings.Contains(body, "\npartial_fixpoint") {
			t.Errorf("%s:\n%s", name, body)
		}
	}
	leanEvals(t, r.Source,
		[2]string{"(lib.Rec 4).run", "some (Except.ok 16)"},
		[2]string{"(lib.Even 5).run", "some (Except.ok false)"},
	)
}

// Where nothing needs Run, a for loop that assigns a variable and also returns
// is an Except or plain definition with its termination proof, as other for
// loops are.
func TestAGoForThatCarriesAndReturnsKeepsItsTerminationProof(t *testing.T) {
	t.Parallel()
	r := exportGo(t, runLib, "fn search(xs List[Int], t Int) Int { lib.search(xs, t) }\n")
	wants(t, r,
		"def lib.Search.loop1 (xs : List Int64) (t : Int64) (hi : Int) (k : Int) (seen : Int64) : Except Whisker.Defect (Sum Int64 Int64) := do\n",
		"pure (Sum.inl seen)",
		"pure (Sum.inr seen)",
		"decreasing_by all_goals omega\n",
	)
	if strings.Contains(r.Source, "Run") {
		t.Errorf("a Run where nothing needs one:\n%s", r.Source)
	}
	leanEvals(t, r.Source, [2]string{"lib.Search [1, 2, 3] 3", "Except.ok 3"})
}

// A Go function named Sum hides Lean's Sum in its package from there on: the
// type of what a loop carries or returns is written from the root.
func TestAGoFunctionNamedSumDoesNotHideLeansSum(t *testing.T) {
	t.Parallel()
	r := exportGo(t, runLib, "fn sum(xs List[Int]) (Int, Bool) { lib.sum(xs) }\n")
	wants(t, r, "_root_.Sum.inl")
	leanEvals(t, r.Source, [2]string{"lib.Sum [1, 2]", "(3, true)"})
}

// What calls a definition of Run is one too, Go or Whisker, and a theorem
// about one says the run ends: a clause that calls one, and a requires, say so
// of what they read.
func TestWhatCallsARunIsARun(t *testing.T) {
	t.Parallel()
	r := exportGo(t, runLib, runMain)
	wants(t, r,
		"def lib.Uses (n : Int64) : Whisker.Run Int64 := do\n",
		"def «rec» (n : Int) : Whisker.Run Int := do\n",
		"def after.requires (n : Int) : Whisker.Run Unit := do\n",
		"def calls (n : Int) : Whisker.Run Int := do\n  after.requires n\n  after n\n",
		"Run.Ends (nest n) (fun result => result >= (-1000))",
		"Run.Ends (stuck n) (fun result => result == 0)",
		"Run.Ends (uses n) (fun result => Run.Ends ((stuck n) >>= fun (__v1 : Int) => pure (__v1 == 0)) (· = true))",
		"(h1 : Run.Ends (Run.check (!(uses.requires n)) .contract >>= fun _ => (uses n) >>= fun (__v1 : Int) => pure (__v1 == 1)) (· = true))",
	)
	for _, d := range r.Defs {
		switch d.Name {
		case "lib.Uses", "lib.Stuck", "after", "calls":
			if !d.Run || d.Recursive || len(d.OpenLoops) != 0 {
				t.Errorf("%s: %+v", d.Name, d)
			}
		case "search":
			if d.Run {
				t.Errorf("%s: %+v", d.Name, d)
			}
		}
	}
}

// Lean takes proofs about nested loops and about a function that calls itself
// in its loop; a loop that does not end on some input has no true theorem
// about every input, one whose requires excludes it does, and a wrong
// contract is false.
func TestProofsAboutARun(t *testing.T) {
	t.Parallel()
	r := exportGo(t, runProofLib, runProofMain)
	if len(r.Skipped) > 0 {
		t.Fatalf("skipped: %v", r.Skipped)
	}
	head, _, found := strings.Cut(r.Source, "-- Each theorem states")
	if !found {
		t.Fatalf("no theorems in:\n%s", r.Source)
	}
	for _, name := range []string{"drain_ensures_1", "depth_ensures_1", "stuck_ensures_1", "stuckPos_ensures_1"} {
		if !strings.Contains(r.Source, "theorem "+name+" ") {
			t.Fatalf("no theorem %s in:\n%s", name, r.Source)
		}
	}
	// Each proof below is of the statement the export wrote.
	statement := func(name string) string {
		_, after, _ := strings.Cut(r.Source, "theorem "+name+" ")
		s, _, _ := strings.Cut(after, " := by sorry")
		return s
	}
	proofs := runProofs
	proofs += "\ntheorem drain_ensures_1 " + statement("drain_ensures_1") + ` := by
  have h : (Int64.ofInt n).toInt = n := Int64.toInt_ofInt_of_le (by omega) (by omega)
  exact Run.Ends.bind (drain_outer _ (Int64.ofInt n) (by omega) rfl) (fun v hv => by subst hv; exact Run.Ends.pure rfl)
#print axioms drain_ensures_1

theorem depth_ensures_1 ` + statement("depth_ensures_1") + ` := by
  exact Run.Ends.bind (depth_all _ (Int64.ofInt n) (Nat.le_refl _)) (fun v hv => by subst hv; exact Run.Ends.pure rfl)
#print axioms depth_ensures_1
`
	proofs += stuckPosProof + "\ntheorem stuckPos_ensures_1 " + statement("stuckPos_ensures_1") + " := by\n  exact stuck_pos n n_range h1\n#print axioms stuckPos_ensures_1\n" +
		stuckRefuted + "#print axioms stuck_false\n" +
		// A wrong contract: drain does not give 1.
		`
theorem drain_wrong : ¬ Run.Ends (drain 3) (fun result => result == 1) := by
  intro ⟨v, e, hv⟩
  obtain ⟨w, ew, hw⟩ := drain_ensures_1 3 (by omega) (by decide)
  rw [ew] at e
  simp only [Option.some.injEq, Except.ok.injEq] at e
  subst e
  simp only [beq_iff_eq] at hv hw
  omega
#print axioms drain_wrong
`
	out, ok := leanRuns(t, head+"end Whisker\n", proofs)
	if !ok || strings.Contains(out, "sorryAx") || strings.Count(out, "depends on axioms") != 5 {
		t.Errorf("lean refuses the proofs:\n%s\n%s", out, r.Source)
	}
}

// stuckRefuted shows the theorem of stuck, as the export states it, false: its
// loop does not end at -1.
const stuckRefuted = `
theorem stuck_false : ¬ (∀ (n : Int) (_ : -2 ^ 63 ≤ n ∧ n < 2 ^ 63), Run.Ends (stuck n) (fun result => result == 0)) := by
  intro h
  obtain ⟨v, e, _⟩ := h (-1) (by omega)
  have hn : lib.Stuck.loop1 (-1) = (none : Option (Except Defect Int64)) := by
    match hc : (lib.Stuck.loop1 (-1) : Option (Except Defect Int64)) with
    | none => rfl
    | some r => exact absurd (stuck_neg _ r hc) (by decide)
  have h1 : Int64.ofInt (-1) = -1 := rfl
  have : (stuck (-1)).run = none := by
    unfold stuck lib.Stuck
    rw [h1, hn]
    rfl
  rw [this] at e
  cases e
`

// stuckPosProof shows that the same loop ends where its argument is not
// negative.
const stuckPosProof = `
theorem stuck_inner : ∀ (k : Nat) (m : Int64), 0 ≤ m.toInt → m.toInt.toNat = k → Run.Ends (lib.Stuck.loop2 m) (fun r => r = 0) := by
  intro k
  induction k with
  | zero =>
    intro m h e
    have h0 : m = 0 := Int64.toInt_inj.mp (by simp; omega)
    subst h0
    rw [lib.Stuck.loop2.eq_def]
    exact Run.Ends.pure rfl
  | succ k ih =>
    intro m h e
    rw [lib.Stuck.loop2.eq_def]
    have hp : m > 0 := Int64.lt_iff_toInt_lt.mpr (by simp; omega)
    simp only [hp, if_true]
    have hs : (m - 1).toInt = m.toInt - 1 := by
      have := m.toInt_lt
      rw [Int64.toInt_sub, Int.bmod_eq_of_le] <;> simp <;> omega
    exact ih (m - 1) (by omega) (by omega)

theorem stuck_pos (n : Int) (n_range : -2 ^ 63 ≤ n ∧ n < 2 ^ 63) (h1 : n >= 0) : Run.Ends (stuckPos n) (fun result => result == 0) := by
  have h : (Int64.ofInt n).toInt = n := Int64.toInt_ofInt_of_le (by omega) (by omega)
  have outer : Run.Ends (lib.Stuck.loop1 (Int64.ofInt n)) (fun r => r = 0) := by
    rw [lib.Stuck.loop1.eq_def]
    by_cases h0 : (Int64.ofInt n != 0) = true
    · rw [ite_eq_left h0]
      refine Run.Ends.bind (stuck_inner _ (Int64.ofInt n) (by omega) rfl) (fun v hv => ?_)
      subst hv
      rw [lib.Stuck.loop1.eq_def]
      exact Run.Ends.pure rfl
    · rw [ite_eq_right h0]
      exact Run.Ends.pure (by simpa using h0)
  exact Run.Ends.bind outer (fun v hv => by subst hv; exact Run.Ends.pure rfl)
`

// A local or a parameter named as a model the Lean calls would hide it: the
// function that binds it and calls the model is left out, with the reason.
func TestANameThatWouldHideAModelIsSkipped(t *testing.T) {
	t.Parallel()
	r := exportGo(t, hidingLib,
		"fn c(strings Int, s String) Int { lib.c(strings, s) }\n\nfn d(n Int) Int { lib.d(n) }\n\nfn g(n Int, s String) Int { lib.g(n, s) }\n\n"+
			"fn w(utf8 String) Int { len(toRunes(utf8)) }\n\nfn x(strings String) Bool { contains(strings, \"a\") }\n\n"+
			// A binding that hides a model the function does not call stays.
			"fn y(rt String) List[String] { split(rt, \"a\") }\n")
	for fn, name := range map[string]string{"lib.C": "strings", "lib.D": "Run", "lib.G": "utf8", "w": "utf8", "x": "strings"} {
		if why := skippedFor(r, fn); !strings.Contains(why, "it binds the name "+name+", which would hide Whisker's "+name+" in Lean: rename it") {
			t.Errorf("%s: got %q in %v", fn, why, r.Skipped)
		}
	}
	if !strings.Contains(r.Source, "def y (rt : Whisker.Bytes)") {
		t.Errorf("y is not written:\n%s", r.Source)
	}
	leanAccepts(t, r.Source)
}

const hidingLib = `import (
	"strings"
	"unicode/utf8"
)

func C(n int, s string) int {
	c := 0
	{
		strings := 1
		c += strings
	}
	return c + strings.Index(s, "a") + n
}

func D(n int) int {
	Run := 0
	for n > 0 {
		for n > 1 {
			n--
		}
		n--
		Run++
	}
	return Run
}

func G(utf8 int, s string) int { return utf8 + len([]rune(s)) }

var _ = utf8.RuneLen
`
