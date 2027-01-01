package compiler

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/exectest"
)

// fakeGoOnPath answers a compiler with a go on its PATH that leaves a mark
// when it is run, and the mark's path.
func fakeGoOnPath(t *testing.T) (c *Compiler, mark string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the go that stands in is a shell script")
	}
	bin := t.TempDir()
	mark = filepath.Join(bin, "go-was-run")
	exectest.Write(t, filepath.Join(bin, "go"), "#!/bin/sh\npwd >> "+mark+"\nexit 1\n")
	c = whiskerCompiler()
	c.SetEnv(withEnv("PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")))
	return c, mark
}

// [A] A go.mod that is not the one of an imported module is not read by the Go
// toolchain: a newer go line or a directive it does not know changes nothing,
// and no go command is run.
func TestGoModOfAnUnrelatedModuleIsNotReadByGo(t *testing.T) {
	t.Parallel()
	for name, gomod := range map[string]string{
		"newer go":          "module example.com/other\n\ngo 1.99\n",
		"unknown directive": "module example.com/other\n\ngarbage\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeTree(t, dir, map[string]string{"go.mod": gomod, "main.wsk": ""})
			want := plainGoMod(t)
			c, mark := fakeGoOnPath(t)
			if got := goModWith(t, c, filepath.Join(dir, "main.wsk"), "strings"); got != want {
				t.Errorf("go.mod changed:\n%s", got)
			}
			if _, err := os.Stat(mark); err == nil {
				t.Error("a go command was run")
			}
		})
	}
}

// [B] What is taken from the user's go.mod is checked before it is written
// into another go.mod.
func TestGoModRefusesAnInjectingReplace(t *testing.T) {
	t.Parallel()
	bad := map[string]string{
		"newline in path": "replace \"example.com/nothing => ./p\\ngodebug panicnil=1\\nrequire example.com/injected v1.2.3\\nreplace example.com/other\" => ./p\n",
		"space in path":   "replace \"example.com/a b\" => ./p\n",
		"dash path":       "replace -x => ./p\n",
		"bad version":     "replace example.com/x v1.0.0\"x => ./p\n",
	}
	for name, line := range bad {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			app := t.TempDir()
			writeTree(t, app, map[string]string{"go.mod": "module example.com/app\n\ngo 1.27\n\n" + line, "main.wsk": ""})
			dir := t.TempDir()
			err := whiskerCompiler().writeGoMod(dir, filepath.Join(app, "main.wsk"), []string{"example.com/app"})
			if err == nil {
				data, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
				t.Fatalf("want an error; go.mod:\n%s", data)
			}
			// The go command refuses some lines itself, before the directive is known.
			if !strings.Contains(err.Error(), "go.mod") || (!strings.Contains(err.Error(), "replace") && name != "bad version") {
				t.Errorf("the error should name the go.mod and the directive: %v", err)
			}
			if data, _ := os.ReadFile(filepath.Join(dir, "go.mod")); strings.Contains(string(data), "injected") || strings.Contains(string(data), "godebug") {
				t.Errorf("injected lines reached go.mod:\n%s", data)
			}
		})
	}
}

func TestGoModRefusesABadVersionInTheUsersReplace(t *testing.T) {
	t.Parallel()
	app := t.TempDir()
	writeTree(t, app, map[string]string{
		"go.mod":   "module example.com/app\n\ngo 1.27\n\nreplace example.com/x => example.com/y latest\n",
		"main.wsk": "",
	})
	err := whiskerCompiler().writeGoMod(t.TempDir(), filepath.Join(app, "main.wsk"), []string{"example.com/app"})
	if err == nil {
		t.Fatal("want an error")
	}
}

func TestGoModKeepsAQuotedDirectoryWithSpaces(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"app/go.mod":   "module example.com/app\n\ngo 1.27\n\nreplace example.com/libx => \"../my libs/libx\"\n",
		"app/main.wsk": "",
	})
	got := goModFor(t, filepath.Join(root, "app", "main.wsk"), "example.com/app")
	want := "replace example.com/libx => " + strconv.Quote(filepath.Join(root, "my libs", "libx"))
	if !strings.Contains(got, want) {
		t.Errorf("go.mod lacks %q:\n%s", want, got)
	}
}

// [D] An import path is never a flag for the go command.
func TestImportPathStartingWithADashIsRefused(t *testing.T) {
	t.Parallel()
	c, mark := fakeGoOnPath(t)
	_, err := c.CompileToGo("import go m \"-modfile=/abs/y@z.mod\"\nprint(m.x)\n", "t.wsk")
	if err == nil || !strings.Contains(err.Error(), "-modfile=/abs/y") || !strings.Contains(err.Error(), "-") {
		t.Fatalf("got %v", err)
	}
	prog, perr := c.parse("import go m \"-modfile=/abs/y@z.mod\"\nprint(m.x)\n", "t.wsk")
	if perr != nil {
		t.Fatal(perr)
	}
	if _, cleanup, err := c.GoPackages(prog, "t.wsk"); err == nil {
		cleanup()
		t.Error("GoPackages should refuse it")
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("a go command was run")
	}
}
