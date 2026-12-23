package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// A Float is an IEEE 754 binary64 in the solver, so a contract over it is
// proved for every value, NaN and the infinities included.
func TestVerifyProvesAContractOverFloat(t *testing.T) {
	t.Parallel()
	needZ3(t)
	wsk := "fn positive(x Float) Bool\n  ensures result == (x > 0.0)\n{\n  x > 0.0\n}\n"
	out, code := verifyFile(t, dialect.Whisker, wsk, "-strict")
	if code != 0 || !strings.Contains(out, "proved: positive") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// x + 1.0 > x is false for NaN and for the infinity, and the model is written
// the way Go writes a float64.
func TestVerifyFindsTheNaN(t *testing.T) {
	t.Parallel()
	needZ3(t)
	wsk := "fn bigger(x Float) Bool\n  ensures result\n{\n  x + 1.0 > x\n}\n"
	out, code := verifyFile(t, dialect.Whisker, wsk, "-strict")
	if code != 1 || !strings.Contains(out, "counterexample: bigger (x = ") || strings.Contains(out, "#b") || strings.Contains(out, "(fp") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// == is IEEE equality: NaN is not equal to itself, so x == x is not a theorem.
func TestVerifyFloatEqualityIsIEEE(t *testing.T) {
	t.Parallel()
	needZ3(t)
	wsk := "fn same(x Float) Bool\n  ensures result\n{\n  x == x\n}\n"
	out, code := verifyFile(t, dialect.Whisker, wsk, "-strict")
	if code != 1 || !strings.Contains(out, "counterexample: same (x = NaN)") {
		t.Errorf("code %d:\n%s", code, out)
	}
	wsk = "fn differs(x Float) Bool\n  ensures result == !(x == x)\n{\n  x != x\n}\n"
	out, code = verifyFile(t, dialect.Whisker, wsk, "-strict")
	if code != 0 || !strings.Contains(out, "proved: differs") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A run stops on a Float divided by zero (#256), so a contract that holds of the
// infinity IEEE 754 gives there is not proved, wherever the division is; one
// whose divisor cannot be zero is. -0.0 is a zero, and is >= 0.0.
func TestVerifyAsksAboutTheDivisorOfAFloat(t *testing.T) {
	t.Parallel()
	needZ3(t)
	const breaks = "breaks: the divisor in total / heads is not zero"
	head := "fn perHead(total Float, heads Float) Float\n  requires total >= 1.0 && total < 1000.0\n"
	body := "  ensures result != 0.0\n{\n  total / heads\n}\n"
	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"in a body": {head + "  requires heads >= 0.0 && heads < 100.0\n" + body,
			[]string{"counterexample: perHead (", breaks}},
		// The quotient itself is left out of what is promised: z3 takes seconds
		// over the value of a division, which a busy machine does not give it.
		"above zero": {"fn f(x Float) Bool\n  requires x > 0.0\n  ensures result\n{\n  1.0 / x == 1.0 / x || x != x\n}\n",
			[]string{"proved: f"}},
		"on one path": {"fn f(x Float) Bool\n  ensures result\n{\n  if x == 0.0 { true } else { 1.0 / x == 1.0 / x || x != x }\n}\n",
			[]string{"proved: f"}},
		"in a clause": {"fn f(x Float) Bool\n  requires 1.0 / x > 0.0\n  ensures result\n{\n  true\n}\n",
			[]string{"counterexample: f (", "breaks: the divisor in 1.0 / x is not zero"}},
		"in a clause after one that keeps zero out": {"fn f(x Float) Bool\n  requires x != 0.0\n  requires 1.0 / x > 0.0\n  ensures result\n{\n  true\n}\n",
			[]string{"proved: f"}},
		"in a function literal": {"fn f(xs List[Int], x Float) Int\n  ensures result >= 0\n{\n  len(filter(xs, fn(n Int) { 1.0 / x > 0.0 }))\n}\n",
			[]string{"counterexample: f (", "breaks: the divisor in 1.0 / x is not zero"}},
		"in a callee": {"fn div(a Float, b Float) Float {\n  a / b\n}\n\nfn f(x Float) Bool\n  ensures result\n{\n  y := div(1.0, x)\n  y == y || y != y\n}\n",
			[]string{"counterexample: f (", "breaks: error: Division by zero"}},
		"required of a callee": {"fn div(a Float, b Float) Float\n  requires b != 0.0\n{\n  a / b\n}\n\nfn f(x Float) Bool\n  requires x > 0.0\n  ensures result\n{\n  y := div(1.0, x)\n  y == y || y != y\n}\n",
			[]string{"proved: div", "proved: f"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, code := verifyFile(t, dialect.Whisker, c.src, "-strict")
			ok := (code == 0) == strings.HasPrefix(c.want[0], "proved")
			for _, w := range c.want {
				ok = ok && strings.Contains(out, w)
			}
			if !ok {
				t.Errorf("want %q, got code %d:\n%s", c.want, code, out)
			}
		})
	}
}

// Float arithmetic that overflows gives an infinity, not a defect, and a divisor
// that is a literal other than zero cannot stop a run: neither is asked about.
func TestVerifyFloatArithmeticHasNoObligations(t *testing.T) {
	t.Parallel()
	needZ3(t)
	wsk := "fn half(x Float) Float\n  requires x >= 0.0\n  ensures result <= x\n{\n  x / 2.0\n}\n"
	out, code := verifyFile(t, dialect.Whisker, wsk, "-strict")
	if code != 0 || !strings.Contains(out, "proved: half") || strings.Contains(out, "divisor") {
		t.Errorf("code %d:\n%s", code, out)
	}
	wsk = "fn flip(x Float) Float\n  ensures result == 0.0 - x || x != x || x == 0.0\n{\n  -x\n}\n"
	out, code = verifyFile(t, dialect.Whisker, wsk, "-strict")
	if code != 0 || !strings.Contains(out, "proved: flip") {
		t.Errorf("code %d:\n%s", code, out)
	}
}
