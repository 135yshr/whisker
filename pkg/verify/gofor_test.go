package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// foreverGo holds Go loops without a condition, which a return, a break or a
// panic ends. The line of each loop is in a comment.
const foreverGo = `func Index(xs []int, v int) int {
	i := 0
	for { // lib/lib.go:5
		if i >= len(xs) {
			return -1
		}
		if xs[i] == v {
			return i
		}
		i++
	}
}

func Bits(n int) int {
	c := 0
	for { // lib/lib.go:18
		if n <= 0 {
			break
		}
		n /= 2
		c++
	}
	return c
}

func Forever(n int) int {
	for { // lib/lib.go:29
		n++
		if n == 0 {
			return n
		}
	}
}

func Pick(xs []int, k int) int {
	if len(xs) == 0 {
		return -1
	}
	for { // lib/lib.go:41
		if k < 0 {
			panic("negative")
		}
		if k < len(xs) {
			return xs[k]
		}
		k /= 2
	}
}
`

// A loop without a condition is read as one whose condition is true: it is
// worked out on the input as far as it runs, it is asked to end by a measure
// that the conditions of its ifs give (len(xs) - i for `if i >= len(xs)`), and
// what its body asks is asked where it runs.
func TestALoopWithoutAConditionIsWorkedOut(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, foreverGo, "fn f() Int\n  ensures result == 1\n{\n  lib.index([5, 7, 9], 7)\n}\n", "f"))
	wantProved(t, goRun(t, foreverGo, "fn f() Int\n  ensures result == -1\n{\n  lib.index([5, 7, 9], 4)\n}\n", "f"))
	wantProved(t, goRun(t, foreverGo, "fn f() Int\n  ensures result == 4\n{\n  lib.bits(8)\n}\n", "f"))
	wantCounterexample(t, goRun(t, foreverGo, "fn f(n Int) Int\n  requires n >= 0 && n < 4\n  ensures result == 1\n{\n  lib.bits(n)\n}\n", "f"), "", "ensures result == 1")
}

// One whose measure is not found, as for a loop that only an overflow ends,
// may not end, and what rests on it is not proved.
func TestALoopWithoutAConditionThatMayNotEndIsNotProved(t *testing.T) {
	t.Parallel()
	r := goRun(t, foreverGo, "fn f(n Int) Int\n  requires n > 0 && n < 10\n  ensures true\n{\n  lib.forever(n)\n}\n", "f")
	if r.Status != verify.Unknown || !strings.Contains(r.Violates, "the loop of lib.Forever at lib/lib.go:29 ends") {
		t.Errorf("got %+v", r)
	}
}

// A panic in the loop is a counterexample where a run reaches it.
func TestAPanicInALoopWithoutAConditionIsACounterexample(t *testing.T) {
	t.Parallel()
	r := goRun(t, foreverGo, "fn f(k Int) Int\n  requires k > -5 && k < 5\n  ensures true\n{\n  lib.pick([1, 2], k)\n}\n", "f")
	if r.Status != verify.Counterexample || !strings.Contains(r.Violates, "lib.Pick") {
		t.Errorf("got %+v", r)
	}
}

// An invariant of a loop without a condition is written at the line of its
// for, and what holds after the loop is proved from it on any input.
func TestAnInvariantOfALoopWithoutACondition(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, foreverGo, "invariant lib.index at \"lib/lib.go:5\"\n  i >= 0 && i <= len(xs)\n\nfn f(xs List[Int], v Int) Int\n  ensures result >= -1 && result < len(xs)\n{\n  lib.index(xs, v)\n}\n", "f"))
}

// The model of each loop without a condition agrees with Go on generated
// inputs: its values, its panics and where they come.
func TestTheModelOfLoopsWithoutAConditionAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Index", "lib.Bits", "lib.Pick"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + foreverGo}, names...)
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
