package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// nilGo hands out a nil pointer, which the reader does not read, and reads
// what a pointer it is given points at.
const nilGo = `package lib

type S struct{ X int }

func None() *S { return nil }

func GetX(p *S) int { return p.X }
`

// A value of a Go struct that a caller passes may be a nil pointer from Go,
// which the model does not hold: a function that takes one is skipped, not
// proved, since Go panics on it.
func TestAGoStructParameterThatMayBeNilIsNotProved(t *testing.T) {
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\nfn getX(p lib.S) Int\n  ensures result == result\n{\n  lib.getX(p)\n}\n\nprint(getX(lib.none()))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", nilGo)
	out, errs, code := verifyIn(t, path)
	want := "skipped: getX (parameter p: a value of a Go struct from a caller may be a nil pointer from Go, which is not read)"
	if code != 0 || !strings.Contains(out, want) {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}
