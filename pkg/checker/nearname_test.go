package checker_test

import (
	"strings"
	"testing"
)

func TestAnUndefinedNameSaysWhatWasMeant(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		`print(length([1]))`:       "undefined variable length; len gives",
		`print(toStr(1))`:          "; write toString(x)",
		`println("a")`:             "; write print(x)",
		`print(pritn)`:             "; did you mean print?",
		"total := 1\nprint(totla)": "; did you mean total?",
		"fn double(n Int) Int { n }\nprint(doubel(1))": "; did you mean double?",
	}
	for src, want := range tests {
		if got := checkErrors(t, src); !strings.Contains(got, want) {
			t.Errorf("%q: want %q, got %q", src, want, got)
		}
	}
	// A name of other characters is not near, however its bytes count.
	if got := checkErrors(t, "数量 := 1\nprint(価格)"); strings.Contains(got, "did you mean") {
		t.Errorf("got %q", got)
	}
	// A very long name is not compared.
	long := strings.Repeat("a", 20000)
	if got := checkErrors(t, long+" := 1\nprint("+long+"b)"); strings.Contains(got, "did you mean") {
		t.Errorf("a long name was compared")
	}
	// The name the checker keeps a returned value under is no name to write.
	if got := checkErrors(t, "fn f(x Int) Int\n  ensures reslut == x {\n  x\n}"); strings.ContainsRune(got, 0) {
		t.Errorf("got %q", got)
	}
	// Nothing near is nothing said.
	if got := checkErrors(t, `print(zzzzzz)`); strings.Contains(got, ";") {
		t.Errorf("got %q", got)
	}
}
