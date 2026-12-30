package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// verify and check say which modules they read the Go from, once each, on the
// error stream: the module of the program and one replaced by a directory.
func TestVerifySaysTheGoModulesItReads(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	dir := writeTree(t, map[string]string{
		"app/go.mod":       "module example.com/app\n\ngo 1.27\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ../dep\n",
		"app/calc/calc.go": "package calc\n\nfunc Abs(n int) int {\n\tif n < 0 {\n\t\treturn -n\n\t}\n\treturn n\n}\n",
		"dep/go.mod":       "module example.com/dep\n\ngo 1.27\n",
		"dep/dep.go":       "package dep\n\nfunc One() int { return 1 }\n",
		"app/main.wsk":     "import go \"example.com/app/calc\"\nimport go \"example.com/dep\"\n\nfn keep(n Int) Int\n  ensures result == n\n{\n  n\n}\n\neffect fn main() {\n  print(calc.abs(dep.one()))\n}\n",
		"app/other.wsk":    "import go \"example.com/app/calc\"\n\nfn same(n Int) Int\n  ensures result == n\n{\n  n\n}\n\neffect fn main() {\n  print(calc.abs(1))\n}\n",
	})
	out, errs, code := verifyIn(t, filepath.Join(dir, "app", "main.wsk"), filepath.Join(dir, "app", "other.wsk"))
	if code != 0 {
		t.Fatalf("code %d\n%s%s", code, out, errs)
	}
	for _, want := range []string{
		"Go module example.com/app: this program's own module, read from ",
		"Go module example.com/dep: replaced by ",
	} {
		if strings.Count(errs, want) != 1 {
			t.Errorf("want %q once on the error stream:\n%s", want, errs)
		}
	}
	if strings.Contains(out, "Go module") {
		t.Errorf("the report names a module:\n%s", out)
	}
}

// writeTree writes files, named with slashes, under a directory it answers.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
