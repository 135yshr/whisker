package leandiff

import (
	"context"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/leanprove"
	"github.com/135yshr/whisker/runtime/rt"
)

// spareLib slices the runes of a string to a bound of its own, which Go lets
// past their length as far as the room []rune(s) made, and also reads a rune
// by its index.
const spareLib = `package lib

func Head(s string) string {
	r := []rune(s)
	return string(r[0:1])
}

func Second(s string) rune {
	r := []rune(s)
	return r[1]
}
`

func head(s string) string {
	r := []rune(s)
	return string(r[0:1])
}

// An input on which Go slices runes past their length, into room it has, where
// the model gives .error .index, is left out and counted. A difference of any
// other kind, on such a definition too, is still one.
func TestASliceIntoGosSpareRoomIsLeftOut(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	res := exportedLib(t, spareLib, "fn head(s String) String { lib.head(s) }\nfn second(s String) Rune { lib.second(s) }\n")
	f, err := leanprove.Read(res.Source)
	if err != nil {
		t.Fatal(err)
	}
	if res.Probe == "" {
		t.Fatalf("no probe for:\n%s", res.Source)
	}
	probe, err := leanprove.Read(res.Probe)
	if err != nil {
		t.Fatal(err)
	}
	// wrong makes Go return where second stops, which is no slice.
	compare := func(wrong bool) (*Report, error) {
		run := func(d *leanexport.Def, cases [][]rt.Value) ([]Outcome, error) {
			out := make([]Outcome, len(cases))
			for i, c := range cases {
				s := c[0].(*rt.String).Val
				switch {
				case d.Name == "lib.Head" || d.Name == "head":
					out[i] = runtimeOutcome(func() rt.Value { return rt.NewString(head(s)) })
				case len([]rune(s)) > 1:
					out[i] = runtimeOutcome(func() rt.Value { return rt.NewRune([]rune(s)[1]) })
				case wrong:
					out[i] = runtimeOutcome(func() rt.Value { return rt.NewRune(0) })
				default:
					out[i] = Outcome{Stopped: true, Kind: "index", Message: "error: index out of range"}
				}
			}
			return out, nil
		}
		return Compare(context.Background(), Config{File: f, Defs: res.Defs, Probe: probe, Seed: 3, Count: 40, Run: run, Eval: eval})
	}
	rep, err := compare(false)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Failed() {
		t.Fatalf("%v", rep.Problems())
	}
	spare := 0
	for _, d := range rep.Defs {
		spare += d.Skipped[SkipSpare]
		if d.Def.Name == "lib.Second" && d.Skipped[SkipSpare] != 0 {
			t.Errorf("%s: an index is no slice: %s", d.Def.Name, rep.Summary())
		}
	}
	if spare == 0 {
		t.Errorf("nothing was left out: %s", rep.Summary())
	}
	rep, err = compare(true)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Failed() {
		t.Errorf("a difference at an index passed: %s", rep.Summary())
	}
}

// Only what []rune(s) made is left out: a slice of int32 that may be any other
// keeps the model's .error a difference.
func TestASliceOfAnotherInt32SliceIsNotLeftOut(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	res := exportedLib(t, `package lib

func Cut(n int) int {
	a := []int32{1, 2}
	b := a[:1]
	return len(b[:2])
}
`, "fn cut(n Int) Int { lib.cut(n) }\n")
	f, err := leanprove.Read(res.Source)
	if err != nil {
		t.Fatal(err)
	}
	var probe *leanprove.File
	if res.Probe != "" {
		if probe, err = leanprove.Read(res.Probe); err != nil {
			t.Fatal(err)
		}
	}
	run := func(_ *leanexport.Def, cases [][]rt.Value) ([]Outcome, error) {
		out := make([]Outcome, len(cases))
		for i := range out {
			out[i] = runtimeOutcome(func() rt.Value { return rt.NewInt(2) })
		}
		return out, nil
	}
	rep, err := Compare(context.Background(), Config{File: f, Defs: res.Defs, Probe: probe, Seed: 3, Count: 10, Run: run, Eval: eval})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Failed() {
		t.Errorf("the difference passed: %s", rep.Summary())
	}
}
