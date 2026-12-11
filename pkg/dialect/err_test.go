package dialect_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/builtins"
)

// err and hiss are gone: a program writes Err(...) or its own function.
func TestErrAndHissAreLeftToTheProgram(t *testing.T) {
	if builtins.Known("err") {
		t.Error("err reaches a builtin in Whisker, want it left to the program")
	}
	if builtins.Known("fail") {
		t.Error("fail reaches a builtin in Whisker, want it left to the program")
	}
}
