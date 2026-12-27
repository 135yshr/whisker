package leanprove

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// writtenSumTo is the proof file of the sumTo file, as prove writes it.
func writtenSumTo(t *testing.T) (f *File, written string) {
	t.Helper()
	f = readSumTo(t)
	p, err := f.ParseReply(sumToReply)
	if err != nil {
		t.Fatal(err)
	}
	written = f.Assemble(p)
	return f, written
}

// lineOf is the number of the first line of src that starts with prefix.
func lineOf(t *testing.T, src, prefix string) int {
	t.Helper()
	i := slices.IndexFunc(strings.Split(src, "\n"), func(l string) bool { return strings.HasPrefix(l, prefix) })
	if i < 0 {
		t.Fatalf("no line starts with %q in:\n%s", prefix, src)
	}
	return i + 1
}

// A proof file that Assemble wrote gives back, by its markers, the parts it
// was written with, and is written again the same.
func TestReadMarkedTakesBackWhatAssembleWrote(t *testing.T) {
	t.Parallel()
	f, written := writtenSumTo(t)
	m, err := ReadMarked(written)
	if err != nil {
		t.Fatal(err)
	}
	kept, changed, missing, gone := f.Reuse(m)
	if len(changed)+len(missing)+len(gone) != 0 {
		t.Errorf("changed %v, missing %v, gone %v", changed, missing, gone)
	}
	if len(kept.Theorems) != 2 || len(kept.Termination) != 1 || !strings.Contains(kept.Lemmas, "theorem sumTo_mul_two") {
		t.Errorf("kept %+v", kept)
	}
	if again := f.Assemble(kept); again != written {
		t.Errorf("written again:\n%s\nwas:\n%s", again, written)
	}
	if m.Statements["sumTo_ensures_1"] != StatementHash(f.Statements["sumTo_ensures_1"]) {
		t.Errorf("the marker records %q", m.Statements["sumTo_ensures_1"])
	}
}

// [AC4] Only what is between the markers is taken: a statement or a
// definition edited by hand, and a command added outside the markers, are
// not in the file written again from the source.
func TestHandEditsOutsideTheMarkersAreIgnored(t *testing.T) {
	t.Parallel()
	f, written := writtenSumTo(t)
	edited := strings.Replace(written, "sumTo n <= n * 1000000 := by", "True := by", 1)
	edited = strings.Replace(edited, "    n + sumTo (n - 1)", "    0", 1)
	edited = strings.Replace(edited, "namespace Whisker\n", "namespace Whisker\n\naxiom cheat : False\n", 1)
	m, err := ReadMarked(edited)
	if err != nil {
		t.Fatal(err)
	}
	kept, changed, _, _ := f.Reuse(m)
	if len(changed) != 0 {
		t.Errorf("a statement edited in the file counts as changed: %v", changed)
	}
	if again := f.Assemble(kept); again != written {
		t.Errorf("the edits came through:\n%s", again)
	}
}

