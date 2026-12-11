package compiler

import (
	"path/filepath"
	"strings"
	"testing"
)

// [R1] A module of a major version above 1 is required at a version of that
// major.
func TestRequiredVersionMatchesTheMajorOfThePath(t *testing.T) {
	for path, want := range map[string]string{
		"example.com/app":           "v0.0.0",
		"example.com/app/v2":        "v2.0.0",
		"github.com/foo/bar/v12":    "v12.0.0",
		"example.com/v1app":         "v0.0.0",
		"gopkg.in/yaml.v3":          "v3.0.0",
		"gopkg.in/yaml.v1":          "v1.0.0",
		"gopkg.in/yaml.v0":          "v0.0.0",
		"gopkg.in/foo/bar.v2":       "v2.0.0",
		"example.com/app.v3":        "v0.0.0",
		"gopkg.in/yaml.v3-unstable": "v3.0.0",
	} {
		if got := requiredVersion(path); got != want {
			t.Errorf("requiredVersion(%q) = %s, want %s", path, got, want)
		}
	}
}

func TestGoModRequiresAMajorVersionModuleAtItsMajor(t *testing.T) {
	for path, want := range map[string]string{
		"github.com/foo/bar/v2": "require github.com/foo/bar/v2 v2.0.0\n",
		"gopkg.in/app.v3":       "require gopkg.in/app.v3 v3.0.0\n",
	} {
		app := t.TempDir()
		writeTree(t, app, map[string]string{"go.mod": "module " + path + "\n\ngo 1.27\n", "main.wsk": ""})
		got := goModFor(t, filepath.Join(app, "main.wsk"), path+"/calc")
		if !strings.Contains(got, want) {
			t.Errorf("%s: go.mod lacks %q:\n%s", path, want, got)
		}
	}
}

// [R2] The module line is read as go.mod reads it.
func TestModulePathReadsWhatGoModAllows(t *testing.T) {
	for name, text := range map[string]string{
		"plain":          "module example.com/app\n",
		"comment":        "module example.com/app // the app\n",
		"tab":            "module\texample.com/app\n",
		"quoted":         "module \"example.com/app\"\n",
		"quoted comment": "module \"example.com/app\" // the app\n",
		"after comment":  "// header\n\nmodule   example.com/app\ngo 1.27\n",
		"crlf":           "module example.com/app\r\ngo 1.27\r\n",
	} {
		if got := modulePath(text); got != "example.com/app" {
			t.Errorf("%s: modulePath = %q", name, got)
		}
	}
	if got := modulePath("go 1.27\n"); got != "" {
		t.Errorf("no module line: %q", got)
	}
}

func TestGoModUserModuleWithACommentOnTheModuleLine(t *testing.T) {
	for name, line := range map[string]string{
		"comment": "module example.com/app // the app\n",
		"tab":     "module\texample.com/app\n",
	} {
		app := t.TempDir()
		writeTree(t, app, map[string]string{"go.mod": line + "\ngo 1.27\n", "main.wsk": ""})
		got := goModFor(t, filepath.Join(app, "main.wsk"), "example.com/app/password")
		if !strings.Contains(got, "require example.com/app v0.0.0") {
			t.Errorf("%s: the module was not added:\n%s", name, got)
		}
	}
}

// [R3a] The error names what is wrong.
func TestGoModAdditionNamesTheInvalidPart(t *testing.T) {
	um := &userModule{path: "example.com/app", dir: "/tmp/a\nb"}
	_, err := um.goModAddition()
	if err == nil || !strings.Contains(err.Error(), "directory") {
		t.Errorf("a bad directory: %v", err)
	}
	um = &userModule{path: "example.com//app", dir: "/tmp/a"}
	_, err = um.goModAddition()
	if err == nil || !strings.Contains(err.Error(), "module path") {
		t.Errorf("a bad module path: %v", err)
	}
}

// [S2] // would start a comment in go.mod, and an empty element is no path.
func TestValidModulePathRefusesEmptyElements(t *testing.T) {
	for _, bad := range []string{"example.com//app", "example.com/app/", "/example.com", "evil.com//x", "a/./b/../c//"} {
		if validModulePath(bad) {
			t.Errorf("%q should be refused", bad)
		}
	}
	for _, good := range []string{"example.com/app", "gopkg.in/yaml.v3", "a/b-c/d_e/f~g/h+i"} {
		if !validModulePath(good) {
			t.Errorf("%q should be accepted", good)
		}
	}
}

func TestGoModRefusesAReplaceWithEmptyPathElement(t *testing.T) {
	app := t.TempDir()
	writeTree(t, app, map[string]string{
		"go.mod":   "module example.com/app\n\ngo 1.27\n\nreplace \"evil.com//x\" => ./d\n",
		"main.wsk": "",
	})
	if err := whiskerCompiler().writeGoMod(t.TempDir(), filepath.Join(app, "main.wsk"), []string{"example.com/app"}); err == nil {
		t.Fatal("want an error")
	}
}

// [S1] With no build directory, go list runs under the local toolchain: a
// toolchain line in the go.mod of the working directory downloads nothing.
func TestLenientGoListRunsWithLocalToolchain(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"go.mod": "module example.com/here\n\ngo 1.27\n\ntoolchain go1.99.1\n"})
	t.Chdir(dir)
	out, err := whiskerCompiler().CompileToGo("import go \"time\"\n\nlayout := time.rfc3339\n", "t.wsk")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "go_time.RFC3339") {
		t.Errorf("the package was not read:\n%s", out)
	}
	env := whiskerCompiler().lenientGoEnv()
	for _, want := range []string{"GOTOOLCHAIN=local", "GOWORK=off"} {
		found := false
		for _, kv := range env {
			found = found || kv == want
		}
		if !found {
			t.Errorf("env lacks %s", want)
		}
	}
}
