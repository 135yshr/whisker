package verify

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeSolver writes a shell script that stands for z3 and answers what the
// body says; the body finds the script it is given in $script.
func fakeSolver(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the solver that stands in is a shell script")
	}
	bin := filepath.Join(t.TempDir(), "z3")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nscript=$(cat)\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// byteScript is an obligation whose script reads bytes of strings.
func byteScript() *Verification {
	const head = "(declare-fun byte_at (String (_ BitVec 64)) (_ BitVec 8))\n"
	return &Verification{Func: "f", Obligations: []Obligation{{Kind: "ensures", Description: "ensures true", Script: head + "(assert true)\n(check-sat)\n", head: head, goal: "true"}}}
}

// A solver that cannot read a script that reads bytes is an error, as it is
// for any other script, not an unknown answer.
func TestASolverErrorOnAScriptThatReadsBytesIsAnError(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	z3 := fakeSolver(t, "echo '(error \"line 1 column 1: boom\")'\nexit 1")
	rep, err := Run(byteScript(), z3, time.Second)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("got %+v, %v", rep, err)
	}
}

// slowSolver stands for z3 that answers sat with a model after 1.9s, and
// after grounded ms when the input is put again (n fixed), or, given less
// time than that, gives up when it is over.
func slowSolver(t *testing.T, grounded int) string {
	t.Helper()
	return fakeSolver(t, fmt.Sprintf(`ms=${1#-t:}
case "$script" in
*"(assert (= n "*) need=%d ;;
*) need=1900 ;;
esac
if [ "$ms" -lt "$need" ]; then sleep $(awk "BEGIN{print $ms/1000}"); echo timeout; exit 0; fi
sleep $(awk "BEGIN{print $need/1000}")
echo sat
echo '((n #x0000000000000001))'`, grounded))
}

func intParam() *Verification {
	v := byteScript()
	v.Params = []Param{{Name: "n", Sym: "n", Sort: "(_ BitVec 64)", Bits: 64}}
	return v
}

// The input put again has what is left of the obligation's time and half of
// it more, not a clock of its own: the whole keeps to one and a half times
// the time.
func TestAnObligationThatReadsBytesKeepsToItsTime(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY), and it asserts on time.
	z3 := slowSolver(t, 1900)
	start := time.Now()
	rep, err := Run(intParam(), z3, 2*time.Second)
	if took := time.Since(start); err != nil || took > 3500*time.Millisecond {
		t.Fatalf("took %s for a time of 2s: %+v, %v", took, rep, err)
	}
}

// A solver that does not stop at its time when the input is put again is
// stopped at the end of the obligation's, one and a half times its time, and
// not later.
func TestAnInputPutAgainIsStoppedAtTheObligationsEnd(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY), and it asserts on time.
	z3 := fakeSolver(t, `case "$script" in
*"(assert (= n "*) exec sleep 10 ;;
esac
echo sat
echo '((n #x0000000000000001))'`)
	start := time.Now()
	rep, err := Run(intParam(), z3, 2*time.Second)
	if took := time.Since(start); err != nil || took > 3500*time.Millisecond {
		t.Fatalf("took %s for a time of 2s: %+v, %v", took, rep, err)
	}
}

// One script that cannot be broken proves the obligation at once, while the
// model of the other one is still being put again.
func TestAnUnsatScriptStopsTheInputPutAgain(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY), and it asserts on time.
	z3 := fakeSolver(t, `ms=${1#-t:}
case "$script" in
*"(assert (= n "*) sleep $(awk "BEGIN{print $ms/1000}"); echo timeout; exit 0 ;;
*"(str.at "*) sleep 0.3; echo unsat; exit 0 ;;
esac
echo sat
echo '((n #x0000000000000001))'`)
	v := intParam()
	o := &v.Obligations[0]
	o.Script = o.head + "(assert (= (str.at \"a\" 0) \"a\"))\n(assert true)\n(check-sat)\n"
	start := time.Now()
	rep, err := Run(v, z3, 2*time.Second)
	if took := time.Since(start); err != nil || rep.Status != Proved || took > 1500*time.Millisecond {
		t.Fatalf("took %s for a time of 2s: %+v, %v", took, rep, err)
	}
}

// A model the solver finds near the end of the obligation's time is still
// put again, and is the counterexample.
func TestAModelFoundLateIsStillChecked(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY), and it asserts on time.
	z3 := slowSolver(t, 300)
	rep, err := Run(intParam(), z3, 2*time.Second)
	if err != nil || rep.Status != Counterexample {
		t.Fatalf("got %+v, %v", rep, err)
	}
}
