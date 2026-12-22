package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// arrayGo holds Go functions over arrays: values that are copied, written to
// and read, and that cross to Whisker as lists of their length.
const arrayGo = `type Box struct {
	Name string
	Dims [3]int
}

func Sum(a [3]int) int {
	s := 0
	for _, x := range a {
		s += x
	}
	return s
}

func At(a [3]int, i int) int {
	return a[i]
}

func Len() int {
	var a [4]bool
	return len(a)
}

func Made(n int) [3]int {
	return [3]int{n, n + 1}
}

func Set(a [3]int, n int) [3]int {
	b := a
	b[1] = n
	b[2] += a[1]
	return b
}

func Copied(n int) int {
	a := [2]int{n, n}
	b := a
	b[0] = 0
	return a[0] - b[0]
}

func Zero() Box {
	var b Box
	return b
}

func Volume(b Box) int {
	return b.Dims[0] * b.Dims[1] * b.Dims[2]
}

func MakeBox(n int) Box {
	return Box{Name: "box", Dims: [3]int{n, 2, 3}}
}

func Empty() [0][2]int {
	var a [0][2]int
	return a
}

func Grid() [2][2]int {
	g := [2][2]int{{1, 2}}
	g[1] = [2]int{3, 4}
	return g
}
`

// An array is a value: a copy written to leaves the array it was copied from
// as it was, and its zero value and a literal that leaves elements out have
// zeros.
func TestArraysAreValues(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, arrayGo, "fn f(n Int) Int\n  ensures result == n\n{\n  lib.copied(n)\n}\n", "f"))
	wantProved(t, goRun(t, arrayGo, "fn f() Int\n  ensures result == 4\n{\n  lib.len()\n}\n", "f"))
	wantProved(t, goRun(t, arrayGo, "fn f(n Int) List[Int]\n  requires n > -100 && n < 100\n  ensures result == [n, n + 1, 0]\n{\n  lib.made(n)\n}\n", "f"))
	wantProved(t, goRun(t, arrayGo, "fn f(a Int, b Int, c Int, n Int) List[Int]\n  requires a > -100 && a < 100 && b > -100 && b < 100 && c > -100 && c < 100\n  ensures result == [a, n, c + b]\n{\n  lib.set([a, b, c], n)\n}\n", "f"))
	wantProved(t, goRun(t, arrayGo, "fn f(a Int, b Int, c Int) Int\n  requires a > -100 && a < 100 && b > -100 && b < 100 && c > -100 && c < 100\n  ensures result == a + b + c\n{\n  lib.sum([a, b, c])\n}\n", "f"))
}

// A list handed to an array parameter has to be of its length, as the bridge
// refuses another; an index out of range is an obligation, as for a slice.
func TestAnArrayParameterTakesAListOfItsLength(t *testing.T) {
	t.Parallel()
	wantCounterexample(t, goRun(t, arrayGo, "fn f(xs List[Int]) Int\n  ensures true\n{\n  lib.sum(xs)\n}\n", "f"), "", "the argument xs has 3 elements, the length of [3]int, the type of parameter a of lib.Sum (lib/lib.go:8)")
	wantProved(t, goRun(t, arrayGo, "fn f(xs List[Int]) Int\n  requires len(xs) == 3\n  ensures true\n{\n  lib.sum(xs)\n}\n", "f"))
	rep := goRun(t, arrayGo, "fn f(i Int) Int\n  ensures true\n{\n  lib.at([1, 2, 3], i)\n}\n", "f")
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Violates, "the index at lib/lib.go:") {
		t.Fatalf("got %s (%s), breaks %q", rep.Status, rep.Detail, rep.Violates)
	}
	wantProved(t, goRun(t, arrayGo, "fn f(i Int) Int\n  requires i >= 0 && i < 3\n  ensures result == i + 1\n{\n  lib.at([1, 2, 3], i)\n}\n", "f"))
}

// The model of each function over arrays agrees with Go on generated arrays.
func TestTheModelOfArraysAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Sum", "lib.At", "lib.Len", "lib.Made", "lib.Set", "lib.Copied", "lib.Zero", "lib.Volume", "lib.MakeBox", "lib.Grid", "lib.Empty"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + arrayGo}, names...)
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
