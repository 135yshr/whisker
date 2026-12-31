package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
	"github.com/135yshr/whisker/internal/short"
)

// nestedGo counts words with two loops of only a condition, one in the other,
// over a string's runes.
const nestedGo = `// Package words counts the words of a string.
package words

import "unicode/utf8"

// Count counts the runs of runes of s with no space in them.
func Count(s string) int {
	n := 0
	for len(s) > 0 {
		if s[0] == ' ' {
			s = s[1:]
			continue
		}
		n++
		for len(s) > 0 && s[0] != ' ' {
			_, w := utf8.DecodeRuneInString(s)
			s = s[w:]
		}
	}
	return n
}
`

// nestedWhisker states what Count gives, and nestedWrong one thing more that it
// does not: there is no word in "", whose length is 0 too.
const (
	nestedWhisker = `import go "example.com/app/words"

fn count(s String) Int
  ensures result >= 0
  ensures result <= len(s)
{
  words.count(s)
}
`
	nestedWrong = nestedWhisker + `
fn wrong(s String) Int
  ensures result < len(s)
{
  words.count(s)
}
`
)

// nestedAnswer proves the contracts of nestedWhisker as the guide says: a theorem
// of each loop, calling itself, in the lemmas section.
const nestedAnswer = `### lemmas
theorem count_loop2 (s : Bytes) (hs : s.length < 2^63) :
    Run.Ends (words.Count.loop2 s)
      (fun r => r.length ≤ s.length ∧ (0 < s.length → s[0]! ≠ 32 → r.length < s.length)) := by
  unfold words.Count.loop2
  by_cases hp : 0 < s.length
  · have gt : Int64.ofNat s.length > 0 := by simpa [Int64.lt_iff_toInt_lt, i64_len _ hs] using hp
    simp only [ite_eq_left gt, bind_assoc, pure_bind]
    refine Run.Ends.check (by rw [decide_eq_false_iff_not]; omega) ?_
    split
    · have hw := utf8.DecodeRuneInString_width s
      generalize utf8.DecodeRuneInString s = p at hw ⊢
      obtain ⟨c, w⟩ := p
      simp only [] at hw ⊢
      obtain ⟨hw, hle, hpos⟩ := hw
      have h1 := hpos (by intro e; simp [e] at hp)
      refine Run.Ends.check (slice_ok _ _ (by omega) (by omega)) ?_
      have : 1 ≤ w.toInt.toNat := by omega
      have : w.toNatClampNeg = w.toInt.toNat := rfl
      have : (s.drop w.toInt.toNat).length < s.length := by rw [List.length_drop]; omega
      refine Run.Ends.mono (count_loop2 (s.drop w.toInt.toNat) (by omega)) ?_
      intro r hr
      exact ⟨by omega, fun _ _ => by omega⟩
    · rename_i h32
      exact Run.Ends.pure ⟨Nat.le_refl _, fun _ h => absurd h32 (by simpa using h)⟩
  · have gt : ¬ Int64.ofNat s.length > 0 := by
      have : s.length = 0 := by omega
      rw [this]; decide
    simp only [ite_eq_right gt, pure_bind, Bool.false_eq_true, ite_false]
    exact Run.Ends.pure ⟨Nat.le_refl _, fun h => absurd h hp⟩
termination_by s.length

theorem count_loop1 (L : Nat) (hL : L < 2^63) (s : Bytes) (n : Int64) (h0 : 0 ≤ n.toInt)
    (hsum : n.toInt + s.length ≤ L) :
    Run.Ends (words.Count.loop1 s n) (fun r => 0 ≤ r.2.toInt ∧ r.2.toInt ≤ L) := by
  unfold words.Count.loop1
  have hs : s.length < 2^63 := by omega
  split
  · rename_i gt
    have hp : 0 < s.length := by simpa [Int64.lt_iff_toInt_lt, i64_len _ hs] using gt
    refine Run.Ends.check (by rw [decide_eq_false_iff_not]; omega) ?_
    split
    · refine Run.Ends.check (by rw [decide_eq_false_iff_not]; omega) ?_
      have : (s.drop 1).length = s.length - 1 := List.length_drop ..
      exact count_loop1 L hL (s.drop 1) n h0 (by omega)
    · rename_i h32
      have e : (n + 1).toInt = n.toInt + 1 := by
        rw [i64_add] <;> simp only [Int64.reduceToInt] <;> omega
      apply Run.Ends.bind (count_loop2 s hs)
      intro r hr
      have := hr.2 hp (by simpa using h32)
      exact count_loop1 L hL r (n + 1) (by omega) (by omega)
  · exact Run.Ends.pure ⟨h0, by show n.toInt ≤ (L : Int); omega⟩
termination_by s.length

theorem count_ends (s : Bytes) (hs : s.length < 2^63) :
    Run.Ends (count s) (fun r => 0 ≤ r ∧ r ≤ (s.length : Int)) := by
  unfold count words.Count
  simp only [bind_assoc, pure_bind]
  apply Run.Ends.bind (count_loop1 s.length hs s 0 (by decide) (by simp))
  rintro ⟨t, n⟩ h
  exact Run.Ends.pure h

### proof count_ensures_1
exact Run.Ends.mono (count_ends s (by omega)) (fun r h => h.1)

### proof count_ensures_2
exact Run.Ends.mono (count_ends s (by omega)) (fun r h => h.2)
`

