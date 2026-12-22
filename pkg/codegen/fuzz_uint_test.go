package codegen_test

import (
	"strings"
	"testing"
)

// A UInt parameter is fuzzed as a Go uint64, seeded with uint64 literals and
// boxed with NewUInt; the report writes it as the literal 7u.
func TestAFuzzParameterMayBeAUInt(t *testing.T) {
	t.Parallel()
	_, tests := generateFuzz(t, "fn fuzzU(x UInt) {\n  seed(7u)\n  assert(x == x)\n}\n")
	for _, want := range []string{"f.Add(uint64(7))", "x_raw uint64", "rt.NewUInt(x_raw)", "x=%du"} {
		if !strings.Contains(tests, want) {
			t.Errorf("missing %q in:\n%s", want, tests)
		}
	}
}
