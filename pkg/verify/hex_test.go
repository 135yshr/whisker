package verify_test

import (
	"strings"
	"testing"
)

// A hexadecimal literal is the bit vector of its value, like the decimal one
// it equals.
func TestAHexLiteralIsItsValue(t *testing.T) {
	t.Parallel()
	v, err := translate(t, "fn printable(b Int) Bool\n  ensures result == (b > 0x20 && b < 0x7f)\n{\n  b >= 0x21 && b <= 0x7e\n}\n", "printable")
	if err != nil {
		t.Fatal(err)
	}
	s := script(v)
	for _, want := range []string{"(_ bv32 64)", "(_ bv127 64)", "(_ bv33 64)", "(_ bv126 64)"} {
		if !strings.Contains(s, want) {
			t.Errorf("script lacks %q:\n%s", want, s)
		}
	}
	v, err = translate(t, "fn top(h UInt) UInt\n  ensures result == 0xFFFFFFFFFFFFFFFFu\n{\n  0xffffffffffffffffu\n}\n", "top")
	if err != nil {
		t.Fatal(err)
	}
	if s := script(v); !strings.Contains(s, "(_ bv18446744073709551615 64)") {
		t.Errorf("script lacks the largest UInt:\n%s", s)
	}
}
