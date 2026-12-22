package formatter

import (
	"testing"
)

func TestFormatKeepsTheUIntSuffixAndType(t *testing.T) {
	t.Parallel()
	const wsk = "fn f(a UInt) UInt {\n  (a * 31u + 1024u) % 7u\n}\nbig := 18446744073709551615u\n"
	if got := FormatSource(wsk, "t.wsk"); got != wsk {
		t.Errorf("whisker: got:\n%s\nwant:\n%s", got, wsk)
	}
	const messy = "x:=1024u+2u\n"
	if got, want := format(t, messy), "x := 1024u + 2u\n"; got != want {
		t.Errorf("spacing: got %q, want %q", got, want)
	}
}
