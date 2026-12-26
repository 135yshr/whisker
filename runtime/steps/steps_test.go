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

// The steps given may all be made; the one after them panics, and so does each
// after that, whatever recovered the first.
func TestStep(t *testing.T) {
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
}

// ExitAfter ends the program, which a recover does not stop.
func TestExitAfter(t *testing.T) {
	if os.Getenv("STEPS_EXIT") != "" {
		steps.ExitAfter(3)
		made(4)
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestExitAfter$")
	cmd.Env = append(os.Environ(), "STEPS_EXIT=1")
	out, err := cmd.CombinedOutput()
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exit.ExitCode() != steps.SpentStatus || !strings.HasPrefix(string(out), steps.SpentMark+"\n") {
		t.Errorf("%v: %s", err, out)
	}
}
