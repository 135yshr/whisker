package observe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	rttesting "github.com/135yshr/whisker/runtime/testing"
)

var sink []byte

// What a call asks for counts in all, though it holds little of it at a time,
// and what another call asked for does not.
func TestACallThatAsksForTooMuchEndsTheProgram(t *testing.T) {
	const inner = "WHISKER_TEST_METER"
	if os.Getenv(inner) != "" {
		Serve(nil, Own{}, map[string]Target{"F": {Fn: func(mib int) int {
			for range mib {
				sink = make([]byte, 1<<20)
			}
			return mib
		}, Operands: []Operand{{}}}})
		os.Exit(0)
	}
	for calls, ends := range map[string]bool{"F\t40\nF\t40\nF\t40\n": false, "F\t70\n": true} {
		run := exec.Command(os.Args[0], "-test.run=^TestACallThatAsksForTooMuchEndsTheProgram$")
		run.Env = append(os.Environ(), inner+"=1", rttesting.EnvTrialMemory+"=64")
		run.Stdin = strings.NewReader(mark + "\n" + calls)
		out, err := run.Output()
		exit, _ := errors.AsType[*exec.ExitError](err)
		if ended := exit != nil && exit.ExitCode() == rttesting.MemoryStatus; ended != ends || err != nil && !ended {
			t.Errorf("%q: %v: %s", calls, err, out)
		}
	}
}

// A block of a size no machine has ends the program soon, where the system gives
// the room for it, and where it refuses it: no clock has to end the call.
func TestACallThatAsksForMoreThanThereIsEndsSoon(t *testing.T) {
	const inner = "WHISKER_TEST_BLOCK"
	if os.Getenv(inner) != "" {
		Serve(nil, Own{}, map[string]Target{"F": {Fn: func(n int) int { return len(make([]byte, 1<<46*n)) }, Operands: []Operand{{}}}})
		os.Exit(0)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	run := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestACallThatAsksForMoreThanThereIsEndsSoon$")
	run.Env = append(os.Environ(), inner+"=1", rttesting.EnvTrialMemory+"=1024")
	run.Stdin = strings.NewReader(mark + "\nF\t1\n")
	said, err := run.CombinedOutput()
	exit, _ := errors.AsType[*exec.ExitError](err)
	if exit == nil || exit.ExitCode() != rttesting.MemoryStatus && !strings.Contains(string(said), "out of memory") {
		t.Errorf("%v: %.300s", err, said)
	}
}

func TestAValueOfALargeCallIsAskedNothing(t *testing.T) {
	own := Own{Module: "github.com/135yshr/whisker", Looks: map[string][]string{"github.com/135yshr/whisker/runtime/observe.cached": {"Len"}}}
	targets := map[string]Target{"F": {Fn: func(n int) *cached {
		sink = make([]byte, n)
		return &cached{text: "ab"}
	}, Operands: []Operand{{}}}}
	for n, seen := range map[string]int{"10": 1, "70000000": 0} {
		var out strings.Builder
		serve(strings.NewReader(mark+"\n"+Say+"F\t"+n+"\n"), &out, io.Discard, nil, own, targets)
		if o := parsed(t, out.String()); o.Kind != OK || len(o.Values) != 1 || len(o.Values[0].Seen) != seen {
			t.Errorf("%s: %+v", n, o)
		}
	}
}

type placed struct{ n int }

func (p *placed) String() string { return fmt.Sprintf("n %d at %p", p.n, p) }
func (p *placed) Name() string   { return fmt.Sprintf("%p", p) }

// Where a value is differs from run to run, and is nothing it shows.
func TestAMethodAskedDoesNotTellWhereAValueIs(t *testing.T) {
	const name = "github.com/135yshr/whisker/runtime/observe.placed"
	own := Own{Module: "github.com/135yshr/whisker", Looks: map[string][]string{name: {"Name"}}}
	targets := map[string]Target{"make": {Fn: func() *placed { return &placed{1} }}}
	var out strings.Builder
	serve(strings.NewReader(mark+"\n"+Say+"make\n"), &out, io.Discard, []string{name}, own, targets)
	n := parsed(t, out.String()).Values[0]
	if n.Said == nil || *n.Said != "n 1 at 0x…" || len(n.Seen) != 1 || n.Seen[0].Value != `"0x…"` || n.Asked != name {
		t.Errorf("%+v, says %v", n, n.Said)
	}
}
