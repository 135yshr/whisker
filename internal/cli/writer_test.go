package cli

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/135yshr/whisker/compiler"
)

// A file the compiler could not read is named as it is, with the cause after
// it.
func TestAFileThatCannotBeReadIsNamedAsItIs(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	cause := errors.New("open x: y.wsk: no such file or directory")

	report(&buf, &compiler.ReadError{Path: "x: y.wsk", Err: cause})
	if got, want := buf.String(), "error: Cannot read x: y.wsk: open x: y.wsk: no such file or directory\n"; got != want {
		t.Errorf("whisker said %q, want %q", got, want)
	}
}

// The tool's own messages go through stdWriter; when the real writer fails,
// the failure is handed back rather than swallowed.
func TestStdWriterReportsAFailingWriter(t *testing.T) {
	t.Parallel()
	w := stdWriter{func() io.Writer { return failingWriter{} }}
	n, err := w.Write([]byte("hello\n"))
	if err == nil || n != 0 {
		t.Errorf("Write = %d, %v; want the writer's error", n, err)
	}
}
