package leanprove

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func readSumTo(t *testing.T) *File {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", "sumto.lean"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Read(string(src))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// sumToReply is an answer that proves the sumTo file, as an AI might write it:
// with a word ahead of the sections and in a code fence.
const sumToReply = "Here are the proofs.\n\n```lean\n" + `### termination sumTo
decreasing_by
  simp_all
  omega

### lemmas
theorem sumTo_succ (k : Nat) : sumTo (k + 1) = (k + 1) + sumTo k := by
  rw [sumTo]
  simp

theorem sumTo_mul_two (n : Nat) : sumTo n * 2 = n * (n + 1) := by
  induction n with
  | zero => simp [sumTo]
  | succ k ih =>
    rw [sumTo_succ, Nat.add_mul, ih]
    grind

### proof sumTo_ensures_1
have h := sumTo_mul_two n
have h2 : n * (n + 1) ≤ n * 2000000 := Nat.mul_le_mul_left n (by omega)
omega

### proof sumTo_ensures_2
simp [sumTo_mul_two]
` + "```\n"

func TestReadFindsTheTheoremsAndDefinitions(t *testing.T) {
	f := readSumTo(t)
	if f.Namespace != "Whisker" {
		t.Errorf("namespace %q", f.Namespace)
	}
	if !slices.Equal(f.Theorems, []string{"sumTo_ensures_1", "sumTo_ensures_2"}) {
		t.Errorf("theorems %v", f.Theorems)
	}
	if !slices.Equal(f.Defs, []string{"sumTo"}) {
		t.Errorf("defs %v", f.Defs)
	}
}

func TestReadWantsAnExportedFile(t *testing.T) {
	if _, err := Read("theorem x : True := by sorry\n"); err == nil {
		t.Error("a file with no namespace was read")
	}
}

func TestAssemblePutsEachProofInItsPlace(t *testing.T) {
	f := readSumTo(t)
	p, err := f.ParseReply(sumToReply)
	if err != nil {
		t.Fatal(err)
	}
	got := f.Assemble(p)
	want := `def sumTo (n : Nat) : Nat :=
  if n == 0 then
    0
  else
    n + sumTo (n - 1)
decreasing_by
  simp_all
  omega

theorem sumTo_succ (k : Nat) : sumTo (k + 1) = (k + 1) + sumTo k := by
  rw [sumTo]
  simp

theorem sumTo_mul_two (n : Nat) : sumTo n * 2 = n * (n + 1) := by
  induction n with
  | zero => simp [sumTo]
  | succ k ih =>
    rw [sumTo_succ, Nat.add_mul, ih]
    grind

-- Each theorem states a contract: the requires clauses are its hypotheses and the
-- ensures clause its conclusion. Replace each ` + "`sorry`" + ` with a proof.

theorem sumTo_ensures_1 (n : Nat) (n_lt : n < 2 ^ 64) (h1 : n <= 1000000) : sumTo n <= n * 1000000 := by
  have h := sumTo_mul_two n
  have h2 : n * (n + 1) ≤ n * 2000000 := Nat.mul_le_mul_left n (by omega)
  omega

theorem sumTo_ensures_2 (n : Nat) (n_lt : n < 2 ^ 64) (h1 : n <= 1000000) : sumTo n * 2 == n * (n + 1) := by
  simp [sumTo_mul_two]

end Whisker
`
	if !strings.HasSuffix(got, want) {
		t.Errorf("assembled:\n%s\nwant it to end with:\n%s", got, want)
	}
	head, _, found := strings.Cut(f.Source, "def sumTo")
	if !found {
		t.Fatal("the export has no def sumTo")
	}
	if !strings.HasPrefix(got, head) {
		t.Error("the head of the file changed")
	}
}

func TestAssembleLeavesSorryWhereNoProofCame(t *testing.T) {
	f := readSumTo(t)
	got := f.Assemble(Proofs{Theorems: map[string]string{"sumTo_ensures_2": "simp"}})
	if !strings.Contains(got, "sumTo n <= n * 1000000 := by sorry\n") {
		t.Errorf("the theorem with no proof lost its sorry:\n%s", got)
	}
	if !strings.Contains(got, "sumTo n * 2 == n * (n + 1) := by\n  simp\n") {
		t.Errorf("the proof is not in place:\n%s", got)
	}
}

func TestParseReplyTurnsAwayANameTheFileDoesNotHave(t *testing.T) {
	f := readSumTo(t)
	for _, reply := range []string{
		"### proof sumTo_ensures_3\nsimp\n",
		"### termination sumTwo\ndecreasing_by omega\n",
	} {
		if _, err := f.ParseReply(reply); err == nil {
			t.Errorf("%q was taken", reply)
		}
	}
}

func TestCheckTurnsAwayWhatCouldChangeAStatementOrSkipAProof(t *testing.T) {
	cases := map[string]Proofs{
		"sorry":                      {Theorems: map[string]string{"t": "sorry"}},
		"admit":                      {Theorems: map[string]string{"t": "admit"}},
		"native_decide":              {Theorems: map[string]string{"t": "native_decide"}},
		"Lean.ofReduceBool":          {Theorems: map[string]string{"t": "exact Lean.ofReduceBool _ _ rfl"}},
		"axiom":                      {Lemmas: "axiom cheat : False"},
		"notation":                   {Lemmas: "notation a \" <= \" b => True"},
		"instance":                   {Lemmas: "instance : LE Nat := ⟨fun _ _ => True⟩"},
		"def shadowing":              {Lemmas: "def Nat := Unit"},
		"set_option":                 {Theorems: map[string]string{"t": "set_option debug.skipKernelTC true in\nsimp"}},
		"a # command":                {Theorems: map[string]string{"t": "simp\n#exit"}},
		"an attribute":               {Lemmas: "@[implemented_by x] theorem a : True := trivial"},
		"open":                       {Theorems: map[string]string{"t": "open Classical in simp"}},
		"a theorem in a proof":       {Theorems: map[string]string{"t": "simp\ntheorem other : True := trivial"}},
		"termination with no clause": {Termination: map[string]string{"f": "omega"}},
		"an example":                 {Lemmas: "example : True := trivial"},
	}
	for name, p := range cases {
		if err := p.Check(); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func TestCheckTakesAnOrdinaryProof(t *testing.T) {
	f := readSumTo(t)
	p, err := f.ParseReply(sumToReply)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Check(); err != nil {
		t.Error(err)
	}
	p.Lemmas = "@[simp] theorem a : True := trivial\n"
	if err := p.Check(); err != nil {
		t.Error(err)
	}
}

// fakeLean answers with output for every file.
func fakeLean(output string) Lean {
	return func(context.Context, string) (Run, error) { return Run{Output: output}, nil }
}

const cleanAxioms = `'Whisker.sumTo' does not depend on any axioms
'Whisker.sumTo_ensures_1' depends on axioms: [propext]
'Whisker.sumTo_ensures_2' depends on axioms: [propext, Classical.choice, Quot.sound]
`

func TestFileCheckTakesOnlyLeansOwnAxioms(t *testing.T) {
	f := readSumTo(t)
	cases := []struct {
		name   string
		output string
		proved bool
	}{
		{"clean", cleanAxioms, true},
		{"an error", "Proof.lean:12:2: error: unsolved goals\n" + cleanAxioms, false},
		{"sorry", "Proof.lean:20:8: warning: declaration uses 'sorry'\n" + cleanAxioms, false},
		{"native_decide", strings.Replace(cleanAxioms, "[propext]", "[Lean.ofReduceBool]", 1), false},
		{"sorry over several lines", strings.Replace(cleanAxioms, "[propext, Classical.choice, Quot.sound]", "[propext,\n sorryAx,\n Classical.choice,\n Quot.sound]", 1), false},
		{"a declaration Lean said nothing of", strings.Replace(cleanAxioms, "'Whisker.sumTo' does not depend on any axioms\n", "", 1), false},
	}
	for _, c := range cases {
		v, err := f.Check(context.Background(), f.Source, fakeLean(c.output))
		if err != nil {
			t.Fatal(err)
		}
		if v.Proved != c.proved {
			t.Errorf("%s: proved %v, want %v (%v)", c.name, v.Proved, c.proved, v.Problems)
		}
	}
}

func TestFileCheckAsksForTheAxiomsOfEveryDeclaration(t *testing.T) {
	f := readSumTo(t)
	var seen string
	lean := func(_ context.Context, src string) (Run, error) {
		seen = src
		return Run{Output: cleanAxioms}, nil
	}
	if _, err := f.Check(context.Background(), f.Source, lean); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Whisker.sumTo", "Whisker.sumTo_ensures_1", "Whisker.sumTo_ensures_2"} {
		if !strings.Contains(seen, "\n#print axioms "+n+"\n") {
			t.Errorf("no #print axioms %s in:\n%s", n, seen)
		}
	}
}

func TestProveShowsTheAIWhatWentWrongAndTriesAgain(t *testing.T) {
	f := readSumTo(t)
	var prompts []string
	replies := []string{
		"### proof sumTo_ensures_1\nsorry\n",
		"### proof sumTo_ensures_1\nomega\n### proof sumTo_ensures_2\nsimp\n",
		sumToReply,
	}
	ai := func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return replies[len(prompts)-1], nil
	}
	lean := func(_ context.Context, src string) (Run, error) {
		if strings.Contains(src, "sumTo_mul_two") {
			return Run{Output: cleanAxioms}, nil
		}
		return Run{Output: "Proof.lean:17:2: error: omega could not prove the goal\n" + cleanAxioms, Status: 1}, nil
	}
	out, err := Prove(context.Background(), f, ai, lean, Options{Tries: 5, LeanVersion: "Lean (version 4.22.0)"})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Proved || out.Tries != 3 {
		t.Fatalf("proved %v after %d tries", out.Proved, out.Tries)
	}
	if !strings.Contains(out.Source, "simp [sumTo_mul_two]") {
		t.Errorf("the source is not the last answer:\n%s", out.Source)
	}
	if !strings.Contains(prompts[0], "Lean (version 4.22.0)") || !strings.Contains(prompts[0], "- sumTo_ensures_2") {
		t.Errorf("the first prompt:\n%s", prompts[0])
	}
	if !strings.Contains(prompts[1], `uses "sorry"`) {
		t.Errorf("the second prompt does not say why the first answer was turned away:\n%s", prompts[1])
	}
	if !strings.Contains(prompts[2], "omega could not prove the goal") || !strings.Contains(prompts[2], "  17  ") {
		t.Errorf("the third prompt does not show what Lean said, by line:\n%s", prompts[2])
	}
}

func TestProveStopsWhenTheTriesRunOut(t *testing.T) {
	f := readSumTo(t)
	calls := 0
	ai := func(context.Context, string) (string, error) {
		calls++
		return "### proof sumTo_ensures_1\nsorry\n", nil
	}
	out, err := Prove(context.Background(), f, ai, fakeLean(cleanAxioms), Options{Tries: 2})
	if err != nil {
		t.Fatal(err)
	}
	if out.Proved || calls != 2 || len(out.Last) == 0 {
		t.Errorf("proved %v, %d calls, last %v", out.Proved, calls, out.Last)
	}
}

func TestCheckLetsAQuotedNameThrough(t *testing.T) {
	// A function called axiom is exported as «axiom»: a name, not a command.
	p := Proofs{Theorems: map[string]string{"t": "simp [«axiom», «end»]"}}
	if err := p.Check(); err != nil {
		t.Error(err)
	}
	p = Proofs{Theorems: map[string]string{"t": "simp [«axiom»]\naxiom cheat : False"}}
	if err := p.Check(); err == nil {
		t.Error("an axiom after a quoted name was taken")
	}
}

// TestCheckDoesNotLetMarksHideACommand turns away commands that a «» pair
// seems to hold but Lean reads outside it: between two comments, or between
// two character literals.
func TestCheckDoesNotLetMarksHideACommand(t *testing.T) {
	for _, text := range []string{
		"/- « -/ axiom cheat : False /- » -/",
		"/-«-/axiom cheat : False/-»-/",
		`/-«-/#eval IO.println "hi"/-»-/`,
		`/-«-/#eval(IO.println"hi")/-»-/`,
		"'«'axiom cheat : False'»'",
		"«a b» axiom cheat : False «c»",
		"axiom«cheat»:False",
		"«x»axiom cheat : False",
		"x.«y».axiom",
		"set_option«debug».«skipKernelTC» true",
	} {
		lemmas := Proofs{Lemmas: text}
		if err := lemmas.Check(); err == nil {
			t.Errorf("the lemmas section %q was taken", text)
		}
		proof := Proofs{Theorems: map[string]string{"t": text}}
		if err := proof.Check(); err == nil {
			t.Errorf("the proof %q was taken", text)
		}
	}
}

func TestAssembleKeepsTheLayoutOfAnIndentedProof(t *testing.T) {
	f := readSumTo(t)
	got := f.Assemble(Proofs{
		Theorems:    map[string]string{"sumTo_ensures_1": "\n    skip\n    omega\n"},
		Termination: map[string]string{"sumTo": "  decreasing_by\n    omega\n"},
	})
	if !strings.Contains(got, ":= by\n  skip\n  omega\n") {
		t.Errorf("the tactics are not lined up:\n%s", got)
	}
	if !strings.Contains(got, "    n + sumTo (n - 1)\ndecreasing_by\n  omega\n") {
		t.Errorf("the termination clause is not lined up:\n%s", got)
	}
}

func TestFileCheckDoesNotTakeALeanThatFailed(t *testing.T) {
	f := readSumTo(t)
	lean := func(context.Context, string) (Run, error) { return Run{Output: cleanAxioms, Status: 1}, nil }
	v, err := f.Check(context.Background(), f.Source, lean)
	if err != nil {
		t.Fatal(err)
	}
	if v.Proved || !slices.Contains(v.Problems, "Lean ended with status 1") {
		t.Errorf("proved %v: %v", v.Proved, v.Problems)
	}
}

func TestProveSaysWhatWentWrongAfterAnEmptyAnswer(t *testing.T) {
	f := readSumTo(t)
	var prompts []string
	ai := func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "", nil
	}
	lean := func(context.Context, string) (Run, error) {
		return Run{Output: "Proof.lean:17:8: warning: declaration uses 'sorry'\n" + cleanAxioms}, nil
	}
	if _, err := Prove(context.Background(), f, ai, lean, Options{Tries: 2}); err != nil {
		t.Fatal(err)
	}
	if len(prompts) != 2 || !strings.Contains(prompts[1], "It was empty") || !strings.Contains(prompts[1], "declaration uses 'sorry'") {
		t.Errorf("the second prompt:\n%s", prompts[len(prompts)-1])
	}
}

