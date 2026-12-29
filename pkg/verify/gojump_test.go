package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// jumpGo holds Go functions whose loops are no plain count up, or are left by
// a jump that is not a break or a continue of the innermost one.
const jumpGo = `func Down(xs []int) int {
	s := 0
	for i := len(xs) - 1; i >= 0; i-- {
		s = s*3 + xs[i]
	}
	return s
}

func Evens(n int) int {
	c := 0
	for i := 0; i < n; i += 2 {
		c++
	}
	return c
}

func Skips(xs []int) int {
	s := 0
	for i := 0; i < len(xs); i++ {
		if xs[i] == 1 {
			i++
			continue
		}
		s = s*3 + i
	}
	return s
}

func Pairs(xs []int) int {
	s := 0
	for i, j := 0, len(xs)-1; i < j; i, j = i+1, j-1 {
		s = s*5 + xs[i] - xs[j]
	}
	return s
}

func Marked(xs []int) int {
	n := 0
	for _, x := range xs {
		switch {
		case x < 0:
			if x == -1 {
				break
			}
			n += 10
		case x == 0:
			continue
		}
		n++
	}
	return n
}

func Grade(n int) int {
	g := 0
	switch {
	case n > 90:
		g++
		fallthrough
	case n > 80:
		g++
		if n == 85 {
			break
		}
		fallthrough
	case n > 70:
		g++
	default:
		g = -1
	}
	return g
}

func Distinct(xs []int) int {
	n := 0
outer:
	for i, x := range xs {
		for j := 0; j < i; j++ {
			if xs[j] == x {
				continue outer
			}
		}
		n++
	}
	return n
}

func FirstPair(xs []int, t int8) int {
	at := -1
search:
	for i := range xs {
		for j := range xs {
			if j > i && xs[i]+xs[j] == int(t) {
				at = i*10 + j
				break search
			}
		}
	}
	return at
}

func Half(xs []int) int {
	s := 0
	for i, x := range xs {
		if x < 0 {
			x = -x
		}
		i *= 2
		s = s*2 + x + i
	}
	return s
}

func Doubled(n int) int {
	ys := []int{n, 1, 2}
	for i := 0; i < len(ys); i++ {
		ys[i] *= 2
	}
	return ys[0] + ys[1] + ys[2]
}

func count(xs []int, v int) int {
	n := 0
	for _, x := range xs {
		if x == v {
			n++
		}
	}
	return n
}

func Most(xs []int) int {
	m := 0
	for _, x := range xs {
		if n := count(xs, x); n > m {
			m = n
		}
	}
	return m
}

func Tree(n int, xs []int) int {
	s := 0
	for _, x := range xs {
		s += x
	}
	if n <= 0 {
		return s
	}
	return s + Tree(n/2, xs)
}

func Wrong(n int) int {
	c := 0
	for i := 0; i != n; i += 2 {
		c++
	}
	return c
}
`

// The model of each of them agrees with Go on generated inputs.
func TestTheModelOfJumpsAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Down", "lib.Skips", "lib.Pairs", "lib.Marked", "lib.Grade", "lib.Distinct", "lib.FirstPair", "lib.Half", "lib.Doubled", "lib.Most", "lib.Tree"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + jumpGo}, names...)
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGo(f, run, z3, 7, verify.DefaultGoCases)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// What holds of them is proved, and what does not is not.
func TestALoopLeftByAJumpIsProvedOf(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ params, call, requires, holds, broken string }{
		"down":       {"", "lib.down([1, 2, 4])", "true", "result == 43", "result == 42"},
		"skips":      {"", "lib.skips([4, 1, 5, 6])", "true", "result == 3", "result == 11"},
		"pairs":      {"", "lib.pairs([7, 0, 4])", "true", "result == 3", "result == 7"},
		"grade":      {"n Int", "lib.grade(n)", "n > 85", "result >= 2 && result <= 3", "result == 3"},
		"marked":     {"n Int", "lib.marked([n, 0, -1])", "n < -1", "result == 12", "result == 11"},
		"distinct":   {"n Int", "lib.distinct([n, 3, n])", "n > 3", "result == 2", "result == 3"},
		"first pair": {"n Int", "lib.firstPair([1, n, 4], 5)", "n > 4", "result == 2", "result == 1"},
		"half":       {"n Int", "lib.half([n, 0])", "n > -5 && n < 0", "result == 2 - 2 * n", "result == 2 * n + 2"},
		"doubled":    {"n Int", "lib.doubled(n)", "n > -5 && n < 5", "result == 2 * n + 6", "result == n + 6"},
		"most":       {"n Int", "lib.most([n, 2, n])", "n > 2", "result == 2", "result == 1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "fn f(" + c.params + ") Int\n  requires " + c.requires + "\n  ensures %\n{\n  " + c.call + "\n}\n"
			wantProved(t, goRun(t, jumpGo, strings.Replace(src, "%", c.holds, 1), "f"))
			if r := goRun(t, jumpGo, strings.Replace(src, "%", c.broken, 1), "f"); r.Status == verify.Proved {
				t.Errorf("%s is proved", c.broken)
			}
		})
	}
}

