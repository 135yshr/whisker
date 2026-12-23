package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// failingWriter refuses every write, as a full disk or a closed pipe does.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

func TestExportFailsWhenTheOutputCannotBeWritten(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "f.wsk")
	if err := os.WriteFile(path, []byte(absWhisker), 0o644); err != nil {
		t.Fatal(err)
	}
	var errOut bytes.Buffer
	code := runExport([]string{"lean", path}, failingWriter{}, &errOut)
	if code == 0 || !strings.Contains(errOut.String(), "Cannot write the Lean file") {
		t.Errorf("code %d:\n%s", code, errOut.String())
	}
}
