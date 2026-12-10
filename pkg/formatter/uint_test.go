package formatter

import (
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

func TestFormatKeepsTheUIntSuffixAndType(t *testing.T) {
	const wsk = "fn f(a UInt) UInt {\n  (a * 31u + 1024u) % 7u\n}\nbig := 18446744073709551615u\n"
	if got := FormatSourceIn(dialect.Whisker, wsk, "t.wsk"); got != wsk {
		t.Errorf("whisker: got:\n%s\nwant:\n%s", got, wsk)
	}
	const messy = "x:=1024u+2u\n"
	if got, want := format(t, messy), "x := 1024u + 2u\n"; got != want {
		t.Errorf("spacing: got %q, want %q", got, want)
	}
}
