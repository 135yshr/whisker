package compiler_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/dialect"
)

// parMap runs its elements on several goroutines, but the defect it reports is
// the one map would: the lowest index's, at the same position, on every run.
// The elements at index 1 and 3 break the contract; only x = 10 may be named.
func TestParMapReportsTheDefectOfTheLowestIndexOnEveryRun(t *testing.T) {
	const src = "fn inv(x Int) Int\n  requires x % 10 != 0\n{\n  10 / (x % 10)\n}\nprint(parMap([1, 10, 2, 20], inv))\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "prog.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "prog")
	c := compiler.New(nil)
	c.SetDialect(dialect.Whisker)
	if err := c.Build(path, bin); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	const want = "prog.wsk:6:1: contract violated: inv requires x % 10 != 0\n  x = 10"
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
