package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// runeLibGo reads the runes of a string, and Bytes counts its bytes while
// saying it counts runes: a planted bug.
const runeLibGo = `package lib

// Runes is the number of runes of s, as for range s counts them.
func Runes(s string) int {
	n := 0
	for range s {
		n++
	}
	return n
}

// Bytes is meant to count runes too, but counts bytes.
func Bytes(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		n++
	}
	return n
}

// Valid is s with each byte that is not UTF-8 made U+FFFD.
func Valid(s string) string {
	return string([]rune(s))
}
`

// check proves that Go's range over a string counts what toRunes gives, and
// that string([]rune(s)) is runesToString(toRunes(s)), for every string, UTF-8
// or not, with the Go as it is; a count of bytes said to be one of runes is a
// counterexample a run of Go confirms (#118).
func TestCheckReadsTheRunesOfAStringAsGoDoes(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn runes(s String) Int\n  ensures result == len(toRunes(s))\n{\n  lib.runes(s)\n}\n\n"+
		"fn bytes(s String) Int\n  ensures result == len(toRunes(s))\n{\n  lib.bytes(s)\n}\n\n"+
		"fn valid(s String) String\n  ensures result == runesToString(toRunes(s))\n{\n  lib.valid(s)\n}\n\n"+
		"print(runes(\"héllo\"))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", runeLibGo)
	out, errs, code := verifyIn(t, path)
	for _, want := range []string{
		"proved: runes\n  reads Go: lib.Runes (lib/lib.go:4)\n",
		"counterexample: bytes (s = ",
		"confirmed by a run",
		"proved: valid\n  reads Go: lib.Valid (lib/lib.go:22)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 || strings.Contains(out, "proved: bytes") || t.Failed() {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}
