package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// writeGo holds Go functions that make slices and write to them.
const writeGo = `func Pair(a, b int) int {
	xs := []int{0, 0}
	xs[0] = a
	xs[1] += b
	return xs[0] - xs[1]
}

func Put(i, v int) int {
	xs := []int{1, 2, 3}
	xs[i] = v
	return xs[0] + xs[1] + xs[2]
}

func Build(a, b int) int {
	var xs []int
	xs = append(xs, a)
	xs = append(xs, b, a)
	return len(xs)*100 + xs[1]
}

func Squares(n int8) []int {
	var xs []int
	for i := int8(0); i < n; i++ {
		xs = append(xs, int(i)*int(i))
	}
	return xs
}

func ThirdSquare() int {
	return Squares(4)[2]
}

func Positives(xs []int) int {
	var out []int
	for _, x := range xs {
		if x > 0 {
			out = append(out, x)
		}
	}
	return len(out)
}

func Bump(n int8) int {
	xs := []int{5, 5, 5}
	for i := int8(0); i < n; i++ {
		xs[i]++
	}
	return xs[0] + xs[2]
}

func Sum(xs []int) int {
	s := 0
	for _, x := range xs {
		s += x
	}
	return s
}

func Allocate(stock []int, want int) []int {
	var take []int
	for _, s := range stock {
		n := s
		if n > want {
			n = want
		}
		take = append(take, n)
		want -= n
	}
	return take
}

func Allocated(a, b, want int) int {
	return Sum(Allocate([]int{a, b}, want))
}
`

// A slice made in the function may be written to and appended to: the
// writes are what Go leaves in it.
func TestASliceMadeInTheFunctionIsWritten(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, writeGo, "fn f(a Int, b Int) Int\n  requires a > -100 && a < 100 && b > -100 && b < 100\n  ensures result == a - b\n{\n  lib.pair(a, b)\n}\n", "f"))
	wantProved(t, goRun(t, writeGo, "fn f(i Int, v Int) Int\n  requires i >= 0 && i < 3 && v > -100 && v < 100\n  ensures result == 6 - (i + 1) + v\n{\n  lib.put(i, v)\n}\n", "f"))
	wantCounterexample(t, goRun(t, writeGo, "fn f(i Int, v Int) Int\n  requires i >= 0 && i <= 3 && v > -100 && v < 100\n  ensures true\n{\n  lib.put(i, v)\n}\n", "f"), "", "the index at lib/lib.go:12 is in range (in lib.Put)")
	wantProved(t, goRun(t, writeGo, "fn f(a Int, b Int) Int\n  requires a > -100 && a < 100 && b > -100 && b < 100\n  ensures result == 300 + b\n{\n  lib.build(a, b)\n}\n", "f"))
	wantProved(t, goRun(t, writeGo, "fn f() Int\n  ensures result == 4\n{\n  lib.thirdSquare()\n}\n", "f"))
	wantProved(t, goRun(t, writeGo, "fn f(x Int) Int\n  ensures result == (if x > 0 { 2 } else { 1 })\n{\n  lib.positives([x, 1])\n}\n", "f"))
}

// A write in a loop is asked to be in range at every iteration.
func TestAWriteInALoopIsInRange(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, writeGo, "fn f(n Int) Int\n  requires n >= 0 && n <= 3\n  ensures result == 10 + (if n == 3 { 2 } else if n >= 1 { 1 } else { 0 })\n{\n  lib.bump(n)\n}\n", "f"))
	wantCounterexample(t, goRun(t, writeGo, "fn f(n Int) Int\n  requires n >= 0 && n <= 4\n  ensures true\n{\n  lib.bump(n)\n}\n", "f"), "n = 4", "the index at lib/lib.go:48 is in range (in lib.Bump)")
}

// Stock is allocated from each bin in turn: what is taken is what was
// wanted, when the bins hold enough.
func TestStockIsAllocated(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, writeGo, "fn f(a Int, b Int, want Int) Int\n  requires a >= 0 && a < 1000 && b >= 0 && b < 1000 && want >= 0 && want <= a + b\n  ensures result == want\n{\n  lib.allocated(a, b, want)\n}\n", "f"))
	wantCounterexample(t, goRun(t, writeGo, "fn f(a Int, b Int, want Int) Int\n  requires a >= 0 && a < 1000 && b >= 0 && b < 1000 && want >= 0\n  ensures result == want\n{\n  lib.allocated(a, b, want)\n}\n", "f"), "", "ensures result == want")
}

