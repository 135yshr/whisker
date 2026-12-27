package compiler

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// writeTree writes files (path relative to root, slash separated) under root.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// goModFor is the go.mod the compiler writes for a program at srcPath that
// imports paths.
func goModFor(t *testing.T, srcPath string, paths ...string) string {
	t.Helper()
	return goModWith(t, whiskerCompiler(), srcPath, paths...)
}

// goModWith is goModFor, written by c.
func goModWith(t *testing.T, c *Compiler, srcPath string, paths ...string) string {
	t.Helper()
	dir := t.TempDir()
	if err := c.writeGoMod(dir, srcPath, paths); err != nil {
		t.Fatalf("writeGoMod: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// userApp lays out a module example.com/app with a package password.
func userApp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"go.mod":               "module example.com/app\n\ngo 1.27\n",
		"password/password.go": "package password\n\nfunc Double(n int) int { return n * 2 }\n",
		"main.wsk":             "import go \"example.com/app/password\"\n",
		"sub/deeper/tool.wsk":  "import go \"example.com/app/password\"\n",
	})
	return dir
}

// plainGoMod is the go.mod a program gets when no module of its own is added.
func plainGoMod(t *testing.T) string {
	t.Helper()
	c := whiskerCompiler()
	want, err := buildModContent(goVersionFor(c.findModuleRoot()), c.findModuleRoot())
	if err != nil {
		t.Fatal(err)
	}
	return want
}

func TestGoModRequiresAndReplacesTheUserModule(t *testing.T) {
	t.Parallel()
	app := userApp(t)
	got := goModFor(t, filepath.Join(app, "main.wsk"), "example.com/app/password")
	for _, want := range []string{
		"require example.com/app v0.0.0\n",
		"replace example.com/app => " + strconv.Quote(app) + "\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("go.mod lacks %q:\n%s", want, got)
		}
	}
}

func TestGoModOfTheModulePathItselfIsAUserImport(t *testing.T) {
	t.Parallel()
	app := userApp(t)
	got := goModFor(t, filepath.Join(app, "main.wsk"), "example.com/app")
	if !strings.Contains(got, "require example.com/app v0.0.0") {
		t.Errorf("importing the module path itself should add the module:\n%s", got)
	}
}

func TestGoModUserModuleFoundFromASubdirectory(t *testing.T) {
	t.Parallel()
	app := userApp(t)
	got := goModFor(t, filepath.Join(app, "sub", "deeper", "tool.wsk"), "example.com/app/password")
	if !strings.Contains(got, "replace example.com/app => "+strconv.Quote(app)) {
		t.Errorf("a .wsk in a subdirectory should find the module root %s:\n%s", app, got)
	}
}

// [決定] A program that does not import its own module gets the go.mod it
// always got.
func TestGoModUnchangedWhenTheOwnModuleIsNotImported(t *testing.T) {
	t.Parallel()
	app := userApp(t)
	want := plainGoMod(t)
	for _, paths := range [][]string{nil, {"strings"}, {"example.com/application"}, {"example.com/other/password"}} {
		if got := goModFor(t, filepath.Join(app, "main.wsk"), paths...); got != want {
			t.Errorf("imports %v: go.mod changed\n got: %q\nwant: %q", paths, got, want)
		}
	}
}

// A .wsk outside any Go module has no module to add.
func TestGoModOutsideAnyModuleIsUnchanged(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"main.wsk": ""})
	if got, want := goModFor(t, filepath.Join(dir, "main.wsk"), "example.com/app/password"), plainGoMod(t); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The first go.mod upward wins, and the whisker source tree is not a user
// module: it behaves as it did.
func TestGoModWhiskerSourceTreeIsNotAUserModule(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeWhiskerModule(t, root, whiskerModulePath)
	writeTree(t, root, map[string]string{"examples/a.wsk": ""})
	if got, want := goModFor(t, filepath.Join(root, "examples", "a.wsk"), whiskerModulePath+"/runtime/rt"), plainGoMod(t); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestGoModNearestModuleWins(t *testing.T) {
	t.Parallel()
	app := userApp(t)
	writeTree(t, app, map[string]string{
		"inner/go.mod":   "module example.com/app/inner\n\ngo 1.27\n",
		"inner/main.wsk": "",
	})
	got := goModFor(t, filepath.Join(app, "inner", "main.wsk"), "example.com/app/password")
	if strings.Contains(got, "example.com/app v0.0.0") {
		t.Errorf("the outer module must not be used when an inner go.mod is nearer:\n%s", got)
	}
	got = goModFor(t, filepath.Join(app, "inner", "main.wsk"), "example.com/app/inner/x")
	if !strings.Contains(got, "require example.com/app/inner v0.0.0") {
		t.Errorf("the inner module should be used:\n%s", got)
	}
}

// [決定] Go ignores the replace lines of a module that is not the main one, so
// the user's are copied, and a relative directory is made absolute.
func TestGoModCopiesTheUsersReplaceDirectives(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	app := filepath.Join(root, "app")
	writeTree(t, root, map[string]string{
		"app/go.mod": "module example.com/app\n\ngo 1.27\n\nrequire (\n\texample.com/libx v0.0.0\n\texample.com/liby v1.2.3\n\texample.com/libz v1.0.0\n)\n\n" +
			"replace example.com/libx => ../libx\n\n" +
			"replace (\n\texample.com/liby v1.2.3 => /abs/liby\n\texample.com/libz => example.com/libw v1.1.0\n)\n",
		"app/main.wsk": "",
	})
	got := goModFor(t, filepath.Join(app, "main.wsk"), "example.com/app")
	for _, want := range []string{
		"replace example.com/libx => " + strconv.Quote(filepath.Join(root, "libx")),
		"replace example.com/libz => example.com/libw v1.1.0",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("go.mod lacks %q:\n%s", want, got)
		}
	}
	// A path rooted without a drive is no absolute path on Windows.
	if want := "replace example.com/liby v1.2.3 => " + strconv.Quote("/abs/liby"); runtime.GOOS != "windows" && !strings.Contains(got, want) {
		t.Errorf("go.mod lacks %q:\n%s", want, got)
	}
}

func TestGoModUserGoSumIsCopiedBeforeTidy(t *testing.T) {
	t.Parallel()
	app := userApp(t)
	writeTree(t, app, map[string]string{"go.sum": "example.com/dep v1.0.0 h1:abc=\n"})
	dir := t.TempDir()
	if err := whiskerCompiler().writeGoMod(dir, filepath.Join(app, "main.wsk"), []string{"example.com/app/password"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.sum"))
	if err != nil || string(data) != "example.com/dep v1.0.0 h1:abc=\n" {
		t.Errorf("go.sum = %q, %v", data, err)
	}
}
