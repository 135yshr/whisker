package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

func TestACounterexampleHasSmallIntegers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, fn, detail string }{
		{"a bound", "fn f(n Int) Int\n  requires n > 100\n  ensures result == 0\n{\n  n\n}\n", "f", "n = 101"},
		{"the positive of two", "fn f(n Int) Int\n  requires n > 7 || n < -7\n  ensures result == 0\n{\n  n\n}\n", "f", "n = 8"},
		{"above the grid's exact part",
			"fn f(a Int, b Int) Int\n  requires a > 1234567 && b > 2345678\n  ensures result == 0\n{\n  1\n}\n", "f", "a = 1234568, b = 2345679"},
		// Each takes many questions, and the last is made small like the first.
		{"eight far above the grid's exact part",
			"fn f(a Int, b Int, c Int, d Int, e Int, g Int, h Int, i Int) Int\n" + large("a", "b", "c", "d", "e", "g", "h", "i") + "  ensures result < 0\n{\n  1\n}\n", "f",
			strings.ReplaceAll("a = N, b = N, c = N, d = N, e = N, g = N, h = N, i = N", "N", "500000000000000000")},
		// Near the boundary z3 does not decide, so the powers of ten stay.
		{"a product that overflows",
			"fn f(price Int, qty Int) Int\n  requires price > 0 && qty > 0\n  ensures result > 0\n{\n  price * qty\n}\n", "f",
			"price = 1000000000, qty = 10000000000"},
		{"a list and a tuple",
			"fn f(xs List[Int], p (Int, Int)) Bool\n  requires len(xs) == 2\n  ensures result\n{\n  match p { (a, b) => a + b != 5 || len(xs) != 2 }\n}\n",
			"f", "xs = [0, 0], p = (2, 3)"},
		// What the callee reads of the string's bytes is not asked while the
		// input is made small, so the input z3 first found is kept: a smaller n
		// with other bytes would break nothing.
		{"a callee that reads bytes",
			"fn head0(s String) Int\n  ensures result >= 0\n{\n  match toBytes(s) {\n    [a, b, c, d, x, ..rest] => x,\n    _ => 0,\n  }\n}\n\n" +
				"fn f(s String, n Int) Int\n  requires s == \"aaaaz\"\n  requires n >= 122\n  ensures result > n\n{\n  head0(s)\n}\n", "f", `s = "aaaaz", n = 122`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rep := solveWith(t, mustTranslate(t, tc.src, tc.fn))
			if rep.Status != verify.Counterexample {
				t.Fatalf("want a counterexample, got %+v", rep)
			}
			if rep.Detail != tc.detail {
				t.Errorf("want %s, got %+v", tc.detail, rep)
			}
			if rep.NotSmall {
				t.Errorf("z3 was stopped: %+v", rep)
			}
		})
	}
}

// large requires each of the names to be at least 5 * 10^17.
func large(names ...string) string {
	var b strings.Builder
	for _, n := range names {
		b.WriteString("  requires " + n + " >= 500000000000000000\n")
	}
	return b.String()
}
