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

func Clamp(n int) int {
	if n <= 10 {
		return n
	}
	return Clamp(n)
}

func Count(n int) int {
	if n <= 0 {
		return 0
	}
	return Count(n-1) + 1
}

func Via(n int) int { return Count(n) }

func AnyCounted(xs []int) int {
	for _, x := range xs {
		if Via(x) != 0 {
			return 1
		}
	}
	return 0
}

// Near ends, as n comes nearer to 0, but n neither falls nor rises at every
// call.
func Near(n int) int {
	if n == 0 {
		return 100
	}
	if n > 0 {
		return Near(-n)
	}
	return Near(-n - 1)
}

func Gcd(a, b int) int {
	if b == 0 {
		return a
	}
	return Gcd(b, a%b)
}
`

// check proves a lemma of a Go function that calls itself by induction, and a
// theorem that rests on it, and says so (#118).
func TestCheckProvesALemmaByInductionAndATheoremOnIt(t *testing.T) {
	t.Parallel()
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
	// Not parallel: a run that overflows Go's stack confirms a counterexample, and under the load of other tests it may not end in the 30s a run is given (as in #238).
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn near(n Int) Int\n  requires n >= -100 && n <= 100\n  ensures result == 100\n{\n  lib.near(n)\n}\n\n"+
		"fn same(n Int) Int\n  ensures result == 0\n{\n  lib.same(n)\n}\n\n"+
		"print(near(5))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", recGo)
	out, errs, code := verifyIn(t, path)
	for _, want := range []string{
		// Near stops, but by no measure that is tried: it is not proved.
		", which breaks the call of lib.Near at lib/lib.go:83 decreases n",
		// Same calls itself for ever, which a run shows.
		"counterexample: same (n = -1)\n  breaks: the call of lib.Same at lib/lib.go:25 is not on what lib.Same was given, on which it would call itself for ever\n  confirmed by a run: runtime: goroutine stack exceeds",
	} {
		if !strings.Contains(withoutAt(out), want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 || strings.Contains(out, "proved: ") || t.Failed() {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A call that does not make the measure fall is not one the lemma is assumed
// of: Clamp(11) calls itself for ever, and neither its lemma, whose ensures
// such a call could not satisfy, nor a theorem on it is proved.
func TestTheInductionAssumesTheLemmaOnlyWhereTheMeasureFalls(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn clamp(n Int) Int\n  requires n >= 0\n  ensures result <= 10 && n <= 10\n{\n  lib.clamp(n)\n}\n\n"+
		"fn big(n Int) Int\n  requires n > 10\n  ensures result == 42\n{\n  lib.clamp(n) + 0\n}\n\n"+
		"print(clamp(5))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", recGo)
	out, errs, code := verifyIn(t, path)
	// The run that confirms clamp's counterexample overflows Go's stack, which
	// a busy machine may not reach in the time a run is given: clamp is then
	// unknown, which is as far from proved.
	clamp := strings.Contains(out, "counterexample: clamp (n = ") || strings.Contains(out, "unknown: clamp (the solver found n = ")
	if code != 1 || strings.Contains(out, "proved: ") || !clamp || !strings.Contains(out, "unknown: big") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A lemma whose ensures calls the function it is a lemma of is skipped, and
// does not send verify round for ever; so is recursion under a loop, whose
// lemma would be said at one iteration.
func TestRecursionInALemmasContractOrInALoopIsRefused(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn count(n Int) Int\n  requires n >= 0\n  ensures result == n && (n == 0 || result == lib.count(n - 1) + 1)\n{\n  lib.count(n)\n}\n\n"+
		"fn any(xs List[Int]) Int\n  requires len(xs) == 0\n  ensures result == 0\n{\n  lib.anyCounted(xs)\n}\n\n"+
		"print(count(5))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", recGo)
	out, errs, code := verifyIn(t, path)
	for _, want := range []string{
		"skipped: count (the call lib.count(n - 1), in the requires or ensures of a lemma, is of lib.Count, which calls itself: a lemma says what it returns, and is not said with it)",
		"skipped: any (the call of lib.Count at lib/lib.go:63 is of lib.Count, which calls itself, and is in a loop)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 0 || strings.Contains(out, "proved: ") || t.Failed() {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// Two Go functions of one name, in two packages, are two functions to the
// solver: their lemmas, true of each, do not meet in one, and a false theorem
// on both is not proved.
func TestFunctionsOfOneNameInTwoPackagesAreTwo(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\nimport go \"example.com/app/other\"\n\n"+
		"fn zero(n Int) Int\n  requires n >= 0\n  ensures result == 0\n{\n  lib.down(n)\n}\n\n"+
		"fn one(n Int) Int\n  requires n >= 0\n  ensures result == 1\n{\n  other.down(n)\n}\n\n"+
		"fn both(n Int) Int\n  requires n >= 0\n  ensures result == 42\n{\n  lib.down(n) + other.down(n)\n}\n\n"+
		"print(both(5))\n")
	dir := filepath.Dir(path)
	writeGuardFile(t, dir, "lib/lib.go", "package lib\n\nfunc Down(n int) int {\n\tif n <= 0 {\n\t\treturn 0\n\t}\n\treturn Down(n - 1)\n}\n")
	writeGuardFile(t, dir, "other/other.go", "package other\n\nfunc Down(n int) int {\n\tif n <= 0 {\n\t\treturn 1\n\t}\n\treturn Down(n - 1)\n}\n")
	out, errs, code := verifyIn(t, path)
	for _, want := range []string{"proved: zero\n", "proved: one\n", "counterexample: both (n = "} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 || strings.Contains(out, "proved: both") || t.Failed() {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}
