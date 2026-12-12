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
	src := "fn small(n Int) Bool { n >= 0 && n < 10 }\n\nfn f(n Int) Int\n  requires small(n)\n  ensures result < 20\n{\n  n * 2\n}\n"
	proves(t, src)
	counter(t, "fn small(n Int) Bool { n >= 0 && n < 11 }\n\nfn f(n Int) Int\n  requires small(n)\n  ensures result < 20\n{\n  n * 2\n}\n", "n = 10")
}
