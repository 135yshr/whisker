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

// What a function a caller passes returns may be a nil pointer from Go too:
// a function parameter whose result holds a Go struct is skipped as well. One
// that returns an Int is still proved.
func TestAFunctionParameterThatReturnsAGoStructIsNotProved(t *testing.T) {
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn getX(make fn() lib.S) Int\n  ensures result == result\n{\n  lib.getX(make())\n}\n\n"+
		"fn getN(make fn() Int) Int\n  ensures result == result\n{\n  make()\n}\n\n"+
		"p := lib.none()\nprint(getN(fn() { 1 }))\nprint(getX(fn() { p }))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", nilGo)
	out, errs, code := verifyIn(t, path)
	want := "skipped: getX (parameter make is a function whose result holds a Go struct, which a caller's function may give as a nil pointer from Go, which is not read)"
	if code != 0 || !strings.Contains(out, want) || !strings.Contains(out, "proved: getN") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}