func TestProveKeepsWhatLeanSaidWhenTheFileIsLong(t *testing.T) {
	f := readSumTo(t)
	var prompts []string
	ai := func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		// A long lemma makes the checked file longer than the room for it.
		return "### lemmas\n" + strings.Repeat("-- padding padding padding\n", 2000) + "### proof sumTo_ensures_1\nomega\n", nil
	}
	// Lean finds the error on the line of the proof, far past the room for
	// the file.
	var at int
	lean := func(_ context.Context, source string) (Run, error) {
		for i, l := range strings.Split(source, "\n") {
			if l == "  omega" {
				at = i + 1
			}
		}
		return Run{Output: fmt.Sprintf("Proof.lean:%d:2: error: omega could not prove the goal\n%s", at, cleanAxioms), Status: 1}, nil
	}
	if _, err := Prove(context.Background(), f, ai, lean, Options{Tries: 2}); err != nil {
		t.Fatal(err)
	}
	if len(numbered(strings.Repeat("-- padding padding padding\n", 2000))) <= maxSource {
		t.Fatal("the file is not long enough to be cut")
	}
	if !strings.Contains(prompts[1], fmt.Sprintf("%d:2: error: omega could not prove the goal", at)) {
		t.Errorf("the second prompt lost what Lean said:\n%s", prompts[1])
	}
	if !strings.Contains(prompts[1], fmt.Sprintf("%4d    omega", at)) || !strings.Contains(prompts[1], "   ...\n") {
		t.Errorf("the second prompt does not show the line of the error, %d:\n%s", at, prompts[1])
	}
}

