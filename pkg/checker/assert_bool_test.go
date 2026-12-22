package checker_test

import (
	"strings"
	"testing"
)

// assert and assertNot take a condition, and there is no truthiness.
func TestAssertionsWantABoolCondition(t *testing.T) {
	t.Parallel()
	for _, src := range []string{"assert(1)\n", "assertNot(\"x\")\n", "assert(1, \"msg\")\n"} {
		if got := checkErrors(t, src); !strings.Contains(got, "expects a bool condition") {
			t.Errorf("%q: got %q", src, got)
		}
	}
	if got := checkErrors(t, "assert(1 == 1)\nassertNot(1 > 2, \"m\")\n"); got != "" {
		t.Errorf("a bool condition was refused: %q", got)
	}
}
