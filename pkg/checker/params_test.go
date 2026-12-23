package checker_test

import (
	"strings"
	"testing"
)

// Two parameters of one function, or of one lambda, with the same name are
// refused: the second would hide the first, and the Go built from it does not
// compile.
func TestAParameterNamedTwiceIsRefused(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"fn":     "fn f(xs Int, xs Int) Int {\n  xs\n}\nprint(f(1, 2))\n",
		"lambda": "print(fn(a Int, a Int) { a }(1, 2))\n",
	} {
		if got := checkErrors(t, src); !strings.Contains(got, "is declared twice") {
			t.Errorf("%s: got %q, want the parameter refused", name, got)
		}
	}
	if got := checkErrors(t, "fn f(a Int, b Int) Int {\n  a + b\n}\nprint(f(1, 2))\n"); got != "" {
		t.Errorf("two names: %s", got)
	}
}
