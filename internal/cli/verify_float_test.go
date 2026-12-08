package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker-site/pkg/dialect"
)

// A Float is an IEEE 754 binary64 in the solver, so a contract over it is
// proved for every value, NaN and the infinities included.
func TestVerifyProvesAContractOverFloat(t *testing.T) {
	needZ3(t)
	wsk := "fn positive(x Float) Bool\n  ensures result == (x > 0.0)\n{\n  x > 0.0\n}\n"
	out, code := verifyFile(t, dialect.Whisker, wsk, "-strict")
	if code != 0 || !strings.Contains(out, "proved: positive") {
		t.Errorf("code %d:\n%s", code, out)
	}
	meow := "meow positive(x float) bool\n  vow prey == (x > 0.0)\n{\n  x > 0.0\n}\n"
	out, code = verifyFile(t, dialect.Meow, meow, "-strict")
	if code != 0 || !strings.Contains(out, "proved: positive") {
		t.Errorf("meow: code %d:\n%s", code, out)
	}
}

// x + 1.0 > x is false for NaN and for the infinity, and the model is written
// the way Go writes a float64.
func TestVerifyFindsTheNaN(t *testing.T) {
	needZ3(t)
	wsk := "fn bigger(x Float) Bool\n  ensures result\n{\n  x + 1.0 > x\n}\n"
	out, code := verifyFile(t, dialect.Whisker, wsk, "-strict")
	if code != 1 || !strings.Contains(out, "counterexample: bigger (x = ") || strings.Contains(out, "#b") || strings.Contains(out, "(fp") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// == is IEEE equality: NaN is not equal to itself, so x == x is not a theorem.
func TestVerifyFloatEqualityIsIEEE(t *testing.T) {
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

// Dividing a float by zero is not a failure, so there is no obligation for it,
// and arithmetic that overflows gives an infinity, not a defect.
func TestVerifyFloatArithmeticHasNoObligations(t *testing.T) {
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
