package verify

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/goreader"
)

func TestSolversAtOnceByMemory(t *testing.T) {
	t.Parallel()
	for total, want := range map[uint64]int{0: 0, 1 << 30: 1, 4 << 30: 1, 8 << 30: 3, 16 << 30: 6, 64 << 30: 24} {
		if got := solversAtOnce(total); got != want {
			t.Errorf("solversAtOnce(%d) = %d, want %d", total, got, want)
		}
	}
}

func TestTheGateBoundsAndLetsOneRunAlone(t *testing.T) {
	t.Parallel()
	g := newGate(2)
	var running, most, alone atomic.Int32
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			one := i%8 == 0
			leave, err := g.enter(context.Background(), one)
			if err != nil {
				t.Error(err)
				return
			}
			n := running.Add(1)
			for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
			}
			if one {
				alone.Add(1)
			}
			time.Sleep(time.Millisecond)
			if alone.Load() > 0 && running.Load() > 1 {
				t.Error("one ran beside one that runs alone")
			}
			if one {
				alone.Add(-1)
			}
			running.Add(-1)
			leave()
		})
	}
	wg.Wait()
	if most.Load() > 2 {
		t.Errorf("%d ran at once, want 2 at most", most.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	leave, _ := g.enter(ctx, true)
	cancel()
	if _, err := g.enter(ctx, false); err == nil {
		t.Error("entered beside one that runs alone, with the context done")
	}
	leave()
}

// countingSolver is a z3 that runs body, a shell script in which $run is the number
// of the run, 1 first. runs says how many there were.
func countingSolver(t *testing.T, body string) (path string, runs func() int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the solver stood in is a shell script")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "runs")
	path = filepath.Join(dir, "z3")
	script := "#!/bin/sh\ncat >/dev/null\necho run >> " + log + "\nrun=$(grep -c . " + log + ")\n" + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, func() int {
		data, _ := os.ReadFile(log)
		return strings.Count(string(data), "run")
	}
}

// A z3 the system ends is run again, and only what that run says counts: what
// the ended one wrote is never an answer.
func TestASolverEndedByASignalIsRunAgain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body, verdict string
		undecided           bool
	}{
		{"killed once", `if [ $run = 1 ]; then echo unsat; kill -9 $$; fi; echo sat`, "sat", false},
		{"killed both times", `echo unsat; kill -9 $$`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			z3, runs := countingSolver(t, tc.body)
			verdict, _, err := askOnce(context.Background(), z3, "(check-sat)\n", Limit{})
			if verdict != tc.verdict || (interrupted(err) != nil) != tc.undecided || !tc.undecided && err != nil {
				t.Errorf("verdict %q, error %v", verdict, err)
			}
			if runs() != 2 {
				t.Errorf("%d runs, want 2", runs())
			}
		})
	}
}

// A z3 refused memory is run again when others ran beside it, and not when it
// had what there was to itself.
func TestASolverRefusedMemoryBesideAnother(t *testing.T) {
	const refused = `echo '(error "out of memory")'; exit 101`
	old := solvers
	t.Cleanup(func() { solvers = old })
	solvers = newGate(2)

	z3, runs := countingSolver(t, refused)
	if _, _, err := askOnce(context.Background(), z3, "(check-sat)\n", Limit{}); !isCrash(err) || runs() != 1 {
		t.Errorf("alone: error %v after %d runs, want a crash after 1", err, runs())
	}

	leave, err := solvers.enter(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	z3, runs = countingSolver(t, `if [ $run = 1 ]; then `+refused+`; fi; echo unsat`)
	done := make(chan string)
	go func() {
		verdict, _, _ := askOnce(context.Background(), z3, "(check-sat)\n", Limit{})
		done <- verdict
	}()
	// The second run waits for the one beside it to end.
	for runs() < 1 {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if runs() != 1 {
		t.Errorf("run again beside another: %d runs", runs())
	}
	leave()
	if verdict := <-done; verdict != "unsat" || runs() != 2 {
		t.Errorf("verdict %q after %d runs, want unsat after 2", verdict, runs())
	}
}

// The time of a question is that of its z3, not of the wait for its turn.
func TestWaitingForATurnDoesNotCountAsTime(t *testing.T) {
	old := solvers
	t.Cleanup(func() { solvers = old })
	solvers = newGate(1)
	z3, _ := countingSolver(t, `sleep 0.4; echo unsat`)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			verdict, _, err := askOnce(context.Background(), z3, "(check-sat)\n", Limit{Time: 1200 * time.Millisecond})
			if verdict != "unsat" || err != nil {
				t.Errorf("verdict %q, error %v", verdict, err)
			}
		})
	}
	wg.Wait()
}

// A comparison of a model with Go asks z3 through the gate as every question
// does: none runs beside one that runs alone.
func TestEvaluatingAModelWaitsForItsTurn(t *testing.T) {
	old := solvers
	t.Cleanup(func() { solvers = old })
	solvers = newGate(1)
	z3, runs := countingSolver(t, `echo unknown`)
	m := &goModelOf{f: &goreader.Func{Qualified: "lib.F"}}
	q := evalQuestion{script: "(check-sat)\n"}
	leave, err := solvers.enter(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{}, 2)
	go func() { _, _ = m.evalOne(z3, q); done <- struct{}{} }()
	go func() { m.evalTogether(z3, []evalQuestion{q, q}); done <- struct{}{} }()
	time.Sleep(200 * time.Millisecond)
	if n := runs(); n != 0 {
		t.Errorf("%d z3 ran while the one turn was taken", n)
	}
	leave()
	<-done
	<-done
	if n := runs(); n != 2 {
		t.Errorf("%d runs, want 2", n)
	}
}

