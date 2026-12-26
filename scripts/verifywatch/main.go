// Command verifywatch watches what `whisker verify` and `whisker prove` answer
// and how long they take, for the scheduled Verification watch workflow (see
// docs/verification-watch.md). It is run from the root of the repository.
//
//	verifywatch verdicts -whisker BIN [-update]     the answers, repeated, against results.txt
//	verifywatch time     -whisker BIN -ref BIN      the time, against an earlier whisker
//	verifywatch tests    [-update -report FILE]     the time of each slow test, run alone
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// errChanged is what a command answers when it found a change, which it has
// said already.
var errChanged = errors.New("changed")

func main() {
	if len(os.Args) == 2 && os.Args[1] == "burn" {
		burn(time.Hour)
		return
	}
	switch err := run(os.Args[1:], os.Stdout); {
	case errors.Is(err, errChanged):
		os.Exit(1)
	case err != nil:
		fmt.Fprintln(os.Stderr, "verifywatch:", err)
		os.Exit(2)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("name a command: verdicts, time or tests")
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	switch args[0] {
	case "verdicts":
		c := verdicts{out: out}
		fs.StringVar(&c.whisker, "whisker", "./whisker", "the whisker to ask")
		fs.StringVar(&c.baseline, "baseline", "testdata/verifywatch/results.txt", "what it answered before")
		fs.IntVar(&c.reps, "reps", 3, "times each case is asked on an idle machine")
		fs.IntVar(&c.loadReps, "load-reps", 2, "times each case is asked on a busy machine")
		fs.IntVar(&c.load, "load", 3*runtime.NumCPU(), "processes that keep the machine busy")
		fs.BoolVar(&c.prove, "prove", true, "ask prove -check too, which needs lean on the PATH")
		fs.BoolVar(&c.update, "update", false, "write the baseline instead of comparing with it")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return c.run()
	case "time":
		c := timing{out: out}
		fs.StringVar(&c.whisker, "whisker", "./whisker", "the whisker to time")
		fs.StringVar(&c.ref, "ref", "", "the whisker to compare it with")
		fs.StringVar(&c.refDir, "ref-dir", "", "the folder -ref runs in, which has the same files")
		fs.IntVar(&c.reps, "reps", 5, "times each case is timed with each")
		fs.BoolVar(&c.prove, "prove", true, "time prove -check too, which needs lean on the PATH")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return c.run()
	case "tests":
		c := testTimes{out: out, measure: goTest}
		fs.StringVar(&c.report, "report", "", "with -update: the output of go test -json of all the tests, which says which are slow")
		fs.StringVar(&c.baseline, "baseline", "testdata/verifywatch/tests.txt", "how long the slow tests took before")
		fs.BoolVar(&c.update, "update", false, "write the baseline instead of comparing with it")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return c.run()
	}
	return fmt.Errorf("there is no command %q: name verdicts, time or tests", args[0])
}

// burn keeps one CPU busy for d, as a stand-in for other work on the machine.
func burn(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); {
	}
}

// busy starts n processes that each keep a CPU busy, and answers what stops
// them.
func busy(n int) (stop func(), err error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	var started []*exec.Cmd
	stop = func() {
		for _, c := range started {
			_ = c.Process.Kill()
			_ = c.Wait()
		}
	}
	for range n {
		c := exec.Command(self, "burn")
		if err := c.Start(); err != nil {
			stop()
			return nil, fmt.Errorf("cannot start a process to keep the machine busy: %w", err)
		}
		started = append(started, c)
	}
	return stop, nil
}
