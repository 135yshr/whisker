package steps_test

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/steps"
)

func made(n int) (out bool) {
	defer func() {
		if r := recover(); r != nil {
			_, out = r.(steps.Out)
		}
	}()
	for range n {
		steps.Step()
	}
	return false
}

// again runs one test in a process of its own, with env set.
func again(test, env string) ([]byte, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^"+test+"$")
	cmd.Env = append(os.Environ(), env)
	return cmd.CombinedOutput()
}

// The steps given may all be made; the one after them panics, and so does each
// after that, whatever recovered the first.
func TestStep(t *testing.T) {
	// What is counted is of the process: with -count=2 the second test would
	// find what the first left.
	if os.Getenv("STEPS_FRESH") == "" {
		if out, err := again("TestStep", "STEPS_FRESH=1"); err != nil {
			t.Errorf("%v: %s", err, out)
		}
		return
	}
	if made(1000) || steps.Spent() || steps.Counting() {
		t.Error("steps are counted before any are given")
	}
	steps.Give(10)
	if made(7) || steps.Left() != 3 || steps.Spent() || !steps.Counting() {
		t.Errorf("after 7 of 10: %d left", steps.Left())
	}
	if made(3) || steps.Spent() {
		t.Error("the last of the steps given was refused")
	}
	if !made(1) || !steps.Spent() || !made(1) || steps.Left() != 0 {
		t.Error("a step past those given was made")
	}
	steps.Give(5)
	if steps.Spent() || made(5) {
		t.Error("the steps given again are not all there")
	}
	// Less than a step is not carried over to the next steps given.
	for range 3 {
		steps.Give(5)
		steps.TakeEighths(7)
		if steps.Left() != 5 {
			t.Errorf("7 eighths left %d steps of 5", steps.Left())
		}
	}
	steps.TakeEighths(10)
	if steps.Left() != 3 {
		t.Errorf("17 eighths left %d steps of 5", steps.Left())
	}
}

// ExitAfter ends the program, which a recover does not stop.
func TestExitAfter(t *testing.T) {
	if os.Getenv("STEPS_EXIT") != "" {
		steps.ExitAfter(3)
		made(4)
		os.Exit(0)
	}
	out, err := again("TestExitAfter", "STEPS_EXIT=1")
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exit.ExitCode() != steps.SpentStatus || !strings.HasPrefix(string(out), steps.SpentMark+"\n") {
		t.Errorf("%v: %s", err, out)
	}
}
