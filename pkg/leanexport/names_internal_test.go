package leanexport

import "testing"

// A ' in a name starts no character literal.
func TestATermWithAMarkInAName(t *testing.T) {
	for term, want := range map[string]string{
		"money'addTax 1":       "(money'addTax 1)",
		"money'zero":           "money'zero",
		"(money'addTax 'a' 1)": "(money'addTax 'a' 1)",
		"' '":                  "' '",
		"f ' '":                "(f ' ')",
	} {
		if got := atom(term); got != want {
			t.Errorf("atom(%s) is %s, want %s", term, got, want)
		}
	}
	if got, want := outsideBrackets("money'a'b (';' ;) ';';x"), "money'a'b   ; x"; got != want {
		t.Errorf("outsideBrackets is %q, want %q", got, want)
	}
}

func TestNamesInLean(t *testing.T) {
	for n, want := range map[string]string{
		"addTax": "addTax", "end": "«end»", "money·addTax": "money'addTax", "money·end": "money'end",
		"税": "«税»", "税·of": "«税'of»", "σ": "σ", "café": "café", "ł": "ł", "λx": "«λx»", "«c#2»": "«c#2»",
	} {
		if got := name(n); got != want {
			t.Errorf("name(%s) is %s, want %s", n, got, want)
		}
	}
}
