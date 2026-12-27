package verify

import (
	"context"
	"math"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// cubes is a script z3 works on without end: x³ + y³ = z³.
const cubes = "(declare-const x Int)\n(declare-const y Int)\n(declare-const z Int)\n" +
	"(assert (and (> x 0) (> y 0) (> z 0)))\n" +
	"(assert (= (+ (* x x x) (* y y y)) (* z z z)))\n"

// A limit with nothing said is the default, never 0 steps, which z3 reads as
// no limit, and what is made of it keeps its time.
func TestALimitIsNeverNone(t *testing.T) {
	t.Parallel()
	short := Limit{Steps: 3, Time: time.Second}
	for _, tc := range []struct {
		what      string
		got       Limit
		bv, mixed uint32
		time      time.Duration
	}{
		{"the default", Limit{}, DefaultSteps, DefaultMixedSteps, DefaultTime},
		{"given", short, 3, 3, time.Second},
		{"a share of the default", Limit{}.Share(5), DefaultSteps / 5, DefaultMixedSteps / 5, DefaultTime},
		{"a share of a share", Limit{Steps: 100}.Share(5).Share(2), 10, 10, DefaultTime},
		{"a share of too few", short.Share(7), 1, 1, time.Second},
		{"a share between none", short.Share(0), 3, 3, time.Second},
		{"at least, under it", short.atLeast(7), 7, 7, time.Second},
		{"at least, over it", Limit{}.atLeast(7), DefaultSteps, DefaultMixedSteps, DefaultTime},
	} {
		if bv := tc.got.steps(bvScript); bv != tc.bv {
			t.Errorf("%s: %d steps for bit vectors, want %d", tc.what, bv, tc.bv)
		}
		if mixed := tc.got.steps(mixedScript); mixed != tc.mixed {
			t.Errorf("%s: %d steps for the rest, want %d", tc.what, mixed, tc.mixed)
		}
		if tc.got.time() != tc.time {
			t.Errorf("%s: %s, want %s", tc.what, tc.got.time(), tc.time)
		}
	}
}

const (
	bvScript    = "(set-logic QF_BV)\n(check-sat)\n"
	mixedScript = "(set-option :encoding ascii)\n(set-logic ALL)\n(check-sat)\n"
)

// z3 gives up at the same step each time, however long that takes it.
func TestTheSolverGivesUpAtTheSameStep(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	said := map[string]bool{}
	for range 3 {
		verdict, rest, err := askOnce(context.Background(), z3, cubes+"(check-sat)\n(get-info :rlimit)\n", Limit{Steps: 100_000})
		if err != nil || verdict != "limit" {
			t.Fatalf("got %q, %q, %v, want limit", verdict, rest, err)
		}
		said[strings.TrimSpace(rest)] = true
	}
	if len(said) != 1 || said[""] {
		t.Errorf("z3 stopped at %v, want one count", said)
	}
}

// A z3 stopped by the clock, or ended by the system, decided nothing: that is
// neither its unknown nor an error of the script.
func TestAnInterruptedSolverDecidesNothing(t *testing.T) {
	// Not parallel: it runs scripts it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	for name, tc := range map[string]struct{ body, why string }{
		"still running": {"exec sleep 30", "z3 was still running after 1s"},
		"killed":        {"kill -9 $$", "z3 was ended before it had answered (signal: killed)"},
		"cut short":     {"echo sat; kill -9 $$", "z3 was ended before it had answered (signal: killed)"},
	} {
		t.Run(name, func(t *testing.T) {
			rep, err := Run(byteScript(), fakeSolver(t, tc.body), Limit{Time: time.Second})
			if err != nil || rep.Status != Undecided || !strings.HasPrefix(rep.Detail, tc.why+", so nothing was decided") {
				t.Errorf("got %+v, %v", rep, err)
			}
		})
	}
}

// A z3 that ends itself, on a question it has a bug in, does so on each run:
// it is not said to have been interrupted.
func TestACrashOfTheSolverIsNoInterruption(t *testing.T) {
	// Not parallel: it runs scripts it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	for _, body := range []string{"kill -SEGV $$", "echo sat; kill -ABRT $$"} {
		_, err := Run(byteScript(), fakeSolver(t, body), Limit{})
		if err == nil || interrupted(err) != nil || !strings.HasPrefix(err.Error(), "error: z3 ended without an answer: signal: ") {
			t.Errorf("%s: got %v", body, err)
		}
	}
}

