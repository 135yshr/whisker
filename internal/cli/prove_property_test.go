package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
	"github.com/135yshr/whisker/pkg/leanprove"
)

const clampedWhisker = `fn clamp(x Int, lo Int, hi Int) Int
  requires lo <= hi
  ensures result >= lo && result <= hi
{
  if x < lo {
    lo
  } else if x > hi {
    hi
  } else {
    x
  }
}
`

const clampedTestWhisker = `fn propClampInRange(x Int) {
  y := clamp(x, 0, 10)
  assert(y >= 0 && y <= 10)
}
`

// The properties of a test file are exported with the file it tests, whose
// contracts are theorems of that file's export, not of this one's. A file
// exported alone does not read its test file.
func TestExportLeanOfATestFileReadsTheFileItTests(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{"clamp.wsk": clampedWhisker, "clamp_test.wsk": clampedTestWhisker})
	export := func(name string) string {
		var out, errOut strings.Builder
		if code := runExport([]string{"lean", filepath.Join(dir, name)}, &out, &errOut); code != 0 {
			t.Fatalf("code %d:\n%s", code, errOut.String())
		}
		return out.String()
	}
	out := export("clamp_test.wsk")
	for _, want := range []string{"def clamp ", "theorem propClampInRange_holds "} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "theorem clamp_ensures_1") {
		t.Errorf("the contract of the file under test is written:\n%s", out)
	}
	if out = export("clamp.wsk"); strings.Contains(out, "propClampInRange") {
		t.Errorf("the test file is read with the file alone:\n%s", out)
	}
}

// With Lean, prove compares the model with the program built of both files,
// and -check takes the proof until the property changes.
func TestProveAndCheckAProperty(t *testing.T) {
	t.Parallel()
	if _, err := leantest.LookLean(); err != nil {
		t.Skip("lean is not installed")
	}
	dir := writeFiles(t, map[string]string{"clamp.wsk": clampedWhisker, "clamp_test.wsk": clampedTestWhisker})
	file, proofs := filepath.Join(dir, "clamp_test.wsk"), filepath.Join(dir, "clamp_test.lean")
	const reply = "### proof propClampInRange_holds\nsimp [clamp, bind, Except.bind, pure, Except.pure]\nrepeat' split\nall_goals simp_all\nall_goals omega\n"
	setEnv(t).ai = func(string, string) (leanprove.AI, error) {
		return func(context.Context, string) (string, error) { return reply, nil }, nil
	}
	prove := func(flag string) (string, int) {
		var out, errOut strings.Builder
		code := runProve(envOf(t), []string{file, flag, proofs}, &out, &errOut)
		return errOut.String(), code
	}
	if said, code := prove("-o"); code != 0 {
		t.Fatalf("prove: code %d:\n%s", code, said)
	}
	if said, code := prove("-check"); code != 0 {
		t.Fatalf("prove -check: code %d:\n%s", code, said)
	}
	changed := strings.Replace(clampedTestWhisker, "y <= 10)", "y <= 11)", 1)
	if err := os.WriteFile(file, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	said, code := prove("-check")
	if code != 1 || !strings.Contains(said, "has no proof of the current statement of propClampInRange_holds") {
		t.Errorf("code %d:\n%s", code, said)
	}
}
