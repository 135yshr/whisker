package verify

import "testing"

// z3 may give a string's value as an expression of literals rather than one
// literal. A counterexample still shows it as the string it is.
func TestAStringTheSolverWritesAsAnExpressionIsShown(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		`((s ""))`:                             `""`,
		`((s "ab"))`:                           `"ab"`,
		`((s (str.++ "x" (str.power "a" 3))))`: `"xaaa"`,
		`((s (str.++ "\u{c3}\u{a9}" "b" (str.power "" 2))))`: `"éb"`,
		`((s (str.power "ab" 0)))`:                           `""`,
	} {
		m := parseModel(text)
		if got := decode(m["s"], Param{Sort: "String"}); got != want {
			t.Errorf("%s: got %s, want %s", text, got, want)
		}
	}
}

// What cannot be read as a string is said to be so, not left blank.
func TestAStringThatCannotBeReadIsNotBlank(t *testing.T) {
	t.Parallel()
	m := parseModel(`((s (str.from_int x)))`)
	if got := decode(m["s"], Param{Sort: "String"}); got == "" {
		t.Errorf("got an empty rendering")
	}
}

// A model whose bytes are not the string's is not a counterexample.
func TestBytesThatAreNotTheStringsDoNotMatch(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		str, list string
		want      bool
	}{
		"same":      {`"A"`, "(cons_L #x0000000000000041 nil_L)", true},
		"empty":     {`""`, "nil_L", true},
		"escaped":   {`"\u{c3}\u{a9}"`, "(cons_L #x00000000000000c3 (cons_L #x00000000000000a9 nil_L))", true},
		"other":     {`"A"`, "(cons_L #x0000000000000042 nil_L)", false},
		"shorter":   {`"AB"`, "(cons_L #x0000000000000041 nil_L)", false},
		"longer":    {`""`, "(cons_L #x0000000000000041 nil_L)", false},
		"too large": {`"A"`, "(cons_L #x0000000000000141 nil_L)", false},
		"unread":    {`"A"`, "(tl_L x)", false},
	} {
		strs, lists := readSexps(tc.str), readSexps(tc.list)
		if got := bytesMatch(strs[0], lists[0]); got != tc.want {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}
