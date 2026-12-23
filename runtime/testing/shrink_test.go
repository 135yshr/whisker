package rttesting

import (
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

func ints(xs ...int64) []rt.Value {
	out := make([]rt.Value, len(xs))
	for i, x := range xs {
		out[i] = rt.NewInt(x)
	}
	return out
}

func failIf(cond bool) *Failure {
	if cond {
		return &Failure{Kind: FailAssert, Msg: "failed"}
	}
	return nil
}

func TestShrinkIntToBoundary(t *testing.T) {
	t.Parallel()
	prop := func(a []rt.Value) *Failure { return failIf(a[0].(*rt.Int).Val >= 10) }
	got, _, _ := Shrink(prop, []Gen{IntGen()}, ints(98765), &Failure{Kind: FailAssert})
	if got[0].String() != "10" {
		t.Errorf("shrunk to %s, want 10", got[0])
	}
}

func TestShrinkListToMinimalLength(t *testing.T) {
	t.Parallel()
	prop := func(a []rt.Value) *Failure { return failIf(len(a[0].(*rt.List).Items) >= 3) }
	in := rt.NewList(ints(9, 8, 7, 6, 5, 4, 3, 2, 1, 100, 200, 300, 400, 500, 600)...)
	got, _, _ := Shrink(prop, []Gen{ListGen(IntGen())}, []rt.Value{in}, &Failure{Kind: FailAssert})
	if s := got[0].String(); len(got[0].(*rt.List).Items) != 3 {
		t.Fatalf("shrunk to %s, want 3 elements", s)
	}
	for _, e := range got[0].(*rt.List).Items {
		if e.String() != "0" {
			t.Errorf("element %s did not shrink to 0", e)
		}
	}
}

func TestShrinkArgsIndependently(t *testing.T) {
	t.Parallel()
	prop := func(a []rt.Value) *Failure {
		return failIf(a[0].(*rt.Int).Val >= 5 && a[1].(*rt.Int).Val >= 7)
	}
	got, _, _ := Shrink(prop, []Gen{IntGen(), IntGen()}, ints(1000, 2000), &Failure{Kind: FailAssert})
	if got[0].String() != "5" || got[1].String() != "7" {
		t.Errorf("shrunk to %s, %s; want 5, 7", got[0], got[1])
	}
}

func TestShrinkStopsAtStepLimit(t *testing.T) {
	t.Parallel()
	// A shrinker that always offers a "simpler" value that still fails.
	endless := Gen{Name: "endless", Shrink: func(v rt.Value) []rt.Value {
		return []rt.Value{rt.NewInt(v.(*rt.Int).Val + 1)}
	}}
	prop := func([]rt.Value) *Failure { return failIf(true) }
	got, _, steps := Shrink(prop, []Gen{endless}, ints(0), &Failure{Kind: FailAssert})
	if steps != MaxShrinkSteps {
		t.Errorf("steps = %d, want %d", steps, MaxShrinkSteps)
	}
	if got[0].String() != "1000" {
		t.Errorf("returned %s, want the last failing input 1000", got[0])
	}
}

func TestShrinkAlwaysFailingReachesMinimum(t *testing.T) {
	t.Parallel()
	prop := func([]rt.Value) *Failure { return failIf(true) }
	got, _, steps := Shrink(prop, []Gen{IntGen()}, ints(98765), &Failure{Kind: FailAssert})
	if got[0].String() != "0" || steps > MaxShrinkSteps {
		t.Errorf("got %s in %d steps", got[0], steps)
	}
}

func TestShrinkKeepsFailureKind(t *testing.T) {
	t.Parallel()
	// Fails by assertion above 100, but panics for 0 <= x < 50.
	prop := func(a []rt.Value) *Failure {
		x := a[0].(*rt.Int).Val
		switch {
		case x >= 100:
			return &Failure{Kind: FailAssert}
		case x < 50:
			return &Failure{Kind: FailPanic}
		}
		return nil
	}
	got, f, _ := Shrink(prop, []Gen{IntGen()}, ints(5000), &Failure{Kind: FailAssert})
	if got[0].String() != "100" || f.Kind != FailAssert {
		t.Errorf("got %s kind %d; want 100 by assertion", got[0], f.Kind)
	}
}

func TestShrinkString(t *testing.T) {
	t.Parallel()
	prop := func(a []rt.Value) *Failure { return failIf(len([]rune(a[0].(*rt.String).Val)) >= 2) }
	got, _, _ := Shrink(prop, []Gen{StringGen()}, []rt.Value{rt.NewString("日本語字")}, &Failure{Kind: FailAssert})
	if got[0].String() != "aa" {
		t.Errorf("string shrunk to %q, want aa", got[0])
	}
}
