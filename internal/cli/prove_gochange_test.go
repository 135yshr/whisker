package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// moduleOfDouble writes a Go module whose Double a program imports, and
// answers the program and the Go file.
func moduleOfDouble(t *testing.T) (program, goFile string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("go.mod", "module example.com/shop\n\ngo 1.27\n")
	goFile = write("lib/lib.go", "package lib\n\nfunc Double(n int) int { return n * 2 }\n")
	program = write("main.wsk", "import go \"example.com/shop/lib\"\n\nfn twice(n Int) Int\n  ensures result == n + n\n{\n  lib.double(n)\n}\n")
	return program, goFile
}

// A Go file of the module edited while prove runs stops prove: neither a
// difference of the model's nor a counterexample of a run made since is said
// of the theorems, which were written from the Go as it was.
func TestProveStopsWhenTheGoOfTheModuleChangedWhileItRan(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	const edited = "package lib\n\nfunc Double(n int) int { return n * 3 }\n"
	for name, change := range map[string]func(t *testing.T, goFile string){
		"edited": func(t *testing.T, goFile string) {
			if err := os.WriteFile(goFile, []byte(edited), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"added": func(t *testing.T, goFile string) {
			if err := os.WriteFile(filepath.Join(filepath.Dir(goFile), "more.go"), []byte("package lib\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"removed": func(t *testing.T, goFile string) {
			if err := os.Rename(goFile, goFile+".bak"); err != nil {
				t.Fatal(err)
			}
		},
	} {
		for _, stage := range []string{"compare", "search"} {
			t.Run(name+" at the "+stage, func(t *testing.T) {
				program, goFile := moduleOfDouble(t)
				asked := false
				withProvers(t, func(context.Context, string) (string, error) {
					asked = true
					return "", nil
				}, leanTaking)
				if stage == "compare" {
					setEnv(t).compare = func(_ model, stderr io.Writer) bool {
						change(t, goFile)
						fmt.Fprintln(stderr, "differs from Go: lib.Double")
						return false
					}
				} else {
					setEnv(t).search = func(s search, stderr io.Writer) (searched, bool) {
						change(t, goFile)
						return searched{refused: []string{"twice_ensures_1"}}, true
					}
				}
				var out, errOut bytes.Buffer
				code := runProve(envOf(t), []string{program}, &out, &errOut)
				said := errOut.String()
				if code != 1 || asked || out.Len() != 0 {
					t.Errorf("code %d, asked %v, stdout %q:\n%s", code, asked, out.String(), said)
				}
				if !strings.Contains(said, "error: the Go of the module changed while prove ran (lib/") || !strings.Contains(said, "run prove again") {
					t.Errorf("stderr:\n%s", said)
				}
				if strings.Contains(said, "differs from Go") || strings.Contains(said, "refused") {
					t.Errorf("a failure is said of the old theorem:\n%s", said)
				}
			})
		}
	}
}

// A file a build does not read, edited while prove runs, stops nothing.
func TestProveGoesOnWhenNoGoOfTheModuleChanged(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	program, goFile := moduleOfDouble(t)
	withProvers(t, func(context.Context, string) (string, error) {
		return "### proof twice_ensures_1\nrfl\n", nil
	}, leanTaking)
	setEnv(t).search = func(search, io.Writer) (searched, bool) {
		for _, name := range []string{"README.md", "lib_test.go"} {
			if err := os.WriteFile(filepath.Join(filepath.Dir(goFile), name), []byte("package lib\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return searched{}, true
	}
	var out, errOut bytes.Buffer
	if code := runProve(envOf(t), []string{program}, &out, &errOut); code != 0 {
		t.Errorf("code %d:\n%s", code, errOut.String())
	}
}

// The go.mod of a module that the program imports nothing of is not read, as a
// build does not read it.
func TestProveReadsNoGoModOfAnUnrelatedModule(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	dir := t.TempDir()
	program := filepath.Join(dir, "main.wsk")
	for path, text := range map[string]string{
		filepath.Join(dir, "go.mod"): "module example.com/other\n\ngarbage\n",
		program:                      "import go \"strings\"\n\nfn trimmed(s String) String\n  ensures result == strings.trimSpace(s)\n{\n  strings.trimSpace(s)\n}\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	withProvers(t, func(context.Context, string) (string, error) {
		return "### proof trimmed_ensures_1\nrfl\n", nil
	}, leanTaking)
	setEnv(t).search = func(search, io.Writer) (searched, bool) { return searched{}, true }
	var out, errOut bytes.Buffer
	if code := runProve(envOf(t), []string{program}, &out, &errOut); code != 0 {
		t.Errorf("code %d:\n%s", code, errOut.String())
	}
}
