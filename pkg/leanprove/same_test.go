package leanprove

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Lean is given each statement a second time, ahead of the proofs: what it
// finds in one is said of the theorem, not of the one that comes first, at
// the place it has in the file, once, and in the same words in every run.
func TestAProblemInAStatementIsOfItsTheorem(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	f, err := Read(`namespace Whisker

def up (n : Nat) : Nat :=
  n + 1

theorem up_ensures_1 (n : Nat) : up n = n + 1 := by sorry

protected theorem up_ensures_2 (n : Nat) : match n with
| 0 => True
| _ => up "one" = n := by sorry

theorem up_ensures_3 («é日» : Nat) : up "two" = «é日» := by sorry  -- a note

theorem up_ensures_5
/-
theorem up_ensures_3 : True := by sorry
-/
  (n : Nat) : up "three" = n := by sorry

theorem up_ensures_4 (n : Nat) : up n := by sorry

end Whisker
`)
	if err != nil {
		t.Fatal(err)
	}
	src := f.Assemble(Proofs{Theorems: map[string]string{"up_ensures_1": upProof}})
	var before []string
	for range 2 {
		v, err := f.Check(t.Context(), src, RunLean(bin, t.TempDir(), lib.Path))
		if err != nil {
			t.Fatal(err)
		}
		if before != nil && !slices.Equal(v.Problems, before) {
			t.Errorf("two runs differ:\n%q\n%q", before, v.Problems)
		}
		before = v.Problems
		for _, word := range []string{`"one"`, `"two"`, `"three"`} {
			if n := strings.Count(v.Output, word+"\nhas type"); n != 1 {
				t.Errorf("%s is told %d times:\n%s", word, n, v.Output)
			}
		}
	}
	lines := strings.Split(src, "\n")
	found := map[string]int{}
	for _, b := range f.Blame(src, before) {
		if !strings.Contains(b.Problem, "error: Application type mismatch") {
			continue
		}
		found[b.Theorem]++
		m := messageAt.FindStringSubmatch(b.Problem)
		if m == nil {
			t.Errorf("no place in %q", b.Problem)
			continue
		}
		if at := atoi(t, m[2]); !strings.HasPrefix(string([]rune(lines[at-1])[atoi(t, m[3]):]), `"`) {
			t.Errorf("%q is not at the string of %q", b.Problem, lines[at-1])
		}
	}
	if len(found) != 3 || found["up_ensures_2"] != 1 || found["up_ensures_3"] != 1 || found["up_ensures_5"] != 1 {
		t.Errorf("found %v in %q", found, before)
	}
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
