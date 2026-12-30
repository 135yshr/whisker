package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// test -fuzz and test -mutate say the modules they read the Go from, as test
// does.
func TestFuzzAndMutateSayTheGoModulesTheyRead(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	const imp = "import go \"example.com/app/calc\"\n\n"
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"calc/calc.go": "package calc\n\nfunc Twice(n int) int { return n * 2 }\n",
		"a.wsk":        imp + "fn twice(n Int) Int {\n  calc.twice(n) + 0\n}\n",
		"a_test.wsk":   "testTwice := test(\"twice\", fn() {\n  assertEq(twice(2), 4)\n})\n",
		"f_test.wsk":   imp + "fn fuzzTwice(n Int) {\n  assertEq(calc.twice(n), n + n)\n}\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, args := range map[string][]string{
		"fuzz":   {"test", "-fuzz", "-fuzztime", "1x", filepath.Join(dir, "f_test.wsk")},
		"mutate": {"test", "-mutate", filepath.Join(dir, "a.wsk"), filepath.Join(dir, "a_test.wsk")},
	} {
		t.Run(name, func(t *testing.T) {
			out, errs, err := tool(t, "whisker", args...)
			const want = "Go module example.com/app: this program's own module, read from "
			if err != nil || strings.Count(errs, want) != 1 {
				t.Errorf("%v: want %q once on the error stream:\n%s%s", err, want, out, errs)
			}
		})
	}
}
