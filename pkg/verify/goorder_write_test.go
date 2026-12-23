package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/runtime/rt"
)

// gc evaluates the two sides of a write to an element in an order of its own
// (cmd/compile/internal/walk, assign.go). What it has to compute of the index,
// a sum or a conversion, it computes before the value; what only reads, an
// index, a field or a pointer, it leaves until after the value. So
// ys[zs[j]] = 10/d stops at the division and ys[zs[j]+0] = 10/d at the index.
//
// And an array ranged over with no second variable is evaluated only where it
// holds a call, a builtin that is not constant included: then all of it is,
// the index too. A second variable that is _ evaluates it as any range does.
const writeOrderGo = `func F(i int) int { return i }

func arrays() [2][3]int { return [2][3]int{} }

func SetIndex(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[zs[j]] = 10 / d
	return ys[0]
}

func SetNested(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[zs[zs[j]]] = 10 % d
	return ys[0]
}

func SetSum(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[zs[j]+0] = 10 / d
	return ys[0]
}

func SetConverted(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[int(int8(zs[j]))] = 10 / d
	return ys[0]
}

func SetNegated(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[-zs[j]] = 10 / d
	return ys[0]
}

func SetQuotient(d, j, k int) int {
	ys := []int{1, 2}
	ys[1/d] = ys[k]
	return ys[0]
}

func SetLen(d, j, k int) int {
	g := [2][3]int{}
	ys := []int{1, 2, 3, 4}
	ys[len(g[j+F(0)])] = 10 / d
	return ys[0]
}

func SetCall(d, j, k int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[zs[F(j)]] = 10 / d
	return ys[0]
}

func SetArray(d, j, k int) int {
	zs := []int{0}
	a := [2]int{}
	a[zs[j]] = 10 / d
	return a[0]
}

func SetArraySum(d, j, k int) int {
	zs := []int{0}
	a := [2]int{}
	a[zs[j]+0] = 10 / d
	return a[0]
}

func AddElement(d, j, k int) int {
	ys := []int{1, 2}
	ys[j] += 10 / d
	return ys[0]
}

func IncElement(d, j, k int) int {
	ys := []int{1, 2}
	ys[j]++
	return ys[0] + 10/d
}

func LenElement(d, j, k int) int {
	g := [2][3]int{}
	return len(g[j])
}

func LenCall(d, j, k int) int {
	g := [2][3]int{}
	return len(g[F(j)])
}

func LenResult(d, j, k int) int { return len(arrays()[j]) }

func LenAfter(d, j, k int) int {
	g := [2][3]int{}
	return 1/d + len(g[F(j)])
}

func RangeElement(d, j, k int) int {
	g := [2][3]int{}
	n := 0
	for i := range g[j] {
		n += i
	}
	return n
}

func RangeQuotient(d, j, k int) int {
	g := [2][3]int{}
	n := 0
	for i, _ := range g[1/d] {
		n += i
	}
	return n
}

func RangeBlank(d, j, k int) int {
	g := [2][3]int{}
	n := 0
	for i, _ := range g[j] {
		n += i
	}
	return n
}

func RangeKey(d, j, k int) int {
	g := [2][3]int{}
	n := 0
	for i := range g[1/d] {
		n += i
	}
	return n
}

func RangeConverted(d, j, k int) int {
	g := [2][3]int{}
	n := 0
	for i := range g[int(uint8(j))] {
		n += i
	}
	return n
}

func RangeCall(d, j, k int) int {
	g := [2][3]int{}
	n := 0
	for i := range g[F(j)] {
		n += i
	}
	return n
}

func RangeResult(d, j, k int) int {
	n := 0
	for i := range arrays()[j] {
		n += i
	}
	return n
}

func RangeSliced(d, j, k int) int {
	g := [2][3]int{}
	ys := []int{1}
	n := 0
	for i := range g[len(ys[k:])] {
		n += i
	}
	return n
}
`

var writeOrderFuncs = []string{
	"SetIndex", "SetNested", "SetSum", "SetConverted", "SetNegated", "SetQuotient", "SetLen", "SetCall", "SetArray", "SetArraySum",
	"AddElement", "IncElement", "LenElement", "LenCall", "LenResult", "LenAfter",
	"RangeElement", "RangeQuotient", "RangeBlank", "RangeKey", "RangeConverted", "RangeCall", "RangeResult", "RangeSliced",
}

func TestTheModelStopsAWriteAndAnArrayLenWhereGoDoes(t *testing.T) {
	t.Parallel()
	names := make([]string, len(writeOrderFuncs))
	for i, n := range writeOrderFuncs {
		names[i] = "lib." + n
	}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + writeOrderGo}, names...)
	for _, f := range funcs {
		if f.Name == "F" || f.Name == "arrays" {
			continue
		}
		t.Run(f.Name, func(t *testing.T) {
			m, err := verify.DiffGo(f, run, z3, 7, verify.DefaultGoCases)
			if err != nil {
				t.Fatal(err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// len(g[f()]) of an array does stop on an index out of range, as gc's program
// does, and the proof names it.
func TestTheCounterexampleNamesTheIndexInALenOfAnArrayThatCalls(t *testing.T) {
	t.Parallel()
	const lib = `func F(i int) int { return i }

func Count(j int) int {
	g := [2][3]int{}
	return len(g[F(j)])
}
`
	_, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + lib}, "lib.Count")
	got, err := run.Run(funcs[0], [][]rt.Value{{rt.NewInt(5)}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got[0].Message, "index out of range [5]") {
		t.Fatalf("gc answers %v", got[0])
	}
	rep := goRun(t, lib, "fn f(n Int) Int\n  ensures true\n{\n  lib.count(n)\n}\n", "f")
	wantCounterexample(t, rep, "", "the index at lib/lib.go:7 is in range (in lib.Count)")
}

// Where both sides of a write index out of range, DiffGo cannot tell which gc
// stops at, as the two panics are of one kind. The one gc's program names is
// the value's, and the proof names the same.
func TestTheCounterexampleNamesTheIndexOfTheValueBeforeThatOfTheTarget(t *testing.T) {
	t.Parallel()
	const lib = `func Both(j int) int {
	zs := []int{0}
	ys := []int{1, 2}
	ys[zs[5]] =
		ys[9+j*0]
	return ys[0]
}
`
	_, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + lib}, "lib.Both")
	got, err := run.Run(funcs[0], [][]rt.Value{{rt.NewInt(0)}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got[0].Message, "[9]") {
		t.Fatalf("gc stops at %q, not at the value's index", got[0].Message)
	}
	rep := goRun(t, lib, "fn f(n Int) Int\n  ensures true\n{\n  lib.both(n)\n}\n", "f")
	wantCounterexample(t, rep, "", "the index at lib/lib.go:7 is in range (in lib.Both)")
}
