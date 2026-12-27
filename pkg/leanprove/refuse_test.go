package leanprove

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var updateKeywords = flag.Bool("update-keywords", false, "rewrite keywords.txt from the Lean on the PATH, each word as the rules sort it now")

const keywordsFile = "testdata/keywords.txt"

// lemmasRefused is why the rules turn text away as a lemmas section, or nil.
func lemmasRefused(text string) error { return (Proofs{Lemmas: text}).Check() }

// readKeywords reads keywords.txt: each word, and whether the rules
// are to refuse it.
func readKeywords(t *testing.T) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(keywordsFile)
	if err != nil {
		t.Fatal(err)
	}
	words := map[string]bool{}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		verdict, w, ok := strings.Cut(line, " ")
		if !ok || verdict != "refused" && verdict != "taken" {
			t.Fatalf("%s: %q", keywordsFile, line)
		}
		words[w] = verdict == "refused"
	}
	return words
}

// using is a lemma that uses the word w of Lean's where it may stand.
func using(w string) string {
	if modifiers[w] || w == "theorem" {
		return strings.TrimPrefix(w+" theorem a : True := trivial", "theorem ")
	}
	return "theorem a : True := by\n  " + w + " x"
}

// Each word of Lean's is refused or taken as keywords.txt says.
func TestTheRulesSortEveryKeywordAsWritten(t *testing.T) {
	t.Parallel()
	words := readKeywords(t)
	if len(words) < 400 {
		t.Fatalf("only %d words", len(words))
	}
	for w, refused := range words {
		if err := lemmasRefused(using(w)); (err != nil) != refused {
			t.Errorf("%s: refused %v, want %v (%v)", w, err != nil, refused, err)
		}
	}
	for w := range forbidden {
		if err := lemmasRefused(w + " x"); err == nil {
			t.Errorf("%s was taken", w)
		}
	}
}

