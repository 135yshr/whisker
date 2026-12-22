package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// sliceGo holds Go functions over slices that come from outside: they only
// read them.
const sliceGo = `type Line struct {
	Price, Qty int
}

func Find(xs []int, want int) int {
	for i, x := range xs {
		if x == want {
			return i
		}
	}
	return -1
}

func CanAllocate(stock []int, want int) bool {
	for i := range stock {
		if stock[i] >= want {
			return true
		}
	}
	return false
}

func First(xs []int) int {
	return xs[0]
}

func Count(xs []int) int {
	return len(xs)
}

func Small() int {
	xs := []int{3, 1, 2}
	var none []int
	return xs[1] + len(xs) + len(none)
}

func Expensive(lines []Line, limit int) bool {
	for _, l := range lines {
		if l.Price > limit {
			return true
		}
	}
	return false
}

func OverLimit(limit int) bool {
	return Expensive([]Line{{Price: 5, Qty: 1}, {Price: 2, Qty: 3}}, limit)
}

func Twice(xs []int) []int {
	return xs
}

func Rest(xs []int) int {
	ys := xs[1:]
	return len(ys)*100 + ys[0]
}

func Window(xs []int, i, j int) int {
	return len(xs[i:j])
}

func SumFrom(xs []int, i int) int {
	s := 0
	for _, x := range xs[i:] {
		s += x
	}
	return s
}

func Head(xs []int) int {
	return xs[:1][0] + len(xs[:])
}
`

// A search over a slice from outside is the first index where its body
// returns, as a search over integers is.
func TestASearchOverASliceIsProved(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, sliceGo, "fn f(xs List[Int], want Int) Int\n  ensures result >= -1 && result < len(xs)\n{\n  lib.find(xs, want)\n}\n", "f"))
	wantCounterexample(t, goRun(t, sliceGo, "fn f(xs List[Int], want Int) Int\n  ensures result >= 0\n{\n  lib.find(xs, want)\n}\n", "f"), "", "ensures result >= 0")
	wantProved(t, goRun(t, sliceGo, "fn f(stock List[Int], want Int) Bool\n  requires len(stock) > 1 && stock[1] >= want\n  ensures result\n{\n  lib.canAllocate(stock, want)\n}\n", "f"))
	wantCounterexample(t, goRun(t, sliceGo, "fn f(stock List[Int], want Int) Bool\n  requires len(stock) > 1\n  ensures result\n{\n  lib.canAllocate(stock, want)\n}\n", "f"), "", "ensures result")
}

// An index of a slice out of range panics in Go: it is an obligation, met by a
// requires that says the slice is long enough.
func TestAnIndexOfASliceIsAnObligation(t *testing.T) {
	t.Parallel()
	rep := goRun(t, sliceGo, "fn f(xs List[Int]) Int {\n  lib.first(xs)\n}\n", "f")
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Violates, "the index at lib/lib.go:") {
		t.Fatalf("got %s (%s), breaks %q", rep.Status, rep.Detail, rep.Violates)
	}
	wantProved(t, goRun(t, sliceGo, "fn f(xs List[Int]) Int\n  requires len(xs) > 0\n  ensures result == xs[0]\n{\n  lib.first(xs)\n}\n", "f"))
}

// len of a slice is the length of the list, a slice written out is its
// elements, and the zero value of a slice is empty.
func TestTheLengthAndLiteralsOfSlices(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, sliceGo, "fn f(xs List[Int]) Int\n  ensures result == len(xs)\n{\n  lib.count(xs)\n}\n", "f"))
	wantProved(t, goRun(t, sliceGo, "fn f() Int\n  ensures result == 4\n{\n  lib.small()\n}\n", "f"))
}

// A slice of structs is read element by element, with their fields.
func TestASliceOfStructsIsRead(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, sliceGo, "fn f(limit Int) Bool\n  requires limit < 5\n  ensures result\n{\n  lib.overLimit(limit)\n}\n", "f"))
	wantCounterexample(t, goRun(t, sliceGo, "fn f(limit Int) Bool\n  requires limit < 6\n  ensures result\n{\n  lib.overLimit(limit)\n}\n", "f"), "", "ensures result")
}

// A slice that comes back from Go may be nil, which crosses to Whisker as (),
// not as an empty list: a result that holds one is refused.
func TestASliceAsAResultIsRefused(t *testing.T) {
	t.Parallel()
	_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + sliceGo}, "amd64", "fn f(xs List[Int]) List[Int] {\n  lib.twice(xs)\n}\n", "f")
	want := "holds a Go slice, which is not supported: a nil slice comes back as ()"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
}

