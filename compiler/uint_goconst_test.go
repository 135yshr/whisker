package compiler_test

import "testing"

// A Go constant that fits a uint64 but not an int64 is a UInt: it prints as
// itself, and takes part in UInt arithmetic, in a typed function as well as at
// the top level.
func TestGoConstantPastInt64IsAUInt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
	}{
		{"top level", "import go \"math\"\n\nprint(math.maxUint64)\nprint(math.maxUint64 % 1024u)\nprint(math.maxUint64)\n"},
		{"typed", "import go \"math\"\n\nfn low(x UInt) UInt {\n  x % 1024u\n}\nprint(math.maxUint64)\nprint(low(math.maxUint64))\nprint(math.maxUint64)\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := runBinary(t, tt.src)
			want := "18446744073709551615\n1023\n18446744073709551615\n"
			if got.status != 0 || got.stdout != want {
				t.Errorf("status %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
			}
		})
	}
}
