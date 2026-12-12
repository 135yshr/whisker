package verify

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeSolver writes a shell script that stands for z3 and answers what the
// body says.
func fakeSolver(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the solver that stands in is a shell script")
	}
	bin := filepath.Join(t.TempDir(), "z3")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat > /dev/null\n"+body+"\n"), 0o755); err != nil {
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
	z3 := fakeSolver(t, "echo '(error \"line 1 column 1: boom\")'\nexit 1")
	rep, err := Run(byteScript(), z3, time.Second)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("got %+v, %v", rep, err)
	}
}

// The scripts of an obligation that reads bytes, and the input put again,
// share the obligation's time: putting the input again starts no new clock.
func TestAnObligationThatReadsBytesKeepsToItsTime(t *testing.T) {
	// It answers sat with a model after 1.4s, or, given less time than
	// that, gives up when it is over.
	z3 := fakeSolver(t, "ms=${1#-t:}\nif [ \"$ms\" -lt 1400 ]; then sleep $(awk \"BEGIN{print $ms/1000}\"); echo timeout; exit 0; fi\nsleep 1.4\necho sat\necho '((n #x0000000000000001))'")
	v := byteScript()
	v.Params = []Param{{Name: "n", Sym: "n", Sort: "(_ BitVec 64)", Bits: 64}}
	start := time.Now()
	rep, err := Run(v, z3, 2*time.Second)
	if took := time.Since(start); err != nil || took > 2500*time.Millisecond {
		t.Fatalf("took %s for a time of 2s: %+v, %v", took, rep, err)
	}
}
