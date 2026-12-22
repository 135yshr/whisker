package compiler_test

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

// modThousand is satisfied by one int in a thousand, in no shape a trial
// reads: only the solver finds the inputs it needs.
const modThousand = "fn f(n Int) Int\n  requires n % 1000 == 7\n  ensures result % 1000 == 7\n{\n  n\n}\n"

// needSolver is the path of z3, for a test that skips without it.
func needSolver(t *testing.T) string {
	t.Helper()
	short.Skip(t)
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	return z3
}

// With a solver, `whisker test` runs the inputs it finds to satisfy the
// requires before the generated ones, and says how many it found.
func TestWhiskerTestRunsTheInputsTheSolverFound(t *testing.T) {
	t.Parallel()
	z3 := needSolver(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "m.wsk"), []byte(modThousand), 0o644); err != nil {
		t.Fatal(err)
	}
	testPath := filepath.Join(dir, "m_test.wsk")
	if err := os.WriteFile(testPath, []byte(anyTest), 0o644); err != nil {
		t.Fatal(err)
	}
	c := compiler.New(nil)
	c.SetSolver(z3)
	// Ten inputs take ten runs of z3, which a busy machine slows: the test
	// gives them all the time they need, and asks for the count they find.
	c.SetSolveTimeout(time.Minute)
	bin := filepath.Join(dir, "m.bin")
	if err := c.BuildTest(testPath, bin); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(isolatedEnv(), "WHISKER_PROP_COUNT=10")
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Run(); err != nil || !strings.Contains(buf.String(), "PASS: contract of f (10 cases, 10 from z3)") {
		t.Errorf("%v:\n%s", err, buf.String())
	}
}

// verify's trial runs them too.
func TestTryContractsRunsTheInputsTheSolverFound(t *testing.T) {
	t.Parallel()
	z3 := needSolver(t)
	path := filepath.Join(t.TempDir(), "a.wsk")
	if err := os.WriteFile(path, []byte(modThousand), 0o644); err != nil {
		t.Fatal(err)
	}
	c := compiler.New(nil)
	c.SetSolver(z3)
	// Ten inputs take ten runs of z3, which a busy machine slows: the test
	// gives them all the time they need, and asks for the count they find.
	c.SetSolveTimeout(time.Minute)
	got, err := c.TryContracts(path, readSource(t, path), []string{"f"}, 7, 10)
	if err != nil {
		t.Fatal(err)
	}
	if f := got.Trials["f"]; f.Outcome != "passed" || f.Cases != 10 || f.Solved != 10 {
		t.Errorf("f: %+v", f)
	}
}

// The time the solver is given for a function's inputs is the compiler's to
// set: in less than it takes to ask, it finds none, and the trial runs
// generated inputs alone.
func TestTheSolverFindsNothingInTooShortATime(t *testing.T) {
	t.Parallel()
	z3 := needSolver(t)
	path := filepath.Join(t.TempDir(), "a.wsk")
	if err := os.WriteFile(path, []byte(modThousand), 0o644); err != nil {
		t.Fatal(err)
	}
	c := compiler.New(nil)
	c.SetSolver(z3)
	c.SetSolveTimeout(time.Nanosecond)
	got, err := c.TryContracts(path, readSource(t, path), []string{"f"}, 7, 10)
	if err != nil {
		t.Fatal(err)
	}
	// The trial still runs, on generated inputs alone.
	f, tried := got.Trials["f"]
	if !tried || f.Attempts == 0 || f.Outcome == "error" || f.Solved != 0 {
		t.Errorf("f (tried %v): %+v, not tried: %v", tried, f, got.NotTried)
	}
}
