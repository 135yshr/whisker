package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// nestGo holds Go loops inside loops.
const nestGo = `func Triangle(n int8) int {
	s := 0
	for i := int8(0); i < n; i++ {
		for j := int8(0); j < i; j++ {
			s++
		}
	}
	return s
}

func BestRow(xs []int, n int8) int {
	best := 0
	for i := int8(0); i < n; i++ {
		row := 0
		for _, x := range xs {
			row += x * int(i)
		}
		if row > best {
			best = row
		}
	}
	return best
}

func PairSum(xs []int, t int) int {
	for i := range xs {
		for j := i + 1; j < len(xs); j++ {
			if xs[i]+xs[j] == t {
				return i*100 + j
			}
		}
	}
	return -1
}

func HasDup(xs []int) bool {
	for i := range xs {
		for j := range xs {
			if i != j && xs[i] == xs[j] {
				return true
			}
		}
	}
	return false
}

func FirstRowOver(xs []int, n int8, lim int) int {
	for i := int8(0); i < n; i++ {
		row := 0
		for _, x := range xs {
			row += x
		}
		if row*int(i) > lim {
			return int(i)
		}
	}
	return -1
}

func DivPairs(xs []int) int {
	s := 0
	for _, x := range xs {
		for _, y := range xs {
			s += x / y
		}
	}
	return s
}

func Grid(n, m int8) int {
	s := 0
	for i := int8(0); i < n; i++ {
		for j := int8(0); j < m; j++ {
			for k := int8(0); k < 2; k++ {
				s += int(i) + int(j) + int(k)
			}
		}
	}
	return s
}

func Window(xs []int) int {
	s := 0
	for i := range xs {
		for j := 0; j < 2; j++ {
			s += xs[i+j]
		}
	}
	return s
}

func FindNext(xs []int, t int) int {
	for i := range xs {
		for j := 0; j < 3; j++ {
			if xs[i+j] == t {
				return i
			}
		}
	}
	return -1
}

func DivDiag(n int8) int {
	s := 0
	for i := int8(0); i < n; i++ {
		for j := int8(0); j < 3; j++ {
			s += 100 / int(i-j)
		}
	}
	return s
}

func CountA(xs []string) int {
	n := 0
	for _, w := range xs {
		for i := 0; i < len(w); i++ {
			if w[i] == 'a' {
				n++
			}
		}
	}
	return n
}

func FirstWithA(xs []string) int {
	for k, w := range xs {
		for i := 0; i < len(w); i++ {
			if w[i] == 'a' {
				return k
			}
		}
	}
	return -1
}

func SamePairs(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		for j := i + 1; j < len(s); j++ {
			if s[i] == s[j] {
				n++
			}
		}
	}
	return n
}

func FindInFold(xs []int) int {
	s := 0
	for _, x := range xs {
		for j := 0; j < x; j++ {
			if j == 3 {
				return -1
			}
		}
		s += x
	}
	return s
}
`

// A fold inside a fold is the fold of the inner one at each index of the
// outer, the inner bound reading the outer index: proved, and a wrong total
// is a counterexample.
func TestAFoldInsideAFoldIsProved(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, nestGo, "fn f(n Int) Int\n  requires n >= 0 && n <= 5\n  ensures result * 2 == n * (n - 1)\n{\n  lib.triangle(n)\n}\n", "f"))
	wantCounterexample(t, goRun(t, nestGo, "fn f(n Int) Int\n  requires n >= 0 && n <= 5\n  ensures result < 10\n{\n  lib.triangle(n)\n}\n", "f"), "n = 5", "ensures result < 10")
	wantProved(t, goRun(t, nestGo, "fn f(x Int) Int\n  requires x > -100 && x < 100\n  ensures result == (if x > 0 { 2 * x } else { 0 })\n{\n  lib.bestRow([x], 3)\n}\n", "f"))
}

// A search inside a search returns what the inner one finds at the first
// outer index where it finds one.
func TestASearchInsideASearchIsProved(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, nestGo, "fn f(x Int, y Int) Int\n  requires x > -100 && x < 100 && y > -100 && y < 100\n  ensures result == 1\n{\n  lib.pairSum([x, y], x + y)\n}\n", "f"))
	wantProved(t, goRun(t, nestGo, "fn f(x Int, y Int) Bool\n  ensures result == (x == y)\n{\n  lib.hasDup([x, y])\n}\n", "f"))
	wantCounterexample(t, goRun(t, nestGo, "fn f(x Int, y Int) Bool\n  ensures !result\n{\n  lib.hasDup([x, y])\n}\n", "f"), "", "ensures !result")
}

// A loop inside a loop may read the bytes of a string: proved of a string
// written out, short enough that its bytes are tied to its characters (see
// tieBytes), and a wrong count is a counterexample.
func TestALoopInsideALoopOverAStringIsProved(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, nestGo, "fn f() Int\n  ensures result == 2\n{\n  lib.samePairs(\"abab\")\n}\n", "f"))
	wantCounterexample(t, goRun(t, nestGo, "fn f() Int\n  ensures result == 3\n{\n  lib.samePairs(\"abab\")\n}\n", "f"), "", "ensures result == 3")
}

// What the inner body has to satisfy is asked at every pair of indexes the
// run reaches.
func TestTheObligationsOfALoopInsideALoopAreAskedAtEveryIteration(t *testing.T) {
	t.Parallel()
	wantCounterexample(t, goRun(t, nestGo, "fn f(x Int, y Int) Int\n  ensures true\n{\n  lib.divPairs([x, y])\n}\n", "f"), "", "the divisor at lib/lib.go:66 is not zero (in lib.DivPairs)")
	wantProved(t, goRun(t, nestGo, "fn f(x Int, y Int) Int\n  requires x != 0 && y != 0\n  ensures true\n{\n  lib.divPairs([x, y])\n}\n", "f"))
}

// A loop that returns inside a loop that carries a variable is a fold that
// returns, which is not translated yet.
func TestASearchInsideAFoldIsRefused(t *testing.T) {
	t.Parallel()
	_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + nestGo}, "amd64", "fn f(xs List[Int]) Int {\n  lib.findInFold(xs)\n}\n", "f")
	want := "assigns s, declared outside it, and also returns or panics, which is not supported yet"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
}

// The model of each loop inside a loop agrees with Go on generated inputs:
// its values, its panics and where they come. Window, FindNext and DivDiag
// panic on most of them, in the inner loop.
func TestTheModelOfLoopsInsideLoopsAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Triangle", "lib.BestRow", "lib.PairSum", "lib.HasDup", "lib.FirstRowOver", "lib.DivPairs", "lib.Grid", "lib.Window", "lib.FindNext", "lib.DivDiag", "lib.CountA", "lib.FirstWithA", "lib.SamePairs"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + nestGo}, names...)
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
