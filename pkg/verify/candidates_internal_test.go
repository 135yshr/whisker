package verify

import (
	"slices"
	"strings"
	"testing"
)

func TestTheCandidatesAreShortStringsAndTheScriptsOwn(t *testing.T) {
	got := candidateStrings("(define-fun-rec f ((i Int)) Int (ite (> i 99) 99 (f (+ i 1))))\n(assert (= (str.indexof s \"@\" 0) 1))\n(assert (= x \"a\"\"b\"))\n", "(and (= y \"far too long a string\") (> (str.len s) (_ bv20 64)))")
	for _, want := range []string{"", "a", " ", "a ", "@", "a@b", "A@B", `a"b`} {
		if !slices.Contains(got, want) {
			t.Errorf("%q is not tried, in %q", want, got)
		}
	}
	for _, want := range []string{strings.Repeat("a", 20), strings.Repeat("a", 21)} {
		if !slices.Contains(got, want) {
			t.Errorf("a string of %d letters is not tried, in %q", len(want), got)
		}
	}
	if slices.Contains(got, strings.Repeat("a", 99)) {
		t.Errorf("a number of a definition gives a length: %q", got)
	}
	if slices.Contains(got, "far too long a string") {
		t.Errorf("a long string is tried: %q", got)
	}
	if len(got) > maxCandidates {
		t.Errorf("%d inputs are tried, more than %d", len(got), maxCandidates)
	}
	seen := map[string]bool{}
	for _, c := range got {
		if seen[c] {
			t.Errorf("%q is tried twice", c)
		}
		seen[c] = true
	}
}
