package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// recGo holds Go functions that call themselves.
const recGo = `// Depth is the depth of node i of a binary tree laid out in an array, the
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

const depthLemma = "fn depth(i Int) Int\n  requires i >= 0\n  ensures result >= 0 && result <= i\n{\n  lib.depth(i)\n}\n\n"

// A lemma of a Go function that calls itself is proved by induction: each call
// of itself has a measure that falls, satisfies the requires, and returns what
// the ensures says.
func TestALemmaIsProvedByInduction(t *testing.T) {
	t.Parallel()
	rep := goRun(t, recGo, depthLemma, "depth")
	wantProved(t, rep)
	if rep.Induction != "lib.Depth" || rep.Measure != "i" {
		t.Errorf("induction %q on %q", rep.Induction, rep.Measure)
	}
	wantProved(t, goRun(t, recGo, "fn sum(xs List[Int]) Int\n  ensures (len(xs) == 0) == (len(xs) == 0)\n{\n  lib.sum(xs)\n}\n", "sum"))
	// Through a function of its cycle, the call is of itself again.
	wantProved(t, goRun(t, recGo, "fn isEven(n Int) Bool\n  requires n >= 0\n  ensures result == (n % 2 == 0)\n{\n  lib.isEven(n)\n}\n", "isEven"))
}

// Where the parameter the first call changes is not the one that falls,
// another measure is found, one that rises among them.
func TestALemmaIsProvedOnAnotherMeasure(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ src, fn, measure string }{
		{"fn gcd(a Int, b Int) Int\n  requires a >= 0 && b >= 0\n  ensures result >= 0\n{\n  lib.gcd(a, b)\n}\n", "gcd", "b"},
		{"fn up(n Int) Int\n  requires n >= 0\n  ensures result >= 100\n{\n  lib.up(n)\n}\n", "up", "n"},
	} {
		rep := goRun(t, recGo, c.src, c.fn)
		wantProved(t, rep)
		if rep.Measure != c.measure {
			t.Errorf("%s: measure %q, want %q", c.fn, rep.Measure, c.measure)
		}
	}
	if rep := goRun(t, recGo, "fn gcd(a Int, b Int) Int\n  requires a >= 0 && b >= 0\n  ensures result <= 5\n{\n  lib.gcd(a, b)\n}\n", "gcd"); rep.Status == verify.Proved {
		t.Error("a false lemma was proved")
	}
}

// A lemma whose ensures does not hold is not proved.
func TestAFalseLemmaIsNotProved(t *testing.T) {
	t.Parallel()
	rep := goRun(t, recGo, "fn depth(i Int) Int\n  requires i >= 0\n  ensures result < i\n{\n  lib.depth(i)\n}\n", "depth")
	if rep.Status == verify.Proved {
		t.Fatal("proved")
	}
}

// A call that does not make the measure fall fails: recursion that may not
// stop proves nothing.
func TestRecursionThatDoesNotFallIsNotProved(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ src, fn, breaks string }{
		{"fn same(n Int) Int\n  ensures result == 0\n{\n  lib.same(n)\n}\n", "same", "the call of lib.Same at lib/lib.go:25 is not on what lib.Same was given"},
		{"fn near(n Int) Int\n  requires n >= -100 && n <= 100\n  ensures result == 100\n{\n  lib.near(n)\n}\n", "near", "the call of lib.Near at lib/lib.go:58 decreases n"},
	} {
		rep := goRun(t, recGo, c.src, c.fn)
		if rep.Status != verify.Counterexample || !strings.Contains(rep.Violates, c.breaks) {
			t.Errorf("%s: got %s (%s), breaks %q", c.fn, rep.Status, rep.Detail, rep.Violates)
		}
	}
}

// A call of a Go function that calls itself, elsewhere, stands for what its
// lemmas say; with none, it is refused.
func TestACallOfARecursiveGoFunctionRestsOnItsLemma(t *testing.T) {
	t.Parallel()
	theorem := "fn twice(i Int) Int\n  requires i >= 0 && i < 1000\n  ensures result <= 2 * i\n{\n  lib.twice(i)\n}\n"
	rep := goRun(t, recGo, depthLemma+theorem, "twice")
	wantProved(t, rep)
	if strings.Join(rep.Lemmas, ", ") != "depth (of lib.Depth)" {
		t.Errorf("lemmas %q", rep.Lemmas)
	}
	// Past the lemma's requires, the call is not known to be right.
	rep = goRun(t, recGo, depthLemma+"fn twice(i Int) Int\n  requires i < 1000\n  ensures true\n{\n  lib.twice(i)\n}\n", "twice")
	if rep.Status == verify.Proved || !strings.Contains(rep.Violates, "satisfies the requires of the lemma depth") {
		t.Errorf("got %s (%s), breaks %q", rep.Status, rep.Detail, rep.Violates)
	}
	_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + recGo}, "amd64", theorem, "twice")
	if err == nil || !strings.Contains(err.Error(), "lib.Depth calls itself, and no fn is a lemma of it") {
		t.Errorf("without a lemma: %v", err)
	}
	// IsOdd has none, but is expanded, and its call of IsEven has one. (A fn
	// whose body is lib.isOdd(n) alone would be a lemma of IsOdd.)
	isEven := "fn isEven(n Int) Bool\n  requires n >= 0\n  ensures result == (n % 2 == 0)\n{\n  lib.isEven(n)\n}\n\n"
	rep = goRun(t, recGo, isEven+"fn isOdd(n Int) Bool\n  requires n > 0\n  ensures result == (n % 2 == 1)\n{\n  lib.isOdd(n) && true\n}\n", "isOdd")
	wantProved(t, rep)
	if strings.Join(rep.Lemmas, ", ") != "isEven (of lib.IsEven)" {
		t.Errorf("lemmas %q", rep.Lemmas)
	}
}

// The model of a function that calls itself agrees with Go on the inputs it
// works out.
func TestTheModelOfRecursionAgreesWithGo(t *testing.T) {
	t.Parallel()
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + recGo}, "lib.Depth", "lib.Twice", "lib.Sum", "lib.IsEven")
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

// A fn that is a lemma and is also called directly is a contract the
// counterexample rests on, whatever it reads: its input is confirmed before
// it is reported.
func TestADirectCallOfALemmaIsConfirmed(t *testing.T) {
	t.Parallel()
	const countGo = "func Count(n int) int {\n\tif n <= 0 {\n\t\treturn 0\n\t}\n\treturn Count(n-1) + 1\n}\n"
	src := "fn count(n Int) Int\n  requires n >= 0\n  ensures result >= 0\n{\n  lib.count(n)\n}\n\n" +
		"fn t(n Int) Int\n  requires n >= 0 && n < 10\n  ensures result == n\n{\n  a := lib.count(n)\n  count(n)\n}\n"
	if rep := goRun(t, countGo, src, "t"); rep.Status == verify.Counterexample {
		t.Fatalf("a counterexample that rests on the contract of count was not confirmed: %+v", rep)
	}
}

// An input that panics before a call goes too deep is compared with Go: the
// cut is only where a run gets to it (n = 0 divides by zero first).
func TestAPanicBeforeTheCutIsCompared(t *testing.T) {
	t.Parallel()
	const invGo = "package lib\n\nfunc Inv(n int) int {\n\tx := 100 / n\n\treturn Inv(n) + x\n}\n"
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": invGo}, "lib.Inv")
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

// A panic in a loop before the cut is not taken to say where a run goes: the
// loop's variables are free in the model, and an input that recurses past the
// cut is not compared with a model cut there.
func TestAPanicInALoopBeforeTheCutIsNotTakenToStopARun(t *testing.T) {
	t.Parallel()
	const src = "package lib\n\nfunc R(n int) int {\n\tif n <= 0 {\n\t\treturn 0\n\t}\n\treturn R(n-1) + 1\n}\n\nfunc F(k int, n int) int {\n\ts := 1\n\tfor i := 0; i < 3; i++ {\n\t\ts = s + 100/s\n\t}\n\tif n > 40 {\n\t\tn = 40\n\t}\n\treturn s + R(n)\n}\n"
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": src}, "lib.F")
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
