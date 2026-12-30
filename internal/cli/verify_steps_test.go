package cli

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/verify"
)

// slowOnLarge is skipped by verify, and makes far more steps than a run has on
// a large n, as one that counts Fibonacci numbers does.
const slowOnLarge = "fn fib(n Int) Int\n  ensures result >= 0\n{\n  t := toString([n])\n" +
	"  if n < 2 { if n < 0 { 0 } else { n } } else { fib(n - 1) + fib(n - 2) }\n}\n"

// With no -seed two runs try the same inputs, from seed 1, and an input the
// function does not end on in its steps is left out the same way each time.
func TestVerifyTriesTheSameInputsEachTime(t *testing.T) {
	t.Parallel()
	needTrial(t)
	setenv(t, "WHISKER_PROP_SEED", "")
	first, code := verifyFile(t, dialect.Whisker, slowOnLarge)
	if code != 0 || !strings.Contains(first, "seed 1;") || !strings.Contains(first, "more did not end within the steps a run has") {
		t.Errorf("code %d:\n%s", code, first)
	}
	if again, _ := verifyFile(t, dialect.Whisker, slowOnLarge); again != first {
		t.Errorf("the second run differs:\n%s\nfrom\n%s", again, first)
	}
}

// A run stopped by the clock says nothing of the function: it is undecided,
// whatever it was before. Another error of a run leaves it as it is.
func TestAnInterruptedRunLeavesTheFunctionUndecided(t *testing.T) {
	t.Parallel()
	o := outcome{skipped: "it calls toString", rep: verify.Report{Func: "f"}}
	if o.interruptedBy(errors.New("does not build")) || o.skipped == "" {
		t.Errorf("after another error: %+v", o)
	}
	if !o.interruptedBy(fmt.Errorf("f: %w", verify.RunOutOfTime("the run", 5*time.Minute))) {
		t.Fatal("not seen as interrupted")
	}
	want := "the run was still running after 5m0s, so nothing was decided: run it again, on a machine less busy"
	if o.skipped != "" || o.rep.Func != "f" || o.rep.Status != verify.Undecided || o.rep.Detail != want {
		t.Errorf("got %+v", o)
	}
}

// A run that the machine had no more memory for says nothing of the function
// either, though Go ends it with a status of its own. One the program ended does.
func TestARunOutOfMemoryIsAnInterruption(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	for said, interrupted := range map[string]bool{
		"fatal error: runtime: out of memory":                      true,
		"runtime: x\nfatal error: runtime: cannot allocate memory": true,
		"fatal error: failed to reserve page summary memory":       true,
		"fatal error: newosproc":                                   true,
		"fatal error: stack overflow":                              false,
		"error: out of memory":                                     false,
	} {
		err := exec.Command("go", "tool", "no-such-tool").Run()
		if got := verify.RunInterrupted("the run", err, []byte(said)); (got != nil) != interrupted {
			t.Errorf("%q: got %v", said, got)
		}
	}
}

// Nor does one a signal from outside ended, as the system sends one when it is
// short of memory. One of a crash is the program's own.
func TestARunASignalEndedIsAnInterruption(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the program that is ended is a shell script")
	}
	for signal, interrupted := range map[string]bool{"KILL": true, "TERM": true, "SEGV": false} {
		err := exec.Command("sh", "-c", "kill -"+signal+" $$").Run()
		if got := verify.RunInterrupted("the run", err, nil); (got != nil) != interrupted {
			t.Errorf("%s: %v: got %v", signal, err, got)
		}
	}
}

