package compiler

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// [F1] The module line written as a block is read as go.mod reads it.
func TestModulePathReadsTheBlockForm(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"block":                 "module (\n    example.com/app\n)\n\ngo 1.27\n",
		"block without a space": "module(\n\texample.com/app\n)\n",
		"quoted in a block":     "module (\n\t\"example.com/app\"\n)\n",
		"comments in a block":   "module ( // the module\n\t// the path\n\n\texample.com/app // the app\n  )\n",
		"empty block first":     "module (\n)\nmodule (\n\texample.com/app\n)\n",
		"crlf block":            "module (\r\n\texample.com/app\r\n)\r\n",
	} {
		if got := modulePath(text); got != "example.com/app" {
			t.Errorf("%s: modulePath = %q", name, got)
		}
	}
}

func TestGoModUserModuleWrittenAsABlock(t *testing.T) {
	t.Parallel()
	app := t.TempDir()
	writeTree(t, app, map[string]string{"go.mod": "module (\n    example.com/app\n)\n\ngo 1.27\n", "main.wsk": ""})
	got := goModFor(t, filepath.Join(app, "main.wsk"), "example.com/app/password")
	if !strings.Contains(got, "require example.com/app v0.0.0") {
		t.Errorf("the module was not added:\n%s", got)
	}
}

// [F2] Transpiling builds nothing, so it reads the Go packages where it is run,
// go.work included: the names and the types are read alike, and a wrong
// argument to a package of a workspace module is still an error.
func TestTranspileReadsTypesInTheCurrentWorkspace(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"go.work":          "go 1.27\n\nuse ./lib\n",
		"lib/go.mod":       "module example.com/lib\n\ngo 1.27\n",
		"lib/calc/calc.go": "package calc\n\nfunc Double(n int) int { return n * 2 }\n",
	})
	c := whiskerCompiler()
	c.SetEnv(withEnv(
		"GOPROXY=off",
		// go.work refuses -mod=mod.
		"GOFLAGS=",
		// The workspace is named, so that a GOWORK=off in the caller's
		// environment does not turn it off.
		"GOWORK="+filepath.Join(root, "go.work"),
	))
	c.SetDir(root)
	src := "import go \"example.com/lib/calc\"\n\nprint(calc.double(\"x\"))\n"
	_, err := c.CompileToGo(src, filepath.Join(t.TempDir(), "main.wsk"))
	if err == nil {
		t.Fatal("want an argument type error: the types of calc are readable in the workspace")
	}
}

// [F2] GOWORK=off is for the temporary build directory only: with no build
// site the Go commands run in the environment as it is.
func TestGoWorkOffOnlyAtABuildSite(t *testing.T) {
	t.Parallel()
	work := filepath.Join(t.TempDir(), "go.work")
	c := whiskerCompiler()
	c.SetEnv(withEnv("GOWORK=" + work))
	if got := lastEnv(c.goCommandEnv(), "GOWORK"); got != work {
		t.Errorf("without a build site GOWORK is %q, want the caller's %q", got, work)
	}
	if got := lastEnv(c.buildSiteEnv(), "GOWORK"); got != "off" {
		t.Errorf("at the build site GOWORK is %q, want off", got)
	}
	if got := lastEnv(c.goCommand(t.TempDir(), "version").Env, "GOWORK"); got != "off" {
		t.Errorf("a go command in a build directory has GOWORK %q, want off", got)
	}
}

// lastEnv answers the value of key in env as a command started with it sees
// it: the last setting wins.
func lastEnv(env []string, key string) string {
	value := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			value = v
		}
	}
	return value
}

// [F7] With the user's module added, the build module is named below it, by
// the first name the module has nothing at; without it, it is whisker_build as
// it always was.
func TestBuildModuleIsNamedBelowTheUsersModule(t *testing.T) {
	t.Parallel()
	app := userApp(t)
	got := goModFor(t, filepath.Join(app, "main.wsk"), "example.com/app/password")
	if !strings.HasPrefix(got, "module example.com/app/whisker_build\n") {
		t.Errorf("go.mod:\n%s", got)
	}
	writeTree(t, app, map[string]string{"whisker_build": "a file", "whisker_build2/x.txt": ""})
	got = goModFor(t, filepath.Join(app, "main.wsk"), "example.com/app/password")
	if !strings.HasPrefix(got, "module example.com/app/whisker_build3\n") {
		t.Errorf("go.mod:\n%s", got)
	}
	if got := goModFor(t, filepath.Join(app, "main.wsk"), "strings"); !strings.HasPrefix(got, "module whisker_build\n") {
		t.Errorf("without the user's module, go.mod:\n%s", got)
	}
}
