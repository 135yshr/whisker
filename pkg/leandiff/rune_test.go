package leandiff

import (
	"context"
	"slices"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

const runesWhisker = "type Pair struct { c Rune, s String }\n\n" +
	"fn codes(cs List[Rune], p Pair) (Int, Rune, List[Rune], String, Option[Rune]) {\n" +
	"  (runeToInt(p.c), p.c, toRunes(p.s), runesToString(cs), intToRune(runeToInt(p.c)))\n" +
	"}\n"

// A Whisker function on runes is compared with the runtime on any int32, code
// point or not, and on bytes that are not UTF-8, which go to Lean and come
// back whole.
func TestRunesAreComparedOnAnyInt32(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	f, defs := exported(t, runesWhisker)
	var drawn []rune
	run := func(_ *leanexport.Def, cases [][]rt.Value) ([]Outcome, error) {
		out := make([]Outcome, len(cases))
		for i, c := range cases {
			p := c[1].(*rt.Struct)
			r, s := p.Fields["c"], p.Fields["s"]
			drawn = append(drawn, r.(*rt.Rune).Val)
			out[i] = runtimeOutcome(func() rt.Value {
				return rt.NewTuple(rt.RuneToInt(r), r, rt.ToRunes(s), rt.RunesToString(c[0]), rt.IntToRune(rt.RuneToInt(r)))
			})
		}
		return out, nil
	}
	rep, err := Compare(context.Background(), Config{File: f, Defs: defs, Seed: 3, Count: 100, Run: run, Eval: eval})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Failed() || rep.Summary() != "compared with Go: codes on 100 inputs (seed 3)" {
		t.Errorf("%s\n%v", rep.Summary(), rep.Problems())
	}
	for _, c := range []rune{-1, 0xD800, 0x110000} {
		if !slices.Contains(drawn, c) {
			t.Errorf("the rune %d is not drawn", c)
		}
	}
}

// An int32 of Go, and a slice of them, is drawn at the runes where UTF-8 has
// its edges too.
func TestAGoRuneIsDrawnAtTheEdgesOfUTF8(t *testing.T) {
	t.Parallel()
	int32Type := goreader.Type{Kind: goreader.Int, Bits: 32, Signed: true, Go: "rune"}
	for _, ty := range []goreader.Type{int32Type, {Kind: goreader.SliceKind, Go: "[]rune", Elem: &int32Type}} {
		g := goGen(ty)
		var drawn []int64
		r := rttesting.NewRand(1)
		for i := range 200 {
			switch v := g.Generate(r, i).(type) {
			case *rt.Int:
				drawn = append(drawn, v.Val)
			case *rt.List:
				for _, it := range v.Items {
					drawn = append(drawn, it.(*rt.Int).Val)
				}
			default:
				t.Fatalf("%s: drew %v", ty.Go, v)
			}
		}
		for _, c := range []int64{-1, 0x7F, 0x80, 0xD800, 0xDFFF, 0xFFFD, 0x10FFFF, 0x110000} {
			if !slices.Contains(drawn, c) {
				t.Errorf("%s: %d is not drawn", ty.Go, c)
			}
		}
	}
}