// [AC9] A marker that is missing, there twice or out of order is named by its
// line, and nothing is guessed.
func TestReadMarkedNamesAMarkerOutOfPlace(t *testing.T) {
	t.Parallel()
	_, written := writtenSumTo(t)
	proof1 := lineOf(t, written, "  -- whisker: proof sumTo_ensures_1 ")
	proof2 := lineOf(t, written, "  -- whisker: proof sumTo_ensures_2 ")
	endOf1 := proof1 + 4
	lines := strings.Split(written, "\n")
	without := func(n int) string {
		return strings.Join(slices.Delete(slices.Clone(lines), n-1, n), "\n")
	}
	cases := map[string]struct {
		src  string
		want string
	}{
		"an end missing": {without(endOf1),
			fmt.Sprintf("line %d: the proof of sumTo_ensures_2 starts inside the proof of sumTo_ensures_1, which starts at line %d", proof2-1, proof1)},
		"a start missing": {without(proof1),
			fmt.Sprintf("line %d: -- whisker: end ends nothing", endOf1-1)},
		"the last end missing": {strings.Replace(written, "  simp [sumTo_mul_two]\n  -- whisker: end\n", "  simp [sumTo_mul_two]\n", 1),
			fmt.Sprintf("line %d: the proof of sumTo_ensures_2 has no -- whisker: end after it", proof2)},
		"a proof twice": {written + "-- whisker: proof sumTo_ensures_1\nsimp\n-- whisker: end\n",
			fmt.Sprintf("is marked a second time (first at line %d)", proof1)},
		"a marker whisker does not write": {strings.Replace(written, "-- whisker: lemmas", "-- whisker: lemma", 1),
			`"-- whisker: lemma" is not a marker whisker writes`},
		"a proof of no theorem": {strings.Replace(written, "-- whisker: proof sumTo_ensures_1 ", "-- whisker: proof ", 1),
			"does not name one theorem"},
		"a hash that is not one": {strings.Replace(written, " sha256:6be786d9b9e290fc", " sha256:XYZ", 1),
			`"sha256:XYZ" is not the hash of a statement`},
	}
	for name, c := range cases {
		_, err := ReadMarked(c.src)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	if _, err := ReadMarked(readSumTo(t).Source); !errors.Is(err, ErrNoMarkers) {
		t.Errorf("a file with no markers: %v", err)
	}
}

// [AC2] A theorem whose statement changed since its proof was written is
// changed, not kept; a proof whose marker records no statement is tried
// against the statement there is, and a part the file has no place for is
// gone.
func TestReuseSortsTheProofsByTheStatementsOfNow(t *testing.T) {
	t.Parallel()
	f, written := writtenSumTo(t)
	now, err := Read(strings.Replace(f.Source, "sumTo n <= n * 1000000 := by sorry", "sumTo n <= n * 2000000 := by sorry", 1))
	if err != nil {
		t.Fatal(err)
	}
	m, err := ReadMarked(written)
	if err != nil {
		t.Fatal(err)
	}
	kept, changed, missing, gone := now.Reuse(m)
	if !slices.Equal(changed, []string{"sumTo_ensures_1"}) || len(missing) != 0 || len(gone) != 0 {
		t.Errorf("changed %v, missing %v, gone %v", changed, missing, gone)
	}
	if _, ok := kept.Theorems["sumTo_ensures_1"]; ok || kept.Theorems["sumTo_ensures_2"] == "" {
		t.Errorf("kept %v", kept.Theorems)
	}

	noHash := strings.Replace(written, " sha256:6be786d9b9e290fc", "", 1)
	noHash += "-- whisker: proof sumTo_ensures_9\nsimp\n-- whisker: end\n-- whisker: termination sumTwo\ndecreasing_by omega\n-- whisker: end\n"
	if m, err = ReadMarked(noHash); err != nil {
		t.Fatal(err)
	}
	kept, changed, _, gone = now.Reuse(m)
	if len(changed) != 0 || kept.Theorems["sumTo_ensures_1"] == "" {
		t.Errorf("the proof with no statement hash: changed %v, kept %v", changed, kept.Theorems)
	}
	if !slices.Equal(gone, []string{"the termination proof of sumTwo", "the proof of sumTo_ensures_9"}) {
		t.Errorf("gone %v", gone)
	}
	_, _, missing, _ = now.Reuse(Marked{})
	if !slices.Equal(missing, now.Theorems) {
		t.Errorf("missing %v", missing)
	}
}

// A proof may not hold a line of the markers, which would end it, or start
// another part, when the file is read again.
func TestCheckTurnsAwayAMarkerLine(t *testing.T) {
	t.Parallel()
	for _, p := range []Proofs{
		{Theorems: map[string]string{"t": "simp\n  -- whisker: end\nomega"}},
		{Lemmas: "-- whisker: proof t\ntheorem x : True := trivial"},
	} {
		if err := p.Check(); err == nil || !strings.Contains(err.Error(), "as the markers of a proof file do") {
			t.Errorf("%+v: %v", p, err)
		}
	}
	ok, why := Proofs{
		Lemmas:   "theorem x : True := trivial",
		Theorems: map[string]string{"a": "simp", "b": "native_decide"},
	}.Sound()
	if ok.Lemmas == "" || ok.Theorems["a"] != "simp" || len(ok.Theorems) != 1 || len(why) != 1 || !strings.Contains(why[0], "the proof of b") {
		t.Errorf("sound %+v, turned away %v", ok, why)
	}
}

// Each problem Lean finds is put on the part of the file its line is in, or on
// the declaration it names.
func TestBlamePutsEachProblemOnItsPart(t *testing.T) {
	t.Parallel()
	f, written := writtenSumTo(t)
	inProof := lineOf(t, written, "  have h2 ")
	atStatement := lineOf(t, written, "theorem sumTo_ensures_2 ")
	inLemma := lineOf(t, written, "    grind")
	inTermination := lineOf(t, written, "  simp_all")
	atDef := lineOf(t, written, "def sumTo ")
	problems := []string{
		fmt.Sprintf("P.lean:%d:2: error: omega could not prove the goal", inProof),
		fmt.Sprintf("P.lean:%d:0: warning: declaration uses 'sorry'", atStatement),
		fmt.Sprintf("P.lean:%d:4: error: grind failed", inLemma),
		fmt.Sprintf("P.lean:%d:2: error: simp made no progress", inTermination),
		fmt.Sprintf("P.lean:%d:4: error: fail to show termination", atDef),
		"Whisker.sumTo_ensures_1 rests on the axiom sorryAx",
		"Lean did not say which axioms Whisker.sumTo rests on",
		"P.lean:1:0: error: somewhere else",
		"Lean ended with status 1",
	}
	var got []string
	for _, b := range f.Blame(written, problems) {
		got = append(got, b.Theorem+"|"+b.Part)
	}
	want := []string{
		"sumTo_ensures_1|the proof of sumTo_ensures_1",
		"sumTo_ensures_2|the proof of sumTo_ensures_2",
		"|the lemmas",
		"|the termination proof of sumTo",
		"|the definition of sumTo",
		"sumTo_ensures_1|the proof of sumTo_ensures_1",
		"|the definition of sumTo",
		"|",
		"|",
	}
	if !slices.Equal(got, want) {
		t.Errorf("blamed:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// keptOf are the proofs of the sumTo proof file, sorted by now, the file the
// source exports now.
func keptOf(t *testing.T, now *File) (kept Proofs, changed []string) {
	t.Helper()
	_, written := writtenSumTo(t)
	m, err := ReadMarked(written)
	if err != nil {
		t.Fatal(err)
	}
	kept, changed, _, _ = now.Reuse(m)
	return kept, changed
}

// When Lean takes every proof kept from before, the AI is not asked.
func TestProveDoesNotAskTheAIWhenLeanTakesTheKeptProofs(t *testing.T) {
	t.Parallel()
	f := readSumTo(t)
	kept, _ := keptOf(t, f)
	ai := func(context.Context, string) (string, error) {
		t.Error("the AI was asked")
		return "", nil
	}
	out, err := Prove(context.Background(), f, ai, fakeLean(cleanAxioms), Options{Tries: 3, Kept: &kept})
	if err != nil {
		t.Fatal(err)
	}
	_, written := writtenSumTo(t)
	if !out.Proved || out.Tries != 0 || out.Source != written || !slices.Equal(out.Kept, f.Theorems) {
		t.Errorf("proved %v after %d tries, kept %v:\n%s", out.Proved, out.Tries, out.Kept, out.Source)
	}
}

// [AC6] With one statement changed, the AI is asked only for its theorem, and
// the other proof is kept as it was.
func TestProveAsksOnlyForTheTheoremWhoseStatementChanged(t *testing.T) {
	t.Parallel()
	f := readSumTo(t)
	now, err := Read(strings.Replace(f.Source, "sumTo n <= n * 1000000 := by sorry", "sumTo n <= n * 2000000 := by sorry", 1))
	if err != nil {
		t.Fatal(err)
	}
	kept, changed := keptOf(t, now)
	if !slices.Equal(changed, []string{"sumTo_ensures_1"}) {
		t.Fatalf("changed %v", changed)
	}
	var prompts []string
	ai := func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "### proof sumTo_ensures_1\nhave h := sumTo_mul_two n\nomega\n", nil
	}
	// The first check is of the kept proofs, with sorry where none is kept.
	var checked []string
	lean := func(_ context.Context, src, _ string) (Run, error) {
		checked = append(checked, src)
		return Run{Axioms: cleanAxioms}, nil
	}
	var log strings.Builder
	out, err := Prove(context.Background(), now, ai, lean, Options{Tries: 3, Kept: &kept, Log: &log})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Proved || out.Tries != 1 || len(prompts) != 1 || !slices.Equal(out.Kept, []string{"sumTo_ensures_2"}) {
		t.Fatalf("proved %v after %d tries, kept %v:\n%s", out.Proved, out.Tries, out.Kept, log.String())
	}
	if !strings.Contains(prompts[0], "- sumTo_ensures_1\n") || strings.Contains(prompts[0], "- sumTo_ensures_2\n") ||
		!strings.Contains(prompts[0], "The proofs of sumTo_ensures_2, and the lemmas") ||
		!strings.Contains(prompts[0], "sumTo n <= n * 2000000 := by sorry") {
		t.Errorf("the prompt:\n%s", prompts[0])
	}
	if len(checked) != 2 || !strings.Contains(checked[0], "2000000 := by sorry") {
		t.Errorf("%d checks; the first:\n%s", len(checked), checked[0])
	}
	if !strings.Contains(out.Source, "  have h := sumTo_mul_two n\n  omega\n") ||
		!strings.Contains(out.Source, "  simp [sumTo_mul_two]\n") || !strings.Contains(out.Source, "theorem sumTo_succ") {
		t.Errorf("the source:\n%s", out.Source)
	}
	if !strings.Contains(log.String(), "kept: Lean took the proofs from before of sumTo_ensures_2") ||
		!strings.Contains(log.String(), "asking the AI for the proofs of sumTo_ensures_1") {
		t.Errorf("log:\n%s", log.String())
	}
}

// A kept proof Lean refuses, as a definition it reads changed, is asked for
// again; a problem in the lemmas cannot be put on one theorem, so every
// theorem is.
func TestProveAsksAgainForAKeptProofLeanRefuses(t *testing.T) {
	t.Parallel()
	f := readSumTo(t)
	kept, _ := keptOf(t, f)
	for _, c := range []struct {
		at   string
		ask  []string
		kept []string
	}{
		{"  have h2 ", []string{"sumTo_ensures_1"}, []string{"sumTo_ensures_2"}},
		{"    grind", f.Theorems, nil},
	} {
		var prompts []string
		ai := func(_ context.Context, prompt string) (string, error) {
			prompts = append(prompts, prompt)
			reply := "### proof sumTo_ensures_1\nomega\n"
			if strings.Contains(prompt, "- sumTo_ensures_2\n") {
				reply += "### proof sumTo_ensures_2\nomega\n"
			}
			return reply, nil
		}
		checks := 0
		lean := func(_ context.Context, src, _ string) (Run, error) {
			checks++
			if checks > 1 {
				return Run{Axioms: cleanAxioms}, nil
			}
			return Run{Output: fmt.Sprintf("P.lean:%d:2: error: no\n", lineOf(t, src, c.at)), Axioms: cleanAxioms, Status: 1}, nil
		}
		k := kept
		out, err := Prove(context.Background(), f, ai, lean, Options{Tries: 2, Kept: &k})
		if err != nil {
			t.Fatal(err)
		}
		if !out.Proved || len(prompts) != 1 {
			t.Fatalf("%s: proved %v after %d prompts", c.at, out.Proved, len(prompts))
		}
		for _, th := range f.Theorems {
			if asked := strings.Contains(prompts[0], "- "+th+"\n"); asked != slices.Contains(c.ask, th) {
				t.Errorf("%s: %s asked %v:\n%s", c.at, th, asked, prompts[0])
			}
		}
		if !slices.Equal(out.Kept, c.kept) {
			t.Errorf("%s: kept %v", c.at, out.Kept)
		}
	}
}

// bothChanged is the sumTo file with the statements of both theorems changed
// and sumTo as it was, and the proofs of its proof file sorted by it: the
// lemmas and the termination proof of sumTo, and no proof of a theorem.
func bothChanged(t *testing.T) (now *File, kept Proofs) {
	t.Helper()
	f := readSumTo(t)
	src := strings.Replace(f.Source, "sumTo n <= n * 1000000 := by sorry", "sumTo n <= n * 2000000 := by sorry", 1)
	src = strings.Replace(src, "sumTo n * 2 == n * (n + 1) := by sorry", "sumTo n * 2 = n * (n + 1) := by sorry", 1)
	now, err := Read(src)
	if err != nil {
		t.Fatal(err)
	}
	kept, changed := keptOf(t, now)
	if !slices.Equal(changed, now.Theorems) || len(kept.Theorems) != 0 {
		t.Fatalf("changed %v, kept %+v", changed, kept)
	}
	return now, kept
}

// bothChangedReply proves the theorems of bothChanged with the lemma of the
// proof file, and has no termination proof: the one kept is what sumTo needs.
const bothChangedReply = `### proof sumTo_ensures_1
have h := sumTo_mul_two n
have h2 : n * (n + 1) ≤ n * 2000000 := Nat.mul_le_mul_left n (by omega)
omega

### proof sumTo_ensures_2
exact sumTo_mul_two n
`

// With no proof of a theorem left to keep, the lemmas and the termination
// proof of a definition that did not change are still checked by Lean, and
// kept when it takes them: the AI is shown them, and asked only for the
// proofs of the theorems.
func TestProveKeepsTheLemmasAndTerminationProofWhenNoTheoremProofIsKept(t *testing.T) {
	t.Parallel()
	now, kept := bothChanged(t)
	var prompts []string
	ai := func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return bothChangedReply, nil
	}
	var checked []string
	lean := func(_ context.Context, src, _ string) (Run, error) {
		checked = append(checked, src)
		return Run{Axioms: cleanAxioms}, nil
	}
	var log strings.Builder
	out, err := Prove(context.Background(), now, ai, lean, Options{Tries: 3, Kept: &kept, Log: &log})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Proved || out.Tries != 1 || len(out.Kept) != 0 {
		t.Fatalf("proved %v after %d tries, kept %v:\n%s", out.Proved, out.Tries, out.Kept, log.String())
	}
	// The first check is of the lemmas and the termination proof kept, with
	// a sorry for each theorem.
	if len(checked) != 2 || !strings.Contains(checked[0], "-- whisker: termination sumTo\n") ||
		!strings.Contains(checked[0], "theorem sumTo_mul_two") || !strings.Contains(checked[0], "2000000 := by sorry") {
		t.Fatalf("%d checks:\n%s", len(checked), strings.Join(checked, "\n----\n"))
	}
	if !strings.Contains(prompts[0], "-- whisker: termination sumTo\n") || !strings.Contains(prompts[0], "theorem sumTo_mul_two") ||
		!strings.Contains(prompts[0], "The lemmas and termination proofs between") {
		t.Errorf("the prompt:\n%s", prompts[0])
	}
	if !strings.Contains(out.Source, "-- whisker: termination sumTo\ndecreasing_by\n") || !strings.Contains(out.Source, "theorem sumTo_mul_two") ||
		!strings.Contains(out.Source, "  exact sumTo_mul_two n\n") {
		t.Errorf("the source:\n%s", out.Source)
	}
	if !strings.Contains(log.String(), "kept: Lean took the lemmas and the termination proof of sumTo from before") {
		t.Errorf("log:\n%s", log.String())
	}
}

// A termination proof kept from before that Lean refuses, with no proof of a
// theorem kept, is named and not kept: the AI is asked for it again.
func TestProveDropsARefusedTerminationProofWhenNoTheoremProofIsKept(t *testing.T) {
	t.Parallel()
	now, kept := bothChanged(t)
	lemmas := sumToReply[strings.Index(sumToReply, "### lemmas"):strings.Index(sumToReply, "### proof")]
	var prompts []string
	ai := func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "### termination sumTo\ndecreasing_by\n  omega\n\n" + lemmas + bothChangedReply, nil
	}
	checks := 0
	lean := func(_ context.Context, src, _ string) (Run, error) {
		checks++
		if checks > 1 {
			return Run{Axioms: cleanAxioms}, nil
		}
		return Run{Output: fmt.Sprintf("P.lean:%d:2: error: failed to prove termination\n", lineOf(t, src, "  simp_all")), Axioms: cleanAxioms, Status: 1}, nil
	}
	var log strings.Builder
	out, err := Prove(context.Background(), now, ai, lean, Options{Tries: 2, Kept: &kept, Log: &log})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Proved || len(prompts) != 1 {
		t.Fatalf("proved %v after %d prompts:\n%s", out.Proved, len(prompts), log.String())
	}
	if strings.Contains(prompts[0], "-- whisker: termination sumTo\n") || strings.Contains(prompts[0], "The lemmas and termination proofs between") {
		t.Errorf("the refused termination proof is in the prompt:\n%s", prompts[0])
	}
	if !strings.Contains(log.String(), "not kept: no proof from before, since Lean found a problem in the termination proof of sumTo") {
		t.Errorf("log:\n%s", log.String())
	}
	if !strings.Contains(out.Source, "-- whisker: termination sumTo\ndecreasing_by\n  omega\n") {
		t.Errorf("the source:\n%s", out.Source)
	}
}

// Lean itself takes the termination proof and the lemmas kept, with no proof
// of a theorem kept, and then the proofs the AI wrote with them.
func TestRealLeanKeepsTheTerminationProofWhenNoTheoremProofIsKept(t *testing.T) {
	t.Parallel()
	lean := realLean(t)
	now, kept := bothChanged(t)
	asked := 0
	ai := func(context.Context, string) (string, error) {
		asked++
		return bothChangedReply, nil
	}
	var log strings.Builder
	out, err := Prove(context.Background(), now, ai, lean, Options{Tries: 1, Kept: &kept, Log: &log})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Proved || asked != 1 || !strings.Contains(out.Source, "-- whisker: termination sumTo\n") {
		t.Errorf("proved %v, asked %d times, last %v:\n%s\n%s", out.Proved, asked, out.Last, log.String(), out.Source)
	}
}

// oneChanged is the sumTo file with the statement of sumTo_ensures_1 changed,
// and the proofs of its proof file sorted by it: those of sumTo_ensures_2 and
// sumTo, and the lemmas.
func oneChanged(t *testing.T) (now *File, kept Proofs) {
	t.Helper()
	f := readSumTo(t)
	now, err := Read(strings.Replace(f.Source, "sumTo n <= n * 1000000 := by sorry", "sumTo n <= n * 2000000 := by sorry", 1))
	if err != nil {
		t.Fatal(err)
	}
	kept, _ = keptOf(t, now)
	return now, kept
}

// axiomsWithSorry is what Lean says of the axioms of the sumTo file when
// sumTo_ensures_1 has a sorry and sumTo_ensures_2 uses it.
const axiomsWithSorry = `'Whisker.sumTo' does not depend on any axioms
'Whisker.sumTo_ensures_1' depends on axioms: [sorryAx]
'Whisker.sumTo_ensures_2' depends on axioms: [propext, sorryAx]
`

// A kept proof whose only problem is the sorry of a theorem it uses, one
// that is asked for, is kept; once that theorem is proved, a problem Lean
// finds in the kept proof has it asked for from the next try on.
func TestProveKeepsAProofThatInheritsTheSorryOfATheoremAskedFor(t *testing.T) {
	t.Parallel()
	now, kept := oneChanged(t)
	var prompts []string
	ai := func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		reply := "### proof sumTo_ensures_1\nomega\n"
		if strings.Contains(prompt, "- sumTo_ensures_2\n") {
			reply += "### proof sumTo_ensures_2\nexact sumTo_mul_two n\n"
		}
		return reply, nil
	}
	for _, c := range []struct {
		name string
		// second is what Lean says of the file with the first answer.
		second  func(src string) Run
		prompts int
		kept    []string
	}{
		{"kept", func(string) Run { return Run{Axioms: cleanAxioms} }, 1, []string{"sumTo_ensures_2"}},
		{"refused after", func(src string) Run {
			return Run{Output: fmt.Sprintf("P.lean:%d:2: error: simp made no progress\n", lineOf(t, src, "  simp [sumTo_mul_two]")), Axioms: cleanAxioms, Status: 1}
		}, 2, nil},
	} {
		prompts = nil
		checks := 0
		lean := func(_ context.Context, src, _ string) (Run, error) {
			checks++
			switch checks {
			case 1:
				return Run{Output: fmt.Sprintf("P.lean:%d:8: warning: declaration uses `sorry`\n", lineOf(t, src, "theorem sumTo_ensures_1 ")), Axioms: axiomsWithSorry}, nil
			case 2:
				return c.second(src), nil
			}
			return Run{Axioms: cleanAxioms}, nil
		}
		k := Proofs{Lemmas: kept.Lemmas, Termination: maps.Clone(kept.Termination), Theorems: maps.Clone(kept.Theorems)}
		var log strings.Builder
		out, err := Prove(context.Background(), now, ai, lean, Options{Tries: 3, Kept: &k, Log: &log})
		if err != nil {
			t.Fatal(err)
		}
		if !out.Proved || len(prompts) != c.prompts || !slices.Equal(out.Kept, c.kept) {
			t.Fatalf("%s: proved %v after %d prompts, kept %v:\n%s", c.name, out.Proved, len(prompts), out.Kept, log.String())
		}
		if strings.Contains(prompts[0], "- sumTo_ensures_2\n") {
			t.Errorf("%s: the first prompt asks for sumTo_ensures_2:\n%s", c.name, prompts[0])
		}
		if c.prompts > 1 && (!strings.Contains(prompts[1], "- sumTo_ensures_2\n") || !strings.Contains(out.Source, "  exact sumTo_mul_two n\n")) {
			t.Errorf("%s: the second prompt:\n%s\nthe source:\n%s", c.name, prompts[1], out.Source)
		}
	}
}

