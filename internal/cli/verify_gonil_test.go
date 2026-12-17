package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// nilGo hands out a nil pointer, and reads what a pointer it is given points
// at.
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

// ptrGo hands out a pointer that is nil for a negative number.
const ptrGo = `package lib

type S struct{ X int }

func Make(n int) *S {
	if n < 0 {
		return nil
	}
	return &S{X: n}
}

func GetX(p *S) int { return p.X }
`

// A Go pointer to a struct that Whisker is given is held as the struct: that
// it is not nil is an obligation, and the struct is handed back as a pointer.
func TestAGoPointerResultHasToBeNotNil(t *testing.T) {
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn good(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n\n{\n  lib.getX(lib.make(n))\n}\n\n"+
		"fn field(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n\n{\n  lib.make(n).x\n}\n\n"+
		"fn bad(n Int) Int\n  ensures true\n{\n  lib.getX(lib.make(n))\n}\n\n"+
		"print(good(1))\nprint(field(1))\nprint(bad(1))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", ptrGo)
	out, errs, _ := verifyIn(t, path)
	for _, want := range []string{"proved: good", "proved: field", "lib.make gives a Go pointer that is not nil"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\nstdout:\n%s\nstderr:\n%s", want, out, errs)
		}
	}
}
