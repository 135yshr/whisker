package compiler_test

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goenv"
	"github.com/135yshr/whisker/internal/short"
)

// writeModTree writes files (slash separated paths) under root.
func writeModTree(t *testing.T, root string, files map[string]string) {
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

// treeSnapshot is every path under root with the contents of its files.
func treeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() {
			snap[rel+"/"] = ""
			return nil
		}
		data, err := os.ReadFile(path)
		snap[rel] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// offlineGo answers the environment that keeps the Go commands of a test off
// the network: every module these tests use is on disk. It is handed to the
// compiler (see compiler.SetEnv) rather than set on the process, so that the
// tests can run in parallel.
func offlineGo(t *testing.T) []string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	return withEnv("GOPROXY=off", "GOFLAGS=-mod=mod")
}

// withEnv is the process's environment with kv set: a later setting of a name
// is the one a command started in it sees.
func withEnv(kv ...string) []string {
	return append(os.Environ(), kv...)
}

const passwordGo = "package password\n\nfunc Double(n int) int { return n * 2 }\n"

const myappMain = "import go \"example.com/app/password\"\n\nprint(password.double(21))\n"

// myapp is a Go module with a package and a .wsk that imports it.
func myapp(t *testing.T, mainWsk string) string {
	t.Helper()
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":               "module example.com/app\n\ngo 1.27\n",
		"password/password.go": passwordGo,
		"main.wsk":             mainWsk,
	})
	return dir
}

// buildAndRunFile builds path with the Go commands started in env and runs
// the binary, answering its output.
func buildAndRunFile(t *testing.T, env []string, path string) (string, error) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), goenv.Exe("prog"))
	c := whiskerCompiler()
	c.SetEnv(env)
	if err := c.Build(path, bin); err != nil {
		return "", err
	}
	var out bytes.Buffer
	cmd := exec.Command(bin)
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

// The issue: a .wsk inside the user's own module imports its packages, and
// nothing in the user's tree is written.
func TestWskInsideAGoModuleImportsItsPackages(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := myapp(t, myappMain)
	before := treeSnapshot(t, app)

	out, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err != nil || out != "42\n" {
		t.Fatalf("got %q, %v; want 42", out, err)
	}
	after := treeSnapshot(t, app)
	if len(after) != len(before) {
		t.Errorf("files changed under the module:\nbefore %v\nafter  %v", before, after)
	}
	for name, text := range before {
		if after[name] != text {
			t.Errorf("%s changed", name)
		}
	}
	for _, name := range []string{"go.sum", "main.go", "go.work"} {
		if _, ok := after[name]; ok {
			t.Errorf("%s appeared in the user's module", name)
		}
	}
}

func TestWskInASubdirectoryImportsTheModulesPackages(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := myapp(t, "")
	writeModTree(t, app, map[string]string{"cmd/tool/tool.wsk": myappMain})
	out, err := buildAndRunFile(t, env, filepath.Join(app, "cmd", "tool", "tool.wsk"))
	if err != nil || out != "42\n" {
		t.Fatalf("got %q, %v; want 42", out, err)
	}
}

// [決定] A relative replace in the user's go.mod works: the module's package
// imports another local module.
func TestUsersRelativeReplaceWorks(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	root := t.TempDir()
	writeModTree(t, root, map[string]string{
		"libx/go.mod":      "module example.com/libx\n\ngo 1.27\n",
		"libx/libx.go":     "package libx\n\nfunc Triple(n int) int { return n * 3 }\n",
		"app/go.mod":       "module example.com/app\n\ngo 1.27\n\nrequire example.com/libx v0.0.0\n\nreplace example.com/libx => ../libx\n",
		"app/calc/calc.go": "package calc\n\nimport \"example.com/libx\"\n\nfunc Nine(n int) int { return libx.Triple(n) * 3 }\n",
		"app/main.wsk":     "import go \"example.com/app/calc\"\n\nprint(calc.nine(2))\n",
	})
	out, err := buildAndRunFile(t, env, filepath.Join(root, "app", "main.wsk"))
	if err != nil || out != "18\n" {
		t.Fatalf("got %q, %v; want 18", out, err)
	}
}

func TestWskOutsideAnyGoModuleStillBuilds(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{"main.wsk": "import go \"strings\"\n\nprint(strings.toUpper(\"a\"))\n"})
	out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err != nil || out != "A\n" {
		t.Fatalf("got %q, %v", out, err)
	}
}

