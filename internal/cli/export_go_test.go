package cli

import (
	"bytes"
	"os"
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

// A theorem of a test file would rest on less than what the file it tests is
// when that file imports another, whose names were not read.
func TestExportLeanRefusesATestOfAProgramOfSeveralFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"lib.wsk":      "x := 1\n",
		"app.wsk":      "import \"lib\"\nfn len(s String) Int { 0 - 1 }\n",
		"app_test.wsk": "fn propLen(s String) { assert(len(s) >= 0) }\n",
		// One without a property calls the len of app.wsk too.
		"plain.wsk":      "import \"lib\"\nfn len(s String) Int { 0 - 1 }\n",
		"plain_test.wsk": "fn size(s String) Int\n  ensures result >= 0\n{ len(s) }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"app.wsk", "app_test.wsk", "plain_test.wsk"} {
		out, errs, code := exportPath(t, filepath.Join(dir, name))
		if code == 0 || out != "" || !strings.Contains(errs, "a program of several files yet") {
			t.Errorf("%s: code %d\nstdout:\n%s\nstderr:\n%s", name, code, out, errs)
		}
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
