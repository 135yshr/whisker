package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// refusedLibGo calls what verify does not model of strings and unicode.
const refusedLibGo = `package lib

import (
	"strings"
	"unicode"
)

// Dashes replaces each space with a dash, by a Replacer.
func Dashes(s string) string {
	return strings.NewReplacer(" ", "-").Replace(s)
}

// FirstLine is the first line of s, by the iterator of its lines.
func FirstLine(s string) string {
	for l := range strings.Lines(s) {
		return l
	}
	return ""
}

// Turkish is the upper case of r in Turkish.
func Turkish(r rune) rune {
	return unicode.TurkishCase.ToUpper(r)
}
`

// verify proves nothing that reads strings.NewReplacer, strings.Lines or a
// unicode.SpecialCase, which are not modeled, and says which (#119): the
// contracts are tried, since the Go has no side effects.
func TestStrictProvesNothingOfWhatIsNotModeledOfStrings(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn dashes(s String) String\n  ensures len(result) == len(s)\n{\n  lib.dashes(s)\n}\n\n"+
		"fn firstLine(s String) String\n  ensures len(result) <= len(s)\n{\n  lib.firstLine(s)\n}\n\n"+
		"fn turkish(r Rune) Rune\n  ensures result == result\n{\n  lib.turkish(r)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", refusedLibGo)
	out, errs, code := verifyIn(t, "-strict", path)
	if code != 0 || strings.Contains("\n"+out, "\nproved: ") || strings.Count(out, "not proved: ") != 3 {
		t.Errorf("verify -strict proved it:\n%s%s", out, errs)
	}
	for _, want := range []string{
		"a call of strings.Replacer.Replace is not read: a Replacer is not modeled",
		"a call of strings.Lines is not read: a function that gives an iterator is not modeled",
		"a call of unicode.SpecialCase.ToUpper is not read: a SpecialCase is not modeled",
	} {
		if !strings.Contains(out+errs, want) {
			t.Errorf("missing %q in:\n%s%s", want, out, errs)
		}
	}
}
