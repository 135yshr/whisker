package verify

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// Limit is what z3 is given for one question.
//
// What decides is Steps. z3 counts what it does (its rlimit), and the count at
// which it answers, or gives up, is the same on a fast machine and a slow one,
// idle or busy, so a proof does not become unknown because the machine was
// busy, nor the other way round. How long the steps take depends on the
// machine and the question.
//
// Memory is bounded too, since the steps do not count it: a z3 can take
// gigabytes in the seconds a few steps last. One that needs more than
// memoryMB ends, and its question is not decided. It needs as much each time,
// on every machine with the same z3 and that much to give.
//
// Time is there so that verify ends whatever becomes of z3, which does not
// count every step it makes. It depends on the machine, so running into it
// decides nothing (see Interrupted), and the default is set far enough off
// that a busy machine does not come near it.
//
// A field that is zero is the default.
type Limit struct {
	Steps uint32
	Time  time.Duration

	// memory is the megabytes z3 is given, memoryMB when zero.
	memory uint32
	// part is in how many equal parts the steps are split, of which this is
	// one (see Share), and least the fewest there are (see atLeast).
	part, least uint32
	// early is the part of the steps a first try has (see early), and short is
	// set when a question that was not decided made all it had.
	early uint32
	short *atomic.Bool
	// known are the answers kept (see Remembering), nil when none are.
	known *answers
	// newly is set for a question of a contract over what is newly read (see
	// Verification.Newly), which has NewlyReadSteps unless Steps says more.
	newly bool
	// brief is set for a question given UnboundedSteps at most, unless Steps says
	// how many.
	brief bool
}

// DefaultSteps is what z3 is given for a question on bit vectors alone, and
// DefaultMixedSteps for any other: one with strings, lists, floats, loops or
// integers without bounds, whose steps take longer, and the longer the more
// have been made, when the integers are large. Each is what the proofs an idle
// machine found in ten seconds needed, and a little more.
//
// DefaultTime is over seven times what the slowest question took to make as
// many on an idle machine, four minutes.
const (
	DefaultSteps      = 50_000_000
	DefaultMixedSteps = 25_000_000
	DefaultTime       = 30 * time.Minute
)

// NewlyReadSteps is what z3 is given instead, when Steps is zero, for a question
// of a contract over what is newly read (see Verification.Newly). One that is
// not decided is tried on inputs or skipped, and fails nothing, so it does not
// hold up the run as long: it is over twice what the proofs over such a
// contract needed.
const NewlyReadSteps = 12_000_000

// UnboundedSteps is the most z3 is given, when Steps is zero, for whether what
// strings.Repeat makes of a string nothing is known of is short enough (see
// repeated.unbounded). It is not, unless the count is always 0 or the call is
// never reached, so there is next to nothing to prove; and z3 looks for a string of millions of
// characters, over which it takes the longer over each step the longer it is:
// 25 million took over a minute, and some of the ways it is asked in took all
// the memory, to decide nothing. A string found would be no counterexample
// either, as no run confirms a limit of the model.
const UnboundedSteps = 1_000_000

// memoryMB is the megabytes one z3 is given, several times what the proofs of
// the tests take at most (under 450). Several are asked at once for one
// question, and no more run at once than the memory holds (see solvers).
const memoryMB = 2048

// steps is how many steps z3 is given for script.
func (l Limit) steps(script string) uint32 {
	n := l.Steps
	if n == 0 {
		n = DefaultMixedSteps
		if bitVectorsAlone(script) {
			n = DefaultSteps
		}
		if l.newly {
			n = NewlyReadSteps
		}
		if l.brief {
			n = min(n, UnboundedSteps)
		}
	}
	return max(n/max(l.part, 1)/max(l.early, 1), l.least, 1)
}

// bitVectorsAlone reports whether script is one in a logic of bit vectors. An
// integer image (see intimage.go) is not.
func bitVectorsAlone(script string) bool {
	return strings.Contains(script, "(set-logic QF_BV)\n") || strings.Contains(script, "(set-logic QF_UFBV)\n")
}

func (l Limit) time() time.Duration { return cmp.Or(l.Time, DefaultTime) }

// Share is one of n equal parts of the steps of l. The time is not split: it
// is for a z3 that does not end.
func (l Limit) Share(n int) Limit {
	l.part = max(l.part, 1) * uint32(max(n, 1))
	return l
}

// Early is l for a first try, with one of n parts of the steps. Unlike a Share it
// is one that all its steps can follow: see Report.OutOfSteps.
func (l Limit) Early(n int) Limit {
	l.early = uint32(max(n, 1))
	return l
}

