package leanprove

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// A theorem refused is not asked for: the prompt names it to leave as it is,
// a proof of it in the answer is not taken, and the tries end once Lean took
// a proof of each other. The source has a sorry for it under a line that says
// it is incomplete.
func TestProveDoesNotAskForATheoremRefused(t *testing.T) {
	t.Parallel()
	f := readSumTo(t)
	var prompts []string
	ai := func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return sumToReply, nil
	}
	var log strings.Builder
	out, err := Prove(context.Background(), f, ai, leanRefusing("bad_tactic"), Options{Tries: 3, Log: &log, Refused: []string{"sumTo_ensures_1"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Proved || out.Tries != 1 || len(prompts) != 1 || len(out.Theorems) != 2 {
		t.Fatalf("proved %v after %d tries, %d prompts, %+v:\n%s", out.Proved, out.Tries, len(prompts), out.Theorems, log.String())
	}
	refused, proved := out.Theorems[0], out.Theorems[1]
	if !refused.Refused || refused.Proved || len(refused.Said) != 0 {
		t.Errorf("sumTo_ensures_1 ended %+v", refused)
	}
	if proved.Refused || !proved.Proved {
		t.Errorf("sumTo_ensures_2 ended %+v", proved)
	}
	if !strings.Contains(prompts[0], "- sumTo_ensures_2\n") || strings.Contains(prompts[0], "- sumTo_ensures_1\n") ||
		!strings.Contains(prompts[0], "Leave the proofs of sumTo_ensures_1 as they are, sorry: a counterexample shows\neach false.") {
		t.Errorf("the prompt:\n%s", prompts[0])
	}
	if !strings.HasPrefix(out.Source, Incomplete([]string{"sumTo_ensures_1"})+"\n") ||
		!strings.Contains(out.Source, "sumTo n <= n * 1000000 := by sorry\n") ||
		!strings.Contains(out.Source, "  -- whisker: proof sumTo_ensures_2 sha256:") {
		t.Errorf("the source:\n%s", out.Source)
	}
	if !strings.Contains(log.String(), "try 1 of 3: asking the AI for the proofs of sumTo_ensures_2\n") {
		t.Errorf("log:\n%s", log.String())
	}
}

// With every theorem refused, the AI is not asked and nothing is written.
func TestProveAsksNothingWhenEveryTheoremIsRefused(t *testing.T) {
	t.Parallel()
	f := readSumTo(t)
	ai := func(context.Context, string) (string, error) {
		t.Error("the AI was asked")
		return "", nil
	}
	out, err := Prove(context.Background(), f, ai, leanRefusing("bad_tactic"), Options{Tries: 3, Refused: f.Theorems})
	if err != nil {
		t.Fatal(err)
	}
	if out.Proved || out.Tries != 0 || out.Source != "" || !out.Theorems[0].Refused || !out.Theorems[1].Refused {
		t.Errorf("%+v", out)
	}
}

// A proof from before of a theorem refused is not kept: the other's is, and
// the AI is not asked.
func TestProveDoesNotKeepAProofOfATheoremRefused(t *testing.T) {
	t.Parallel()
	f := readSumTo(t)
	whole, err := Prove(context.Background(), f, func(context.Context, string) (string, error) { return sumToReply, nil },
		leanRefusing("bad_tactic"), Options{Tries: 1})
	if err != nil || !whole.Proved {
		t.Fatalf("%v: %+v", err, whole)
	}
	m, err := ReadMarked(whole.Source)
	if err != nil {
		t.Fatal(err)
	}
	kept, _, _, _ := f.Reuse(m)
	ai := func(context.Context, string) (string, error) {
		t.Error("the AI was asked")
		return "", nil
	}
	out, err := Prove(context.Background(), f, ai, leanRefusing("bad_tactic"), Options{Tries: 3, Kept: &kept, Refused: []string{"sumTo_ensures_1"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Proved || out.Tries != 0 || !out.Theorems[0].Refused || out.Theorems[0].Proved || !out.Theorems[1].Kept {
		t.Errorf("%+v", out.Theorems)
	}
	if !strings.Contains(out.Source, "sumTo n <= n * 1000000 := by sorry\n") {
		t.Errorf("the source:\n%s", out.Source)
	}
}

// A kept proof that rests on the sorry of a theorem refused is not kept, as a
// proof that rests on a theorem a counterexample shows false is not taken:
// with a theorem refused, the sorry a kept proof rests on may be that one's.
func TestProveDoesNotKeepAProofThatRestsOnATheoremRefused(t *testing.T) {
	t.Parallel()
	now, kept := oneChanged(t)
	var prompts []string
	ai := func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "### proof sumTo_ensures_2\nexact sumTo_mul_two n\n", nil
	}
	lean := func(_ context.Context, src, _ string) (Run, error) {
		said := fmt.Sprintf("P.lean:%d:8: warning: declaration uses `sorry`\n", lineOf(t, src, "theorem sumTo_ensures_1 "))
		if strings.Contains(src, "  simp [sumTo_mul_two]\n") {
			return Run{Output: said, Axioms: axiomsWithSorry}, nil
		}
		return Run{Output: said, Axioms: "'Whisker.sumTo' does not depend on any axioms\n'Whisker.sumTo_ensures_1' depends on axioms: [sorryAx]\n'Whisker.sumTo_ensures_2' depends on axioms: [propext]\n"}, nil
	}
	var log strings.Builder
	out, err := Prove(context.Background(), now, ai, lean, Options{Tries: 3, Kept: &kept, Log: &log, Refused: []string{"sumTo_ensures_1"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Proved || out.Tries != 1 || len(prompts) != 1 || len(out.Kept) != 0 ||
		!out.Theorems[0].Refused || !out.Theorems[1].Proved || out.Theorems[1].Kept {
		t.Fatalf("proved %v after %d tries, kept %v, %+v:\n%s", out.Proved, out.Tries, out.Kept, out.Theorems, log.String())
	}
	if !strings.Contains(prompts[0], "- sumTo_ensures_2\n") || !strings.Contains(out.Source, "  exact sumTo_mul_two n\n") {
		t.Errorf("the prompt:\n%s\nthe source:\n%s", prompts[0], out.Source)
	}
	if !strings.Contains(log.String(), "not kept: Lean did not take the proof of sumTo_ensures_2: ") {
		t.Errorf("log:\n%s", log.String())
	}
}
