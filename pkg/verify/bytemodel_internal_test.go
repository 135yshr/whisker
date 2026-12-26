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
	rep, err := Run(byteScript(), z3, Limit{})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("got %+v, %v", rep, err)
	}
}

func intParam() *Verification {
	v := byteScript()
	v.Params = []Param{{Name: "n", Sym: "n", Sort: "(_ BitVec 64)", Bits: 64}}
	return v
}

// One script that cannot be broken proves the obligation at once, while the
// model of the other one is still being put again.
func TestAnUnsatScriptStopsTheInputPutAgain(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY), and it asserts on time.
	z3 := fakeSolver(t, `case "$script" in
*"(assert (= n "*) exec sleep 5 ;;
*"(str.at "*) sleep 0.3; echo unsat; exit 0 ;;
esac
echo sat
echo '((n #x0000000000000001))'`)
	v := intParam()
	o := &v.Obligations[0]
	o.Script = o.head + "(assert (= (str.at \"a\" 0) \"a\"))\n(assert true)\n(check-sat)\n"
	start := time.Now()
	rep, err := Run(v, z3, Limit{})
	if took := time.Since(start); err != nil || rep.Status != Proved || took > 1500*time.Millisecond {
		t.Fatalf("took %s: %+v, %v", took, rep, err)
	}
}

// Where both scripts give an input that breaks the obligation, the same one is
// the counterexample whichever comes first.
func TestTheInputOfAScriptThatReadsBytesIsTheSameEachTime(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	for _, late := range []string{"whole", "loose"} {
		z3 := fakeSolver(t, fmt.Sprintf(`case "$script" in
*"(assert (= n #x0000000000000001))"*) n=1 ;;
*"(assert (= n #x0000000000000002))"*) n=2 ;;
*"(str.at "*) n=2; [ %[1]s = whole ] && sleep 0.5 ;;
*) n=1; [ %[1]s = loose ] && sleep 0.5 ;;
esac
echo sat
echo "((n #x000000000000000$n))"`, late))
		v := intParam()
		o := &v.Obligations[0]
		o.Script = o.head + "(assert (= (str.at \"a\" 0) \"a\"))\n(assert true)\n(check-sat)\n"
		rep, err := Run(v, z3, Limit{})
		if err != nil || rep.Status != Counterexample || rep.Detail != "n = 1" {
			t.Errorf("%s last: got %+v, %v, want n = 1", late, rep, err)
		}
	}
}
