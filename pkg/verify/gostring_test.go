package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// allDigitsGo searches a string's bytes for one that is not a digit.
const allDigitsGo = `func AllDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x30 || s[i] > 0x39 {
			return false
		}
	}
	return true
}
`

// A search loop over a string's bytes is proved of every string, whatever its
// length: it is not unrolled.
func TestASearchLoopOverTheBytesOfAStringIsProved(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, allDigitsGo,
		"fn digits(s String) Bool\n  requires filter(toBytes(s), fn(b) { b < 0x30 || b > 0x39 }) == []\n  ensures result\n{\n  lib.allDigits(s)\n}\n", "digits"))
	rep := goRun(t, allDigitsGo,
		"fn digits(s String) Bool\n  requires len(s) > 0\n  ensures result\n{\n  lib.allDigits(s)\n}\n", "digits")
	wantCounterexample(t, rep, "", "ensures result")
	if !strings.Contains(strings.Join(rep.InGo, "\n"), "returned in the loop at lib/lib.go:4") {
		t.Errorf("the counterexample should name the return in the loop: %+v", rep)
	}
}

// s[i] and s[i:] are obligations that the index and the bounds are in range,
// as Go panics otherwise.
func TestAStringIndexAndSliceOutOfRangeAreObligations(t *testing.T) {
	t.Parallel()
	rep := goRun(t, "func First(s string) int {\n\treturn int(s[0])\n}\n",
		"fn first(s String) Int\n  ensures true\n{\n  lib.first(s)\n}\n", "first")
	wantCounterexample(t, rep, "s = \"\"", "the index at lib/lib.go:4 is in range (in lib.First)")
	rep = goRun(t, "func Tail(s string) string {\n\treturn s[2:]\n}\n",
		"fn tail(s String) String\n  ensures true\n{\n  lib.tail(s)\n}\n", "tail")
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Violates, "the bounds of the slice at lib/lib.go:4 are in range (in lib.Tail)") {
		t.Fatalf("got %s (%s), breaks %q", rep.Status, rep.Detail, rep.Violates)
	}
	wantProved(t, goRun(t, "func Tail(s string) string {\n\tif len(s) < 2 {\n\t\treturn s\n\t}\n\treturn s[2:]\n}\n",
		"fn tail(s String) String\n  ensures true\n{\n  lib.tail(s)\n}\n", "tail"))
}

// A pure callee with no contract is expanded into what it does: a requires
// that calls it is about what it computes.
func TestACalleeWithNoContractIsExpanded(t *testing.T) {
	t.Parallel()
	src := "fn small(n Int) Bool { n >= 0 && n < 10 }\n\nfn f(n Int) Int\n  requires small(n)\n  ensures result < 20\n{\n  n * 2\n}\n"
	proves(t, src)
	counter(t, "fn small(n Int) Bool { n >= 0 && n < 11 }\n\nfn f(n Int) Int\n  requires small(n)\n  ensures result < 20\n{\n  n * 2\n}\n", "n = 10")
}

// A byte Go reads of a string made from a parameter, a slice of it or a field
// of a struct, is what the string holds there when a counterexample is checked
// with every byte stated: a model that gives it another byte is no
// counterexample.
func TestAByteOfADerivedStringIsCheckedInACounterexample(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ lib, fn string }{
		"a slice": {"func F(s string) int { return int(s[1:][4]) }\n", "lib.f(s)"},
		"a field": {"type W struct{ v string }\n\nfunc F(s string) int {\n\tw := &W{v: s}\n\treturn int(w.v[5])\n}\n", "lib.f(s)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rep := goRun(t, c.lib, "fn f(s String) Int\n  requires s == \"aaaaaa\"\n  ensures result == 97\n{\n  "+c.fn+"\n}\n", "f")
			if rep.Status == verify.Counterexample {
				t.Fatalf("a counterexample to a true theorem: %s, breaks %q", rep.Detail, rep.Violates)
			}
		})
	}
}

// A byte Go reads in a loop of a string that changes with the index, named
// by a local first, is no byte of a string that stays: no counterexample is
// made of it that Go does not have.
func TestAByteOfALoopsStringThroughALocalIsNoCounterexample(t *testing.T) {
	t.Parallel()
	const lib = "func F(s string) bool {\n\tfor i := 0; i < len(s); i++ {\n\t\ttail := s[i:]\n\t\tif tail[0] == 0x78 {\n\t\t\treturn true\n\t\t}\n\t}\n\treturn false\n}\n"
	rep := goRun(t, lib, "fn f(s String) Bool\n  requires s == \"abcx\"\n  ensures result\n{\n  lib.f(s)\n}\n", "f")
	if rep.Status == verify.Counterexample {
		t.Fatalf("a counterexample to a true theorem: %s, breaks %q", rep.Detail, rep.Violates)
	}
}

// The comparison with Go states the bytes of a string made from a parameter,
// as Go reads them, as well as those of the parameter. Twenty inputs are
// enough to meet bytes past the first four, and a struct with a string is
// slow to evaluate at each.
func TestAByteOfADerivedStringAgreesWithGo(t *testing.T) {
	t.Parallel()
	const lib = "package lib\n\nfunc Second(s string) int {\n\tif len(s) < 2 {\n\t\treturn 0\n\t}\n\treturn int(s[1:][0])\n}\n\nfunc Fifth(s string) int {\n\tif len(s) < 7 {\n\t\treturn 0\n\t}\n\treturn int(s[2:][4])\n}\n\ntype W struct{ v string }\n\nfunc Field(w W) int {\n\tif len(w.v) < 6 {\n\t\treturn 0\n\t}\n\treturn int(w.v[5])\n}\n"
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": lib}, "lib.Second", "lib.Fifth", "lib.Field")
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGoWithin(f, run, z3, 7, 20, diffTime)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}