// The model of each function over slices agrees with Go on generated slices,
// the empty one and a slice of structs included.
func TestTheModelOfSlicesAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Find", "lib.CanAllocate", "lib.First", "lib.Count", "lib.Small", "lib.Expensive", "lib.Find", "lib.CanAllocate", "lib.First", "lib.Count", "lib.Small", "lib.Expensive", "lib.OverLimit", "lib.Twice", "lib.Rest", "lib.Window", "lib.SumFrom", "lib.Head"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + sliceGo}, names...)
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

// The elements of a slice written out are evaluated in the order they are
// written, as Go does: the first to panic is the first written.
func TestTheElementsOfASliceAreEvaluatedInOrder(t *testing.T) {
	t.Parallel()
	lib := "func A(n int) int {\n\treturn 1 / n\n}\n\nfunc B(n int) int {\n\treturn 1 << (n - 1)\n}\n\nfunc Pair(n int) int {\n\txs := []int{A(n), B(n)}\n\treturn xs[0]\n}\n"
	rep := goRun(t, lib, "fn f(n Int) Int\n  ensures true\n{\n  lib.pair(n)\n}\n", "f")
	wantCounterexample(t, rep, "", "the divisor at lib/lib.go:4 is not zero (in lib.A)")
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + lib}, "lib.Pair")
	m, err := verify.DiffGoWithin(funcs[0], run, z3, 7, verify.DefaultGoCases, diffTime)
	if err != nil {
		t.Fatal(err)
	}
	if m != nil {
		t.Errorf("%v", m)
	}
}

// A conversion between two slice types is read when their elements are one
// type to verify, and refused when they are not: two structs whose tags
// differ are two types.
func TestAConversionBetweenSlicesKeepsItsElements(t *testing.T) {
	t.Parallel()
	lib := "type A []struct {\n\tX int `a`\n}\n\ntype B []struct {\n\tX int `b`\n}\n\ntype C []int\n\nfunc Conv() int {\n\txs := A{{X: 1}}\n\tys := B(xs)\n\treturn len(ys)\n}\n\nfunc Same(xs []int) int {\n\treturn len(C(xs))\n}\n"
	wantProved(t, goRun(t, lib, "fn f(xs List[Int]) Int\n  ensures result == len(xs)\n{\n  lib.same(xs)\n}\n", "f"))
	_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + lib}, "amd64", "fn f() Int {\n  lib.conv()\n}\n", "f")
	want := "a Go conversion from"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
}

// A slice of a slice is its elements from one index up to another, which
// have to be in range.
func TestASliceOfASliceIsItsElements(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, sliceGo, "fn f(xs List[Int]) Int\n  requires len(xs) >= 2 && len(xs) < 100 && xs[1] >= 0 && xs[1] < 100\n  ensures result == (len(xs) - 1) * 100 + xs[1]\n{\n  lib.rest(xs)\n}\n", "f"))
	wantCounterexample(t, goRun(t, sliceGo, "fn f(xs List[Int]) Int\n  requires len(xs) < 100 && len(xs) >= 1\n  ensures true\n{\n  lib.rest(xs)\n}\n", "f"), "", "the index at lib/lib.go:58 is in range (in lib.Rest)")
	wantProved(t, goRun(t, sliceGo, "fn f(xs List[Int], i Int, j Int) Int\n  requires 0 <= i && i <= j && j <= len(xs)\n  ensures result == j - i\n{\n  lib.window(xs, i, j)\n}\n", "f"))
	wantLimit(t, goRun(t, sliceGo, "fn f(xs List[Int], i Int, j Int) Int\n  requires 0 <= i && i <= j\n  ensures true\n{\n  lib.window(xs, i, j)\n}\n", "f"), "the slice at lib/lib.go:62 ends within the length of what it slices (in lib.Window)")
	wantCounterexample(t, goRun(t, sliceGo, "fn f(xs List[Int], i Int, j Int) Int\n  requires 0 <= j && j < i\n  ensures true\n{\n  lib.window(xs, i, j)\n}\n", "f"), "", "the bounds of the slice at lib/lib.go:62 are in order (in lib.Window)")
	wantProved(t, goRun(t, sliceGo, "fn f(a Int, b Int, c Int) Int\n  requires a > -100 && a < 100 && b > -100 && b < 100 && c > -100 && c < 100\n  ensures result == b + c\n{\n  lib.sumFrom([a, b, c], 1)\n}\n", "f"))
	wantProved(t, goRun(t, sliceGo, "fn f(xs List[Int]) Int\n  requires len(xs) >= 1 && len(xs) < 100 && xs[0] > -100 && xs[0] < 100\n  ensures result == xs[0] + len(xs)\n{\n  lib.head(xs)\n}\n", "f"))
}
