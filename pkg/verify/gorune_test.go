package verify_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// runeGo holds Go that reads the runes of a string.
const runeGo = `func CountRunes(s string) int {
	n := 0
	for range s {
		n++
	}
	return n
}

func CountWide(s string) int {
	n := 0
	for _, r := range s {
		if r > 127 {
			n++
		}
	}
	return n
}

func FromOne(s string) int {
	n := 1
	for range s {
		n++
	}
	return n
}

func Half(s string) uint8 {
	var n uint8
	for range s {
		n += 128
	}
	return n
}

func Upper(s string) string {
	rs := []rune(s)
	n := len(rs)
	for i := 0; i < n; i++ {
		r := rs[i]
		if r >= 'a' && r <= 'z' {
			rs[i] = r - 32
		}
	}
	return string(rs)
}
`

// Counting the runes of a string with for range s is len(toRunes(s)), for every
// string, valid UTF-8 or not.
func TestCountingRunesInGoIsLenOfToRunes(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, runeGo, "fn f(s String) Bool\n  ensures result\n{\n  lib.countRunes(s) == len(toRunes(s))\n}\n", "f"))
}

// The closed form of a fold that adds the same every iteration starts where
// the variable did, and steps by what is added, wrapping as Go does.
func TestTheClosedFormOfACountIsExact(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, runeGo, "fn f(s String) Bool\n  ensures result\n{\n  lib.fromOne(s) == len(toRunes(s)) + 1\n}\n", "f"))
	wantProved(t, goRun(t, runeGo, "fn f(s String) Bool\n  requires len(s) < 1000\n  ensures result\n{\n  lib.half(s) == (128 * len(toRunes(s))) % 256\n}\n", "f"))
	for name, src := range map[string]string{
		"from one":  "fn f(s String) Bool\n  ensures result\n{\n  lib.fromOne(s) == len(toRunes(s))\n}\n",
		"no wrap":   "fn f(s String) Bool\n  requires len(s) < 1000\n  ensures result\n{\n  lib.half(s) == 128 * len(toRunes(s))\n}\n",
		"only wide": "fn f(s String) Bool\n  ensures result\n{\n  lib.countWide(s) == len(toRunes(s))\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := goRun(t, runeGo, src, "f"); rep.Status != verify.Counterexample {
				t.Errorf("got %s (%s), want a counterexample", rep.Status, rep.Detail)
			}
		})
	}
}

// The model of Go that reads runes agrees with Go, on strings of invalid
// UTF-8 too (see goStringGen).
func TestTheModelOfRunesAgreesWithGo(t *testing.T) {
	t.Parallel()
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + runeGo}, "lib.CountRunes", "lib.CountWide", "lib.FromOne", "lib.Half", "lib.Upper")
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			// Upper writes its runes one after another, which the model works
			// out slowly on a long string: it is given fewer inputs.
			cases := verify.DefaultGoCases
			if f.Qualified == "lib.Upper" {
				cases = 40
			}
			m, err := verify.DiffGoWithin(f, run, z3, 7, cases, diffTime)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}