// TestExcerptShowsTheLastErrorWhenTheWindowsDoNotFit gives up the lines
// around the errors before the lines of the errors.
func TestExcerptShowsTheLastErrorWhenTheWindowsDoNotFit(t *testing.T) {
	src := strings.Repeat("-- padding padding padding\n", 3000)
	var output strings.Builder
	for at := 10; at <= 2990; at += 10 {
		fmt.Fprintf(&output, "Proof.lean:%d:2: error: no\n", at)
	}
	got := excerpt(src, output.String(), maxSource)
	if len(got) > maxSource {
		t.Errorf("the excerpt is %d bytes, more than %d", len(got), maxSource)
	}
	if !strings.Contains(got, "2990  -- padding") {
		t.Errorf("the last error's line is left out:\n%s", got)
	}
}

// TestExcerptShortensALongLineBesideAnError keeps the line of an error even
// beside a line longer than the room for the file.
func TestExcerptShortensALongLineBesideAnError(t *testing.T) {
	src := "a\n" + strings.Repeat("x", 500) + "\nomega\n"
	got := excerpt(src, "Proof.lean:3:0: error: no\n", 300)
	if !strings.Contains(got, "   3  omega") || !strings.Contains(got, " ... (cut)") {
		t.Errorf("excerpt:\n%s", got)
	}
}

