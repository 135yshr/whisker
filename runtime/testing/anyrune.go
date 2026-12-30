package rttesting

import (
	"math"
	"math/rand/v2"

	"github.com/135yshr/whisker/runtime/rt"
)

// AnyRuneGen generates any int32 as a Rune, as Go may hand one over: what
// `prove` holds a Lean model to the program on, whose theorems are of every
// int32. A test is tried on RuneGen's code points instead. Edges: 0, 'a', -1,
// the ends of the surrogates and either side of them, where UTF-8 takes one
// byte more, U+FFFD, the last code point and the first past it, and the ends
// of int32. A run shrinks toward 'a'.
func AnyRuneGen() Gen {
	edges := []rune{
		0, 'a', -1, 0xD800, 0xDFFF, 0xD7FF, 0xE000, 0x7F, 0x80, 0x7FF, 0x800,
		0xFFFD, 0xFFFF, 0x10000, 0x10FFFF, 0x110000, math.MinInt32, math.MaxInt32,
	}
	code := RuneGen()
	return Gen{
		Name:  "anyrune",
		Edges: len(edges),
		Generate: func(r *rand.Rand, i int) rt.Value {
			if v, ok := pick(edges, i); ok {
				return rt.NewRune(v)
			}
			switch r.IntN(4) {
			case 0:
				return rt.NewRune(rune(int32(r.Uint32()))) //nolint:gosec // every int32 is wanted
			case 1:
				return rt.NewRune(edges[r.IntN(len(edges))])
			}
			return code.Generate(r, code.Edges+i)
		},
		Shrink: func(v rt.Value) []rt.Value {
			c, ok := v.(*rt.Rune)
			if !ok || c.Val == 'a' {
				return nil
			}
			out := []rt.Value{rt.NewRune('a')}
			for h := (c.Val/2 - 'a'/2); h != 0; h /= 2 {
				out = append(out, rt.NewRune(c.Val-h))
			}
			return out
		},
	}
}