// An input that makes all its steps leaves the ones after it to be tried: the
// clause of a type, which calls a function, has steps of its own.
func TestVerifyTriesTheInputsAfterASlowOne(t *testing.T) {
	t.Parallel()
	needTrial(t)
	out, code := verifyFile(t, dialect.Whisker, "type R struct { lo Int, hi Int }\n  requires ok(lo, hi)\n\n"+
		"fn ok(lo Int, hi Int) Bool { lo <= hi }\n\n"+
		"fn walk(n Int) Int {\n  if n <= 0 { 0 } else { walk(n - 1) }\n}\n\n"+
		"fn f(r R) String\n  ensures result != \"7\"\n{\n  w := if r.hi % 5 == 0 { walk(2000000) } else { 0 }\n"+
		"  toString(if r.hi % 10 == 3 { 7 } else { w })\n}\n")
	if code != 1 || !strings.Contains(out, "counterexample: f (") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A turn that copies all it has made so far takes longer each time, and counts
// more: the trial ends by its steps, long before the time a run has.
func TestATrialCountsWhatEachTurnCopies(t *testing.T) {
	t.Parallel()
	needTrial(t)
	for name, src := range map[string]string{
		"a string": "fn grow(n Int, acc String) String {\n  if n <= 0 { acc } else { grow(n - 1, acc + \"-\") }\n}\n\n" +
			"fn size(n Int) Int\n  ensures result >= 0\n{\n  len(grow(n, \"\"))\n}\n",
		"a list": "fn grow(n Int, acc List[Int]) List[Int] {\n  if n <= 0 { acc } else { grow(n - 1, append(acc, n)) }\n}\n\n" +
			"fn size(n Int) Int\n  ensures result >= 0\n{\n  len(grow(n, []))\n}\n",
		"a string that is searched": "fn twice(n Int, acc String) String {\n  if n <= 0 { acc } else { twice(n - 1, acc + acc) }\n}\n\n" +
			"fn scan(n Int, s String, hits Int) Int {\n  if n <= 0 { hits } else { scan(n - 1, s, if contains(s, \"b\") { hits + 1 } else { hits }) }\n}\n\n" +
			"fn size(n Int) Int\n  ensures result >= 0\n{\n  scan(n, twice(20, \"a\"), 0)\n}\n",
	} {
		start := time.Now()
		out, _ := verifyFile(t, dialect.Whisker, src)
		if !strings.Contains(out, "did not break it") || !strings.Contains(out, "more did not end within the steps a run has") {
			t.Errorf("%s:\n%s", name, out)
		}
		if took := time.Since(start); took > 2*time.Minute {
			t.Errorf("%s took %v", name, took)
		}
	}
}

// Counting what Go copies leaves it the Go it was: it builds where it declares
// a name twice, and it reads no place an assignment made another.
func TestGoWhoseCopiesAreCountedIsTheSameGo(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\nimport go \"example.com/app/own\"\n\n"+
		"fn hop(n Int) Int\n  requires n > 0 && n < 100\n  ensures result == n + 5\n{\n  lib.hop(n)\n}\n\n"+
		"fn more(n Int) Int\n  requires n > 0 && n < 100\n  ensures result == n + 1\n{\n  own.more(n)\n}\n\n"+
		"print(hop(5))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", `package lib

type S struct{ xs []int64 }

func Hop(n int64) int64 {
	xs := make([]int64, 2)
	xs[xs[0]] = n + 5
	return xs[0]
}

func (s S) Merge(more []int64) []int64 {
	if len(more) > 0 {
		s := append([]int64{}, s.xs...)
		return append(s, more...)
	}
	return nil
}
`)
	writeGuardFile(t, filepath.Dir(path), "own/own.go", `package own

func helper[string ~int64](x string) string { return x + 1 }

func More(n int64) int64 {
	return n + 1
}
`)
	out, errs, code := verifyIn(t, path)
	if code != 0 || !strings.Contains(out, "proved: hop\n") || !strings.Contains(out, "proved: more\n") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A trial whose run fills the stack says nothing of the contract: a recursion
// that goes too deep is a defect of a program, not an input that breaks what
// the function promises.
func TestATrialThatFillsTheStackIsNotTried(t *testing.T) {
	t.Parallel()
	needTrial(t)
	// Bindings enough that a call takes so much stack that the stack is full
	// before the steps of an input are made.
	out, code := verifyFile(t, dialect.Whisker, "fn walk(n Int) Int\n  ensures result >= 0\n{\n"+
		"  if n <= 0 { len(toString([n])) - 1 } else {\n    a1 := toString([n])\n    a2 := toString([n])\n    a3 := toString([n])\n    a4 := toString([n])\n    a5 := toString([n])\n    a6 := toString([n])\n    a7 := toString([n])\n    a8 := toString([n])\n    a9 := toString([n])\n    a10 := toString([n])\n    a11 := toString([n])\n    a12 := toString([n])\n    a13 := toString([n])\n    a14 := toString([n])\n    a15 := toString([n])\n    a16 := toString([n])\n"+
		"    walk(n - 1) + len(a1 + a2 + a3 + a4 + a5 + a6 + a7 + a8 + a9 + a10 + a11 + a12 + a13 + a14 + a15 + a16) * 0\n  }\n}\n")
	if code != 0 || !strings.Contains(out, "not tried") || strings.Contains(out, "counterexample") {
		t.Errorf("code %d\n%s", code, out)
	}
}

// Nor does a run of a property that fills the stack confirm a counterexample of
// it.
func TestAPropertyRunThatFillsTheStackConfirmsNothing(t *testing.T) {
	t.Parallel()
	needTrial(t)
	out, code := verifyFile(t, dialect.Whisker, "fn depth(n Int) Int {\n  if n <= 0 { 0 } else { 1 + depth(n - 1) }\n}\n\n"+
		"fn propDepth(n Int) {\n  if n > 100000000 { assert(depth(n) >= 0) }\n}\n")
	if code != 1 || !strings.Contains(out, "unknown: property propDepth") || strings.Contains(out, "counterexample: ") {
		t.Errorf("code %d\n%s", code, out)
	}
}