// Lean itself says a theorem rests on sorryAx when a theorem it uses has a
// sorry: the kept proof of f_ensures_2, which uses f_ensures_1, is kept while
// the AI is asked for f_ensures_1.
func TestRealLeanKeepsAProofThatUsesATheoremAskedFor(t *testing.T) {
	t.Parallel()
	lean := realLean(t)
	f, err := Read("namespace Whisker\n\ndef f (n : Nat) : Nat := n + 0\n\n" +
		"theorem f_ensures_1 (n : Nat) : f n = n := by sorry\n\n" +
		"theorem f_ensures_2 (n : Nat) : f n + 0 = n := by sorry\n\nend Whisker\n")
	if err != nil {
		t.Fatal(err)
	}
	kept := Proofs{Theorems: map[string]string{"f_ensures_2": "simp [f_ensures_1]"}}
	var prompts []string
	ai := func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "### proof f_ensures_1\nsimp [f]\n", nil
	}
	var log strings.Builder
	out, err := Prove(context.Background(), f, ai, lean, Options{Tries: 1, Kept: &kept, Log: &log})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Proved || len(prompts) != 1 || strings.Contains(prompts[0], "- f_ensures_2\n") || !slices.Equal(out.Kept, []string{"f_ensures_2"}) {
		t.Errorf("proved %v after %d prompts, kept %v, last %v:\n%s", out.Proved, len(prompts), out.Kept, out.Last, log.String())
	}
}

