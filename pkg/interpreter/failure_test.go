package interpreter_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/interpreter"
	"github.com/135yshr/whisker/pkg/whisker"
)

// failureOf runs a Whisker program the way the playground does and describes
// how it ended.
func failureOf(t *testing.T, src string) interpreter.Failure {
	t.Helper()
	prog, perrs := whisker.Parse(src, "playground.wsk")
	if len(perrs) > 0 {
		t.Fatalf("parse: %v", perrs)
	}
	ti, errs := checker.New().Check(prog)
	if len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	var out bytes.Buffer
	in := interpreter.New(&out)
	in.SetTypeInfo(ti)
	err := in.RunSafe(prog)
	if err == nil {
		t.Fatal("the program ran to the end")
	}
	return interpreter.Describe(err)
}

// The values of a report are the program's own: a string that holds what
// looks like a message's framing is shown as it is.
// Not parallel: asserts on the source position the runtime keeps in one process-wide variable (rt.Here), which other tests' programs overwrite.
func TestADefectsValuesAreShownAsTheyAre(t *testing.T) {
	const wsk = "fn f(s String) String\n  requires s == \"\"\n{\n  s\n}\n_ := f(\"error: mine\")\n"
	f := failureOf(t, wsk)
	if !f.Defect {
		t.Fatal("not a defect")
	}
	if want := `playground.wsk:6:6: contract violated: f requires s == ""` + "\n" + `  s = "error: mine"`; f.Message != want {
		t.Errorf("message = %q, want %q", f.Message, want)
	}
}

// Whatever came before it, a defect has a heading, in the dialect's voice.
func TestADefectHasAHeadingInTheDialectsVoice(t *testing.T) {
	t.Parallel()
	wsk := failureOf(t, "fn f(n Int) Int\n  requires n > 0\n{\n  n\n}\n_ := f(0)\n")
	if want := "--- contract violated: the program stopped (status 3) ---"; wsk.Heading != want {
		t.Errorf("whisker heading = %q, want %q", wsk.Heading, want)
	}
	// An operation that cannot be done is a defect too, voiced the same way.
	oops := failureOf(t, "print(1 / 0)\n")
	if !oops.Defect || oops.Heading != wsk.Heading || !strings.Contains(oops.Message, "Division by zero") {
		t.Errorf("a division by zero is described as %+v", oops)
	}
}

// An overflow names the type in the dialect's spelling: Int and UInt.
// Not parallel: asserts on the source position the runtime keeps in one process-wide variable (rt.Here), which other tests' programs overwrite.
func TestAnOverflowNamesTheTypeInTheDialectsSpelling(t *testing.T) {
	tests := []struct {
		src  string
		want string
	}{
		{"x := 9223372036854775806\nprint(x + 2)\n", "playground.wsk:2:1: error: Integer overflow: 9223372036854775806 + 2 does not fit in an Int"},
		{"u := 1u\nprint(u - 2u)\n", "playground.wsk:2:1: error: Integer overflow: 1 - 2 does not fit in a UInt"},
	}
	for _, tt := range tests {
		f := failureOf(t, tt.src)
		if !f.Defect || !strings.Contains(f.Message, tt.want) {
			t.Errorf("message = %q (defect %v), want it to contain %q", f.Message, f.Defect, tt.want)
		}
	}
}