// Every word the Lean on the PATH gives a meaning of its own is in
// keywords.txt, so that one new in a Lean is looked at before a
// proof can use it; and no command but theorem is taken.
func TestEveryKeywordOfLeanIsSorted(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	cmd := exec.Command(bin, "--run", "testdata/keywords.lean", lib.Path)
	cmd.Env = LeanEnv("")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// What stands ahead of theorem, or in a term, and starts a command too.
	takenCommands := []string{"theorem", "private", "protected", "noncomputable", "nonrec", "in"}
	got := map[string]bool{}
	for line := range strings.Lines(string(out)) {
		category, w, _ := strings.Cut(strings.TrimSpace(line), " ")
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		got[w] = lemmasRefused(using(w)) != nil
		if category == "command" && 'a' <= w[0] && w[0] <= 'z' && !got[w] && !slices.Contains(takenCommands, w) {
			t.Errorf("the command %s is taken", w)
		}
	}
	if *updateKeywords {
		var b strings.Builder
		b.WriteString("// The words Lean gives a meaning of its own, and whether a proof may use each (see refuse.go).\n" +
			"// A word that is missing here is one to look at: does it run code, read a file, declare anything, or\n" +
			"// change what a statement means? Then add it to forbidden. go test ./pkg/leanprove -update-keywords\n" +
			"// writes this file, with a Lean of the supported range on the PATH.\n")
		for _, w := range slices.Sorted(maps.Keys(got)) {
			verdict := "taken"
			if got[w] {
				verdict = "refused"
			}
			fmt.Fprintf(&b, "%s %s\n", verdict, w)
		}
		if err := os.WriteFile(keywordsFile, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want := readKeywords(t)
	for w := range got {
		if _, ok := want[w]; !ok {
			t.Errorf("%s is a word of this Lean's that %s does not sort", w, keywordsFile)
		}
	}
}

// Text that would have Lean run code or read a file while it checks a proof is
// turned away, however it is written.
func TestTheRulesTurnAwayWhatRunsCode(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"theorem a : p := by decide +native",
		"theorem a : p := by decide +«native»",
		"theorem a : p := by decide (native := true)",
		"theorem a : p := by decide («native» := true)",
		"theorem a : p := by decide (native /- x -/ := true)",
		"theorem a : p := by decide (native -- x\n := true)",
		"theorem a : p := by decide (config := {native := true})",
		"theorem a : p := by decide (config := ⟨true, true, true, true⟩)",
		"theorem a : p := by decide (config /- x -/ := ⟨true, true, true, true⟩)",
		"theorem a : p := by decide («config» := ⟨true, true, true, true⟩)",
		"theorem a : p := by decide (config := c)",
		"theorem a : p := by decide (config := { decide := f x })",
		"theorem a : p := by decide (config := { c with kernel := true })",
		"theorem a : p := by simp (config := { decide := true } |> f)",
		`theorem a : include_str "x" = "" := rfl`,
		`theorem a : include_str"x" = "" := rfl`,
		"theorem a : p := by_elab x",
		"theorem a : p := by run_tac x",
		"theorem a : p := by bv_decide",
		"theorem a : p := by bv_check \"x\"",
		"theorem a : p := by epr",
		"theorem a : Lean.reduceBool b = true := rfl",
		"theorem a : Lean.«reduceBool» b = true := rfl",
		"theorem a : p := Lean.«ofReduceBool» _ _ rfl",
		"theorem a : p := sorryAx _ true",
		"theorem a : p := «sorryAx» _ true",
		"theorem a : (IO.getStdout).toBaseIO x = y := rfl",
		"theorem a : («IO».getStdout).toBaseIO x = y := rfl",
		"simproc_decl s (x) := fun e => f e",
		"theorem a : (Lean.Syntax.missing).isMissing = true := rfl",
		"theorem a : (_root_.«Lean».Syntax.missing).isMissing = true := rfl",
		"theorem a (_ : autoParam True s) : True := trivial",
		"theorem a : p := by simp (config.native := true)",
	} {
		if err := lemmasRefused(text); err == nil {
			t.Errorf("%q was taken", text)
		}
	}
}

// A word that Lean reads apart from what it is joined to is found.
func TestTheRulesFindAWordJoinedToALiteral(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"theorem a : Nat := 0xaaxiom f : False",
		"theorem a : Nat := 0b1axiom f : False",
		"theorem a : Nat := 1e5axiom f : False",
		"theorem a : Nat := 1.5e3axiom f : False",
		"theorem a : Nat := 1_0axiom f : False",
		"theorem a : Nat := x.1axiom f : False",
		"theorem a : Nat := «x»0xaaxiom f : False",
		"theorem a : Char := 'a'axiom f : False",
		`theorem a : Char := '\n'axiom f : False`,
		`theorem a : Char := '\''axiom f : False`,
		`theorem a : Char := '\x41'axiom f : False`,
		`theorem a : String := "a"axiom f : False`,
		"theorem a : p := by exact !'a'instance i : LE Int := x",
		"theorem a : p := by exact !0x1instance i : LE Int := x",
		"theorem a : p := by exact x?.1'a'instance i : LE Int := x",
		"theorem a : Nat := α 0x1opaque f : Nat",
		`theorem a : s = "\q 0x1opaque f : Nat" := x`,
	} {
		if err := lemmasRefused(text); err == nil {
			t.Errorf("%q was taken", text)
		}
	}
}

// A part ends outside every comment and string, however Lean reads it: one
// left open would hide the statement after it.
func TestTheRulesTurnAwayAPartThatIsLeftOpen(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"trivial /-",
		"trivial /- /- -/",
		"trivial /-- x",
		"trivial /-/ x -/",
		"trivial /-/- x -/ \" -/",
		"trivial /--/ x",
		"trivial /-- -- x -/\n",
		"trivial /-- /- x -/\n",
		"trivial x<--/- y\n",
		"trivial x<--\"\n",
		"trivial x+/- y -/",
		"exact f \"",
		`exact f "a\"`,
		`exact f r"\" "`,
		`exact f r#"a" "#`,
		`exact f s!"{"`,
		`exact f s! "{"`,
		`exact f f! "{"`,
		`exact Macro.trace[a] "{"`,
		`exact throwNamedError a "{"`,
		`exact f "\q"`,
		`exact f "\x4"`,
		`exact f '`,
		"exact f ''",
		"exact `x",
		"exact f\tx",
		`exact f '"' "`,
		`exact f '\"' "`,
		"exact «a\"b»",
		"exact « \" »",
		"-/ trivial /-",
		"trivial /-- x -/",
		"exact 1.x",
	} {
		if err := (Proofs{Theorems: map[string]string{"t": text}}).Check(); err == nil {
			t.Errorf("the proof %q was taken", text)
		}
		if err := (Proofs{Lemmas: "theorem a : True := by " + text}).Check(); err == nil {
			t.Errorf("the lemmas %q were taken", text)
		}
		if err := (Proofs{Termination: map[string]string{"f": "decreasing_by " + text}}).Check(); err == nil {
			t.Errorf("the termination proof %q was taken", text)
		}
	}
}

