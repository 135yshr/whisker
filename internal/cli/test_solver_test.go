package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/short"
)

// whisker test asks z3, when it is on the PATH, for inputs that satisfy the
// requires of each function whose contract it tries, and runs them first.
func TestWhiskerTestUsesTheSolverOnThePath(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	needZ3(t)
	dir := t.TempDir()
	src := "fn f(n Int) Int\n  requires n % 1000 == 7\n  ensures result % 1000 == 7\n{\n  n\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "m.wsk"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	testPath := filepath.Join(dir, "m_test.wsk")
	if err := os.WriteFile(testPath, []byte("testNothing := test(\"test_nothing\", fn() {\n  assert(true)\n})\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := compiler.New(nil)
	// The solver is given a minute (see enoughTimeToSolve).
	_ = useSolver(c, time.Minute)
	bin := filepath.Join(dir, "m.bin")
	if err := c.BuildTest(testPath, bin); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), "WHISKER_PROP_COUNT=10")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil || !strings.Contains(out.String(), "PASS: contract of f (10 cases, 10 from z3)") {
		t.Errorf("%v:\n%s", err, out.String())
	}
}

// enoughTimeToSolve gives the solver a minute for each function's inputs, for
// a test that counts the inputs it finds: each is asked of a z3 of its own,
// and on a busy machine the five seconds it is given otherwise can run out
// before the last.
func enoughTimeToSolve(t *testing.T) {
	t.Helper()
	setEnv(t).solveTimeout = time.Minute
}
