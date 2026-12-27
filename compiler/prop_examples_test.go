package compiler_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goenv"
)

// The example shipped for property tests must pass.
func TestPropExamplesPass(t *testing.T) {
	t.Parallel()
	file := filepath.Join("..", "testdata", "examples", "whisker", "prop_example_test.wsk")
	bin := filepath.Join(t.TempDir(), goenv.Exe("ex.bin"))
	if err := whiskerCompiler().BuildTest(file, bin); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	cmd := exec.Command(bin)
	cmd.Env = isolatedEnv()
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "All 4 tests passed") {
		t.Errorf("example should pass: %v\n%s", err, out)
	}
}
