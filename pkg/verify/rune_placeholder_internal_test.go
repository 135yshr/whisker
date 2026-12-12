package verify

import (
	"fmt"
	"testing"

	"github.com/135yshr/whisker/pkg/token"
)

// A placeholder for a Rune that is no code point is picked at random, and a
// code point of the model's may be the same one. The arguments are then
// written again with another, so the run can tell the two apart.
func TestARunePlaceholderIsNoRuneOfTheModel(t *testing.T) {
	params := []Param{
		{Name: "c", Sym: "c", Sort: "(_ BitVec 32)", Bits: 32, Signed: true, Rune: true},
		{Name: "d", Sym: "d", Sort: "(_ BitVec 32)", Bits: 32, Signed: true, Rune: true},
	}
	// Every code point a placeholder can be is tried as d.
	for d := rune(0x100000); d < 0x10F000+0x10; d++ {
		m := parseModel(fmt.Sprintf("((c #xffffffff) (d #x%08x))", d))
		args, _, runes := modelArgs(params, m)
		if len(runes) != 1 {
			t.Fatalf("d=%U: got %d placeholders, want 1", d, len(runes))
		}
		for p, r := range runes {
			if p == d {
				t.Fatalf("the placeholder for %d is d, %U: %v", r, d, args)
			}
		}
		if args[1] != token.QuoteRune(d) {
			t.Fatalf("d=%U is written %s", d, args[1])
		}
	}
}

// A placeholder written twice in the arguments is not alone.
func TestPlaceholdersAloneSeesTwoOfOne(t *testing.T) {
	p := rune(0x100123)
	runes := map[rune]rune{p: -1}
	if placeholdersAlone([]string{token.QuoteRune(p), token.QuoteRune(p)}, runes) {
		t.Error("two of one placeholder read as alone")
	}
	if !placeholdersAlone([]string{token.QuoteRune(p), "'a'"}, runes) {
		t.Error("one placeholder read as not alone")
	}
}
