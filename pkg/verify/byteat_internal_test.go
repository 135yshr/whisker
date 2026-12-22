package verify

import (
	"strings"
	"testing"
)

// The byte_at of an input grows with the input, not with the number of its
// strings.
func TestTheByteTableOfAnInputIsAsLongAsTheInput(t *testing.T) {
	t.Parallel()
	inputs := map[string]bool{}
	for _, s := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p", "q", "r", "s", "t"} {
		inputs[s+"xy"] = true
	}
	def := byteAtOf(inputs)
	if n := strings.Count(def, "str.at"); n != 1 {
		t.Errorf("the definition by characters is written %d times, not once:\n%s", n, def)
	}
	if n := strings.Count(def, "(ite "); n != 60 {
		t.Errorf("%d cases, want one for each of the 60 bytes", n)
	}
}

func TestALiteralThatSpellsStrAtIsNotATie(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]bool{
		`(assert (=> (> (str.len s_1) 0) (= (byte_at s_1 (_ bv0 64)) ((_ int2bv 8) (str.to_code (str.at s_1 0))))))`: true,
		`(define-fun lit_1 () String "(str.at x 0)")`:                                                                false,
		`(assert (= s_1 "a""(str.at "))`:                                                                             false,
		`(assert (= s_1 "a""b"))`:                                                                                    false,
	} {
		if got := namesStrAt(line); got != want {
			t.Errorf("namesStrAt(%s) = %v, want %v", line, got, want)
		}
	}
}