// What was asked beside a z3 that was interrupted may still settle a question.
func TestAnUnsatBesideAnInterruptedSolverStands(t *testing.T) {
	// Not parallel: it runs scripts it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	const script = "(assert true) ; lemma\n(check-sat)\n"
	z3 := fakeSolver(t, `case "$script" in
*"; lemma"*) kill -9 $$ ;;
esac
sleep 0.3; echo unsat`)
	if verdict, _, err := askIn(context.Background(), z3, script, Limit{}); err != nil || verdict != "unsat" {
		t.Errorf("got %q, %v, want unsat", verdict, err)
	}
	// The sat of the lemmas is not taken: the other script might have been
	// unsat, or have had another model.
	z3 = fakeSolver(t, `case "$script" in
*"; lemma"*) echo sat; exit ;;
esac
kill -9 $$`)
	if verdict, _, err := askIn(context.Background(), z3, script, Limit{}); interrupted(err) == nil {
		t.Errorf("got %q, %v, want it interrupted", verdict, err)
	}
}

// A script z3 fails on does not hide that its integer image is unsat, whichever
// of the two is answered first.
func TestAnUnsatImageStandsBesideAScriptThatFails(t *testing.T) {
	// Not parallel: it replaces the package variable prepareImage, and runs scripts it has just written.
	saved := prepareImage
	prepareImage = func(string) string { return "; image\n(check-sat)\n" }
	defer func() { prepareImage = saved }()
	const script = "(declare-datatypes ((GoTime 0)) (((gt (gt_sec Int)))))\n(check-sat)\n"
	for name, body := range map[string]string{
		"the script first": `case "$script" in *"; image"*) sleep 0.5; echo unsat; exit ;; esac; kill -SEGV $$`,
		"the image first":  `case "$script" in *"; image"*) echo unsat; exit ;; esac; sleep 0.5; kill -SEGV $$`,
	} {
		if verdict, _, err := askIn(context.Background(), fakeSolver(t, body), script, Limit{}); err != nil || verdict != "unsat" {
			t.Errorf("%s: got %q, %v, want unsat", name, verdict, err)
		}
	}
	z3 := fakeSolver(t, `case "$script" in *"; image"*) echo unknown; exit ;; esac; kill -SEGV $$`)
	if verdict, _, err := askIn(context.Background(), z3, script, Limit{}); err == nil || interrupted(err) != nil {
		t.Errorf("got %q, %v, want the failure of the script", verdict, err)
	}
}

// z3 is told to end by itself too, a minute after it would have been stopped:
// one whose whisker was killed is not left running.
func TestTheSolverEndsItself(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		limit Limit
		want  string
	}{
		{Limit{Steps: 7, Time: 90 * time.Second}, "rlimit=7 -T:150 -in"},
		{Limit{Steps: 7, Time: time.Millisecond}, "rlimit=7 -T:60 -in"},
		{Limit{}, "rlimit=50000000 -T:1860 -in"},
		// z3 counts the milliseconds in 32 bits, and the longest Duration has
		// no minute left to add.
		{Limit{Steps: 7, Time: 4294908 * time.Second}, "rlimit=7 -T:3600060 -in"},
		{Limit{Steps: 7, Time: math.MaxInt64}, "rlimit=7 -T:3600060 -in"},
	} {
		if got := strings.Join(tc.limit.args(bvScript), " "); got != tc.want {
			t.Errorf("%+v: %s, want %s", tc.limit, got, tc.want)
		}
	}
}

// A z3 that ended itself for its time says nothing of the question.
func TestASolverOutOfTimeIsAnInterruption(t *testing.T) {
	// Not parallel: it runs a script it has just written.
	z3 := fakeSolver(t, "echo timeout")
	if verdict, _, err := askIn(context.Background(), z3, bvScript, Limit{}); interrupted(err) == nil {
		t.Errorf("got %q, %v, want an interruption", verdict, err)
	}
}

// Only a first try that has run out of steps is sure to be asked again, and
// leaves for then what it need not ask.
func TestOnlyAFirstTryOutOfStepsIsAskedAgain(t *testing.T) {
	t.Parallel()
	out := func(l Limit) Limit {
		l.short = new(atomic.Bool)
		l.ranOut()
		return l
	}
	for _, tc := range []struct {
		what string
		l    Limit
		want bool
	}{
		{"a first try with steps left", Limit{short: new(atomic.Bool)}.Early(5), false},
		{"a first try with nothing to say it", Limit{}.Early(5), false},
		{"a first try out of steps", out(Limit{}).Early(5), true},
		{"all the steps, made", out(Limit{}), false},
		{"all the steps, in a first try", out(Limit{}).Early(5).whole(), false},
	} {
		if got := tc.l.askedAgain(); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.what, got, tc.want)
		}
	}
}