// The model of each function that writes slices agrees with Go.
func TestTheModelOfWritesAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Pair", "lib.Put", "lib.Build", "lib.Squares", "lib.ThirdSquare", "lib.Positives", "lib.Bump", "lib.Allocate", "lib.Allocated"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + writeGo}, names...)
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

// makeGo holds Go functions that make slices of a length.
const makeGo = `func Filled(n int8, i int8) int {
	xs := make([]int, n)
	xs[i] = 7
	return xs[i] + xs[0] + len(xs)
}

func Huge(n int) int {
	return len(make([]int, n))
}

func Counts(xs []int) int {
	seen := make([]int, 3)
	for _, x := range xs {
		if x >= 0 && x < 3 {
			seen[x]++
		}
	}
	return seen[0]*100 + seen[1]*10 + seen[2]
}
`

// make([]T, n) is n zero values: n has to be neither negative nor more than
// Go can allocate.
func TestMakeIsZeroValues(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, makeGo, "fn f(n Int, i Int) Int\n  requires n > 0 && n < 100 && i > 0 && i < n\n  ensures result == 7 + n\n{\n  lib.filled(n, i)\n}\n", "f"))
	wantCounterexample(t, goRun(t, makeGo, "fn f(n Int, i Int) Int\n  requires n > -100 && n < 100 && i == 0\n  ensures true\n{\n  lib.filled(n, i)\n}\n", "f"), "", "the length made at lib/lib.go:4 is not negative (in lib.Filled)")
	wantProved(t, goRun(t, makeGo, "fn f(a Int, b Int) Int\n  requires a >= 0 && a < 3 && b >= 0 && b < 3 && a != b\n  ensures result == (if a == 0 || b == 0 { 100 } else { 0 }) + (if a == 1 || b == 1 { 10 } else { 0 }) + (if a == 2 || b == 2 { 1 } else { 0 })\n{\n  lib.counts([a, b])\n}\n", "f"))
	wantLimit(t, goRun(t, makeGo, "fn f(n Int) Int\n  requires n >= 0\n  ensures true\n{\n  lib.huge(n)\n}\n", "f"), "the length made at lib/lib.go:10 is at most 4294967296, which every target allocates (in lib.Huge)")
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + makeGo}, "lib.Filled", "lib.Counts")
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

// Go panics on a slice whose bytes pass what it allocates, which is less on a
// 32-bit target and for larger elements: make asks for no more than that.
func TestMakeIsLimitedByWhatTheTargetAllocates(t *testing.T) {
	t.Parallel()
	files := func() map[string]string {
		return map[string]string{"lib/lib.go": "package lib\n\ntype P struct{ A, B, C int64 }\n\nfunc Words(n int) int { return len(make([]int64, n)) }\n\nfunc Points(n int) int { return len(make([]P, n)) }\n"}
	}
	wantLimit(t, goRunFiles(t, files(), "386", "fn f(n Int) Int\n  requires n >= 0 && n < 2147483647\n  ensures true\n{\n  lib.words(n)\n}\n", "f"),
		"the length made at lib/lib.go:5 is at most 268435455, which every target allocates (in lib.Words)")
	wantProved(t, goRunFiles(t, files(), "386", "fn f(n Int) Int\n  requires n >= 0 && n <= 268435455\n  ensures result == n\n{\n  lib.words(n)\n}\n", "f"))
	wantLimit(t, goRunFiles(t, files(), "386", "fn f(n Int) Int\n  requires n >= 0 && n <= 268435455\n  ensures true\n{\n  lib.points(n)\n}\n", "f"),
		"the length made at lib/lib.go:7 is at most 89478485, which every target allocates (in lib.Points)")
	wantProved(t, goRunFiles(t, files(), "amd64", "fn f(n Int) Int\n  requires n >= 0 && n <= 4294967296\n  ensures result == n\n{\n  lib.points(n)\n}\n", "f"))
}

