package verify

import (
	"slices"
	"strings"
	"testing"
)

func TestTheCandidatesAreShortStringsAndTheScriptsOwn(t *testing.T) {
	t.Parallel()
	got := candidateStrings("(define-fun-rec f ((i Int)) Int (ite (> i 99) 99 (f (+ i 1))))\n(assert (= (str.indexof s \"@\" 0) 1))\n(assert (= x \"a\"\"b\"))\n(assert (= z \"\"))\n(define-fun w () (_ BitVec 64) (_ bv3 64))\n", "(and (= y \"far too long a string\") (> (str.len s) (_ bv20 64)))", nil)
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
	for _, junk := range []string{strings.Repeat("a", 64), ") (= y "} {
		if slices.Contains(got, junk) {
			t.Errorf("%q is tried, which the script does not name: %q", junk, got)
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

func TestTheLiteralsOfAScriptAreRead(t *testing.T) {
	t.Parallel()
	got := stringLiterals(`(= x "") (= y "a""b") (= z "c")`)
	want := []string{"", `a"b`, "c"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
