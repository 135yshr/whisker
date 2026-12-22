package rttesting

import (
	"math"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// A Go integer type's generator makes only numbers the type holds, and meets
// its edges first: 0, -1, 1 and the type's smallest and largest.
func TestWidthGenStaysInItsTypeAndMeetsItsEdges(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		bits     int
		signed   bool
		min, max float64
		edges    []float64
	}{
		{8, true, math.MinInt8, math.MaxInt8, []float64{0, -1, 1, math.MinInt8, math.MaxInt8}},
		{16, false, 0, math.MaxUint16, []float64{0, 1, math.MaxUint16, math.MaxUint16 - 1}},
		{32, true, math.MinInt32, math.MaxInt32, []float64{0, -1, 1, math.MinInt32, math.MaxInt32}},
		{64, true, math.MinInt64, math.MaxInt64, []float64{0, -1, 1, math.MinInt64, math.MaxInt64}},
		{64, false, 0, math.MaxUint64, []float64{0, 1, math.MaxUint64}},
	} {
		g := WidthGen(c.bits, c.signed)
		r := NewRand(3)
		seen := map[float64]bool{}
		for i := range 300 {
			n := widthNumber(t, g.Generate(r, i))
			if n < c.min || n > c.max {
				t.Fatalf("%d bits, signed %v: %v is out of range", c.bits, c.signed, n)
			}
			seen[n] = true
			for _, s := range g.Shrink(g.Generate(r, i)) {
				if m := widthNumber(t, s); m < c.min || m > c.max {
					t.Fatalf("%d bits, signed %v: shrinks to %v, out of range", c.bits, c.signed, m)
				}
			}
		}
		for _, e := range c.edges {
			if !seen[e] {
				t.Errorf("%d bits, signed %v: edge %v missing", c.bits, c.signed, e)
			}
		}
	}
}

// The smallest number of a signed type does not shrink to its negation, which
// the type does not hold.
func TestWidthGenDoesNotShrinkPastItsType(t *testing.T) {
	t.Parallel()
	for _, s := range WidthGen(8, true).Shrink(rt.NewInt(math.MinInt8)) {
		if s.(*rt.Int).Val > math.MaxInt8 {
			t.Fatalf("shrinks to %s", s)
		}
	}
}

// A 64-bit unsigned type is a UInt; every other one is an Int.
func TestWidthGenValueKinds(t *testing.T) {
	t.Parallel()
	r := NewRand(1)
	if _, ok := WidthGen(64, false).Generate(r, 0).(*rt.UInt); !ok {
		t.Error("uint64 is not a UInt")
	}
	if _, ok := WidthGen(32, false).Generate(r, 0).(*rt.Int); !ok {
		t.Error("uint32 is not an Int")
	}
}

func widthNumber(t *testing.T, v rt.Value) float64 {
	t.Helper()
	switch v := v.(type) {
	case *rt.Int:
		return float64(v.Val)
	case *rt.UInt:
		return float64(v.Val)
	}
	t.Fatalf("not a number: %v", v)
	return 0
}
