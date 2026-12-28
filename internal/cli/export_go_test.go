package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// exportPath runs export lean on a file that is already written.
func exportPath(t *testing.T, path string, extra ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	args := append([]string{"lean", path}, extra...)
	code = runExport(args, &out, &errOut)
	return out.String(), errOut.String(), code
}

// [1] export reads the Go packages a program imports, as check and verify do:
// a pure function that calls a pure Go function is pure.
func TestExportLeanReadsTheGoPackages(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/password\"\n\nfn add(a Int, b Int) Int { a + b }\n\nfn twice(n Int) Int { password.double(n) }\n")
	out, errs, code := exportPath(t, path)
	if code != 0 || strings.Contains(errs, "side effects") || !strings.Contains(out, "def add") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A test file that holds no property is exported though the file it tests has a
// syntax error.
func TestExportLeanOfATestOfAFileWithASyntaxError(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{
		"app.wsk":      "fn broken(\n",
		"app_test.wsk": "fn size(s String) Int { len(s) }\n",
	})
	if out, errs, code := exportPath(t, filepath.Join(dir, "app_test.wsk")); code != 0 || !strings.Contains(out, "def size") {
		t.Errorf("code %d\n%s\n%s", code, out, errs)
	}
}
