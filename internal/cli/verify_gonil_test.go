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
// which the model does not hold: a function that takes one is only tried, on
// structs that are there, and not proved, since Go panics on it.
func TestAGoStructParameterThatMayBeNilIsNotProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\nfn getX(p lib.S) Int\n  ensures result == result\n{\n  lib.getX(p)\n}\n\nprint(getX(lib.none()))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", nilGo)
	out, errs, code := verifyIn(t, path)
	want := "not proved: getX (parameter p: a value of a Go struct from a caller may be a nil pointer from Go, which is not read)"
	if code != 0 || !strings.Contains(out, want) {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// What a function a caller passes returns may be a nil pointer from Go too:
// a function parameter whose result holds a Go struct is skipped as well. One
// that returns an Int is still proved.
func TestAFunctionParameterThatReturnsAGoStructIsNotProved(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn good(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n\n{\n  lib.getX(lib.make(n))\n}\n\n"+
		"fn field(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n\n{\n  lib.make(n).x\n}\n\n"+
		"fn bad(n Int) Int\n  ensures true\n{\n  lib.getX(lib.make(n))\n}\n\n"+
		"print(good(1))\nprint(field(1))\nprint(bad(1))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", ptrGo)
	// -no-try: what is checked is the proof's obligation; a run would find
	// the nil it is about and report that instead.
	out, errs, _ := verifyIn(t, "-no-try", path)
	for _, want := range []string{"proved: good", "proved: field", "lib.make gives a Go pointer that is not nil"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\nstdout:\n%s\nstderr:\n%s", want, out, errs)
		}
	}
}

// aliasGo hands out two pointers that are one, and a pointer to an int.
const aliasGo = `package lib

type S struct{ X int }

type T struct{ A, B *S }

type N struct{ P *int }

func Two(n int) T {
	p := &S{X: n}
	return T{A: p, B: p}
}

func IntP(n int) N {
	p := new(int)
	return N{P: p}
}
`

// TestTwoGoPointersThatMayBeOneAreRefused: the bridge reads a pointer to a
// struct once, and holds it whole the second time, so a result holding two
// is refused rather than read as two values.
func TestTwoGoPointersThatMayBeOneAreRefused(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn two(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n\n{\n  lib.two(n).b.x\n}\n\n"+
		"fn intp(n Int) Int\n  ensures result == 0\n{\n  lib.intP(n).p.deref()\n}\n\n"+
		"print(two(1))\nprint(intp(1))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", aliasGo)
	// -no-try: what is checked is why the proof refuses; a run would report
	// what the pointers do instead.
	out, errs, _ := verifyIn(t, "-no-try", path)
	t.Logf("stdout:\n%s\nstderr:\n%s", out, errs)
	if strings.Contains(out, "proved: two") || !strings.Contains(out+errs, "more than one Go pointer to a struct") {
		t.Errorf("two pointers were not refused")
	}
	if strings.Contains(out, "proved: intp") {
		t.Errorf("a pointer to an int was read")
	}
}

// mapGo hands out maps, nil for a negative number.
const mapGo = `package lib

func Counts(a, b string) map[string]int {
	m := map[string]int{}
	m[a]++
	m[b]++
	return m
}

func Maybe(n int) map[string]uint8 {
	if n < 0 {
		return nil
	}
	return map[string]uint8{"n": uint8(n)}
}
`

// A Go map crosses to Whisker as a Dict, which is asked not to be nil.
func TestAGoMapCrossesAsADict(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn twice(a String) Int\n  ensures result == 2\n{\n  unwrapOr(get(lib.counts(a, a), a), 0)\n}\n\n"+
		"fn maybe(n Int) Int\n  requires n >= 0 && n < 256\n  ensures result == n\n{\n  unwrapOr(get(lib.maybe(n), \"n\"), -1)\n}\n\n"+
		"fn any(n Int) Int\n  ensures true\n{\n  unwrapOr(get(lib.maybe(n), \"n\"), -1)\n}\n\n"+
		"print(twice(\"x\"))\nprint(maybe(7))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", mapGo)
	// -no-try: what is checked is the proof's obligation; a run would find
	// the nil map it is about and report that instead.
	out, errs, _ := verifyIn(t, "-no-try", path)
	for _, want := range []string{"proved: twice", "proved: maybe", "lib.maybe gives a Go map that is not nil"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\nstdout:\n%s\nstderr:\n%s", want, out, errs)
		}
	}
}

// failPtrGo gives a pointer that is nil together with an error.
const failPtrGo = `package lib

import "errors"

var ErrNeg = errors.New("negative")

type S struct{ X int }

func Open(n int) (*S, error) {
	if n < 0 {
		return nil, ErrNeg
	}
	return &S{X: n}, nil
}
`

// The bridge gives Err of the error and never reads the pointer beside a
// error that is not nil: a nil pointer there is no fault.
func TestAGoPointerBesideAnErrorIsAskedNothingOf(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn open(n Int) Int\n  requires n < 1000\n  ensures (n < 0) == (result == -1)\n{\n  match lib.open(n) {\n    Ok(s) => s.x\n    Err(e) => -1\n  }\n}\n\n"+
		"print(open(1))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", failPtrGo)
	out, errs, code := verifyIn(t, path)
	if code != 0 || !strings.Contains(out, "proved: open") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}
