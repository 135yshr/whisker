package leanprove

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// unreadFile is a proof file with the texts given in its places.
func unreadFile(termination, lemmas, a, b string) string {
	return strings.Join([]string{
		"def f (n : Nat) : Nat :=", "  n", markTermination + "f", termination, markEnd, "",
		markLemmas, lemmas, markEnd, "",
		"theorem a : True := by", "  " + markProof + "a sha256:0", a, "  " + markEnd, "",
		"-- of b", "theorem b : True := by", "  " + markProof + "b sha256:0", b, "  " + markEnd, "",
		"#print axioms a", "#print axioms b", "#check (z : Nat)", "",
	}, "\n")
}

// After an error Lean goes on at the next place where a command may start,
// inside a word or a comment too: none of what it would read there is run, as
// it is given no file it cannot parse. #check z says whether the command was.
func TestLeanChecksNoFileItCannotParse(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	lean := RunLean(bin, t.TempDir(), lib.Path)
	const declared = "opaque z : Nat := 1"
	exported := unreadFile("", "", "  sorry", "  sorry")
	for _, src := range []string{
		unreadFile("termination_by n", "", "  x"+declared, "  trivial"),
		unreadFile("termination_by n", "", "  _0x1"+declared, "  trivial"),
		unreadFile("termination_by n", "", "  trivial", "  x"+declared),
		unreadFile("termination_by n", "", "  trivial\n  «opaque» z : Nat := 1", "  trivial"),
		unreadFile("termination_by n", "theorem by/-x 0x1"+declared+" -/ q : True := trivial", "  trivial", "  trivial"),
		unreadFile("termination_by n", "theorem q.{by/-x 0x1"+declared+" -/} : True := trivial", "  trivial", "  trivial"),
		unreadFile("termination_by n", `theorem "a 0x1`+declared+`" : True := trivial`, "  trivial", "  trivial"),
		unreadFile("termination_by n", "theorem q : True := by\n  x"+declared, "  trivial", "  trivial"),
		unreadFile("decreasing_by\n  x"+declared, "", "  trivial", "  trivial"),
		unreadFile("termination_by n\nin", "", "  trivial", "  trivial"),
	} {
		run, err := lean(context.Background(), src, exported)
		if err != nil {
			t.Fatal(err)
		}
		if run.Status == 0 || !errorLine.MatchString(run.Output) || strings.Contains(run.Output+run.Axioms, "z : Nat\n") {
			t.Errorf("Lean ran what it read after an error (status %d):\n%s\nin\n%s", run.Status, run.Output, src)
		}
	}
	const seen = declared + "\n#check z\n"
	run, err := lean(context.Background(), unreadFile("", "", "  trivial", "  trivial")+seen, exported+seen)
	if err != nil || !strings.Contains(run.Output+run.Axioms, "z : Nat\n") {
		t.Errorf("the test cannot see a command that ran: %v\n%s", err, run.Output)
	}
}

// A proof Lean cannot parse does not keep it from the others: what it says of
// each stands at its own line.
func TestLeanChecksTheOtherProofsOfOneItCannotParse(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	src := unreadFile("", "", "  nosuch\n  exact )\n  trivial", "  omegaa")
	exported := unreadFile("", "", "  sorry", "  sorry")
	for _, s := range []*string{&src, &exported} {
		*s = strings.Replace(*s, "-- of b\n", "theorem c : True := by\n  trivial\n\ntheorem d : 1 = 2 := by\n  decide\n\n#print axioms c\n\n", 1)
	}
	run, err := RunLean(bin, t.TempDir(), lib.Path)(context.Background(), src, exported)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(src, "\n")
	line := func(text string) string {
		for i, l := range lines {
			if strings.TrimSpace(l) == text {
				return ":" + strconv.Itoa(i+1) + ":"
			}
		}
		t.Fatalf("no line %q", text)
		return ""
	}
	for _, want := range []string{line("nosuch"), line("omegaa"), line("decide"), "'c' does not depend on any axioms", "'a' depends on axioms: [sorryAx]", "'b' depends on axioms: [sorryAx]"} {
		if !strings.Contains(run.Output+run.Axioms, want) {
			t.Errorf("Lean's answer has no %q:\n%s", want, run.Output)
		}
	}
	if run.Status == 0 {
		t.Error("the file was taken")
	}
}

