package cli

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// verify does not run the initialization code of a module the module
// requires, even when the module cache it is fetched into has a tab in its
// path: a proof whose Go cannot be compared without it is unknown, and so is
// a counterexample that cannot be run without it.
func TestInitializationCodeOfAModuleInACacheWithATabIsNotRun(t *testing.T) {
	// Not parallel: sets GOPROXY, GOMODCACHE and GOFLAGS, which the Go commands of every test read.
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not allow a tab in the name of a directory")
	}
	needZ3(t)
	offlineGo(t)
	const found = "example.com/dep (dep.go:5) has initialization code, which verify does not run)\n"
	for _, c := range []struct {
		name, wsk, want string
	}{
		{"comparison", "fn biggest(a Int, b Int) Int\n  ensures result >= a && result >= b\n{\n  calc.max(a, b)\n}\n",
			"unknown: biggest (the Go functions it reads could not be compared with Go: " + found},
		{"confirmation", "fn next(n Int) Int\n  requires n >= 0 && n <= 127\n  ensures result > n\n{\n  calc.inc(n)\n}\n",
			"unknown: next (the solver found n = 127, which breaks ensures result > n, but a run of next(127) in Go could not be made to confirm it: " + found},
	} {
		t.Run(c.name, func(t *testing.T) {
			made := filepath.Join(t.TempDir(), "made-by-dep")
			dep := fmt.Sprintf("package dep\n\nimport \"os\"\n\nfunc init() { _ = os.Mkdir(%q, 0o755) }\n\n"+
				"func Pick(a, b int) int { return a }\n", made)
			t.Setenv("GOPROXY", serveModule(t, "example.com/dep", "v1.0.0", map[string]string{"dep.go": dep}))
			t.Setenv("GOMODCACHE", filepath.Join(t.TempDir(), "mod"+"\t"+"cache"))
			t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
			t.Setenv("GOSUMDB", "off")
			t.Setenv("GOTOOLCHAIN", "local")
			path := calcApp(t, c.wsk)
			dir := filepath.Dir(path)
			writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n\nrequire example.com/dep v1.0.0\n")
			writeGuardFile(t, dir, "calc/use.go", "package calc\n\nimport \"example.com/dep\"\n\n// Other uses dep, so a program that links calc links dep.\nfunc Other() int { return dep.Pick(1, 2) }\n")
			out, errs, code := verifyIn(t, path)
			if code != 1 || !strings.Contains(out, c.want) {
				t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
			if _, err := os.Stat(made); err == nil {
				t.Errorf("the init of dep ran")
			}
		})
	}
}

// serveModule writes a module proxy that serves the module path at version,
// with a go.mod and files, and answers its file URL.
func serveModule(t *testing.T, path, version string, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	v := filepath.Join(root, filepath.FromSlash(path), "@v")
	if err := os.MkdirAll(v, 0o755); err != nil {
		t.Fatal(err)
	}
	gomod := "module " + path + "\n\ngo 1.27\n"
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	all := map[string]string{"go.mod": gomod}
	for name, text := range files {
		all[name] = text
	}
	for name, text := range all {
		w, err := zw.Create(path + "@" + version + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{
		version + ".zip":  zbuf.Bytes(),
		version + ".mod":  []byte(gomod),
		version + ".info": []byte(`{"Version":"` + version + `","Time":"2024-01-01T00:00:00Z"}`),
		"list":            []byte(version + "\n"),
	} {
		if err := os.WriteFile(filepath.Join(v, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A Windows path starts with its drive, and the path of a file URL with "/".
	return (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(root), "/")}).String()
}
