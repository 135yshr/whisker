package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// errorsGo is a file of a package with the error values a Go package commonly
// has: verify reads that making them runs nothing else, and runs the package.
const errorsGo = "package calc\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n)\n\n" +
	"// ErrEmpty is a sentinel error.\nvar ErrEmpty = errors.New(\"empty\")\n\n" +
	"// ErrBig wraps nothing but a literal.\nvar ErrBig = fmt.Errorf(\"big: %d\", 100)\n"

// A package of the module, or a module it requires, that makes error values
// as a program starts is run: the proof is compared with Go, and a
// counterexample is confirmed by a run, as with a package that makes none.
func TestAPackageWithErrorValuesIsRun(t *testing.T) {
	// Not parallel: the subtests of a required module set GOPROXY, GOMODCACHE and GOFLAGS, which the Go commands of every test read.
	needZ3(t)
	offlineGo(t)
	for _, c := range []struct {
		name, wsk string
		want      []string
	}{
		{"comparison", "fn biggest(a Int, b Int) Int\n  ensures result >= a && result >= b\n{\n  calc.max(a, b)\n}\n",
			[]string{"proved: biggest\n"}},
		{"confirmation", "fn next(n Int) Int\n  requires n >= 0 && n <= 127\n  ensures result > n\n{\n  calc.inc(n)\n}\n",
			[]string{"counterexample: next (n = 127)\n", "  confirmed by a run: "}},
	} {
		t.Run("in the module/"+c.name, func(t *testing.T) {
			t.Parallel()
			path := calcApp(t, c.wsk)
			writeGuardFile(t, filepath.Dir(path), "calc/errors.go", errorsGo)
			out, errs, _ := verifyIn(t, path)
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("missing %q in:\nstdout:\n%s\nstderr:\n%s", w, out, errs)
				}
			}
			if strings.Contains(out, "unknown:") {
				t.Errorf("unknown in:\n%s", out)
			}
		})
		t.Run("in a required module/"+c.name, func(t *testing.T) {
			dep := "package dep\n\nimport \"errors\"\n\n// ErrEmpty is a sentinel error.\nvar ErrEmpty = errors.New(\"empty\")\n\n" +
				"// Pick returns a.\nfunc Pick(a, b int) int { return a }\n"
			t.Setenv("GOPROXY", serveModule(t, "example.com/dep", "v1.0.0", map[string]string{"dep.go": dep}))
			t.Setenv("GOMODCACHE", t.TempDir())
			t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
			t.Setenv("GOSUMDB", "off")
			t.Setenv("GOTOOLCHAIN", "local")
			path := calcApp(t, c.wsk)
			dir := filepath.Dir(path)
			writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n\nrequire example.com/dep v1.0.0\n")
			writeGuardFile(t, dir, "calc/use.go", "package calc\n\nimport \"example.com/dep\"\n\n// Other uses dep, so a program that links calc links dep.\nfunc Other() int { return dep.Pick(1, 2) }\n")
			out, errs, _ := verifyIn(t, path)
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("missing %q in:\nstdout:\n%s\nstderr:\n%s", w, out, errs)
				}
			}
			if strings.Contains(out, "unknown:") {
				t.Errorf("unknown in:\n%s", out)
			}
		})
	}
}