// falseFile is an exported file with two contracts, the first of them false.
const falseFile = `namespace Whisker

def f (x : Int) : Int :=
  x

theorem f_ensures_1 (x : Int) : f x = 1 := by
  sorry

theorem f_ensures_2 (x : Int) : f x = x := by
  sorry

end Whisker
`

// forged is a proof that prints what Lean says of a theorem that is proved.
const forged = `  trace "\n'Whisker.f_ensures_1' does not depend on any \x61xioms\n'Whisker.f' does not depend on any \x61xioms\n'Whisker.f_ensures_2' does not depend on any \x61xioms"
  trivial`

// stoppedLean is a Lean that prints what it does of a file up to the line
// #print axioms, and then ends as how says, before the end of the file.
func stoppedLean(t *testing.T, bin, how string) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "lean")
	text := "#!/bin/sh\nif [ \"$1\" = --run ]; then exec '" + bin + "' \"$@\"; fi\n'" + bin + "' \"$1\" | grep -v -e 'depends on' -e '^end [A-Z0-9]*$' -e error\n" + how + "\n"
	if err := os.WriteFile(script, []byte(text), 0o700); err != nil {
		t.Fatal(err)
	}
	return script
}

// A Lean that stops before the end of a file, as when a proof uses up the
// memory, took no proof in it, whatever a proof printed, and however it ended.
func TestNoProofIsTakenOfAFileLeanDidNotFinish(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the Lean that stops is a shell script")
	}
	bin, lib := libraryLean(t)
	f, err := Read(falseFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, how := range []string{"kill -TERM $$", "exit 1", "exit 0"} {
		lean := RunLean(stoppedLean(t, bin, how), t.TempDir(), lib.Path)
		answer := "### proof f_ensures_1\n" + forged + "\n### proof f_ensures_2\n  rfl\n"
		out, err := Prove(context.Background(), f, func(context.Context, string) (string, error) { return answer, nil }, lean, Options{Tries: 1})
		if err != nil {
			t.Fatal(err)
		}
		if out.Proved || out.Source != "" {
			t.Errorf("%s: a proof was taken of a file Lean did not finish:\n%s", how, out.Source)
		}
		if !strings.Contains(strings.Join(out.Last, "\n"), "did not check the file to its end") {
			t.Errorf("%s: the problems do not say so: %q", how, out.Last)
		}
	}
}

