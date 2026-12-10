package compiler_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A contract that breaks inside a fuzz target is a defect and no Err comes
// back to be looked at, so the case is failed from the panic: with the report
// and the input that provoked it (#240).
func TestAFuzzedContractViolationIsReported(t *testing.T) {
	dir := t.TempDir()
	src := `fn positive(x Int) Int
  requires x > 0
{
  x
}

fn fuzzPositive(x Int) {
  seed(0)

  _ := positive(x)
}
`
	path := filepath.Join(dir, "fuzz_positive.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	var err error
	out := captureStdio(t, func() {
		err = whiskerCompiler().RunFuzz(path, fuzzTime)
	})

	if err == nil {
		t.Fatalf("expected the fuzz run to fail, got:\n%s", out)
	}
	for _, want := range []string{
		"FAIL: FuzzPositive",
		"fuzzPositive(x=0) broke a contract",
		"contract violated: positive requires x > 0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected the report to contain %q, got:\n%s", want, out)
		}
	}
}
