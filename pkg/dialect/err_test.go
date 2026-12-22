package dialect_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/builtins"
)

// err and fail are gone: a program writes Err(...) or its own function.
func TestErrAndFailAreLeftToTheProgram(t *testing.T) {
	t.Parallel()
	if builtins.Known("err") {
		t.Error("err reaches a builtin in Whisker, want it left to the program")
	}
	if builtins.Known("fail") {
		t.Error("fail reaches a builtin in Whisker, want it left to the program")
	}
}
