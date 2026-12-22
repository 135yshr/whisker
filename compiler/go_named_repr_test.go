package compiler_test

import (
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// A Go named type the checker reads as a number (time.Duration as an int,
// reflect.Kind as a uint) is that number where a typed function returns it:
// the generated Go must unbox the value the bridge gave, not return it boxed.
func TestAGoNamedNumberIsReturnedFromATypedFunction(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"Duration as an int", "import go \"time\"\nfn plain() Int {\n  time.second\n}\nprint(plain())\n", "1000000000\n"},
		{"Kind as a uint", "import go \"reflect\"\nfn kind() UInt {\n  reflect.string\n}\nprint(kind())\n", "24\n"},
		// What a Go method answers takes another path through codegen.
		{"a method's Duration as an int", "import go \"time\"\neffect fn gap() Int {\n  time.unix(5, 0).sub(time.unix(2, 0))\n}\nprint(gap())\n", "3000000000\n"},
		{"a method's Kind as a uint", "import go \"reflect\"\neffect fn kind() UInt {\n  reflect.typeOf(1).kind()\n}\nprint(kind())\n", "6\n"}, // a Whisker Int is an int64 in Go
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := runBinary(t, tt.src)
			if got.status != 0 || got.stdout != tt.want {
				t.Errorf("status %d, stdout %q, stderr %q, want %q", got.status, got.stdout, got.stderr, tt.want)
			}
		})
	}
}
