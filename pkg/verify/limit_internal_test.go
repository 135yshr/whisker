package verify

import (
	"context"
	"errors"
	"fmt"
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
// it is not said to have been interrupted, and the question is not decided,
// which is no failure of the run. An answer it wrote before an assertion of its
// own failed is not taken.
func TestACrashOfTheSolverIsAnUnknownAnswer(t *testing.T) {
	// Not parallel: it runs scripts it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	const assertion = "echo 'ASSERTION VIOLATION'; echo 'File: theory_bv.cpp'; "
	for _, c := range []struct{ body, why string }{
		{"kill -SEGV $$", "signal: "},
		{"echo sat; kill -ABRT $$", "signal: "},
		{assertion + "exit 1", "an assertion of its own failed"},
		{assertion + "exit 0", "an assertion of its own failed"},
		{"echo unsat; " + assertion + "exit 1", "an assertion of its own failed"},
		{"echo unsat; exit 107", "exit status 107"},
		{"exit 1", "exit status 1"},
		{"echo nonsense; exit 1", "exit status 1"},
	} {
		rep, err := Run(byteScript(), fakeSolver(t, c.body), Limit{})
		if err != nil || rep.Status != Unknown || rep.Violates != "ensures true" ||
			!strings.HasPrefix(rep.Detail, "z3 crashed before it answered ("+c.why) {
			t.Errorf("%s: got %+v, %v", c.body, rep, err)
		}
	}
}

// Only the obligation z3 crashed on is left undecided: the next one is still put
// to it, and a counterexample to it stands.
func TestACrashLeavesTheOtherObligationsToBeAsked(t *testing.T) {
	// Not parallel: it runs a script it has just written.
	z3 := fakeSolver(t, `case "$script" in
*"; second"*) echo sat; echo '((n #x0000000000000001))'; exit 0 ;;
esac
echo 'ASSERTION VIOLATION'; exit 1`)
	v := intParam()
	second := v.Obligations[0]
	second.Description = "ensures second"
	second.Script, second.head = "; second\n"+second.Script, "; second\n"+second.head
	v.Obligations = append(v.Obligations, second)
	rep, err := Run(v, z3, Limit{})
	if err != nil || rep.Status != Counterexample || rep.Violates != "ensures second" {
		t.Errorf("got %+v, %v, want the counterexample of the second", rep, err)
	}
}

// What z3 crashed on before it said whether anything meets the requires, or
// reaches an assertion, may be proved of nothing, and is not said to be proved.
func TestACrashWhereAnInputIsLookedForProvesNothing(t *testing.T) {
	// Not parallel: it runs a script it has just written.
	z3 := fakeSolver(t, `case "$script" in
*"; goal"*) echo unsat; exit 0 ;;
*"; reached"*) echo sat; exit 0 ;;
esac
echo 'ASSERTION VIOLATION'; exit 1`)
	marked := func(v *Verification) *Verification {
		for i, o := range v.Obligations {
			v.Obligations[i].Script, v.Obligations[i].head = "; goal\n"+o.Script, "; goal\n"+o.head
		}
		return v
	}
	property := marked(intParam())
	property.property, property.assertions, property.reach = true, 1, []string{"(check-sat)\n"}
	// One z3 crashed on the first assertion of is reached at the second.
	reached := marked(intParam())
	reached.property, reached.assertions, reached.reach = true, 2, []string{"(check-sat)\n", "; reached\n(check-sat)\n"}
	for _, c := range []struct {
		v    *Verification
		want string
	}{
		{marked(translated(t, "fn f(n Int) Int\n  requires n > 3 && n < 2\n  ensures result == 7\n{\n  n\n}\n")), "whether any input meets what it requires is not known: z3 crashed"},
		{property, "whether any input reaches an assertion of it is not known: z3 crashed"},
		{reached, ""},
	} {
		rep, err := Run(c.v, z3, Limit{})
		status := Unknown
		if c.want == "" {
			status = Proved
		}
		if err != nil || rep.Status != status || !strings.HasPrefix(rep.Detail, c.want) {
			t.Errorf("got %+v, %v, want %q", rep, err, c.want)
		}
	}
}

// A script z3 will not read is an error, though it crashes on it after.
func TestAScriptTheSolverWillNotReadStaysAnError(t *testing.T) {
	// Not parallel: it runs a script it has just written.
	for _, body := range []string{
		"echo '(error \"line 1: boom\")'; echo sat; exit 1",
		"echo '(error \"line 1: boom\")'; echo 'ASSERTION VIOLATION'; exit 1",
	} {
		rep, err := Run(byteScript(), fakeSolver(t, body), Limit{})
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Errorf("%s: got %+v, %v", body, rep, err)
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
		{Limit{Steps: 7, Time: 90 * time.Second}, "rlimit=7 memory_max_size=2048 -T:150 -in"},
		{Limit{Steps: 7, Time: time.Millisecond}, "rlimit=7 memory_max_size=2048 -T:60 -in"},
		{Limit{}, "rlimit=50000000 memory_max_size=2048 -T:1860 -in"},
		// z3 counts the milliseconds in 32 bits, and the longest Duration has
		// no minute left to add.
		{Limit{Steps: 7, Time: 4294908 * time.Second}, "rlimit=7 memory_max_size=2048 -T:3600060 -in"},
		{Limit{Steps: 7, Time: math.MaxInt64}, "rlimit=7 memory_max_size=2048 -T:3600060 -in"},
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

// The steps do not count the memory z3 takes, so it is given only so much. A
// question it needs more for is not decided, as one it crashes on is not, and
// is never proved.
func TestASolverOutOfMemoryDecidesNothing(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	// A text added to itself 25 times is 256 MB.
	var b strings.Builder
	b.WriteString("(define-fun a0 () String \"aaaaaaaa\")\n")
	for i := 1; i <= 25; i++ {
		fmt.Fprintf(&b, "(define-fun a%d () String (str.++ a%d a%d))\n", i, i-1, i-1)
	}
	b.WriteString("(declare-const n Int)\n(assert (= n (str.len a25)))\n(check-sat)\n")
	verdict, _, err := askIn(context.Background(), z3, b.String(), Limit{memory: 100})
	c, ok := errors.AsType[*crashed](err)
	if !ok || !c.memory || verdict != "" {
		t.Fatalf("got %q, %v, want that it ran out of memory", verdict, err)
	}
	if got := c.detail(); !strings.Contains(got, "z3 needed more memory than it is given") {
		t.Errorf("detail %q", got)
	}
}

// Only a contract over what is newly read has fewer steps, and only where none
// are asked for.
func TestStepsOfWhatIsNewlyRead(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		limit        Limit
		newly        bool
		mixed, bytes uint32
	}{
		{Limit{}, false, DefaultMixedSteps, DefaultSteps},
		{Limit{}, true, NewlyReadSteps, NewlyReadSteps},
		{Limit{Steps: 40_000_000}, true, 40_000_000, 40_000_000},
	} {
		l := c.limit.of(&Verification{Newly: c.newly})
		if got := l.steps(""); got != c.mixed {
			t.Errorf("%+v, newly %t: %d steps, want %d", c.limit, c.newly, got, c.mixed)
		}
		if got := l.steps("(set-logic QF_BV)\n"); got != c.bytes {
			t.Errorf("%+v, newly %t: %d steps on bit vectors, want %d", c.limit, c.newly, got, c.bytes)
		}
	}
}

// A Repeat of a string nothing is known of is asked about in fewer steps, unless
// -steps says how many.
func TestStepsOfAnUnboundedRepeat(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		limit Limit
		want  uint32
	}{
		{Limit{brief: true}, UnboundedSteps},
		{Limit{brief: true, newly: true}, UnboundedSteps},
		{Limit{brief: true}.Early(5), UnboundedSteps / 5},
		{Limit{brief: true, Steps: 40_000_000}, 40_000_000},
	} {
		if got := c.limit.steps(""); got != c.want {
			t.Errorf("%+v: %d steps, want %d", c.limit, got, c.want)
		}
	}
}