func TestBuildRefusesAMemberTheUserPackageLacks(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := myapp(t, "import go \"example.com/app/password\"\n\nprint(password.nosuch(1))\n")
	_, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "nosuch") {
		t.Fatalf("want an error naming nosuch, got %v", err)
	}
}

func TestBuildRefusesAWrongArgumentTypeToTheUserPackage(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := myapp(t, "import go \"example.com/app/password\"\n\nprint(password.double(\"x\"))\n")
	_, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err == nil {
		t.Fatal("want a type error")
	}
}

// [決定] go.work is not read. When the build fails and one exists above the
// module, the error says so.
func TestBuildFailureSaysGoWorkIsNotRead(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	root := t.TempDir()
	writeModTree(t, root, map[string]string{
		"go.work":          "go 1.27\n\nuse (\n\t./app\n\t./libx\n)\n",
		"libx/go.mod":      "module example.com/libx\n\ngo 1.27\n",
		"libx/libx.go":     "package libx\n\nfunc Triple(n int) int { return n * 3 }\n",
		"app/go.mod":       "module example.com/app\n\ngo 1.27\n",
		"app/calc/calc.go": "package calc\n\nimport \"example.com/libx\"\n\nfunc Nine(n int) int { return libx.Triple(n) * 3 }\n",
		"app/main.wsk":     "import go \"example.com/app/calc\"\n\nprint(calc.nine(2))\n",
	})
	_, err := buildAndRunFile(t, env, filepath.Join(root, "app", "main.wsk"))
	if err == nil {
		t.Fatal("the build should fail: libx is only in go.work")
	}
	for _, want := range []string{"go.work is not read", "replace"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%s", want, err)
		}
	}
}

// Without a go.work the sentence is not added.
func TestBuildFailureWithoutGoWorkSaysNothingOfIt(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := myapp(t, "import go \"example.com/app/nosuchpkg\"\n\nprint(1)\n")
	_, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err == nil {
		t.Fatal("want an error")
	}
	if strings.Contains(err.Error(), "go.work") {
		t.Errorf("no go.work exists, yet: %v", err)
	}
}

// A go.work above the module does not leak into a build that works.
func TestGoWorkAboveTheModuleIsIgnored(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := myapp(t, myappMain)
	writeModTree(t, app, map[string]string{"go.work": "go 1.27\n\nuse (\n\t.\n\t./nowhere\n)\n"})
	out, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err != nil || out != "42\n" {
		t.Fatalf("got %q, %v; want 42", out, err)
	}
}

// [A] Building a stdlib-only program under a go.mod that is not its own, even
// one with a go line from the future, is what it is anywhere else.
func TestBuildUnderAnUnrelatedGoModBuildsAsBefore(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	env := offlineGo(t)
	for name, gomod := range map[string]string{
		"newer go":          "module example.com/other\n\ngo 1.99\n",
		"unknown directive": "module example.com/other\n\ngarbage\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeModTree(t, dir, map[string]string{"go.mod": gomod, "main.wsk": "import go \"strings\"\n\nprint(strings.toUpper(\"a\"))\n"})
			out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
			if err != nil || out != "A\n" {
				t.Fatalf("got %q, %v", out, err)
			}
		})
	}
}

// [D] An import path that is a flag is refused by a build.
func TestBuildRefusesAnImportPathThatIsAFlag(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := myapp(t, "import go m \"-modfile=/abs/y@z.mod\"\n\nprint(m.x)\n")
	_, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "-modfile=/abs/y") {
		t.Fatalf("got %v", err)
	}
}

// [R1] A module whose path ends in a major version builds and runs.
func TestWskImportsAMajorVersionModule(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	for _, path := range []string{"github.com/foo/bar/v2", "gopkg.in/app.v3"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeModTree(t, dir, map[string]string{
				"go.mod":       "module " + path + "\n\ngo 1.27\n",
				"calc/calc.go": "package calc\n\nfunc Double(n int) int { return n * 2 }\n",
				"main.wsk":     "import go \"" + path + "/calc\"\n\nprint(calc.double(21))\n",
			})
			out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
			if err != nil || out != "42\n" {
				t.Fatalf("got %q, %v", out, err)
			}
		})
	}
}

// [R2] A comment, or a tab, on the module line does not hide the module.
func TestWskInAModuleWithACommentOnTheModuleLine(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := myapp(t, myappMain)
	writeModTree(t, app, map[string]string{"go.mod": "module\texample.com/app // the app\n\ngo 1.27\n"})
	out, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err != nil || out != "42\n" {
		t.Fatalf("got %q, %v", out, err)
	}
}
