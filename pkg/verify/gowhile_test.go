package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// whileGo holds Go loops with only a condition.
const whileGo = `func Halve(n int) int {
	c := 0
	for n > 0 {
		n /= 2
		c++
	}
	return c
}

func SumTo(xs []int) int {
	s, i := 0, 0
	for i < len(xs) {
		s += xs[i]
		i++
	}
	return s
}

func Find(xs []int, v int) int {
	i := 0
	for i < len(xs) {
		if xs[i] == v {
			return i
		}
		i++
	}
	return -1
}

func Spin(n int) int {
	for n != 0 {
		n -= 2
	}
	return n
}

func Drop(xs []int) int {
	c := 0
	for len(xs) > 0 && xs[0] != 0 {
		xs = xs[1:]
		c++
	}
	return c
}

func DivDown(n, d int) int {
	q := 0
	for n > 0 {
		n /= 2
		q += 10 / d
	}
	return q
}

func Until(n int) int {
	i := 0
	for i < n {
		if i == 3 {
			break
		}
		i++
	}
	return i
}

func Skip(xs []int) int {
	s, i := 0, 0
	for i < len(xs) {
		x := xs[i]
		i++
		if x < 0 {
			continue
		}
		s += x
	}
	return s
}
`

// A loop with only a condition is worked out on the input, as far as it
// runs: a contract of what it gives there is proved, and one it breaks has a
// counterexample that ends.
func TestALoopWithOnlyAConditionIsWorkedOut(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, whileGo, "fn f() Int\n  ensures result == 4\n{\n  lib.halve(8)\n}\n", "f"))
	wantProved(t, goRun(t, whileGo, "fn f() Int\n  ensures result == 1\n{\n  lib.find([5, 7, 9], 7)\n}\n", "f"))
	wantProved(t, goRun(t, whileGo, "fn f() Int\n  ensures result == -1\n{\n  lib.find([5, 7, 9], 4)\n}\n", "f"))
	wantProved(t, goRun(t, whileGo, "fn f() Int\n  ensures result == 6\n{\n  lib.sumTo([1, 2, 3])\n}\n", "f"))
	wantProved(t, goRun(t, whileGo, "fn f() Int\n  ensures result == 2\n{\n  lib.drop([4, 5, 0, 6])\n}\n", "f"))
	wantCounterexample(t, goRun(t, whileGo, "fn f(n Int) Int\n  requires n >= 0 && n < 4\n  ensures result == 0\n{\n  lib.halve(n)\n}\n", "f"), "", "ensures result == 0")
}

// A loop that may not end is said to, by its file and line, and what rests on
// it is not proved.
func TestALoopThatMayNotEndIsNotProved(t *testing.T) {
	t.Parallel()
	r := goRun(t, whileGo, "fn f(n Int) Int\n  requires n >= 0 && n < 10\n  ensures true\n{\n  lib.spin(n)\n}\n", "f")
	if r.Status != verify.Unknown || !strings.Contains(r.Violates, "the loop of lib.Spin at lib/lib.go:33 ends") || !strings.Contains(r.Detail, "may not end") {
		t.Errorf("got %+v", r)
	}
}

// What the body asks is asked at each iteration the run reaches, and a
// break and a continue end the iteration as in any loop.
func TestTheBodyOfALoopWithOnlyAConditionIsAskedWhereItRuns(t *testing.T) {
	t.Parallel()
	wantCounterexample(t, goRun(t, whileGo, "fn f(n Int, d Int) Int\n  requires n > -100 && n < 100 && d > -100 && d < 100\n  ensures true\n{\n  lib.divDown(n, d)\n}\n", "f"), "", "the divisor at lib/lib.go:52 is not zero (in lib.DivDown)")
	wantProved(t, goRun(t, whileGo, "fn f() Int\n  ensures result == 3\n{\n  lib.until(10)\n}\n", "f"))
	wantProved(t, goRun(t, whileGo, "fn f() Int\n  ensures result == 4\n{\n  lib.skip([1, -2, 3])\n}\n", "f"))
}

// A loop inside a loop with only a condition is refused, with the loop named.
func TestALoopInsideALoopWithOnlyAConditionIsRefused(t *testing.T) {
	t.Parallel()
	const nested = "func Nested(n int) int {\n\tc := 0\n\tfor n > 0 {\n\t\tfor i := range n {\n\t\t\tc += i\n\t\t}\n\t\tn /= 2\n\t}\n\treturn c\n}\n"
	_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + nested}, "amd64", "fn f(n Int) Int\n  ensures true\n{\n  lib.nested(n)\n}\n", "f")
	want := "lib/lib.go:5: a loop inside a loop with only a condition (in lib.Nested) is not supported yet"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
}

// The model of each loop with only a condition agrees with Go on generated
// inputs: its values, its panics and where they come.
func TestTheModelOfLoopsWithOnlyAConditionAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Halve", "lib.SumTo", "lib.Find", "lib.Drop", "lib.DivDown", "lib.Until", "lib.Skip"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + whileGo}, names...)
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
