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
`

// A search over a slice from outside is the first index where its body
// returns, as a search over integers is.
func TestASearchOverASliceIsProved(t *testing.T) {
	wantProved(t, goRun(t, sliceGo, "fn f(xs List[Int], want Int) Int\n  ensures result >= -1 && result < len(xs)\n{\n  lib.find(xs, want)\n}\n", "f"))
	wantCounterexample(t, goRun(t, sliceGo, "fn f(xs List[Int], want Int) Int\n  ensures result >= 0\n{\n  lib.find(xs, want)\n}\n", "f"), "", "ensures result >= 0")
	wantProved(t, goRun(t, sliceGo, "fn f(stock List[Int], want Int) Bool\n  requires len(stock) > 1 && stock[1] >= want\n  ensures result\n{\n  lib.canAllocate(stock, want)\n}\n", "f"))
	wantCounterexample(t, goRun(t, sliceGo, "fn f(stock List[Int], want Int) Bool\n  requires len(stock) > 1\n  ensures result\n{\n  lib.canAllocate(stock, want)\n}\n", "f"), "", "ensures result")
}

// An index of a slice out of range panics in Go: it is an obligation, met by a
// requires that says the slice is long enough.
func TestAnIndexOfASliceIsAnObligation(t *testing.T) {
	rep := goRun(t, sliceGo, "fn f(xs List[Int]) Int {\n  lib.first(xs)\n}\n", "f")
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Violates, "the index at lib/lib.go:") {
		t.Fatalf("got %s (%s), breaks %q", rep.Status, rep.Detail, rep.Violates)
	}
	wantProved(t, goRun(t, sliceGo, "fn f(xs List[Int]) Int\n  requires len(xs) > 0\n  ensures result == xs[0]\n{\n  lib.first(xs)\n}\n", "f"))
}

// len of a slice is the length of the list, a slice written out is its
// elements, and the zero value of a slice is empty.
func TestTheLengthAndLiteralsOfSlices(t *testing.T) {
	wantProved(t, goRun(t, sliceGo, "fn f(xs List[Int]) Int\n  ensures result == len(xs)\n{\n  lib.count(xs)\n}\n", "f"))
	wantProved(t, goRun(t, sliceGo, "fn f() Int\n  ensures result == 4\n{\n  lib.small()\n}\n", "f"))
}

// A slice of structs is read element by element, with their fields.
func TestASliceOfStructsIsRead(t *testing.T) {
	wantProved(t, goRun(t, sliceGo, "fn f(limit Int) Bool\n  requires limit < 5\n  ensures result\n{\n  lib.overLimit(limit)\n}\n", "f"))
	wantCounterexample(t, goRun(t, sliceGo, "fn f(limit Int) Bool\n  requires limit < 6\n  ensures result\n{\n  lib.overLimit(limit)\n}\n", "f"), "", "ensures result")
}

// A slice that comes back from Go may be nil, which crosses to Whisker as (),
// not as an empty list: a result that holds one is refused.
func TestASliceAsAResultIsRefused(t *testing.T) {
	_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + sliceGo}, "amd64", "fn f(xs List[Int]) List[Int] {\n  lib.twice(xs)\n}\n", "f")
	want := "holds a Go slice, which is not supported: a nil slice comes back as ()"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
}

// The model of each function over slices agrees with Go on generated slices,
// the empty one and a slice of structs included.
func TestTheModelOfSlicesAgreesWithGo(t *testing.T) {
	names := []string{"lib.Find", "lib.CanAllocate", "lib.First", "lib.Count", "lib.Small", "lib.Expensive", "lib.Find", "lib.CanAllocate", "lib.First", "lib.Count", "lib.Small", "lib.Expensive", "lib.OverLimit", "lib.Twice"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + sliceGo}, names...)
	for i, f := range funcs {
		m, err := verify.DiffGo(f, run, z3, 7, verify.DefaultGoCases)
		if err != nil {
			t.Fatalf("%s: %v", names[i], err)
		}
		if m != nil {
			t.Errorf("%v", m)
		}
	}
}