// A make of a negative length, and a slice whose bounds are out of order,
// are confirmed and reported when the function also calls a fn of its own,
// whose contract the counterexample rests on. A make longer than the model
// allows, or a slice past the length, is not: Go may make the one, and the
// other may be within the capacity, which the model does not have.
func TestMakeAndSliceAreConfirmedPastAHelper(t *testing.T) {
	t.Parallel()
	const helper = "fn same(n Int) Int\n  ensures result == n\n{\n  n\n}\n\n"
	wantCounterexample(t, goRun(t, makeGo, helper+"fn f(n Int) Int\n  requires n < 0\n  ensures true\n{\n  lib.huge(same(n))\n}\n", "f"), "", "the length made at lib/lib.go:10 is not negative (in lib.Huge)")
	if rep := goRun(t, makeGo, helper+"fn f(n Int) Int\n  requires n >= 0\n  ensures true\n{\n  lib.huge(same(n))\n}\n", "f"); rep.Status != verify.Unknown || rep.Violates != "the length made at lib/lib.go:10 is at most 4294967296, which every target allocates (in lib.Huge)" {
		t.Errorf("got %s (%s), breaks %q", rep.Status, rep.Detail, rep.Violates)
	}
	const cutGo = "func Cut(xs []int, i int, j int) int {\n\treturn len(xs[i:j])\n}\n"
	wantCounterexample(t, goRun(t, cutGo, helper+"fn f(xs List[Int], i Int, j Int) Int\n  requires 0 <= j && j < i\n  ensures true\n{\n  lib.cut(xs, same(i), j)\n}\n", "f"), "", "the bounds of the slice at lib/lib.go:4 are in order (in lib.Cut)")
	if rep := goRun(t, cutGo, helper+"fn f(xs List[Int], i Int, j Int) Int\n  requires 0 <= i && i <= j\n  ensures true\n{\n  lib.cut(xs, i, same(j))\n}\n", "f"); rep.Status != verify.Unknown || rep.Violates != "the slice at lib/lib.go:4 ends within the length of what it slices (in lib.Cut)" {
		t.Errorf("got %s (%s), breaks %q", rep.Status, rep.Detail, rep.Violates)
	}
}

// A slice of a slice may end past its length and within its capacity, which
// Go allows and the model does not have: an input that does is not compared,
// and the rest agree with Go.
func TestASlicePastTheLengthIsNotCompared(t *testing.T) {
	t.Parallel()
	src := "package lib\n\nfunc Regrow(n int) int {\n\txs := []int{1, 2}\n\tys := xs[:0]\n\tzs := ys[:n]\n\treturn len(zs)\n}\n"
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": src}, "lib.Regrow")
	m, err := verify.DiffGoWithin(funcs[0], run, z3, 7, verify.DefaultGoCases, diffTime)
	if err != nil {
		t.Fatal(err)
	}
	if m != nil {
		t.Errorf("%v", m)
	}
}

// An input past a limit of the model is unknown, and does not hide a real
// panic further on: here a division by zero.
func TestALimitOfTheModelHidesNoPanicAfterIt(t *testing.T) {
	t.Parallel()
	const bothGo = "func Both(n int) int {\n\txs := make([]int, n)\n\treturn 10 / (len(xs) - 1)\n}\n"
	wantCounterexample(t, goRun(t, bothGo, "fn f(n Int) Int\n  requires n >= 0\n  ensures true\n{\n  lib.both(n)\n}\n", "f"), "n = 1", "the divisor at lib/lib.go:5 is not zero (in lib.Both)")
}

// A slice past the length in a loop gives way to a panic in the loop, which Go
// stops at whichever index it passes the length; and a comparison that leaves
// out every input says so rather than agree.
func TestALimitInALoopGivesWayToAPanic(t *testing.T) {
	t.Parallel()
	src := "package lib\n\nfunc G(n int) int {\n\txs := []int{1, 2, 3, 4}\n\tys := xs[:1]\n\ts := 0\n\tfor i := 0; i < 3; i++ {\n\t\ts += len(ys[:i])\n\t\ts += 10 / (n - i)\n\t}\n\treturn s\n}\n\nfunc F(n uint8) int {\n\tvar xs []int\n\treturn len(xs[:int(n)+1])\n}\n"
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": src}, "lib.G", "lib.F")
	if m, err := verify.DiffGoWithin(funcs[0], run, z3, 7, verify.DefaultGoCases, diffTime); err != nil || m != nil {
		t.Errorf("lib.G: %v %v", m, err)
	}
	if _, err := verify.DiffGoWithin(funcs[1], run, z3, 7, verify.DefaultGoCases, diffTime); err == nil || !strings.Contains(err.Error(), "so none was compared") {
		t.Errorf("lib.F: got %v", err)
	}
}
