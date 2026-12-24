package verify_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// nilLoopGo holds Go loops that carry a slice, which json.Marshal writes as
// null where it is nil and as [] where it is empty. A slice that is appended to
// is marshaled by another function: verify reads no call given it that answers
// a slice where it is made.
const nilLoopGo = `import "encoding/json"

func text(xs []int) string {
	b, _ := json.Marshal(xs)
	return string(b)
}

func Drop(xs []int) []int {
	for len(xs) > 0 {
		xs = xs[1:]
	}
	return xs
}

func withOne(xs []int) []int {
	ys := []int{}
	for _, x := range xs {
		ys = append(ys, x)
	}
	ys = append(ys, 1)
	return ys
}

func Drain(xs []int) string { return text(Drop(withOne(xs))) }

func Dropped(xs []int) string { return text(Drop(xs)) }

func positive(xs []int) []int {
	ys := []int{}
	for _, x := range xs {
		if x > 0 {
			ys = append(ys, x)
		}
	}
	return ys
}

func Positive(xs []int) string { return text(positive(xs)) }

func maybe(xs []int) []int {
	var ys []int
	for _, x := range xs {
		if x > 0 {
			ys = append(ys, x)
		}
	}
	return ys
}

func Maybe(xs []int) string { return text(maybe(xs)) }

func count(n int) []int {
	var ys []int
	for i := 0; i < n%4; i++ {
		ys = append(ys, i)
	}
	return ys
}

func Count(n int) string { return text(count(n)) }

func copied(xs []int) []int {
	ys := []int{}
	i := 0
	for {
		if i >= len(xs) {
			return ys
		}
		ys = append(ys, xs[i])
		i++
	}
}

func Copied(xs []int) string { return text(copied(xs)) }
`

// A loop with only a condition keeps whether the slice it carries is nil. On
// an input written out it is run through, and the result is []. On any input,
// an invariant, which says nothing of nil, stands for the loop, and the flag,
// which no iteration changes, is known after it: the result is not null.
func TestALoopWithOnlyAConditionCarriesTheNilFlagOfASlice(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, nilLoopGo, "fn f() String\n  ensures result == \"[]\"\n{\n  lib.drain([4, 5])\n}\n", "f"))
	for _, fn := range []string{"drain", "dropped"} {
		t.Run(fn, func(t *testing.T) {
			t.Parallel()
			wantProved(t, goRun(t, nilLoopGo, "invariant lib.drop at \"lib/lib.go:11\"\n  true\n\nfn f(xs List[Int]) String\n  ensures result != \"null\"\n{\n  lib."+fn+"(xs)\n}\n", "f"))
		})
	}
}

// So does a range loop: a slice that starts not nil stays so.
func TestARangeLoopCarriesTheNilFlagOfASlice(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, nilLoopGo, "fn f(xs List[Int]) String\n  ensures result != \"null\"\n{\n  lib.positive(xs)\n}\n", "f"))
	wantProved(t, goRun(t, nilLoopGo, "fn f() String\n  ensures result == \"[]\"\n{\n  lib.positive([-1, -2])\n}\n", "f"))
}

// One that starts nil and may stay so is not proved not to be.
func TestASliceALoopMayLeaveNilIsNotProvedNotNil(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"fn f(xs List[Int]) String\n  requires len(xs) < 3\n  ensures result != \"null\"\n{\n  lib.maybe(xs)\n}\n",
		"fn f(n Int) String\n  requires n >= 0 && n < 3\n  ensures result != \"null\"\n{\n  lib.count(n)\n}\n",
	} {
		r := goRun(t, nilLoopGo, src, "f")
		if r.Status != verify.Counterexample {
			t.Errorf("got %s (%s), breaks %q", r.Status, r.Detail, r.Violates)
		}
	}
	wantProved(t, goRun(t, nilLoopGo, "fn f() String\n  ensures result == \"null\"\n{\n  lib.maybe([-1])\n}\n", "f"))
	wantProved(t, goRun(t, nilLoopGo, "fn f() String\n  ensures result == \"[1]\"\n{\n  lib.maybe([1])\n}\n", "f"))
}

// What a loop returns from inside keeps whether it is nil too.
func TestASliceReturnedFromALoopKeepsItsNilFlag(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, nilLoopGo, "fn f() String\n  ensures result == \"[]\"\n{\n  lib.copied([])\n}\n", "f"))
}

// The model of each agrees with Go on generated inputs.
func TestTheModelOfLoopsThatCarryASliceAgreesWithGoOnNil(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Drain", "lib.Dropped", "lib.Positive", "lib.Maybe", "lib.Count", "lib.Copied"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + nilLoopGo}, names...)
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
