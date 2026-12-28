package goreader_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/goreader"
)

// initModule writes files into a module and answers its root, skipping
// without go.
func initModule(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	root := t.TempDir()
	files["go.mod"] = "module " + module + "\n\ngo 1.27\n"
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func goIn(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off", "GOTOOLCHAIN=local")
	return cmd
}

// A program of the module is run with the PATH, the temporary directory and
// a HOME of its own, and nothing else of the environment.
func TestRunEnvHandsOnNoSecret(t *testing.T) {
	t.Parallel()
	// The environment is handed in rather than set, so that the test runs
	// in parallel; RunEnv reads the process's own, which is checked below.
	vars := map[string]string{"WHISKER_TEST_SECRET": "hunter2", "PATH": "/usr/bin", "HOME": "/home/someone"}
	lookup := func(name string) (string, bool) {
		v, ok := vars[name]
		return v, ok
	}
	handsOnNoSecret := func(env []string) map[string]bool {
		got := map[string]bool{}
		for _, kv := range env {
			name, _, _ := strings.Cut(kv, "=")
			got[name] = true
			if name != "PATH" && name != "TMPDIR" && name != "HOME" && name != "SYSTEMROOT" {
				t.Errorf("handed on %s", kv)
			}
		}
		return got
	}
	env := goreader.RunEnvFrom("/tmp/run", lookup)
	if got := handsOnNoSecret(env); !got["PATH"] || !slices.Contains(env, "PATH=/usr/bin") || !slices.Contains(env, "HOME=/tmp/run") || slices.Contains(env, "HOME=/home/someone") {
		t.Errorf("env %v", env)
	}
	env = goreader.RunEnv("/tmp/run")
	handsOnNoSecret(env)
	if !slices.Contains(env, "HOME=/tmp/run") {
		t.Errorf("env %v", env)
	}
}

// A package of the module that runs code when a program starts, in itself or
// in a package it imports, is found, with the file and the line; one whose
// variables are only literals, constants and conversions is not. The
// standard library is left to Go.
func TestInitCodeOfTheModuleIsFound(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	const top = "package calc\n\nimport (\n\t\"strings\"\n\n\t\"" + module + "/calc/inner\"\n)\n\nfunc Max(a, b int) int { return inner.Pick(a, b) }\n\nvar _ = strings.ToUpper\n"
	const plain = "package inner\n\nconst limit = 10\n\nvar (\n\tsmall      = int8(limit)\n\tnames      = []string{\"a\", \"b\"}\n\tby         = map[string]int{\"a\": 1 + limit}\n\tf          = func() int { return 1 }\n\tnothing    int\n)\n\nfunc Pick(a, b int) int {\n\tif a > b {\n\t\treturn a\n\t}\n\treturn b\n}\n"
	for name, c := range map[string]struct {
		extra map[string]string
		want  string
	}{
		"none":            {nil, ""},
		"a func init":     {map[string]string{"calc/inner/setup.go": "package inner\n\nfunc init() {}\n"}, module + "/calc/inner (calc/inner/setup.go:3) has initialization code, which verify does not run"},
		"a computed var":  {map[string]string{"calc/setup.go": "package calc\n\nimport \"os\"\n\nvar home = os.Getenv(\"HOME\")\n"}, module + "/calc (calc/setup.go:5) has initialization code, which verify does not run"},
		"a call in a lit": {map[string]string{"calc/inner/lit.go": "package inner\n\nvar xs = []int{1, Pick(1, 2)}\n"}, module + "/calc/inner (calc/inner/lit.go:3) has initialization code, which verify does not run"},
		// The line is the one in the file, whatever a //line directive says.
		"under a line directive": {map[string]string{"calc/made.go": "package calc\n\nimport \"os\"\n\n//line made.tmpl:100\nvar home = os.Getenv(\"HOME\")\n"}, module + "/calc (calc/made.go:6) has initialization code, which verify does not run"},
		// A function the package names after a basic type is called, not
		// converted to, even from another file of the package.
		"a shadowed conversion": {map[string]string{
			"calc/inner/a.go": "package inner\n\nvar wide = uint16(3)\n",
			"calc/inner/z.go": "package inner\n\nimport \"os\"\n\nfunc uint16(n int) int {\n\t_ = os.Mkdir(\"/tmp/whisker-init\", 0o755)\n\treturn n\n}\n",
		}, module + "/calc/inner (calc/inner/a.go:3) has initialization code, which verify does not run"},
		// A function of the standard library known to touch nothing but the
		// value it makes is called as a value is computed.
		"error values and a pattern": {map[string]string{"calc/inner/errs.go": "package inner\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n\t\"regexp\"\n)\n\n" +
			"const what = \"big\"\n\nvar (\n\tErrEmpty = errors.New(\"empty\")\n\tErrBig   = errors.New(what + \": over\")\n\tErrWrap  = fmt.Errorf(\"wrap %d %q\", 1, \"x\")\n" +
			"\tdigits   = regexp.MustCompile(\"[0-9]+\")\n\tword     = regexp.MustCompilePOSIX(what)\n)\n"}, ""},
		"errors under a name of its own": {map[string]string{"calc/inner/errs.go": "package inner\n\nimport e \"errors\"\n\nvar ErrX = e.New(\"x\")\n"}, ""},
		// Errorf calls the Error, String or Format method of a value that is
		// not a literal: code no one read.
		"Errorf with a value": {map[string]string{"calc/inner/errs.go": "package inner\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n)\n\nvar ErrBase = errors.New(\"base\")\n\nvar ErrWrap = fmt.Errorf(\"wrap: %w\", ErrBase)\n"},
			module + "/calc/inner (calc/inner/errs.go:10) has initialization code, which verify does not run"},
		"Errorf with a spread": {map[string]string{"calc/inner/errs.go": "package inner\n\nimport \"fmt\"\n\nvar args = []any{1}\n\nvar ErrX = fmt.Errorf(\"x %d\", args...)\n"},
			module + "/calc/inner (calc/inner/errs.go:7) has initialization code, which verify does not run"},
		"New of a call": {map[string]string{"calc/inner/errs.go": "package inner\n\nimport \"errors\"\n\nvar ErrX = errors.New(name())\n\nfunc name() string { return \"x\" }\n"},
			module + "/calc/inner (calc/inner/errs.go:5) has initialization code, which verify does not run"},
		"another package named errors": {map[string]string{
			"calc/inner/errs.go": "package inner\n\nimport errors \"" + module + "/calc/fake\"\n\nvar ErrX = errors.New(\"x\")\n",
			"calc/fake/fake.go":  "package fake\n\n// New is not errors.New.\nfunc New(s string) error { return nil }\n",
		}, module + "/calc/inner (calc/inner/errs.go:5) has initialization code, which verify does not run"},
		"a variable named errors": {map[string]string{"calc/inner/errs.go": "package inner\n\nimport \"os\"\n\ntype finder struct{}\n\n" +
			"func (finder) New(s string) error { _ = os.Mkdir(\"/tmp/whisker-init\", 0o755); return nil }\n\nvar errors finder\n\nvar ErrX = errors.New(\"x\")\n"},
			module + "/calc/inner (calc/inner/errs.go:11) has initialization code, which verify does not run"},
		"another function of errors": {map[string]string{"calc/inner/errs.go": "package inner\n\nimport \"errors\"\n\nvar base = errors.New(\"base\")\n\nvar joined = errors.Join(base)\n"},
			module + "/calc/inner (calc/inner/errs.go:7) has initialization code, which verify does not run"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"calc/calc.go": top, "calc/inner/inner.go": plain}
			for k, v := range c.extra {
				files[k] = v
			}
			root := initModule(t, files)
			found, err := goreader.FindInitCode(goIn, root, []string{module + "/calc"}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			if found != nil {
				got = found.Error()
			}
			if got != c.want {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

// A module the module requires runs its initialization code in a program that
// links it as the module does, so it is looked in too, unless it is trusted
// as the build takes it: from the directory that replaces it, or, with no
// directory, as required and not replaced.
func TestInitCodeOfARequiredModuleIsFound(t *testing.T) {
	t.Parallel()
	const calc = "package calc\n\nimport \"example.com/dep\"\n\nfunc Max(a, b int) int { return dep.Pick(a, b) }\n"
	const dep = "package dep\n\nfunc Pick(a, b int) int {\n\tif a > b {\n\t\treturn a\n\t}\n\treturn b\n}\n"
	const setup = "package dep\n\nimport \"os\"\n\nfunc init() { _ = os.Mkdir(\"/tmp/whisker-init\", 0o755) }\n"
	const want = "example.com/dep (setup.go:5) has initialization code, which verify does not run"
	for name, c := range map[string]struct {
		files   map[string]string
		trusted []goreader.Trusted
		want    string
	}{
		"none":                     {map[string]string{"dep/dep.go": dep}, nil, ""},
		"a func init":              {map[string]string{"dep/dep.go": dep, "dep/setup.go": setup}, nil, want},
		"trusted from where it is": {map[string]string{"dep/dep.go": dep, "dep/setup.go": setup}, []goreader.Trusted{{Path: "example.com/dep", Dir: "DEP"}}, ""},
		"trusted from elsewhere":   {map[string]string{"dep/dep.go": dep, "dep/setup.go": setup}, []goreader.Trusted{{Path: "example.com/dep", Dir: "ELSEWHERE"}}, want},
		"trusted as required":      {map[string]string{"dep/dep.go": dep, "dep/setup.go": setup}, []goreader.Trusted{{Path: "example.com/dep"}}, want},
		"another module trusted":   {map[string]string{"dep/dep.go": dep, "dep/setup.go": setup}, []goreader.Trusted{{Path: module}}, want},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"calc/calc.go": calc, "dep/go.mod": "module example.com/dep\n\ngo 1.27\n"}
			for k, v := range c.files {
				files[k] = v
			}
			root := initModule(t, files)
			gomod := "module " + module + "\n\ngo 1.27\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n"
			if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(gomod), 0o644); err != nil {
				t.Fatal(err)
			}
			// DEP is where the build takes the module from, a replacement.
			var trusted []goreader.Trusted
			for _, tr := range c.trusted {
				switch tr.Dir {
				case "DEP":
					tr.Dir = filepath.Join(root, "dep")
				case "ELSEWHERE":
					tr.Dir = t.TempDir()
				}
				trusted = append(trusted, tr)
			}
			found, err := goreader.FindInitCode(goIn, root, []string{module + "/calc"}, trusted, nil)
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			if found != nil {
				got = found.Error()
			}
			if got != c.want {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

// A package whose directory has a tab in its name, in the module cache or in
// a replacement, is looked in as any other.
func TestInitCodeInADirectoryWithATabIsFound(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not allow a tab in the name of a directory")
	}
	const calc = "package calc\n\nimport \"example.com/dep\"\n\nfunc Max(a, b int) int { return dep.Pick(a, b) }\n"
	const dep = "package dep\n\nfunc init() {}\n\nfunc Pick(a, b int) int { return a }\n"
	root := initModule(t, map[string]string{
		"calc/calc.go":     calc,
		"dep\tname/go.mod": "module example.com/dep\n\ngo 1.27\n",
		"dep\tname/dep.go": dep,
	})
	gomod := "module " + module + "\n\ngo 1.27\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => \"./dep\\tname\"\n"
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}
	found, err := goreader.FindInitCode(goIn, root, []string{module + "/calc"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "example.com/dep (dep.go:3) has initialization code, which verify does not run"
	if found == nil || found.Error() != want {
		t.Errorf("got %v\nwant %s", found, want)
	}
}

// A module fetched into a module cache whose path has a tab in it is looked in
// as any other, and looking runs nothing of it.
func TestInitCodeInAModuleCacheWithATabIsFound(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not allow a tab in the name of a directory")
	}
	made := filepath.Join(t.TempDir(), "made-by-dep")
	dep := fmt.Sprintf("package dep\n\nimport \"os\"\n\nfunc init() { _ = os.Mkdir(%q, 0o755) }\n\n"+
		"func Pick(a, b int) int { return a }\n", made)
	proxy := moduleProxy(t, "example.com/dep", "v1.0.0", map[string]string{"dep.go": dep})
	const calc = "package calc\n\nimport \"example.com/dep\"\n\nfunc Max(a, b int) int { return dep.Pick(a, b) }\n"
	root := initModule(t, map[string]string{"calc/calc.go": calc})
	gomod := "module " + module + "\n\ngo 1.27\n\nrequire example.com/dep v1.0.0\n"
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(t.TempDir(), "mod"+"\t"+"cache")
	goCmd := func(dir string, args ...string) *exec.Cmd {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOPROXY="+proxy, "GOMODCACHE="+cache, "GONOSUMDB=example.com",
			"GONOSUMCHECK=1", "GOFLAGS=-mod=mod -modcacherw", "GOSUMDB=off", "GOWORK=off", "GOTOOLCHAIN=local")
		return cmd
	}
	found, err := goreader.FindInitCode(goCmd, root, []string{module + "/calc"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "example.com/dep (dep.go:5) has initialization code, which verify does not run"
	if found == nil || found.Error() != want {
		t.Errorf("got %v\nwant %s", found, want)
	}
	if _, err := os.Stat(made); err == nil {
		t.Errorf("looking for initialization code made %s", made)
	}
}

// moduleProxy writes a module proxy that serves the module path at version,
// with a go.mod and files, and answers its file URL.
func moduleProxy(t *testing.T, path, version string, files map[string]string) string {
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
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(root)}).String()
}