// TestExcerptCutsAFileWithNoErrorLine shows the start of a long file when
// Lean named no line.
func TestExcerptCutsAFileWithNoErrorLine(t *testing.T) {
	src := strings.Repeat("-- padding\n", 100)
	if got := excerpt(src, "", 50); !strings.HasSuffix(got, "... (cut)") || !strings.HasPrefix(got, "   1  -- padding") {
		t.Errorf("excerpt:\n%s", got)
	}
	if got := excerpt("a\nb", "", 1000); got != "   1  a\n   2  b" {
		t.Errorf("a short file is not shown whole: %q", got)
	}
}

func TestRunCommandSendsThePromptAndReadsTheReply(t *testing.T) {
	if _, err := exec.LookPath("cat"); err != nil {
		t.Skip("no cat here")
	}
	ai, err := RunCommand("cat", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reply, err := ai(context.Background(), "### proof t\nsimp\n")
	if err != nil || reply != "### proof t\nsimp\n" {
		t.Errorf("reply %q, %v", reply, err)
	}
}

func TestRunCommandSaysWhenTheProgramIsMissing(t *testing.T) {
	for _, command := range []string{"", "./no-such-ai --flag"} {
		if _, err := RunCommand(command, t.TempDir()); err == nil {
			t.Errorf("%q was taken", command)
		}
	}
}

func TestProveReportsAnAIThatCannotBeAsked(t *testing.T) {
	f := readSumTo(t)
	ai := func(context.Context, string) (string, error) { return "", errors.New("not found") }
	if _, err := Prove(context.Background(), f, ai, fakeLean(""), Options{Tries: 3}); err == nil {
		t.Error("no error")
	}
}

// TestRealLeanTakesTheAssembledProof checks the assembled file with Lean
// itself, when Lean is installed.
func TestRealLeanTakesTheAssembledProof(t *testing.T) {
	bin, err := exec.LookPath("lean")
	if err != nil {
		t.Skip("lean is not installed")
	}
	// Under elan, lean is a proxy; the toolchain's own lean is what runs.
	bin = ResolveLean(context.Background(), bin)
	_, err = os.Stat(bin)
	if err != nil {
		t.Fatalf("ResolveLean answered %s: %v", bin, err)
	}
	f := readSumTo(t)
	p, err := f.ParseReply(sumToReply)
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.Check(context.Background(), f.Assemble(p), RunLean(bin, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if !v.Proved {
		t.Errorf("Lean did not take it: %v\n%s", v.Problems, v.Output)
	}
	// And the export as it is, with its sorry, is not taken.
	v, err = f.Check(context.Background(), f.Source, RunLean(bin, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if v.Proved {
		t.Error("the file with sorry was taken")
	}
}