// A section of the answer for a proof or a termination proof kept from
// before, which Lean took, is not used: the kept one stays, and a wrong one
// of the answer's does not fail the try.
func TestProveDoesNotLetTheAnswerReplaceAKeptProof(t *testing.T) {
	t.Parallel()
	now, kept := oneChanged(t)
	ai := func(context.Context, string) (string, error) {
		return "### termination sumTo\ndecreasing_by\n  bogus\n\n### proof sumTo_ensures_2\nbogus\n\n### proof sumTo_ensures_1\nomega\n", nil
	}
	lean := func(_ context.Context, src, _ string) (Run, error) {
		if strings.Contains(src, "bogus") {
			return Run{Output: fmt.Sprintf("P.lean:%d:2: error: unknown tactic\n", lineOf(t, src, "  bogus")), Axioms: cleanAxioms, Status: 1}, nil
		}
		return Run{Axioms: cleanAxioms}, nil
	}
	var log strings.Builder
	out, err := Prove(context.Background(), now, ai, lean, Options{Tries: 1, Kept: &kept, Log: &log})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Proved || !slices.Equal(out.Kept, []string{"sumTo_ensures_2"}) {
		t.Fatalf("proved %v, kept %v, last %v:\n%s", out.Proved, out.Kept, out.Last, log.String())
	}
	if strings.Contains(out.Source, "bogus") || !strings.Contains(out.Source, "  simp [sumTo_mul_two]\n") || !strings.Contains(out.Source, "  simp_all\n") {
		t.Errorf("the source:\n%s", out.Source)
	}
	for _, want := range []string{"the proof of sumTo_ensures_2 in the answer is not used", "the termination proof of sumTo in the answer is not used"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("no %q in the log:\n%s", want, log.String())
		}
	}
}

// A requirement ID is written above its theorem in a comment that no marker
// is read from, though the ID holds the text of one (an ID that starts with it
// is refused by the checker); a marker out of place is still one.
func TestARequirementIDIsNeverReadAsAMarker(t *testing.T) {
	t.Parallel()
	f := exportWhisker(t, "fn f(x Int) Int\n  ensures \"-- whisker: end\": result >= x\n  ensures \"see whisker: proof f_ensures_2\": result <= x\n{\n  x\n}\n")
	written := f.Assemble(Proofs{Theorems: map[string]string{f.Theorems[0]: "omega", f.Theorems[1]: "omega"}})
	m, err := ReadMarked(written)
	if err != nil {
		t.Fatalf("%v:\n%s", err, written)
	}
	kept, changed, missing, gone := f.Reuse(m)
	if len(kept.Theorems) != 2 || len(changed)+len(missing)+len(gone) != 0 {
		t.Errorf("kept %v, changed %v, missing %v, gone %v", kept.Theorems, changed, missing, gone)
	}
	if _, err := ReadMarked(written + "\n-- whisker: end\n"); err == nil {
		t.Error("an end marker with no part to end was taken")
	}
}