// A loop whose step passes over what ends it may not end, and what rests on
// it is not proved; one that steps past its bound without an overflow does.
func TestALoopWhoseStepMayNotEndItIsNotProved(t *testing.T) {
	t.Parallel()
	r := goRun(t, jumpGo, "fn f(n Int) Int\n  requires n > 0 && n < 10\n  ensures true\n{\n  lib.wrong(n)\n}\n", "f")
	if r.Status == verify.Proved {
		t.Errorf("proved: %+v", r)
	}
	r = goRun(t, jumpGo, "fn f(n Int) Int\n  ensures true\n{\n  lib.evens(n)\n}\n", "f")
	if r.Status == verify.Proved {
		t.Errorf("a loop that an overflow keeps from ending is proved: %+v", r)
	}
}

// A lemma of a function that calls itself and has a loop is proved by
// induction, and a false one is not.
func TestALemmaOfAFunctionWithALoop(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, jumpGo, "fn tree(n Int, xs List[Int]) Int\n  requires len(xs) == 0\n  ensures result == 0\n{\n  lib.tree(n, xs)\n}\n", "tree"))
	if r := goRun(t, jumpGo, "fn tree(n Int, xs List[Int]) Int\n  requires len(xs) == 1\n  ensures result == 0\n{\n  lib.tree(n, xs)\n}\n", "tree"); r.Status == verify.Proved {
		t.Error("a false lemma was proved")
	}
}

// What verify does not carry says so, and is not proved.
func TestALoopVerifyDoesNotCarryIsNotProved(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ src, why string }{
		"a loop with only a condition in a loop": {"func F(n int) int {\n\ts := 0\n\tfor i := range 3 {\n\t\tfor s < i {\n\t\t\ts++\n\t\t}\n\t}\n\treturn s * n\n}", "a loop with only a condition inside a loop"},
		"a loop in a loop with only a condition": {"func F(n int) int {\n\ts := 0\n\tfor i := 3; i > 0; i-- {\n\t\tfor j := range i {\n\t\t\ts += j\n\t\t}\n\t}\n\treturn s * n\n}", "a loop inside a loop with only a condition"},
		"a call of one":                          {"func sum(i int) int {\n\ts := 0\n\tfor j := range i {\n\t\ts += j\n\t}\n\treturn s\n}\n\nfunc F(n int) int {\n\ts := 0\n\tfor i := 3; i > 0; i-- {\n\t\ts += sum(i)\n\t}\n\treturn s * n\n}", "a loop (in lib.sum) inside a loop with only a condition"},
		"a call of itself in a loop":             {"func F(n int) int {\n\tif n <= 0 {\n\t\treturn 0\n\t}\n\ts := 0\n\tfor i := range n {\n\t\ts += F(i)\n\t}\n\treturn s\n}", "which calls itself, and is in a loop"},
		"a jump and a return":                    {"func F(n int) int {\nouter:\n\tfor i := range 3 {\n\t\tfor j := range 3 {\n\t\t\tif i+j == n {\n\t\t\t\treturn 1\n\t\t\t}\n\t\t\tif i*j == n {\n\t\t\t\tcontinue outer\n\t\t\t}\n\t\t}\n\t}\n\treturn 0\n}", "is left by a break or a continue of what it is inside of, and also returns"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + c.src + "\n"}, "amd64", "fn f(n Int) Int {\n  lib.f(n)\n}\n", "f")
			if err == nil || !strings.Contains(err.Error(), c.why) {
				t.Errorf("got %v, want %q", err, c.why)
			}
		})
	}
}
