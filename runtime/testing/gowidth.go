package rttesting

import (
	"math/rand/v2"

	"github.com/135yshr/whisker/runtime/rt"
)

// WidthGen generates the numbers of a Go integer type bits wide, signed or
// not: verify compares a Go function with its model on them. Like IntGen and
// UIntGen, it meets the type's edges first, 0, -1 and 1 where the type holds
// them, and its smallest and largest, then draws small numbers and numbers of
// the whole range. A 64-bit unsigned number is a UInt and every other an Int,
// as the bridge reads them. Shrinking moves toward 0 and never leaves the
// type.
func WidthGen(bits int, signed bool) Gen {
	lo, hi := widthRange(bits, signed)
	var edges []rt.Value
	if signed {
		edges = []rt.Value{rt.NewInt(0), rt.NewInt(-1), rt.NewInt(1), rt.NewInt(lo), rt.NewInt(hi)}
	} else {
		top := uint64(1)<<(bits-1) - 1 + uint64(1)<<(bits-1)
		for _, u := range []uint64{0, 1, top, top - 1} {
			edges = append(edges, widthValue(u, bits, signed))
		}
	}
	name := "int"
	if !signed {
		name = "uint"
	}
	return Gen{
		Name: name,
		Generate: func(r *rand.Rand, i int) rt.Value {
			if v, ok := pick(edges, i); ok {
				return v
			}
			var u uint64
			if r.IntN(2) == 0 {
				// A small number, of either sign where the type has both.
				u = uint64(r.IntN(201))
				if signed {
					u -= 100
				}
			} else {
				u = r.Uint64()
			}
			return widthValue(u, bits, signed)
		},
		Shrink: func(v rt.Value) []rt.Value {
			var out []rt.Value
			switch n := v.(type) {
			case *rt.Int:
				for _, c := range shrinkInt64(n.Val) {
					if c >= lo && c <= hi {
						out = append(out, rt.NewInt(c))
					}
				}
			case *rt.UInt:
				for _, c := range shrinkUint64(n.Val) {
					out = append(out, rt.NewUInt(c))
				}
			}
			return out
		},
	}
}

// widthRange is the smallest and largest number of the type, as int64s; for
// a 64-bit unsigned type, which they cannot hold, it is never read.
func widthRange(bits int, signed bool) (lo, hi int64) {
	switch {
	case signed:
		return -(int64(1) << (bits - 1)), int64(1)<<(bits-1) - 1
	case bits < 64:
		return 0, int64(1)<<bits - 1
	}
	return 0, -1
}

// widthValue keeps the low bits of u as the type reads them.
func widthValue(u uint64, bits int, signed bool) rt.Value {
	switch {
	case bits == 64 && !signed:
		return rt.NewUInt(u)
	case bits == 64:
		return rt.NewInt(int64(u))
	}
	u &= uint64(1)<<bits - 1
	if signed && u>>(bits-1) == 1 {
		return rt.NewInt(int64(u) - int64(1)<<bits)
	}
	return rt.NewInt(int64(u))
}
