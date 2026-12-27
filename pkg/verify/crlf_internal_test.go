package verify

import (
	"bytes"
	"testing"
)

// What z3 writes on Windows is read as what it writes elsewhere.
func TestTheStepsOfACRLFAnswerAreRead(t *testing.T) {
	t.Parallel()
	out := bytes.NewBufferString("unknown\r\n(:rlimit 10000000)\r\n")
	unixLines(out)
	text, used := stepsMade(out.String())
	if text != "unknown\n" || used != 10_000_000 {
		t.Errorf("text %q, used %d", text, used)
	}
}
