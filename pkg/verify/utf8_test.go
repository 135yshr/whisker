package verify_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// toRunes and runesToString read and write UTF-8 as Go's []rune(s) and
// string(rs) do. A string is known to the solver by its first bytes (see
// bytesUnrolled), so a string a requires fixes is a short one. Invalid UTF-8,
// which no literal holds, is in utf8_internal_test.go.
func TestToRunesAndRunesToStringAreGoUTF8(t *testing.T) {
	for name, src := range map[string]string{
		"literal":    "fn f(s String) Bool\n  ensures result\n{\n  len(toRunes(\"h\u00e9llo \u65e5\U0001F600\")) == 8\n}\n",
		"encoded":    "fn f(c Rune) Bool\n  requires c == '\u00e9'\n  ensures result\n{\n  runesToString([c, 'x']) == \"\u00e9x\"\n}\n",
		"round trip": "fn f(s String) Bool\n  requires s == \"a\u00e9\"\n  ensures result\n{\n  runesToString(toRunes(s)) == s\n}\n",
		"empty":      "fn f(s String) Bool\n  requires s == \"\"\n  ensures result\n{\n  len(toRunes(s)) == 0\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			if rep := verifyRuneSrc(t, src, "f"); rep.Status != verify.Proved {
				t.Errorf("got %s (%s)", rep.Status, rep.Detail)
			}
		})
	}
}

// A false claim about the runes of a string is a counterexample: a string is
// not as many runes as bytes.
func TestAFalseClaimAboutRunesIsACounterexample(t *testing.T) {
	rep := verifyRuneSrc(t, "fn f(s String) Bool\n  requires len(s) <= 3\n  ensures result\n{\n  len(toRunes(s)) == len(s)\n}\n", "f")
	if rep.Status != verify.Counterexample {
		t.Fatalf("got %s (%s)", rep.Status, rep.Detail)
	}
}
