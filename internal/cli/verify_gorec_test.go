package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// recGo holds Go functions that call themselves.
const recGo = `package lib

// Depth is the depth of node i of a binary tree laid out in an array, the
// root at 0 and the parent of i at (i-1)/2.
func Depth(i int) int {
	if i <= 0 {
		return 0
	}
	return Depth((i-1)/2) + 1
}

func Twice(i int) int { return Depth(i) * 2 }

func Sum(xs []int) int {
	if len(xs) == 0 {
		return 0
	}
	return xs[0] + Sum(xs[1:])
}

func Same(n int) int {
	if n == 0 {
		return 0
	}
	return Same(n)
}

func Up(n int) int {
	if n >= 100 {
		return n
	}
	return Up(n + 1)
}

func IsEven(n int) bool {
	if n == 0 {
		return true
	}
	return IsOdd(n - 1)
}

func IsOdd(n int) bool {
	if n == 0 {
		return false
	}
	return IsEven(n - 1)
}
`

// check proves a lemma of a Go function that calls itself by induction, and a
// theorem that rests on it, and says so (#118).
func TestCheckProvesALemmaByInductionAndATheoremOnIt(t *testing.T) {
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn depth(i Int) Int\n  requires i >= 0\n  ensures result >= 0 && result <= i\n{\n  lib.depth(i)\n}\n\n"+
		"fn twice(i Int) Int\n  requires i >= 0 && i < 1000\n  ensures result <= 2 * i\n{\n  lib.twice(i)\n}\n\n"+
		"print(twice(5))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", recGo)
	out, errs, code := checkIn(t, path)
	for _, want := range []string{
		"proved: depth\n  reads Go: lib.Depth (lib/lib.go:5)\n  a lemma of lib.Depth, by induction on i\n",
		"proved: twice\n  reads Go: lib.Twice (lib/lib.go:12), lib.Depth (lib/lib.go:5)\n  uses lemmas: depth (of lib.Depth)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 0 || t.Failed() {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A lemma of a Go function whose call does not make a measure fall is not
// proved, and verify fails (#118).
func TestALemmaOfRecursionThatDoesNotFallFails(t *testing.T) {
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn up(n Int) Int\n  requires n >= 0\n  ensures result >= 100\n{\n  lib.up(n)\n}\n\n"+
		"fn same(n Int) Int\n  ensures result == 0\n{\n  lib.same(n)\n}\n\n"+
		"print(up(5))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", recGo)
	out, errs, code := verifyIn(t, path)
	for _, want := range []string{
		// Up stops, but not by a measure that falls: it is not proved.
		"unknown: up (the solver found n = 3, which breaks the call of lib.Up at lib/lib.go:32 decreases n",
		// Same calls itself for ever, which a run shows.
		"counterexample: same (n = -1)\n  breaks: the call of lib.Same at lib/lib.go:25 is not on what lib.Same was given, on which it would call itself for ever\n  confirmed by a run: runtime: goroutine stack exceeds",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 || strings.Contains(out, "proved") || t.Failed() {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}
