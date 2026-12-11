package rttesting_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// A test that fails by panicking reports the panic's message, as one that
// returns an error does: a typed function's failing builtin panics with the
// message.
func TestAPanickingTestReportsThePanicsMessage(t *testing.T) {
	panicking := rt.NewFunc("test", func(args ...rt.Value) rt.Value {
		panic("error: Division by zero")
	})

	buf, _ := setup(t)
	rttesting.Run(rt.NewString("test_divide"), panicking)
	if got := buf.String(); !strings.Contains(got, "FAIL: test_divide - error: Division by zero") {
		t.Errorf("Run reported %q", got)
	}

	buf, _ = setup(t)
	rttesting.Example(rt.NewString("exampleDivide"), panicking, rt.NewString(""))
	if got := buf.String(); !strings.Contains(got, "FAIL: exampleDivide - panic: error: Division by zero") {
		t.Errorf("Example reported %q", got)
	}
}

// A value the program set is quoted in an error as it was set.
func TestAPropertyConfigErrorQuotesTheValueAsSet(t *testing.T) {
	t.Setenv("WHISKER_PROP_COUNT", "a: b")
	_, _, err := rttesting.PropConfig()
	if err == nil || err.Error() != `error: the number of cases must be 1 or more, got "a: b"` {
		t.Errorf("PropConfig: %v", err)
	}
}