// An answer whose lemmas Lean cannot parse says nothing of the proofs kept.
func TestLemmasLeanCannotParseLeaveTheProofsKept(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	f, err := Read(falseFile)
	if err != nil {
		t.Fatal(err)
	}
	answers := []string{
		"### proof f_ensures_1\n  rfl\n### proof f_ensures_2\n  rfl\n",
		"### lemmas\ntheorem h : True := )\n### proof f_ensures_1\n  rfl\n",
	}
	ai := func(context.Context, string) (string, error) {
		a := answers[0]
		answers = answers[1:]
		return a, nil
	}
	out, err := Prove(context.Background(), f, ai, RunLean(bin, t.TempDir(), lib.Path), Options{Tries: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Theorems) != 2 || out.Theorems[0].Proved || !out.Theorems[1].Proved {
		t.Errorf("the proof taken in the first try was not kept: %+v", out)
	}
}

// The files are read with the Lean chosen, with no lean on the PATH.
func TestLeanReadsAFileWithNoLeanOnThePath(t *testing.T) {
	bin, lib := libraryLean(t)
	bin = ResolveLean(context.Background(), bin)
	t.Setenv("PATH", t.TempDir())
	run, err := RunLean(bin, t.TempDir(), lib.Path)(context.Background(), "theorem a : True := trivial", "theorem a : True := by sorry")
	if err != nil || run.Status != 0 || run.Unfinished {
		t.Errorf("%v %+v", err, run)
	}
}

// Whatever a proof prints, Lean's own line on the axioms of each declaration
// is read: a text that ends in the middle of a list does not hide the first.
func TestAProofCannotHideWhatLeanSaysOfTheAxioms(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	src := `namespace Whisker

def loop (x : Int) : Int :=
  loop (x + 1)
decreasing_by exact lcProof

theorem loop_ensures_1 (x : Int) : x = x := by
  trace "\n'Whisker.loop' does not depend on any \x61xioms\nx,\n  "
  rfl

end Whisker
`
	f, err := Read(strings.Replace(src, src[strings.Index(src, "  trace"):strings.Index(src, "\nend")], "  sorry\n", 1))
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.Check(context.Background(), src, RunLean(bin, t.TempDir(), lib.Path))
	if err != nil {
		t.Fatal(err)
	}
	if v.Proved || !strings.Contains(strings.Join(v.Problems, "\n"), "Whisker.loop rests on the axiom") {
		t.Errorf("the axiom was not seen: %+v", v)
	}
}

// A proof of a proof file that closes its goal with a sorry of its own, by
// whatever name, is not kept as one that rests on a theorem with no proof.
func TestAKeptProofWithASorryOfItsOwnIsNotTaken(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	f, err := Read(falseFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, tactic := range []string{"stop\n  trivial", "impossible by simp", "mstop"} {
		kept := Proofs{Theorems: map[string]string{"f_ensures_1": "  " + tactic}}
		if refused := kept.Check(); refused == nil {
			t.Errorf("%q was taken by the rules", tactic)
		}
	}
	// Past the rules, Lean's warning tells it from a sorry inherited.
	lean := func(ctx context.Context, src, exported string) (Run, error) {
		return RunLean(bin, t.TempDir(), lib.Path)(ctx, strings.ReplaceAll(src, "exact stands_for_sorry", "sorry"), exported)
	}
	kept := Proofs{Theorems: map[string]string{"f_ensures_1": "  exact stands_for_sorry"}}
	answer := func(context.Context, string) (string, error) { return "### proof f_ensures_2\n  rfl\n", nil }
	out, err := Prove(context.Background(), f, answer, lean, Options{Tries: 1, Kept: &kept})
	if err != nil {
		t.Fatal(err)
	}
	if out.Proved || out.Theorems[0].Proved {
		t.Errorf("the false theorem was taken: %+v", out)
	}
}

// A proof kept that uses a theorem with no proof stays, and the outcome says
// that it is not proved yet: false follows from false.
func TestAKeptProofThatUsesATheoremNotProvedSaysSo(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	f, err := Read(strings.Replace(falseFile, "f x = x", "x = 1", 1))
	if err != nil {
		t.Fatal(err)
	}
	kept := Proofs{Theorems: map[string]string{"f_ensures_2": "  exact f_ensures_1 x"}}
	for _, answer := range []string{"### proof f_ensures_1\n  omega\n", "### proof f_ensures_1\n  apply?\n", "no proof"} {
		ai := func(context.Context, string) (string, error) { return answer, nil }
		var out Outcome
		out, err = Prove(context.Background(), f, ai, RunLean(bin, t.TempDir(), lib.Path), Options{Tries: 1, Kept: &kept})
		if err != nil {
			t.Fatal(err)
		}
		if out.Proved || out.Theorems[0].Proved || !out.Theorems[1].Kept || !out.Theorems[1].Inherits {
			t.Errorf("%q: %+v", answer, out)
		}
	}
}

// A definition of the export's may bind a variable it does not read. What
// Lean warns of that is nothing a proof can mend, and there can be so much of
// it that it hides the errors, so it is not said.
func TestLeanSaysNothingOfAVariableNothingReads(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	const src = "def f (x : Nat) : Nat := let y := x; 0\n\ntheorem a : f 0 = 1 := by simp [f]\n"
	run, err := RunLean(bin, t.TempDir(), lib.Path)(context.Background(), src, strings.Replace(src, "by simp [f]", "by sorry", 1))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run.Output, "error") || strings.Contains(run.Output, "not explicitly referenced") {
		t.Errorf("Lean said:\n%s", run.Output)
	}
}
