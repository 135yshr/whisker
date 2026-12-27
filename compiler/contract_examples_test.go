package compiler_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goenv"
)

// contractExampleDir is where the Whisker contract examples are read from.
var contractExampleDir = filepath.Join("..", "testdata", "examples", "whisker")

// The contract examples run, and print what they promise.
func TestContractExamplesRun(t *testing.T) {
	t.Parallel()
	want := "5\n10\nreport:  3\n10\ncaught: lo is above hi\n"
	bin := filepath.Join(t.TempDir(), goenv.Exe("ex.bin"))
	if err := whiskerCompiler().Build(filepath.Join(contractExampleDir, "contract.wsk"), bin); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	cmd := exec.Command(bin)
	cmd.Env = isolatedEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, out)
	}
	if got := string(out); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// The tests beside them pass, and try the contracts of abs and clamp.
func TestContractExampleTestsPass(t *testing.T) {
	t.Parallel()
	bin := filepath.Join(t.TempDir(), goenv.Exe("ex.bin"))
	if err := whiskerCompiler().BuildTest(filepath.Join(contractExampleDir, "contract_test.wsk"), bin); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	cmd := exec.Command(bin)
	cmd.Env = isolatedEnv()
	out, err := cmd.CombinedOutput()
	got := string(out)
	if err != nil {
		t.Fatalf("tests failed: %v\n%s", err, got)
	}
	for _, name := range []string{"contract of abs (100 cases)", "contract of clamp (100 cases)"} {
		if !strings.Contains(got, name) {
			t.Errorf("missing %q in:\n%s", name, got)
		}
	}
}
