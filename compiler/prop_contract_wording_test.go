package compiler_test

import (
	"strings"
	"testing"
)

// The refusal names the words Whisker has (requires / ensures) and points at
// assert, a builtin that exists.
func TestAContractRefusalSpeaksInWhiskersWords(t *testing.T) {
	t.Parallel()
	_, err := whiskerCompiler().CompileTestToGo("fn propA(x Int)\n  requires x > 0\n{\n  assert(true)\n}\n", "p_test.wsk")
	if err == nil {
		t.Fatal("want a refusal")
	}
	msg := err.Error()
	if !strings.Contains(msg, "(requires / ensures)") || !strings.Contains(msg, "with assert") {
		t.Errorf("got %q", msg)
	}
	for _, old := range []string{"beg", "vow", "judge"} {
		if strings.Contains(msg, old) {
			t.Errorf("%q still in %q", old, msg)
		}
	}
}
