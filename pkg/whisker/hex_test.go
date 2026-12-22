package whisker_test

import (
	"math"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/whisker"
)

// valueOf parses `x := <lit>` and gives the literal bound.
func valueOf(t *testing.T, lit string) ast.Expr {
	t.Helper()
	return parseWsk(t, "x := "+lit+"\n").Stmts[0].(*ast.VarStmt).Value
}

// A hexadecimal literal is an Int, or a UInt with a u, of the value its digits
// say, and keeps its spelling in its token for the formatter.
func TestHexLiteralValues(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		src  string
		want int64
	}{
		{"0x7e", 0x7e}, {"0X7E", 0x7e}, {"0xAbC", 0xabc}, {"0x0", 0},
		{"0x7fffffffffffffff", math.MaxInt64},
		// A 0 before decimal digits is a digit like any other: never octal.
		{"0755", 755},
	} {
		lit, ok := valueOf(t, tc.src).(*ast.IntLit)
		if !ok || lit.Value != tc.want || lit.Token.Literal != tc.src {
			t.Errorf("%s = %#v, want IntLit %d spelt %s", tc.src, valueOf(t, tc.src), tc.want, tc.src)
		}
	}
	for _, tc := range []struct {
		src  string
		want uint64
	}{
		{"0xffu", 0xff}, {"0XFFFFFFFFFFFFFFFFu", math.MaxUint64}, {"0x0u", 0},
	} {
		lit, ok := valueOf(t, tc.src).(*ast.UIntLit)
		if !ok || lit.Value != tc.want || lit.Token.Literal != tc.src {
			t.Errorf("%s = %#v, want UIntLit %d spelt %s", tc.src, valueOf(t, tc.src), tc.want, tc.src)
		}
	}
}

// A hexadecimal literal that does not fit is refused as a decimal one is, and
// one with no digits or a letter that is not a digit says what is wrong.
func TestHexLiteralErrors(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		"0x8000000000000000":    "0x8000000000000000 overflows int",
		"0x10000000000000000u":  "0x10000000000000000u overflows uint",
		"-0x8000000000000000":   "0x8000000000000000 overflows int",
		"0x":                    "0x has no digits",
		"0xu":                   "0xu has no digits",
		"0xg":                   `0xg is not a number: 'g' is not a hexadecimal digit`,
		"0x1g":                  `0x1g is not a number: 'g' is not a hexadecimal digit`,
		"0xff_ff":               `0xff_ff is not a number: '_' is not a hexadecimal digit`,
		"9223372036854775808":   "9223372036854775808 overflows int",
		"18446744073709551616u": "18446744073709551616u overflows uint",
	} {
		_, errs := whisker.Parse("x := "+src+"\n", "p.wsk")
		if len(errs) != 1 || !strings.Contains(errs[0].Error(), want) {
			t.Errorf("%s: errs = %v, want one with %q", src, errs, want)
		}
	}
}

// A variant may stand for a hexadecimal value, negative too, and the smallest
// Int is one, as it is in decimal.
func TestHexVariantValues(t *testing.T) {
	t.Parallel()
	_, got := variantValues(t, "type L struct { A = 0x10, B, C = -0x8000000000000000 }\n")
	if len(got) != 3 || got[0] != 16 || got[1] != 17 || got[2] != math.MinInt64 {
		t.Errorf("values = %v, want 16 17 %d", got, int64(math.MinInt64))
	}
	_, errs := whisker.Parse("type L struct { A = 0xg }\n", "p.wsk")
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "0xg is not a number") {
		t.Errorf("errs = %v, want one saying 0xg is not a number", errs)
	}
}
