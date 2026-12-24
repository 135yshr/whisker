package verify_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// appendParamGo holds Go functions that append to the slice they are given.
const appendParamGo = `import "encoding/json"

func Drain(xs []int) string {
	xs = append(xs, 1)
	for len(xs) > 0 {
		xs = xs[1:]
	}
	b, _ := json.Marshal(xs)
	return string(b)
}

func cut(xs []int) []int {
	xs = append(xs, 1)
	for len(xs) > 0 {
		xs = xs[1:]
	}
	return xs
}

func text(xs []int) string {
	b, _ := json.Marshal(xs)
	return string(b)
}

func Cut(a, b int) string { return text(cut([]int{a, b})) }

func Length(xs []int, x int) int {
	xs = append(xs, x)
	return len(xs)
}

func Last(xs []int, x int) int {
	xs = append(xs, x)
	return xs[len(xs)-1]
}

func Rest(xs []int, n int) int {
	xs = append(xs, 7, 8)
	xs = xs[n:]
	return len(xs)*100 + xs[0]
}

func Made(x int) int {
	ys := []int{x}
	ys = append(ys, x)
	return Last(ys, 5) + ys[1] + len(ys)
}
`

// A parameter may be appended to, and cut from its start: the example of
// issue 280, on an input written out, leaves an empty slice and not a nil one.
func TestAParameterIsAppendedTo(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"drained":    "fn f() String\n  ensures result == \"[]\"\n{\n  lib.drain([4, 5])\n}\n",
		"made in Go": "fn f() String\n  ensures result == \"[]\"\n{\n  lib.cut(1, 2)\n}\n",
		"length":     "fn f(xs List[Int], x Int) Int\n  requires len(xs) < 100\n  ensures result == len(xs) + 1\n{\n  lib.length(xs, x)\n}\n",
		"last":       "fn f(xs List[Int], x Int) Int\n  requires len(xs) < 100\n  ensures result == x\n{\n  lib.last(xs, x)\n}\n",
		"rest":       "fn f() Int\n  ensures result == 303\n{\n  lib.rest([1, 2, 3], 2)\n}\n",
		"from Go":    "fn f(x Int) Int\n  requires x > -100 && x < 100\n  ensures result == 5 + x + 2\n{\n  lib.made(x)\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wantProved(t, goRun(t, appendParamGo, src, "f"))
		})
	}
}

// The model of each agrees with Go.
func TestTheModelOfAppendsToAParameterAgreesWithGo(t *testing.T) {
	t.Parallel()
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + appendParamGo}, "lib.Drain", "lib.Cut", "lib.Length", "lib.Last", "lib.Rest", "lib.Made")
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

// A cut past the end is a panic of Go's, whatever room append left.
func TestACutPastTheEndIsNotProved(t *testing.T) {
	t.Parallel()
	r := goRun(t, appendParamGo, "fn f(n Int) Int\n  requires n >= 0 && n < 9\n  ensures true\n{\n  lib.rest([1], n)\n}\n", "f")
	if r.Status != verify.Counterexample {
		t.Errorf("got %s (%s), breaks %q", r.Status, r.Detail, r.Violates)
	}
}
