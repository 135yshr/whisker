package verify

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/135yshr/whisker/internal/short"
)

// A lemma the solver ran out of steps on is not put to it again, but each
// function that rests on it is told so: with more steps it may be proved.
func TestEachFunctionIsToldOfALemmaOutOfSteps(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not on the PATH")
	}
	script := "(declare-const x Int)\n(declare-const y Int)\n(declare-const z Int)\n" +
		"(assert (and (> x 1) (> y 1) (> z 1) (= (+ (* x x x) (* y y y)) (* z z z))))\n(check-sat)\n"
	for i := range 2 {
		var ranOut atomic.Bool
		v := &Verification{jsonSide: []jsonSideProof{{key: "k", script: script}}}
		failed, err := v.jsonFailed(z3, Limit{Steps: 5000, short: &ranOut})
		if err != nil || !failed["k"] || !ranOut.Load() {
			t.Errorf("function %d: failed %v, out of steps %v, %v", i, failed, ranOut.Load(), err)
		}
	}
}

// An input whose bytes are not those of its strings is no counterexample, so
// that the scripts ran out of their steps before it was found is told too.
func TestAnInputThatDoesNotAgreeHidesNoStepsRunOut(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the solver is a shell script")
	}
	// It runs out on each script but those of the short strings, whose
	// answers hold no bytes.
	z3 := filepath.Join(t.TempDir(), "z3")
	const fake = "#!/bin/sh\ncase \"$(cat)\" in\n*'(define-fun byte_at'*) printf 'sat\\n((s \"a\"))\\n((x y))\\n(:rlimit 10)\\n' ;;\n" +
		"*) printf 'unknown\\n(error \"no model\")\\n(:rlimit 999999999)\\n' ;;\nesac\n"
	if err := os.WriteFile(z3, []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	head := byteAtDecl + "\n(declare-const s String)\n(define-fun b () (List Int) (bytes_of s))\n"
	v := &Verification{Params: []Param{{Sym: "s", Sort: "String"}}, bytesArgs: []string{"s"}}
	var ranOut atomic.Bool
	verdict, _, agree, err := v.byteVerdict(z3, Obligation{head: head, goal: "true", Script: finish(head, "true")}, Limit{Steps: 5000, short: &ranOut})
	if verdict != "sat" || agree || err != nil || !ranOut.Load() {
		t.Errorf("%s, agrees %v, out of steps %v, %v", verdict, agree, ranOut.Load(), err)
	}
}

// One way of asking that is stopped by the clock does not hide that the other
// ran out of its steps: with more it may decide the question.
func TestAnInterruptedQuestionHidesNoStepsRunOut(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	if runtime.GOOS == "windows" {
		t.Skip("the solver is a shell script")
	}
	z3 := filepath.Join(t.TempDir(), "z3")
	const fake = "#!/bin/sh\ncase \"$(cat)\" in\n*'; lemma'*) exec sleep 60 ;;\n*) printf 'unknown\\n(:rlimit 999999999)\\n' ;;\nesac\n"
	if err := os.WriteFile(z3, []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	var ranOut atomic.Bool
	_, _, err := askLemmas(t.Context(), z3, "(assert true)"+lemmaMark+"\n(check-sat)\n", Limit{Steps: 5000, Time: 5 * time.Second, short: &ranOut})
	if interrupted(err) == nil || !ranOut.Load() {
		t.Errorf("out of steps %v, %v", ranOut.Load(), err)
	}
}
