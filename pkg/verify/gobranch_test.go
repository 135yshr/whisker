package verify_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// branchGo holds Go loops that break and continue.
const branchGo = `func SumUntilNeg(xs []int) int {
	s := 0
	for _, x := range xs {
		if x < 0 {
			break
		}
		s += x
	}
	return s
}

func SumPos(xs []int) int {
	s := 0
	for _, x := range xs {
		if x <= 0 {
			continue
		}
		s += x
	}
	return s
}

func IndexOf(xs []int, v int) int {
	at := -1
	for i, x := range xs {
		if x == v {
			at = i
			break
		}
	}
	return at
}

func FirstNeg(xs []int) int {
	for i, x := range xs {
		if x == 0 {
			break
		}
		if x < 0 {
			return i
		}
	}
	return -1
}

func FirstBig(xs []int) int {
	for i, x := range xs {
		if x < 0 {
			continue
		}
		if x > 10 {
			return i
		}
	}
	return -1
}

func SkipZero(xs []int, n int) int {
	s := 0
	for _, x := range xs {
		if x == 0 {
			continue
		}
		s += n / x
	}
	return s
}

func UntilZero(xs []int, n int) int {
	s := 0
	for _, x := range xs {
		if x == 0 {
			break
		}
		s += n / x
	}
	return s
}

func DivThenBreak(xs []int, n int) int {
	s := 0
	for _, x := range xs {
		s += n / x
		if x == 1 {
			break
		}
	}
	return s
}

func Staircase(n int8) int {
	s := 0
	for i := int8(0); i < n; i++ {
		for j := int8(0); j < n; j++ {
			if j > i {
				break
			}
			s++
		}
	}
	return s
}

func OddRows(n int8) int {
	s := 0
	for i := int8(0); i < n; i++ {
		if i%2 == 0 {
			continue
		}
		for j := int8(0); j < i; j++ {
			s++
		}
	}
	return s
}

func NextPair(xs []int) int {
	s := 0
	for i := range xs {
		if xs[i] == 0 {
			break
		}
		if xs[i] < 0 {
			continue
		}
		s += xs[i+1]
	}
	return s
}

func FirstKept(xs []int) int {
	for _, x := range xs {
		if x < 0 {
			continue
		}
		for j := 0; j < 1; j++ {
			return x + j
		}
	}
	return -1
}

func FirstAfter(xs []int) int {
	for i := range xs {
		if xs[i] == 0 {
			continue
		}
		if xs[i] == 1 {
			break
		}
		if 10/xs[i] > 3 {
			return i
		}
	}
	return -1
}
`

// A fold that breaks leaves the variables it carries as the iteration that
// broke left them; one that continues starts the next iteration from them.
func TestAFoldThatBreaksOrContinuesIsProved(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, branchGo, "fn f(x Int, y Int) Int\n  requires x > -100 && x < 100 && y > -100 && y < 100\n  ensures result == (if x < 0 { 0 } else { if y < 0 { x } else { x + y } })\n{\n  lib.sumUntilNeg([x, y])\n}\n", "f"))
	wantProved(t, goRun(t, branchGo, "fn f(x Int, y Int) Int\n  requires x > -100 && x < 100 && y > -100 && y < 100\n  ensures result == (if x > 0 { x } else { 0 }) + (if y > 0 { y } else { 0 })\n{\n  lib.sumPos([x, y])\n}\n", "f"))
	wantProved(t, goRun(t, branchGo, "fn f(x Int, y Int, v Int) Int\n  ensures result == (if x == v { 0 } else { if y == v { 1 } else { -1 } })\n{\n  lib.indexOf([x, y], v)\n}\n", "f"))
	wantCounterexample(t, goRun(t, branchGo, "fn f(x Int, y Int) Int\n  requires x > -100 && x < 100 && y > -100 && y < 100\n  ensures result == x + y\n{\n  lib.sumUntilNeg([x, y])\n}\n", "f"), "", "ensures result == x + y")
}

// A search that breaks ends where it breaks, having found nothing; one that
// continues goes on to the next index.
func TestASearchThatBreaksOrContinuesIsProved(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, branchGo, "fn f(x Int, y Int) Int\n  ensures result == (if x == 0 { -1 } else { if x < 0 { 0 } else { if y < 0 { 1 } else { -1 } } })\n{\n  lib.firstNeg([x, y])\n}\n", "f"))
	wantProved(t, goRun(t, branchGo, "fn f(x Int, y Int) Int\n  ensures result == (if x > 10 { 0 } else { if y > 10 { 1 } else { -1 } })\n{\n  lib.firstBig([x, y])\n}\n", "f"))
	wantCounterexample(t, goRun(t, branchGo, "fn f(x Int, y Int) Int\n  ensures result != 1\n{\n  lib.firstNeg([x, y])\n}\n", "f"), "", "ensures result != 1")
}

// What comes after a break or a continue in the body is asked only where
// the iteration gets there, and nothing is asked of an iteration after a
// break.
func TestTheObligationsAfterABreakOrAContinueAreAskedWhereTheyAreReached(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, branchGo, "fn f(x Int, y Int, n Int) Int\n  requires n > -100 && n < 100\n  ensures true\n{\n  lib.skipZero([x, y], n)\n}\n", "f"))
	wantProved(t, goRun(t, branchGo, "fn f(x Int, y Int, n Int) Int\n  requires n > -100 && n < 100\n  ensures true\n{\n  lib.untilZero([x, y], n)\n}\n", "f"))
	wantProved(t, goRun(t, branchGo, "fn f(y Int, n Int) Int\n  requires n > -100 && n < 100\n  ensures true\n{\n  lib.divThenBreak([1, y], n)\n}\n", "f"))
	wantCounterexample(t, goRun(t, branchGo, "fn f(x Int, y Int, n Int) Int\n  requires n > -100 && n < 100 && x != 0\n  ensures true\n{\n  lib.divThenBreak([x, y], n)\n}\n", "f"), "", "the divisor at lib/lib.go:85 is not zero (in lib.DivThenBreak)")
}

// A loop after a continue runs only where the iteration gets there: what it
// returns is returned only there.
func TestALoopAfterAContinueReturnsOnlyWhereItIsReached(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, branchGo, "fn f(x Int) Int\n  requires x > -100 && x < 100\n  ensures result == (if x < 0 { 7 } else { x })\n{\n  lib.firstKept([x, 7])\n}\n", "f"))
}

// A break in a loop inside a loop ends the inner one only.
func TestABreakInALoopInsideALoopEndsTheInnerOne(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, branchGo, "fn f(n Int) Int\n  requires n >= 0 && n <= 5\n  ensures result * 2 == n * (n + 1)\n{\n  lib.staircase(n)\n}\n", "f"))
	wantProved(t, goRun(t, branchGo, "fn f() Int\n  ensures result == 4\n{\n  lib.oddRows(4)\n}\n", "f"))
}

// The model of each loop that breaks or continues agrees with Go on
// generated inputs: its values, its panics and where they come. NextPair
// panics on many of them, in an iteration a continue does not end.
func TestTheModelOfLoopsThatBreakOrContinueAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.SumUntilNeg", "lib.SumPos", "lib.IndexOf", "lib.FirstNeg", "lib.FirstBig", "lib.SkipZero", "lib.UntilZero", "lib.DivThenBreak", "lib.Staircase", "lib.OddRows", "lib.NextPair", "lib.FirstKept", "lib.FirstAfter"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + branchGo}, names...)
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGoWithin(f, run, z3, 7, verify.DefaultGoCases, diffTime)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}
