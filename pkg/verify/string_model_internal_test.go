package verify

import "testing"

// z3 may give a string's value as an expression of literals rather than one
// literal. A counterexample still shows it as the string it is.
func TestAStringTheSolverWritesAsAnExpressionIsShown(t *testing.T) {
	for text, want := range map[string]string{
		`((s ""))`:                                     `""`,
		`((s "ab"))`:                                   `"ab"`,
		`((s (str.++ "x" (str.power "a" 3))))`:         `"xaaa"`,
		`((s (str.++ "\u{e9}" "b" (str.power "" 2))))`: `"éb"`,
		`((s (str.power "ab" 0)))`:                     `""`,
	} {
		m := parseModel(text)
		if got := decode(m["s"], Param{Sort: "String"}); got != want {
			t.Errorf("%s: got %s, want %s", text, got, want)
		}
	}
}

// What cannot be read as a string is said to be so, not left blank.
func TestAStringThatCannotBeReadIsNotBlank(t *testing.T) {
	m := parseModel(`((s (str.from_int x)))`)
	if got := decode(m["s"], Param{Sort: "String"}); got == "" {
		t.Errorf("got an empty rendering")
	}
}