// A Go function with a loop in a loop, both of only a condition, is proved
// through the command -ai names, and prove -check takes the proofs; a contract
// it does not meet is not proved.
func TestProveAndCheckALoopInALoopOverAString(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	if runtime.GOOS == "windows" {
		t.Skip("the AI of this test is a shell script")
	}
	if _, err := leantest.LookLean(); err != nil {
		t.Skip(err)
	}
	offlineGo(t)
	setenv(t, "WHISKER_PROP_COUNT", "30")
	path := goApp(t, nestedWhisker)
	dir := filepath.Dir(path)
	writeGuardFile(t, dir, "words/words.go", nestedGo)
	writeGuardFile(t, dir, "wrong/wrong.wsk", nestedWrong)
	writeGuardFile(t, dir, "answer.txt", nestedAnswer)
	// The script keeps the prompt it was given, and answers.
	ai := filepath.Join(dir, "ai.sh")
	if err := os.WriteFile(ai, []byte("#!/bin/sh\ncat > '"+dir+"/prompt.txt'\ncat '"+dir+"/answer.txt'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, int) {
		var errOut bytes.Buffer
		code := runProve(envOf(t), args, io.Discard, &errOut)
		return errOut.String(), code
	}

	proofs := filepath.Join(dir, "Proofs.lean")
	said, code := run(path, "-ai", ai, "-o", proofs, "-tries=1", "-seed=1")
	if code != 0 || !strings.Contains(said, "proved: count_ensures_1\n") || !strings.Contains(said, "proved: count_ensures_2\n") {
		t.Fatalf("prove: code %d:\n%s", code, said)
	}
	prompt, err := os.ReadFile(filepath.Join(dir, "prompt.txt"))
	if err != nil || !strings.Contains(string(prompt), "How to prove a loop.") {
		t.Errorf("no guide in the prompt: %v\n%s", err, prompt)
	}
	said, code = run(path, "-check", proofs, "-seed=1")
	if code != 0 || !strings.Contains(said, "proved by "+proofs+": count_ensures_1, count_ensures_2\n") {
		t.Errorf("-check: code %d:\n%s", code, said)
	}

	wrong := filepath.Join(dir, "wrong", "wrong.wsk")
	wrongProofs := filepath.Join(dir, "wrong", "Proofs.lean")
	said, code = run(wrong, "-ai", ai, "-o", wrongProofs, "-tries=1", "-seed=1")
	if code != 1 || !strings.Contains(said, "refused: wrong_ensures_1 (counterexample)\n") || strings.Contains(said, "proved: wrong_ensures_1") {
		t.Errorf("prove of a wrong contract: code %d:\n%s", code, said)
	}
	said, code = run(wrong, "-check", wrongProofs, "-seed=1")
	if code != 1 || !strings.Contains(said, "wrong_ensures_1") {
		t.Errorf("-check of a wrong contract: code %d:\n%s", code, said)
	}
}
