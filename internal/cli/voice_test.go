package cli

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"fmt"

	"github.com/135yshr/whisker/compiler"
)

// The tool's own messages say "error:" and drop the "nya~".
func TestTheToolSpeaksInWhiskersVoice(t *testing.T) {
	var buf bytes.Buffer
	w := voiced{func() io.Writer { return &buf }}

	fmt.Fprintln(w, "hello.wsk:1:7: Hiss! undefined variable x, nya~")
	if got := buf.String(); got != "hello.wsk:1:7: error: undefined variable x\n" {
		t.Errorf("whisker said %q", got)
	}
}

// A file the compiler could not read is named as it is, even when its name
// holds what looks like one of the markers: the message is voiced before the
// name goes in.
func TestAFileNameIsNotTakenForAMarker(t *testing.T) {
	var buf bytes.Buffer
	w := voiced{func() io.Writer { return &buf }}
	cause := errors.New("open x, nya~: y.wsk: no such file or directory")

	report(w, &compiler.ReadError{Path: "x, nya~: y.wsk", Err: cause})
	if got, want := buf.String(), "error: Cannot read x, nya~: y.wsk: open x, nya~: y.wsk: no such file or directory\n"; got != want {
		t.Errorf("whisker said %q, want %q", got, want)
	}

	// A message the tool writes itself takes the name in the same way.
	buf.Reset()
	sayf(w, "Hiss! %s is not found; %s reads %s files, nya~\n", "a, nya~: b.wsk", "whisker", ".wsk")
	if got, want := buf.String(), "error: a, nya~: b.wsk is not found; whisker reads .wsk files\n"; got != want {
		t.Errorf("whisker said %q, want %q", got, want)
	}
}

// The tool's own messages go through voiced; when the real writer fails, the
// failure is handed back rather than swallowed.
func TestVoicedReportsAFailingWriter(t *testing.T) {
	w := voiced{func() io.Writer { return failingWriter{} }}
	n, err := w.Write([]byte("hello\n"))
	if err == nil || n != 0 {
		t.Errorf("Write = %d, %v; want the writer's error", n, err)
	}
}
