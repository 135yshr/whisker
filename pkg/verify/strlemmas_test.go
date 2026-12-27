package verify

import (
	"math/rand/v2"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// lemmaStrings are strings to check the lemmas of strlemmas.go on: random
// bytes drawn from pieces that make spaces of one byte and of several, letters
// whose case changes their length, and bytes that are not UTF-8, among them
// the start of a sequence cut short.
func lemmaStrings(n int) []string {
	pieces := []string{
		" ", "\t", "\n", "\u0085", " ", " ", "　", "a", "B", "z", "é", "É", "İ", "ı",
		"ſ", "K", "ß", "ẞ", "Σ", "ǅ", "@", ",", ", ", "", "\xff", "\x80", "\xc3", "\xe2\x80",
		"\xe6\x97", "\xf0\x9f\x98", "\xed\xa0\x80", "\xef\xbf\xbd", "1", "٣",
	}
	r := rand.New(rand.NewPCG(1, 119))
	out := []string{""}
	for _, p := range pieces {
		out = append(out, p, p+p, " "+p+" ")
	}
	for range n {
		var b strings.Builder
		for range r.IntN(8) {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		out = append(out, b.String())
	}
	return out
}

// lemmaPreds are functions of runes a string is trimmed by in the lemmas of
// trimming, which hold of any: one that holds of U+FFFD, which a byte that is
// not UTF-8 is read as, among them.
var lemmaPreds = map[string]func(rune) bool{
	"IsSpace":  unicode.IsSpace,
	"IsLetter": unicode.IsLetter,
	"IsDigit":  unicode.IsDigit,
	"error":    func(r rune) bool { return r == utf8.RuneError || r == ' ' },
	"all":      func(rune) bool { return true },
	"lowerA":   func(r rune) bool { return r == 'a' },
}

// The lemmas verify tells the solver of the functions of strings hold of Go's
// functions (see strlemmas.go): on strings of every kind, and, where a lemma
// rests on what a case mapping does to each rune, on every rune.
func TestTheStringLemmasHold(t *testing.T) {
	t.Parallel()
	ss := lemmaStrings(20000)
	for name, f := range lemmaPreds {
		for _, s := range ss {
			trimmed := strings.TrimFunc(s, f)
			if len(trimmed) > len(s) {
				t.Errorf("TrimFunc(%s) of %q is %q, which is longer", name, s, trimmed)
			}
			if again := strings.TrimFunc(trimmed, f); again != trimmed {
				t.Errorf("TrimFunc(%s) twice of %q is %q, once %q", name, s, again, trimmed)
			}
			first, _ := utf8.DecodeRuneInString(s)
			last, _ := utf8.DecodeLastRuneInString(s)
			if want := s == "" || !f(first) && !f(last); (trimmed == s) != want {
				t.Errorf("TrimFunc(%s) of %q is %q: the ends of it say %v", name, s, trimmed, want)
			}
		}
	}
	maps := map[string]func(rune) rune{"u_ToLower": unicode.ToLower, "u_ToUpper": unicode.ToUpper, "u_ToTitle": unicode.ToTitle}
	if len(maps) != len(caseMaps) {
		t.Fatalf("the lemmas are said of %d case mappings, checked of %d", len(caseMaps), len(maps))
	}
	for name, g := range maps {
		if !caseMaps[name] {
			t.Fatalf("%s is not one of caseMaps", name)
		}
		// Each rune, and some that are not code points.
		for r := rune(-2); r <= unicode.MaxRune+2; r++ {
			if g(g(r)) != g(r) {
				t.Fatalf("%s(%s(%U)) is %U, not %U", name, name, r, g(g(r)), g(r))
			}
			if unicode.IsSpace(g(r)) != unicode.IsSpace(r) {
				t.Fatalf("%s(%U) is %U: one is a space and the other is not", name, r, g(r))
			}
		}
		if g(utf8.RuneError) != utf8.RuneError || unicode.IsSpace(utf8.RuneError) {
			t.Fatalf("%s does not keep U+FFFD, or it is a space", name)
		}
		for _, s := range ss {
			m := strings.Map(g, s)
			if again := strings.Map(g, m); again != m {
				t.Errorf("Map(%s) twice of %q is %q, once %q", name, s, again, m)
			}
			if a, b := strings.TrimSpace(m), strings.Map(g, strings.TrimSpace(s)); a != b {
				t.Errorf("of %q, TrimSpace(Map(%s)) is %q, Map(%s, TrimSpace) %q", s, name, a, name, b)
			}
		}
	}
	for _, s := range ss[:2000] {
		for _, sep := range ss[:200] {
			if got := strings.Join(strings.Split(s, sep), sep); got != s {
				t.Errorf("Join(Split(%q, %q)) is %q", s, sep, got)
			}
		}
	}
}
