package formatter

import (
	"testing"
)

// A hexadecimal literal is printed as it was written: the case of its x and of
// its digits, and its u.
func TestFormatKeepsAHexLiteralAsWritten(t *testing.T) {
	t.Parallel()
	const wsk = "fn allUsable(s String) Bool {\n  filter(toBytes(s), fn(b) { b < 0x21 || b > 0x7e }) == []\n}\nbig := 0XFFFFFFFFFFFFFFFFu\nn := -0xAbC + 0755\n"
	got := FormatSource(wsk, "t.wsk")
	if got != wsk {
		t.Errorf("got:\n%s\nwant:\n%s", got, wsk)
	}
	if again := FormatSource(got, "t.wsk"); again != got {
		t.Errorf("not idempotent:\n%s", again)
	}
	const messy = "x:=0x7e+0xffu\n"
	if got, want := format(t, messy), "x := 0x7e + 0xffu\n"; got != want {
		t.Errorf("spacing: got %q, want %q", got, want)
	}
}
