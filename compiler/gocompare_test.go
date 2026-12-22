package compiler_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// A Go struct or handle is held whole, as a record or a handle of Go's, and
// the runtime has no == for it: comparing two is a compile error, as a list or
// a tuple of them is, rather than a defect when the program runs. A Go type
// read as a number or text (time.Duration) is still compared.
func TestComparingGoStructsOrHandlesIsACompileError(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	env := offlineGo(t)
	for name, src := range map[string]string{
		"a struct of the module":  "import go \"example.com/app/lib\"\n\nprint(lib.mk(1) == lib.mk(1))\n",
		"!= of a struct":          "import go \"example.com/app/lib\"\n\nprint(lib.mk(1) != lib.mk(2))\n",
		"a list of structs":       "import go \"example.com/app/lib\"\n\nprint([lib.mk(1)] == [lib.mk(1)])\n",
		"a handle of the library": "import go \"regexp\"\n\nr := regexp.mustCompile(\"a\")\nprint(r == r)\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeModTree(t, dir, map[string]string{
				"go.mod":     "module example.com/app\n\ngo 1.27\n",
				"lib/lib.go": "package lib\n\ntype S struct{ X int }\n\nfunc Mk(n int) S { return S{X: n} }\n",
				"main.wsk":   src,
			})
			_, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
			if err == nil || !strings.Contains(err.Error(), "cannot be compared with == or !=") {
				t.Fatalf("got %v", err)
			}
		})
	}
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":   "module example.com/app\n\ngo 1.27\n",
		"main.wsk": "import go \"time\"\n\nprint(time.second == time.second)\n",
	})
	if out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk")); err != nil || out != "true\n" {
		t.Fatalf("got %q, %v", out, err)
	}
}
