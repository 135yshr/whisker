package compiler_test

import (
	"os"
	"path/filepath"
	"testing"
)

// staleGoroot points GOROOT at a directory that holds no Go, the way a GOROOT
// left behind by an upgrade points at a Go that is no longer the one on PATH.
// The go command on PATH knows where its own tools are; a GOROOT naming another
// installation only makes it run that installation's compiler, which refuses
// to work for a go command of a different version.
func staleGoroot(t *testing.T) {
	t.Helper()
	t.Setenv("GOROOT", t.TempDir())
}

// A program builds and runs whatever GOROOT says.
func TestRunIgnoresAStaleGoroot(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "prog.wsk")
	if err := os.WriteFile(srcPath, []byte("print(1 + 1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	staleGoroot(t)

	if err := whiskerCompiler().Run(srcPath); err != nil {
		t.Errorf("got %v, want the program to run", err)
	}
}

// Tests build and run whatever GOROOT says.
func TestRunTestIgnoresAStaleGoroot(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "math_test.wsk")
	if err := os.WriteFile(srcPath, []byte("testMath := test(\"test_math\", fn() {\n  assertEq(1 + 1, 2)\n})\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	staleGoroot(t)

	if err := whiskerCompiler().RunTest(srcPath); err != nil {
		t.Errorf("got %v, want the tests to pass", err)
	}
}

// A program that imports a Go package is checked against that package, which
// is read with `go list`: that too has to ignore GOROOT.
func TestGoImportIgnoresAStaleGoroot(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "prog.wsk")
	src := "import go \"strings\"\nprint(strings.toUpper(\"cat\"))\n"
	if err := os.WriteFile(srcPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	staleGoroot(t)

	if err := whiskerCompiler().Run(srcPath); err != nil {
		t.Errorf("got %v, want the program to run", err)
	}
}