// waitUntil waits for done to be true, and fails the test where it is not.
func waitUntil(t *testing.T, what string, done func() bool) bool {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !done(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Errorf("waited in vain for %s", what)
			return false
		}
	}
	return true
}

// standIn writes script as a z3, and answers it.
func standIn(t *testing.T, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the solver stood in is a shell script")
	}
	z3 := filepath.Join(t.TempDir(), "z3")
	if err := os.WriteFile(z3, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return z3
}

// The wait for an image made is not timed once it is made: it waits for its
// turn, and has its own time then.
func TestAnImageWaitingForItsTurnIsNotGivenUp(t *testing.T) {
	old, prepared := solvers, prepareImage
	t.Cleanup(func() { solvers, prepareImage = old, prepared })
	solvers = newGate(1)
	release := make(chan struct{})
	prepareImage = func(string) string {
		<-release
		return "(check-sat) ; image\n"
	}
	dir := t.TempDir()
	started, answer := filepath.Join(dir, "started"), filepath.Join(dir, "answer")
	// The script holds its turn until it is told to answer.
	z3 := standIn(t, "if grep -q image; then echo unsat; exit; fi\n: > "+started+
		"\nwhile [ ! -f "+answer+" ]; do sleep 0.01; done\necho unknown")
	// Another waits for the turn behind the script, ahead of the image, and
	// keeps it longer than the time of a question.
	held := make(chan struct{})
	go func() {
		defer close(held)
		var once sync.Once
		defer once.Do(func() { close(release) })
		if !waitUntil(t, "the script to start", func() bool { _, err := os.Stat(started); return err == nil }) {
			return
		}
		turn := make(chan func() bool)
		go func() {
			leave, err := solvers.enter(context.Background(), true)
			if err != nil {
				t.Error(err)
			}
			turn <- leave
		}()
		waitUntil(t, "the other to wait", func() bool {
			solvers.mu.Lock()
			defer solvers.mu.Unlock()
			return solvers.waiting == 1
		})
		once.Do(func() { close(release) })
		if err := os.WriteFile(answer, nil, 0o644); err != nil {
			t.Error(err)
		}
		leave := <-turn
		time.Sleep(1500 * time.Millisecond)
		leave()
	}()
	// The time model is what has a script asked as its image too.
	timed := "(declare-datatypes ((GoTime 0)) (((t))))\n(check-sat)\n"
	verdict, _, err := askScript(context.Background(), z3, timed, Limit{Time: time.Second})
	<-held
	if verdict != "unsat" || err != nil {
		t.Errorf("verdict %q, error %v, want unsat", verdict, err)
	}
}

// A question given up is not kept until its image is made.
func TestAQuestionGivenUpDoesNotWaitForItsImage(t *testing.T) {
	old, prepared, keeping := solvers, prepareImage, answerKept
	t.Cleanup(func() { solvers, prepareImage, answerKept = old, prepared, keeping })
	kept := make(chan struct{})
	answerKept = func() { close(kept) }
	solvers = newGate(2)
	release := make(chan struct{})
	defer close(release)
	prepareImage = func(string) string {
		<-release
		return ""
	}
	z3 := standIn(t, "echo unknown")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan error, 1)
	go func() {
		_, _, err := askScript(ctx, z3, "(declare-datatypes ((GoTime 0)) (((t))))\n(check-sat)\n", Limit{Time: time.Hour})
		ended <- err
	}()
	select {
	case <-kept:
	case <-time.After(30 * time.Second):
		t.Fatal("the answer of the script was not kept")
	}
	cancel()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error %v, want %v", err, context.Canceled)
		}
	case <-time.After(30 * time.Second):
		t.Error("the question is still waiting for its image")
	}
}

// An image made as the time for making it runs out is made: it waits for its
// turn and is asked, whichever of the two is seen first.
func TestAnImageMadeAsItsTimeRunsOutIsAsked(t *testing.T) {
	old, prepared, keeping := solvers, prepareImage, answerKept
	t.Cleanup(func() { solvers, prepareImage, answerKept = old, prepared, keeping })
	z3 := standIn(t, "if grep -q image; then echo unsat; else echo unknown; fi")
	const limit = 500 * time.Millisecond
	// Both are ready where the loop looks next, and it takes either: often
	// enough, it takes each.
	for range 12 {
		solvers = newGate(1)
		release := make(chan struct{})
		made := make(chan struct{})
		prepareImage = func(string) string {
			<-release
			close(made)
			return "(check-sat) ; image\n"
		}
		answerKept = func() {
			// The image waits behind this turn.
			leave, err := solvers.enter(context.Background(), true)
			if err != nil {
				t.Error(err)
				return
			}
			close(release)
			<-made
			time.Sleep(limit + 50*time.Millisecond)
			time.AfterFunc(50*time.Millisecond, func() { leave() })
		}
		verdict, _, err := askScript(context.Background(), z3, "(declare-datatypes ((GoTime 0)) (((t))))\n(check-sat)\n", Limit{Time: limit})
		if verdict != "unsat" || err != nil {
			t.Fatalf("verdict %q, error %v, want unsat", verdict, err)
		}
	}
}
