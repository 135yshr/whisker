package compiler

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/verify"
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
	if _, stopped := errors.AsType[*verify.Interrupted](err); err == nil || stopped || !strings.Contains(err.Error(), "did not end within 100000000 steps") {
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