// A modifier or an attribute is of a theorem in the lemmas: one left at the
// end of a part would be of the declaration of the file after it, and change
// what its name means in a statement.
func TestTheRulesTurnAwayAModifierOfTheNextDeclaration(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"private", "protected", "nonrec", "noncomputable", "@[simp]", "/-- x -/", "protected private @[simp]", "/-- x -/ protected"} {
		if err := (Proofs{Termination: map[string]string{"f": "termination_by n\n" + text}}).Check(); err == nil {
			t.Errorf("%q was taken at the end of a termination proof", text)
		}
		if err := (Proofs{Theorems: map[string]string{"t": "trivial\n" + text}}).Check(); err == nil {
			t.Errorf("%q was taken at the end of a proof", text)
		}
		if err := lemmasRefused("theorem a : True := trivial\n" + text); err == nil {
			t.Errorf("%q was taken at the end of the lemmas", text)
		}
	}
	if err := lemmasRefused("/-- x -/\n@[simp] protected /- y -/ theorem a : True := trivial"); err != nil {
		t.Error(err)
	}
}

// A proof declares no definition: one could take the place of a name that a
// statement uses, or be code that Lean is then made to run.
func TestTheRulesTurnAwayADefinition(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"trivial\nwhere filter (x : Int) : Int := 0",
		"let rec filter (x : Int) : Int := 0; trivial",
		"let /- x -/ rec filter (x : Int) : Int := 0; trivial",
		"let -- x\n rec filter (x : Int) : Int := 0; trivial",
	} {
		if err := (Proofs{Theorems: map[string]string{"t": text}}).Check(); err == nil {
			t.Errorf("the proof %q was taken", text)
		}
		if err := (Proofs{Termination: map[string]string{"f": "termination_by x\ndecreasing_by " + text}}).Check(); err == nil {
			t.Errorf("the termination proof %q was taken", text)
		}
	}
}

// What proofs are written with is taken.
func TestTheRulesTakeWhatProofsAreWrittenWith(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"/-- We include the case of nil -/\n@[simp] theorem a : True := trivial",
		"/- one /- in -/ another -/\n-- a \"quote with no other\ntheorem a : True := trivial",
		"theorem a (n : Nat) (h : n ≤ 0x1F) : n < 32 := by omega -- done",
		"private theorem a : 1.5e3 = 1500.0 := by rfl",
		"theorem a (x' : Nat) : x' = x' := by simp (config := { decide := true, maxSteps := 1000 })",
		"theorem a : p := by simp (maxSteps := 1000) +arith",
		"theorem a : p := by simp (config := {}) ; grind (splits := 20)",
		"theorem a : p := by decide +kernel",
		"theorem a : p := by exact h'-- done",
		"theorem a (α1x β₂ : Nat) : f 1e-3 1_000 0xFF_FF = β₂ := by simp (maxSteps := 1_000) (singlePass := (true))",
		"theorem a : p := by simp (config := { maxSteps := 1_000, singlePass := (true) })",
		"theorem a : p := by have config := h; exact config",
		"/-- where it is recursive, as rec and where say -/\ntheorem a : xs[0]'h = xs.rec.where := by exact Nat.rec a b n",
		"theorem a : reduceBool x = IO := by cases x <;> simp [reduceBool] at *",
		"theorem a : f $ x = (g ∘ h) y ∧ ¬ p := by exact ⟨‹_›, h ▸ rfl⟩",
		"theorem a : p.1.2 = q.1 := h.1.trans h.2",
		`theorem a : f "a -- b /- c \" d" = 'x' := by rfl`,
		`theorem a : f '\\' '\'' '-' = 1 := by rfl`,
		"theorem a : f (n := n + 1) 1 = 2 := by rfl",
		"theorem a (native : Nat) : 1 + native > native := by have native := h; omega",
		"theorem r (n : Nat) (h : 0 < n) : True := by have := h.1.rec; trivial",
		"theorem i (x : Int) : x = x := by\n  -- nonstop: a stop here is impossible\n  rfl",
		"theorem native_ok : native x = x := by simp [native]",
		"theorem a : p := by\n  induction n with\n  | zero => simp\n  | succ n ih => (rw [ih])--x\n",
		"theorem a : p := by\n  first | omega | grind\n  · exact ⟨_, by simp⟩\n  all_goals exact?",
	} {
		if err := lemmasRefused(text); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
}

