package compiler_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goenv"
)

// parallel runs its functions on several goroutines, but the defect it reports is
// the leftmost one's, at its own position, on every run: the second function
// divides by zero and the third breaks a contract; only the second may be named.
func TestParReportsTheDefectOfTheLeftmostFunctionOnEveryRun(t *testing.T) {
	t.Parallel()
	const src = "fn inv(x Int) Int\n  requires x != 0\n{\n  10 / x\n}\nzero := 0\nprint(parallel(fn() { 1 }, fn() { 1 / zero }, fn() { inv(0) }))\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "prog.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, goenv.Exe("prog"))
	c := whiskerCompiler()
	if err := c.Build(path, bin); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	const want = "prog.wsk:7:37: error: Division by zero"
	for range 20 {
		var stderr bytes.Buffer
		cmd := exec.Command(bin)
		cmd.Stderr = &stderr
		if err := cmd.Run(); err == nil {
			t.Fatal("expected the program to fail")
		}
		if got := strings.TrimSpace(stderr.String()); !strings.HasSuffix(got, want) {
			t.Fatalf("got %q, want it to end with %q", got, want)
		}
	}
}