// earlyAtMost is l with no less than one of n parts of the steps in a first try.
func (l Limit) earlyAtMost(n uint32) Limit {
	l.early = min(l.early, n)
	return l
}

// whole is l with all the steps, in a first try too.
func (l Limit) whole() Limit {
	l.early = 0
	return l
}

// of is l for the questions of v.
func (l Limit) of(v *Verification) Limit {
	l.newly = v.Newly
	return l
}

// apart is l for one of the ways a question is asked in at once, and what to
// call when none of them decided it. Of a question one way decided, whether
// another had run out of its steps by then would depend on the machine.
func (l Limit) apart() (each Limit, undecided func()) {
	of := l.short
	l.short = new(atomic.Bool)
	own := l.short
	return l, func() {
		if of != nil && own.Load() {
			of.Store(true)
		}
	}
}

// ranOut notes that a question made all its steps.
func (l Limit) ranOut() {
	if l.short != nil {
		l.short.Store(true)
	}
}

// askedAgain reports whether l is of a first try that has run out of steps on
// some question: all it asked is then asked again with all the steps, unless a
// counterexample is found, so what is dear and seldom settles a question waits
// until then.
func (l Limit) askedAgain() bool {
	return l.early > 1 && l.short != nil && l.short.Load()
}

// atLeast is l with no fewer than steps.
func (l Limit) atLeast(steps uint32) Limit {
	l.least = steps
	return l
}

// args are the arguments of a z3 that reads script from its standard input:
// the steps, the memory, and a time to end itself at, a minute after it would have been
// stopped, so that none is left running for good when whisker itself was
// killed.
func (l Limit) args(script string) []string {
	own := min(l.time(), longestTime) + time.Minute
	return []string{
		fmt.Sprintf("rlimit=%d", l.steps(script)), fmt.Sprintf("memory_max_size=%d", cmp.Or(l.memory, memoryMB)),
		fmt.Sprintf("-T:%d", int64(own/time.Second)), "-in",
	}
}

// longestTime is the most z3 is told to end itself after: it counts the
// milliseconds in 32 bits, and a time past them would end it at once.
const longestTime = 1000 * time.Hour

// within is parent, done when the time of l is over too.
func (l Limit) within(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, l.time())
}

// stillRunning is the error of a z3 stopped when the time of l was over.
func (l Limit) stillRunning() error {
	return &Interrupted{Why: fmt.Sprintf("z3 was still running after %s", l.time())}
}

// Interrupted is the error of a question z3 was stopped at before it answered
// or made its steps: its time was over, or something ended it. It says nothing
// of the question, and another run may answer it.
//
// It is also the error of a run of the program that was stopped so (see
// RunInterrupted).
type Interrupted struct {
	// Why is what happened, as in "z3 was still running after 30m0s".
	Why string
	// Run says that it was a run of the program, which -timeout does not
	// bound.
	Run bool
}

func (e *Interrupted) Error() string { return "error: " + e.Detail() }

// Detail is the error as a report says it.
func (e *Interrupted) Detail() string {
	if e.Run {
		return e.Why + ", so nothing was decided: run it again, on a machine less busy"
	}
	return e.Why + ", so nothing was decided: run it again, on a machine less busy or with a longer -timeout"
}

// interrupted is err when it is that z3 was interrupted, and nil otherwise.
func interrupted(err error) error {
	if i, ok := errors.AsType[*Interrupted](err); ok {
		return i
	}
	return nil
}

// crashed is the error of a question z3 ended on by itself without answering
// it: a failed assertion of its own, a signal or an exit status a bug in it
// gives. It does the same each time. The question is not decided, which says
// nothing of the others, so it is an unknown answer to that one and no failure
// of the run (see run).
type crashed struct {
	// why is how it ended, as in "exit status 107".
	why string
	// memory is set where it ended for needing more than it is given.
	memory bool
}

func (e *crashed) Error() string { return "error: z3 ended without an answer: " + e.why }

// detail is the crash as a report says it.
func (e *crashed) detail() string {
	if e.memory {
		return "z3 needed more memory than it is given (" + e.why + "), so it was not decided"
	}
	return "z3 crashed before it answered (" + e.why + "), so it was not decided"
}

// isCrash reports whether err is that z3 crashed.
func isCrash(err error) bool {
	_, ok := errors.AsType[*crashed](err)
	return ok
}

