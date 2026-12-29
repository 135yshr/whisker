package verify

import (
	"context"
	"math/rand/v2"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// go_quote, as a model is evaluated with it, is strconv.Quote of every string:
// escapes, what is not printable, and bytes that are not UTF-8.
func TestQuoteDefinedForEvaluationIsStrconvQuote(t *testing.T) {
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not on the PATH")
	}
	inputs := []string{
		"", "a", "é", `"\`, "\a\b\f\n\r\t\v", "\x00\x1f\x7f", "\u0080\u00a0\u00ad", "\u2028\ufeff\uffff\ufffd",
		"\U0001F600\U000E0001\U0010FFFF\U00020000", "\xff", "\xc2", "\xc0\xaf", "\xe0\x80\x80", "\xed\xa0\x80",
		"\xf4\x90\x80\x80", "\xf0\x8f\xbf\xbf", "\xe2\x82", "a\x80b", "\xe2\x82\xac\xf0\x9f\x98",
	}
	r := rand.New(rand.NewPCG(1, 2))
	for range 60 {
		b := []byte{}
		for range r.IntN(5) {
			if r.IntN(2) == 0 {
				b = append(b, byte(r.IntN(256)))
			} else {
				b = append(b, string(rune(r.IntN(0x110000)))...)
			}
		}
		inputs = append(inputs, string(b))
	}
	script := "(set-option :encoding ascii)\n(set-logic ALL)\n" + quoteDef()
	for i, s := range inputs {
		n := strconv.Itoa(i)
		script += "(declare-const q" + n + " String)\n(assert (= q" + n + " (go_quote " + stringLit(s) + ")))\n"
	}
	script += "(check-sat)\n"
	for i := range inputs {
		script += "(get-value (q" + strconv.Itoa(i) + "))\n"
	}
	cmd := exec.CommandContext(context.Background(), z3, "-in")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	answers := readSexps(string(out))
	if len(answers) != 1+len(inputs) || answers[0].atom != "sat" {
		t.Fatalf("z3 answered %s", out)
	}
	for i, s := range inputs {
		got, ok := stringValue(answers[1+i].list[0].list[1])
		if !ok || got != strconv.Quote(s) {
			t.Errorf("go_quote of %q is %q, want %q", s, got, strconv.Quote(s))
		}
	}
}
