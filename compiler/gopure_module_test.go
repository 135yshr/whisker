package compiler_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// [決定] A package variable reached through a dot import is state, not a local:
// a pure fn may not call the function that touches it.
func TestPureFnCallingAGoFunctionWithADotImportFails(t *testing.T) {
	offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":         "module example.com/app\n\ngo 1.27\n",
		"state/state.go": "package state\n\nvar Counter int\n",
		"lib/lib.go":     "package lib\n\nimport . \"example.com/app/state\"\n\nfunc Next(a int) int {\n\tCounter += 1\n\treturn Counter + a\n}\n",
		"main.wsk":       "import go \"example.com/app/lib\"\n\nfn next(n Int) Int { lib.next(n) }\nprint(next(0))\n",
	})
	_, err := buildAndRunFile(t, filepath.Join(dir, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "lib/lib.go:3: a dot import is not read") {
		t.Fatalf("got %v", err)
	}
}

// A package under a go.mod of its own is another module, even inside the
// user's directory and reached by a replace.
func TestPureFnCallingAGoFunctionOfANestedModuleFails(t *testing.T) {
	offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":         "module example.com/app\n\ngo 1.27\n\nrequire example.com/app/sub v0.0.0\n\nreplace example.com/app/sub => ./sub\n",
		"sub/go.mod":     "module example.com/app/sub\n\ngo 1.27\n",
		"sub/sub.go":     "package sub\n\nfunc Double(n int) int { return n * 2 }\n",
		"other/other.go": "package other\n\nfunc One() int { return 1 }\n",
		"main.wsk":       "import go \"example.com/app/sub\"\nimport go \"example.com/app/other\"\n\nfn twice(n Int) Int { sub.double(n) }\nfn one() Int { other.one() }\nprint(one())\n",
	})
	_, err := buildAndRunFile(t, filepath.Join(dir, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "function twice is pure, so it cannot call sub.double") {
		t.Fatalf("a function of another module is not read: %v", err)
	}
	if strings.Contains(err.Error(), "function one is pure") {
		t.Errorf("a function of the user's module is read: %v", err)
	}
}

// transpile reads the user's module as run and check do.
func TestTranspileAcceptsAPureFnCallingAReadGoFunction(t *testing.T) {
	offlineGo(t)
	app := pureApp(t, pureImports+"fn twice(n Int) Int { password.double(n) }\nprint(twice(21))\n")
	path := filepath.Join(app, "main.wsk")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	before := treeSnapshot(t, app)
	goSrc, err := whiskerCompiler().CompileToGo(string(src), path)
	if err != nil || !strings.Contains(goSrc, "Double") {
		t.Fatalf("got %v\n%s", err, goSrc)
	}
	if after := treeSnapshot(t, app); len(after) != len(before) {
		t.Errorf("files changed under the module")
	}
	bad := pureApp(t, pureImports+"fn total(n Int) Int { loop.sum(n) }\nprint(total(3))\n")
	path = filepath.Join(bad, "main.wsk")
	src, _ = os.ReadFile(path)
	if _, err := whiskerCompiler().CompileToGo(string(src), path); err == nil || !strings.Contains(err.Error(), "loop/loop.go:5: a for loop is not read") {
		t.Errorf("got %v", err)
	}
}