// assertionLines start what z3 writes where it fails a check of its own.
var assertionLines = []string{"ASSERTION VIOLATION", "UNEXPECTED CODE WAS REACHED", "Failed to verify:", "NOT IMPLEMENTED YET!"}

// outOfMemory is what z3 writes where it needs more memory than it is given,
// before it exits with memoryStatus.
const (
	outOfMemory  = `(error "out of memory")`
	memoryStatus = 101
)

// crashOf is the error of a z3 that crashed, where runErr is what running it
// came to and out what it wrote, and nil where it did not. A z3 that could not
// be run, or that would not read the script, did not crash: it writes
// (error ...) and exits with status 1, as it does too where it is asked for the
// model of what it has not found satisfiable.
func crashOf(runErr error, out string) error {
	// What it wrote after it said it would not read the script may rest on
	// that: the script is what is wrong.
	unread := strings.HasPrefix(out, "(error ")
	for line := range strings.Lines(out) {
		for _, a := range assertionLines {
			// An answer written before it is not taken: z3 says of itself
			// that it was where it cannot be.
			if !unread && strings.HasPrefix(line, a) {
				return &crashed{why: "an assertion of its own failed"}
			}
		}
	}
	exit, ok := errors.AsType[*exec.ExitError](runErr)
	if !ok || !exit.Exited() {
		return nil
	}
	switch code := exit.ExitCode(); {
	case code == memoryStatus && strings.Contains(out, outOfMemory):
		return &crashed{why: runErr.Error(), memory: true}
	case code == 126 || code == 127:
		// A shell's: the solver was not run.
		return nil
	case code != 1:
		return &crashed{why: runErr.Error()}
	}
	first, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	switch strings.TrimSpace(first) {
	case "sat", "unsat", "unknown", "timeout":
		return nil
	}
	if strings.Contains(out, "(error ") {
		return nil
	}
	return &crashed{why: runErr.Error()}
}

// crashes are the signals a z3 with a bug ends itself by.
var crashes = []syscall.Signal{syscall.SIGSEGV, syscall.SIGBUS, syscall.SIGABRT, syscall.SIGILL, syscall.SIGFPE, syscall.SIGTRAP}

// endedEarly is the error of a z3 that a signal ended, where runErr is what
// running it came to, and nil when none did. A signal from outside, as a system
// short of memory sends, interrupted it. One it ended itself by, as it does on a
// question it has a bug in, is no interruption: it does the same each time, and
// to run it again is of no use.
func endedEarly(runErr error) error {
	exit, ok := errors.AsType[*exec.ExitError](runErr)
	if !ok || exit.Exited() {
		return nil
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && slices.Contains(crashes, status.Signal()) {
		return &crashed{why: runErr.Error()}
	}
	return &Interrupted{Why: fmt.Sprintf("z3 was ended before it had answered (%v)", runErr)}
}

// RunTime is how long one run of a program verify or prove built may take. It
// counts its steps (see runtime/steps), and is stopped after a number of them
// on every machine alike: the time is for one that spends it elsewhere, as in a
// loop of the standard library, and is far more than the steps take.
const RunTime = 5 * time.Minute

// RunOutOfTime is the error of a run, of what, stopped after limit.
func RunOutOfTime(what string, limit time.Duration) error {
	return &Interrupted{Why: fmt.Sprintf("%s was still running after %s", what, limit), Run: true}
}

// RunInterrupted is the error of a run, of what, that the machine ended, where
// runErr is what running it came to and stderr what it wrote, and nil when it
// did not: a signal from outside, as a system short of memory sends, or Go
// finding no memory left. It says nothing of the program: on a machine with
// more, the run goes on.
func RunInterrupted(what string, runErr error, stderr []byte) error {
	exit, ok := errors.AsType[*exec.ExitError](runErr)
	if !ok {
		return nil
	}
	if noMemory.Match(stderr) {
		return &Interrupted{Why: what + " was ended before it was done (it found no more memory)", Run: true}
	}
	if exit.Exited() {
		return nil
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && slices.Contains(crashes, status.Signal()) {
		return nil
	}
	return &Interrupted{Why: fmt.Sprintf("%s was ended before it was done (%v)", what, runErr), Run: true}
}

// noMemory is how the Go runtime says that the system gave it no more memory, as
// it starts too, or no thread, which needs some. A program that writes the same
// itself is undecided too, which is no proof.
var noMemory = regexp.MustCompile(`(?m)^fatal error: .*(out of memory|cannot allocate memory|cannot (re)?map pages|` +
	`failed to reserve page summary memory|failed to allocate aligned heap memory|memory reservation exceeds address space limit|newosproc)`)
