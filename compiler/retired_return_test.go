package compiler_test

import (
	"strings"
	"testing"
)

// [決定] return is a compile error: the compiler reads a source with the
// dialect itself, never the formatter's copy that still reads the word.
func TestCompilingReturnIsRefused(t *testing.T) {
	t.Parallel()
	c := whiskerCompiler()
	_, err := c.CompileToGo("fn f(x Int) Int {\n  return x\n}\nprint(f(1))\n", "t.wsk")
	if err == nil || !strings.Contains(err.Error(), "return was removed: a function gives the value of the last expression of its body") {
		t.Errorf("got %v, want the message that says return was removed", err)
	}
	_, err = c.CompileToGo("return := 1\n", "t.wsk")
	if err == nil {
		t.Error("return is reserved, so it cannot name a variable")
	}
}
