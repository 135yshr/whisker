package compiler_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// A defect inside a test fails that test, with the report of the broken
// contract, and the run goes on to the tests after it. The run ends with status
// 1 like any run with a failed test: 3 is for a program that stopped at a
// defect, and a test run is the one place that meets defects and carries on.
func TestADefectInATestFailsThatTestAndTheRunContinues(t *testing.T) {
	const src = `fn clamp(x Int, lo Int, hi Int) Int
  requires lo <= hi
{
  x
}

breaks := test("breaks the requires", fn() {
  _ := clamp(1, 5, 2)
})

after := test("after", fn() {
  assertEq(clamp(1, 0, 2), 1)
})
`
	want := []string{
		"FAIL: breaks the requires - prog_test.wsk:8:8: contract violated: clamp requires lo <= hi\n      lo = 5\n      hi = 2\n",
		"PASS: after\n",
		"1 passed, 1 failed\n",
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "prog_test.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "prog.bin")
	c := whiskerCompiler()
	c.SetDialect(dialect.Whisker)
	if err := c.BuildTest(path, bin); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	cmd := exec.Command(bin)
	cmd.Env = isolatedEnv()
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exit.ExitCode() != 1 {
		t.Errorf("want exit status 1, got %v", err)
	}
	got := strings.ReplaceAll(out.String(), dir+string(filepath.Separator), "")
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}
