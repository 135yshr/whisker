package rttesting

import (
	"math"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

func uints(xs ...uint64) []rt.Value {
	out := make([]rt.Value, len(xs))
	for i, x := range xs {
		out[i] = rt.NewUInt(x)
	}
	return out
}

func TestGenForUInt(t *testing.T) {
	t.Parallel()
	g, ok := GenFor("uint")
	if !ok || g.Name != "uint" {
		t.Fatalf("GenFor(uint) = %v, %v", g.Name, ok)
	}
}

// The edge phase meets 0, 1, the largest UInt and one below it, one past the
// largest Int (2^63), and the largest Int; the rest of a run covers the full
// range.
func TestUIntGenMeetsEdgesAndFullRange(t *testing.T) {
	t.Parallel()
	seen := map[uint64]bool{}
	big := false
	for _, v := range genN(t, "uint", 8, 200) {
		u := v.(*rt.UInt).Val
		seen[u] = true
		if u > math.MaxInt64 {
			big = true
		}
	}
	for _, edge := range []uint64{0, 1, math.MaxUint64, math.MaxUint64 - 1, math.MaxInt64 + 1, math.MaxInt64} {
		if !seen[edge] {
			t.Errorf("no input was %d", edge)
		}
	}
	if !big {
		t.Error("no input above the largest Int")
	}
}

func TestShrinkUIntToBoundary(t *testing.T) {
	t.Parallel()
	prop := func(a []rt.Value) *Failure { return failIf(a[0].(*rt.UInt).Val >= 10) }
	got, _, _ := Shrink(prop, []Gen{UIntGen()}, uints(math.MaxUint64), &Failure{Kind: FailAssert})
	if got[0].String() != "10" {
		t.Errorf("shrunk to %s, want 10", got[0])
	}
}

func TestShrinkUIntNeverBelowZero(t *testing.T) {
	t.Parallel()
	for _, x := range []uint64{0, 1, 2, 3, 1 << 63, math.MaxUint64} {
		for _, c := range shrinkUint64(x) {
			if c >= x {
				t.Errorf("shrinkUint64(%d) gave %d, not smaller", x, c)
			}
		}
	}
	if len(shrinkUint64(0)) != 0 {
		t.Error("0 shrinks to nothing")
	}
}
