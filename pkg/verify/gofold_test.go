package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// foldGo holds Go loops that carry variables from one iteration to the next.
const foldGo = `type Line struct {
	Price, Qty int
}

func Total(lines []Line) int {
	total := 0
	for _, l := range lines {
		total += l.Price * l.Qty
	}
	return total
}

func Order(a, b int) int {
	return Total([]Line{{Price: a, Qty: 2}, {Price: b, Qty: 3}})
}

func SumAll(xs []int) int {
	s := 0
	for _, x := range xs {
		s += x
	}
	return s
}

func SumBelow(n int8) int {
	s := 0
	for i := int8(0); i < n; i++ {
		s += int(i)
	}
	return s
}

func CountPositive(xs []int) int {
	n := 0
	for _, x := range xs {
		if x > 0 {
			n++
		}
	}
	return n
}

func SumMinusCount(xs []int) int {
	s, n := 0, 0
	for _, x := range xs {
		s += x
		n++
	}
	return s - n
}

func Halve(xs []int) int {
	q := 1000
	for _, x := range xs {
		q = q / x
	}
	return q
}

func Chain(xs []int) int {
	q := 7
	for _, x := range xs {
		q = 100 / (q - x)
	}
	return q
}

func Average(xs []int) int {
	s := 0
	for _, x := range xs {
		s += x
	}
	return s / len(xs)
}

func FindAndSum(xs []int) int {
	s := 0
	for _, x := range xs {
		if x < 0 {
			return -1
		}
		s += x
	}
	return s
}
`

// A loop that sums is the sum: proved over a list the solver knows, and a
// wrong total is a counterexample.
func TestALoopThatSumsIsAFold(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, foldGo, "fn f(x Int, y Int) Int\n  requires x > -100 && x < 100 && y > -100 && y < 100\n  ensures result == x + y\n{\n  lib.sumAll([x, y])\n}\n", "f"))
	wantCounterexample(t, goRun(t, foldGo, "fn f(x Int, y Int) Int\n  requires x > -100 && x < 100 && y > -100 && y < 100\n  ensures result == x + y + 1\n{\n  lib.sumAll([x, y])\n}\n", "f"), "", "ensures result == x + y + 1")
	wantProved(t, goRun(t, foldGo, "fn f(a Int, b Int) Int\n  requires a >= 0 && a < 1000 && b >= 0 && b < 1000\n  ensures result == 2 * a + 3 * b\n{\n  lib.order(a, b)\n}\n", "f"))
	wantProved(t, goRun(t, foldGo, "fn f(n Int) Int\n  requires n >= 0 && n <= 4\n  ensures result * 2 == n * (n - 1)\n{\n  lib.sumBelow(n)\n}\n", "f"))
	wantCounterexample(t, goRun(t, foldGo, "fn f(n Int) Int\n  requires n >= 0 && n <= 4\n  ensures result < 6\n{\n  lib.sumBelow(n)\n}\n", "f"), "n = 4", "ensures result < 6")
}

// A loop may carry several variables, each from what the iteration before
// left in all of them, and assign them under a condition.
func TestALoopCarriesSeveralVariables(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, foldGo, "fn f(x Int, y Int) Int\n  requires x > -100 && x < 100 && y > -100 && y < 100\n  ensures result == x + y - 2\n{\n  lib.sumMinusCount([x, y])\n}\n", "f"))
	wantProved(t, goRun(t, foldGo, "fn f(x Int) Int\n  ensures result == (if x > 0 { 2 } else { 1 })\n{\n  lib.countPositive([x, 1])\n}\n", "f"))
}

// What the body has to satisfy is asked at every iteration, with the
// variables as the loop has left them; what follows the loop is asked
// of what it leaves.
func TestTheObligationsOfAFoldAreAskedAtEveryIteration(t *testing.T) {
	t.Parallel()
	wantCounterexample(t, goRun(t, foldGo, "fn f(x Int, y Int) Int\n  ensures true\n{\n  lib.halve([x, y])\n}\n", "f"), "", "the divisor at lib/lib.go:57 is not zero (in lib.Halve)")
	wantProved(t, goRun(t, foldGo, "fn f(x Int, y Int) Int\n  requires x != 0 && y != 0\n  ensures true\n{\n  lib.halve([x, y])\n}\n", "f"))
	wantCounterexample(t, goRun(t, foldGo, "fn f(xs List[Int]) Int\n  ensures true\n{\n  lib.average(xs)\n}\n", "f"), "xs = []", "the divisor at lib/lib.go:75 is not zero (in lib.Average)")
	wantProved(t, goRun(t, foldGo, "fn f(x Int) Int\n  requires x > -100 && x < 100\n  ensures result == x\n{\n  lib.average([x, x])\n}\n", "f"))
	// The divisor at the second iteration is what the first left: 100 / (7 - 3)
	// is 25, so a second element of 25 divides by zero.
	wantCounterexample(t, goRun(t, foldGo, "fn f(y Int) Int\n  ensures true\n{\n  lib.chain([3, y])\n}\n", "f"), "y = 25", "the divisor at lib/lib.go:65 is not zero (in lib.Chain)")
	wantProved(t, goRun(t, foldGo, "fn f(y Int) Int\n  requires y != 25\n  ensures true\n{\n  lib.chain([3, y])\n}\n", "f"))
}

// A loop that both returns and carries a variable is not translated yet.
func TestALoopThatReturnsAndCarriesIsRefused(t *testing.T) {
	t.Parallel()
	_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + foldGo}, "amd64", "fn f(xs List[Int]) Int {\n  lib.findAndSum(xs)\n}\n", "f")
	want := "assigns s, declared outside it, and also returns or panics, which is not supported yet"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
}

// The model of each fold agrees with Go on generated inputs.
func TestTheModelOfFoldsAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Total", "lib.Order", "lib.SumAll", "lib.SumBelow", "lib.CountPositive", "lib.SumMinusCount", "lib.Halve", "lib.Chain", "lib.Average"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + foldGo}, names...)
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
