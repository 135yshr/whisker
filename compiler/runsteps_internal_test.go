package compiler

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/runtime/steps"
)

// forever calls itself last with no contract to check after, so it is a loop in
// Go, which has no stack to run out of.
const endless = `fn forever(n Int) Int {
  if n == 0 { 0 } else { forever(if n > 0 { n - 1 } else { n }) }
}

fn spin(n Int) Int
  ensures result == 0
{
  forever(n)
}
`

func endlessFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.wsk")
	if err := os.WriteFile(path, []byte(endless), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// A run that does not end is stopped after the steps it has, which is no
// interruption: it is stopped there on every machine. A trial goes on with the
// other inputs.
func TestARunIsStoppedByItsSteps(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	path := endlessFile(t)
	c := New(nil)
	_, err := c.RunCall(path, []byte(endless), "spin", []string{"-1"}, nil, nil)
	if _, stopped := errors.AsType[*verify.Interrupted](err); err == nil || stopped || !strings.Contains(err.Error(), "did not end within 50000000 steps") {
		t.Errorf("got %v", err)
	}
	trials, err := c.TryContracts(path, []byte(endless), []string{"spin"}, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if trial := trials.Trials["spin"]; trial.Outcome != "passed" || trial.Slow == 0 || trial.Cases == 0 {
		t.Errorf("trial %+v, not tried %v", trial, trials.NotTried)
	}
}

// What the program wrote before its steps were made does not hide that they
// were, which would take the run for one the function stopped.
func TestARunThatWroteBeforeItsStepsWereMadeIsStopped(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the program that is run is a shell script")
	}
	for said, stopped := range map[string]bool{
		steps.SpentMark + "\n":               true,
		"a note\n" + steps.SpentMark + "\n":  true,
		"cut" + steps.SpentMark + "\n":       true,
		"x\n" + steps.SpentMark + "\nand on": true,
		"a note\n":                           false,
	} {
		var stderr bytes.Buffer
		stderr.WriteString(said)
		err := exec.Command("sh", "-c", fmt.Sprintf("exit %d", steps.SpentStatus)).Run()
		if got := runStopped(err, &stderr); (got != nil) != stopped {
			t.Errorf("%q: %v", said, got)
		}
	}
}

// A run stopped by the clock, or by something else, says nothing of the
// function: it is an interruption.
func TestARunStoppedByTheClockIsAnInterruption(t *testing.T) {
	// Not parallel: it makes the time of every run short.
	short.Skip(t)
	saved := runTime
	t.Cleanup(func() { runTime = saved })
	runTime = time.Millisecond
	path := endlessFile(t)
	c := New(nil)
	_, err := c.RunCall(path, []byte(endless), "spin", []string{"-1"}, nil, nil)
	if _, stopped := errors.AsType[*verify.Interrupted](err); !stopped {
		t.Errorf("got %v", err)
	}
	trials, err := c.TryContracts(path, []byte(endless), []string{"spin"}, 1, 20)
	if err != nil || trials.Interrupted["spin"] == nil {
		t.Errorf("%v: %+v", err, trials)
	}
}