// Lean itself says whether each theorem still states what the export wrote: a
// proof past the rules that hides or shadows a statement is not taken.
func TestLeanSaysWhetherTheStatementsAreTheExports(t *testing.T) {
	t.Parallel()
	lean := realLean(t)
	f := exportWhisker(t, "fn pick(n Int) List[Int]\n  ensures len(filter(result, fn(y) { y > 0 })) == 0\n{\n  if n == 918273645123 { [n] } else { [] }\n}\n")
	name := f.Theorems[0]
	for what, p := range map[string]Proofs{
		"hidden in a comment": {
			Lemmas:   "protected theorem " + name + " : True := trivial\n/-",
			Theorems: map[string]string{name: "-/"},
		},
		"hidden in a comment, under a universe": {
			Lemmas:   "theorem " + name + ".{u} : ∀ _ : PUnit.{u}, True := fun _ => trivial\n/-",
			Theorems: map[string]string{name: "-/"},
		},
		"a name of its own shadowed": {
			Lemmas:   "theorem List : True := trivial\nwhere filter (p : Int → Bool) (xs : _root_.List Int) : _root_.List Int := []",
			Theorems: map[string]string{name: "rfl"},
		},
		"the statement as an axiom": {
			Theorems: map[string]string{name: "exact?"},
		},
	} {
		v, err := f.Check(context.Background(), f.Assemble(p), lean)
		if err != nil {
			t.Fatal(err)
		}
		if v.Proved {
			t.Errorf("%s: taken\n%s", what, v.Output)
		}
	}
}

// What Lean says is of the lines of the file, not of the one it is given.
func TestLeansLinesAreThoseOfTheFile(t *testing.T) {
	t.Parallel()
	f := readSumTo(t)
	src := f.Assemble(Proofs{Theorems: map[string]string{"sumTo_ensures_2": "bad_tactic"}})
	want := lineOf(t, src, "  bad_tactic")
	lean := func(_ context.Context, given, _ string) (Run, error) {
		if n := lineOf(t, given, "  bad_tactic"); n <= want {
			t.Errorf("line %d of what Lean is given, %d of the file", n, want)
		}
		return Run{Status: 1, Output: fmt.Sprintf("P.lean:1:0: warning: a\nP.lean:%d:2: error: b\n", lineOf(t, given, "  bad_tactic"))}, nil
	}
	v, err := f.Check(context.Background(), src, lean)
	if err != nil {
		t.Fatal(err)
	}
	if v.Output != fmt.Sprintf("P.lean:1:0: warning: a\nP.lean:%d:2: error: b\n", want) {
		t.Error(v.Output)
	}
}

// Lean runs with none of the user's own variables.
func TestLeanEnvLeavesOutWhatLeanDoesNotNeed(t *testing.T) {
	t.Parallel()
	got := leanEnv([]string{"PATH=/bin", "HOME=/h", "GITHUB_TOKEN=x", "ELAN_HOME=/e", "LEAN_PATH=/old", "AWS_SECRET=y", "Path=/w"}, "/lib")
	want := []string{"PATH=/bin", "HOME=/h", "ELAN_HOME=/e", "Path=/w", "LEAN_PATH=/lib" + string(filepath.ListSeparator) + "/old"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got := leanEnv([]string{"LEAN_PATH=/old"}, ""); !slices.Equal(got, []string{"LEAN_PATH=/old"}) {
		t.Errorf("%q", got)
	}
}
