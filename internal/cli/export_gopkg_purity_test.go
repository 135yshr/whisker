package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// export go judges what is pure as verify -strict does, whatever kind of Go
// package the program imports: the standard library, the user's own module,
// and either of them through a file the program imports.
func TestExportGoJudgesAGoCallAsVerifyStrictDoes(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27\n",
		"calc/calc.go": `package calc

func Double(n int64) int64 { return n * 2 }

var calls int64

func Count() int64 { calls++; return calls }
`,
		"std.wsk":      "import go \"strings\"\n\nfn up(a String) String { strings.toUpper(a) }\n",
		"own.wsk":      "import go \"example.com/app/calc\"\n\nfn twice(n Int) Int { calc.double(n) }\n",
		"files.wsk":    "import \"std\"\nimport \"own\"\n\nfn both(a String) (String, Int) { (std.up(a), own.twice(len(a))) }\n",
		"readfile.wsk": "import go \"os\"\n\nfn size(p String) Int {\n  _ := os.readFile(p)\n  1\n}\n",
		"clock.wsk":    "import go \"time\"\n\nfn at(n Int) Int {\n  _ := time.now()\n  n\n}\n",
		"mixed.wsk":    "import go \"strings\"\nimport go \"os\"\n\nfn up(a String) String { strings.toUpper(a) }\nfn home(a String) String { os.getenv(a) }\n",
		"state.wsk":    "import go \"example.com/app/calc\"\n\nfn tick(n Int) Int { calc.count() + n }\n",
		"through.wsk":  "import \"state\"\n\nfn next(n Int) Int { state.tick(n) }\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	export := func(file string) (dir, errs string, code int) {
		dir = filepath.Join(t.TempDir(), "out")
		var out, errBuf strings.Builder
		code = runExport([]string{"go", filepath.Join(root, file), "-o", dir}, &out, &errBuf)
		return dir, errBuf.String(), code
	}

	for file, want := range map[string]string{
		"std.wsk":   "func Up(",
		"own.wsk":   "func Twice(",
		"files.wsk": "func Both(",
	} {
		dir, errs, code := export(file)
		if code != 0 {
			t.Errorf("%s: code %d:\n%s", file, code, errs)
			continue
		}
		if _, src := readGo(t, dir); !strings.Contains(src, want) {
			t.Errorf("%s: no %q in:\n%s", file, want, src)
		}
	}

	for file, call := range map[string]string{
		"readfile.wsk": "os.readFile",
		"clock.wsk":    "time.now",
		"mixed.wsk":    "os.getenv",
		"state.wsk":    "calc.count",
		"through.wsk":  "calc.count",
	} {
		dir, errs, code := export(file)
		if code == 0 || !strings.Contains(errs, "is pure, so it cannot call "+call) {
			t.Errorf("%s: code %d:\n%s", file, code, errs)
		}
		if _, err := os.Stat(dir); err == nil {
			t.Errorf("%s: nothing should be written when the file does not check", file)
		}
	}
}
