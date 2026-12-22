package leanexport_test

import (
	"strings"
	"testing"
)

// A hexadecimal literal is exported as the number it is, in decimal.
func TestAHexLiteralIsExportedAsItsValue(t *testing.T) {
	t.Parallel()
	r := export(t, "fn mask(x Int, h UInt) Bool {\n  x > 0x7e && h > 0xffu\n}\n", withTheorems)
	if !strings.Contains(r.Source, "x > 126") || !strings.Contains(r.Source, "h > 255") {
		t.Errorf("got:\n%s", r.Source)
	}
}
