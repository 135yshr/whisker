package verify

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A solver that cannot be started says why: the run error is named when the
// solver wrote nothing, as it has no output to say it.
func TestAskOnceNamesWhyTheSolverCouldNotRun(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the cases are paths a POSIX exec refuses")
	}
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain")
	if err := os.WriteFile(plain, []byte("not a program\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, z3 := range map[string]struct {
		path, cause string
	}{
		"missing":        {filepath.Join(dir, "no-such-z3"), "no such file or directory"},
		"not executable": {plain, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := askOnce(context.Background(), z3.path, "(check-sat)\n", time.Second)
			if err == nil || !strings.Contains(err.Error(), "error: z3 could not run") || !strings.Contains(err.Error(), z3.cause) {
				t.Fatalf("got %v, want the run error naming %q", err, z3.cause)
			}
		})
	}
}

// A solver that starts and ends with no answer is not said to have failed to
// start: the error names its exit.
func TestAskOnceNamesTheExitOfASolverThatSaidNothing(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the solver that stands in is a shell script")
	}
	z3 := filepath.Join(t.TempDir(), "z3")
	if err := os.WriteFile(z3, []byte("#!/bin/sh\ncat >/dev/null\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, err := askOnce(context.Background(), z3, "(check-sat)\n", time.Second)
	if err == nil || !strings.Contains(err.Error(), "error: z3 ended without an answer") || !strings.Contains(err.Error(), "exit status 3") {
		t.Fatalf("got %v, want the exit named", err)
	}
}

// A solver file that is still open for writing cannot be started (ETXTBSY),
// as when a fork of a parallel test holds it. The solver is started again
// once the file is free, so the answer is not an error.
func TestAskOnceStartsASolverThatWasBusy(t *testing.T) {
	// Not parallel: it holds a file open for writing, which a fork by a parallel test can inherit.
	if runtime.GOOS == "windows" {
		t.Skip("the solver that stands in is a shell script")
	}
	z3 := filepath.Join(t.TempDir(), "z3")
	if err := os.WriteFile(z3, []byte("#!/bin/sh\ncat >/dev/null\necho unsat\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	busy, err := os.OpenFile(z3, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	// The file is busy now, so a start fails as the first attempt of askOnce
	// does. A system that starts a file still open for writing (macOS) has no
	// busy solver to start again.
	if startErr := exec.Command(z3).Run(); !errors.Is(startErr, syscall.ETXTBSY) {
		busy.Close()
		t.Skipf("this system starts a file open for writing (got %v), so a solver is never busy", startErr)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		busy.Close()
	}()
	verdict, _, err := askOnce(context.Background(), z3, "(check-sat)\n", time.Second)
	if err != nil || verdict != "unsat" {
		t.Fatalf("got %q, %v, want unsat", verdict, err)
	}
}
