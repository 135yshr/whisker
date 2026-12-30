package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// skippedBreaks is skipped by verify (it calls toString), and its contract
// breaks on every negative n.
const skippedBreaks = "fn f(n Int) Int\n  ensures result >= 0\n{\n  t := toString([n])\n  n\n}\n"

// skippedHolds is skipped by verify too, and its contract holds.
const skippedHolds = "fn f(n Int) Int\n  ensures result == n\n{\n  t := toString([n])\n  n\n}\n"

func needTrial(t *testing.T) {
	t.Helper()
	short.Skip(t)
	needZ3(t)
}

// A function verify skips is tried on generated inputs, and one that breaks
// is a counterexample found by a run: the status is 1 without -strict too.
func TestVerifyTriesASkippedFunctionAndReportsWhatBreaksIt(t *testing.T) {
	t.Parallel()
	needTrial(t)
	out, code := verifyFile(t, dialect.Whisker, skippedBreaks, "-seed", "7")
	for _, want := range []string{
		"counterexample: f (n = -1)\n",
		"  breaks: ensures result >= 0\n",
		"  found by a run on generated inputs, seed 7\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 || strings.Contains(out, "skipped: f") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// One no input breaks stays skipped, and says what was tried: a trial is not
// a proof, so -strict still refuses it.
func TestVerifyTriesASkippedFunctionThatHolds(t *testing.T) {
	t.Parallel()
	needTrial(t)
	setenv(t, "WHISKER_PROP_COUNT", "40")
	out, code := verifyFile(t, dialect.Whisker, skippedHolds, "-seed", "7")
	if code != 0 || !strings.Contains(out, "skipped: f (") ||
		!strings.Contains(out, "  tried: 40 generated inputs did not break it, seed 7\n") {
		t.Errorf("code %d:\n%s", code, out)
	}
	out, code = verifyFile(t, dialect.Whisker, skippedHolds, "-seed", "7", "-strict")
	if code != 1 || !strings.Contains(out, "  tried: ") || !strings.Contains(out, "-strict refuses") {
		t.Errorf("-strict: code %d:\n%s", code, out)
	}
}

// A function that is unknown, here because z3 is given too few steps to
// answer, is tried too.
func TestVerifyTriesAnUnknownFunction(t *testing.T) {
	t.Parallel()
	needTrial(t)
	src := "fn sq(x Int) Int\n  requires x >= 0 && x < 1000\n  ensures result > x\n{\n  x * x\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "7", "-steps", "1")
	for _, want := range []string{
		"counterexample: sq (x = 0)\n",
		"  breaks: ensures result > x\n",
		"  found by a run on generated inputs, seed 7\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 || strings.Contains(out, "unknown: sq") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A run takes what a callee promises on trust, as the proof does: an input on
// which the callee breaks its ensures is the callee's to answer for, and is
// dropped. The caller keeps its status, and says what was tried.
func TestVerifyLeavesWhatACalleeBreaksToTheCallee(t *testing.T) {
	t.Parallel()
	needTrial(t)
	src := skippedBreaks + "\nfn g(n Int) Int\n  ensures result >= 0\n{\n  f(n)\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "7")
	for _, want := range []string{
		"counterexample: f (n = -1)\n",
		"unknown: g (it relies on the contract of f, which is not proved)\n  tried: 100 generated inputs did not break it, seed 7\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 || strings.Contains(out, "counterexample: g") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// The requires of a callee is the caller's to satisfy, not a promise taken on
// trust: a run on the solver's input that breaks one is a counterexample.
func TestVerifyCountsACalleesRequiresTheCallerBreaks(t *testing.T) {
	t.Parallel()
	needTrial(t)
	src := "fn f(n Int) Int\n  ensures result >= n\n{\n  t := toString([n])\n  n\n}\n\n" +
		"fn h(x Int, n Int) Int\n  requires x > n\n  ensures result == x\n{\n  x\n}\n\n" +
		"fn g(n Int) Int\n  requires n == 5\n{\n  h(f(n), n)\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "7", "-strict")
	if code != 1 || !strings.Contains(withoutAt(out), "counterexample: g (n = 5)\n  breaks: contract violated: h requires x > n\n  confirmed by a run: ") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A run that stops on a defect names the defect, whatever the solver named:
// here the requires of h, which the run never reaches.
func TestVerifyNamesTheDefectOverTheSolversObligation(t *testing.T) {
	t.Parallel()
	needTrial(t)
	src := "fn f(n Int) Int\n  ensures result >= 0\n{\n  t := toString([n])\n  100 / n\n}\n\n" +
		"fn h(x Int) Int\n  requires x > 0\n  ensures result == x\n{\n  x\n}\n\n" +
		"fn g(n Int) Int\n  requires n == 0\n{\n  h(f(n))\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "7", "-strict")
	if code != 1 || !strings.Contains(withoutAt(out), "counterexample: g (n = 0)\n  breaks: error: Division by zero\n") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// What breaks is the clause the run broke, which is not always the one the
// solver named.
func TestVerifyNamesTheClauseTheRunBroke(t *testing.T) {
	t.Parallel()
	needTrial(t)
	src := "fn h(n Int) Int\n  ensures true\n{\n  t := toString([n])\n  n\n}\n\n" +
		"fn f(n Int) Int\n  requires n == 1\n  ensures result > 0\n  ensures result == 0\n{\n  h(n)\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "7")
	if code != 1 || !strings.Contains(withoutAt(out), "counterexample: f (n = 1)\n  breaks: ensures result == 0\n") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A run on the solver's input that stops on a defect, not on the clause the
// solver named, is a counterexample all the same, and says what stopped it.
func TestVerifyNamesWhatStoppedARunOnTheSolversCandidate(t *testing.T) {
	t.Parallel()
	needTrial(t)
	src := "fn f(n Int) Int\n  ensures result >= n\n{\n  t := toString([n])\n  100 / n\n}\n\n" +
		"fn g(n Int) Int\n  requires n == 0\n  ensures result > n\n{\n  f(n)\n}\n"
	out, _ := verifyFile(t, dialect.Whisker, src, "-seed", "7", "-no-try")
	if !strings.Contains(out, "unknown: g (the solver found n = 0") {
		t.Errorf("-no-try ran the candidate:\n%s", out)
	}
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "7")
	if code != 1 || !strings.Contains(withoutAt(out), "counterexample: g (n = 0)\n  breaks: error: Division by zero\n  confirmed by a run: ") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// When the solver found an input it could not confirm, a run of the function
// on that input decides it first.
func TestVerifyRunsTheSolversCandidateOfAnUnknownFunction(t *testing.T) {
	t.Parallel()
	needTrial(t)
	src := skippedHolds + "\nfn g(n Int) Int\n  ensures result > n\n{\n  f(n)\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "7")
	for _, want := range []string{
		"counterexample: g (n = ",
		"  breaks: ensures result > n\n",
		"  confirmed by a run: ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 || strings.Contains(out, "found by a run on generated inputs") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// When nearly every input breaks the requires, the contract was not tried,
// and the line says so, naming the clause; the status is what it was. The
// requires is no shape the trial reads, and verify does not translate it, so
// no input is made to satisfy it.
func TestVerifySaysWhenTheRequiresLeftNothingToTry(t *testing.T) {
	t.Parallel()
	needTrial(t)
	src := "fn f(n Int) Int\n  requires len(toString([n])) == 14\n  ensures result == n\n{\n  t := toString([n])\n  n\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "7")
	if code != 0 || !strings.Contains(out, "skipped: f (") ||
		!strings.Contains(out, "  not tried: too few valid inputs: only 0 of 1000 generated satisfied requires") ||
		!strings.Contains(out, "most were refused by requires len(toString([n])) == 14") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A requires whose shape the trial reads narrows the inputs of verify's
// trial too: a function verify skips is still tried in full.
func TestVerifyTriesAFunctionWhoseRequiresIsStrict(t *testing.T) {
	t.Parallel()
	needTrial(t)
	src := "fn f(n Int) Int\n  requires n == 123456789\n  ensures result == n\n{\n  t := toString([n])\n  n\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "7")
	if code != 0 || !strings.Contains(out, "skipped: f (") ||
		!strings.Contains(out, "  tried: 100 inputs did not break it, 1 of them from z3, seed 7") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// verify's trial runs first the inputs z3 finds to satisfy the requires, and
// says how many of the inputs tried it found.
func TestVerifyTriesTheInputsTheSolverFound(t *testing.T) {
	t.Parallel()
	needTrial(t)
	setenv(t, "WHISKER_PROP_COUNT", "10")
	src := "fn f(n Int) Int\n  requires n % 1000 == 7\n  ensures result == n\n{\n  t := toString([n])\n  n\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "7")
	if code != 0 || !strings.Contains(out, "  tried: 10 inputs did not break it, 10 of them from z3, seed 7") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A function whose parameters cannot be generated is not tried, and the line
// says why.
func TestVerifySaysWhyAFunctionIsNotTried(t *testing.T) {
	t.Parallel()
	needTrial(t)
	src := "type Box struct {\n  n Int\n  f fn(Int) Int\n}\n\nfn f(b Box) Int\n  ensures result == b.n\n{\n  t := toString([b.n])\n  b.n\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src)
	if code != 0 || !strings.Contains(out, "  not tried: parameter b has a type (Box, which holds fn(Int) Int) that cannot be generated") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A function that takes a record is tried on generated records, and one that
// breaks its contract on one is a counterexample written as Whisker writes the
// record.
func TestVerifyTriesAFunctionOfARecord(t *testing.T) {
	t.Parallel()
	needTrial(t)
	src := "type Box struct {\n  n Int\n}\n\nfn f(b Box) Int\n  ensures result == b.n\n{\n  t := toString([b.n])\n  b.n\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "7")
	if code != 0 || !strings.Contains(out, "  tried: 100 generated inputs did not break it, seed 7") {
		t.Errorf("code %d:\n%s", code, out)
	}
	bad := "type Box struct {\n  n Int\n}\n\nfn g(b Box) Int\n  ensures result < 10\n{\n  t := toString([b.n])\n  b.n\n}\n"
	out, code = verifyFile(t, dialect.Whisker, bad, "-seed", "7")
	if code != 1 || !strings.Contains(out, "counterexample: g (b = Box(10))") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// -no-try leaves the trial out: nothing is built, and the status is the
// proof's alone.
func TestVerifyNoTryLeavesTheTrialOut(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, skippedBreaks, "-no-try")
	if code != 0 || !strings.Contains(out, "skipped: f (") || strings.Contains(out, "tried") || strings.Contains(out, "counterexample") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// check is the gate: a counterexample found by a run refuses the change, and
// -no-try is handed on to verify.
func TestCheckRefusesWhatATrialBreaks(t *testing.T) {
	t.Parallel()
	needTrial(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "f.wsk")
	if err := os.WriteFile(path, []byte(skippedBreaks), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := runCheck(envOf(t), []string{path}, &out, &errOut)
	if code != 1 || !strings.Contains(out.String(), "found by a run on generated inputs") || !strings.Contains(errOut.String(), "check refused") {
		t.Errorf("code %d:\n%s%s", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	code = runCheck(envOf(t), []string{"-no-try", path}, &out, &errOut)
	if code != 1 || strings.Contains(out.String(), "tried") || !strings.Contains(out.String(), "skipped: f (") {
		t.Errorf("-no-try: code %d:\n%s%s", code, out.String(), errOut.String())
	}
}

// A counterexample that rests on what a call of the function itself promises is
// not one: near keeps its contract on every input. One that breaks it deeper in
// is confirmed by a run: up(28) stops at up(10).
func TestVerifyReportsNoCounterexampleThatRestsOnASelfCall(t *testing.T) {
	t.Parallel()
	needZ3(t)
	src := "fn near(n Int) Int\n  requires n >= -100 && n <= 100\n  ensures result == 7\n{\n  if n == 0 { 7 } else { if n > 0 { near(-n) } else { near(-n - 1) } }\n}\n" +
		"\nfn up(n Int) Int\n  requires n >= 0 && n <= 50\n  ensures result <= 9\n{\n  if n == 0 { 0 } else { 1 + up(n - 1) }\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "1")
	if code != 1 || !strings.Contains(out, "unknown: near (") || !strings.Contains(out, "counterexample: up (n = ") || !strings.Contains(out, "confirmed by a run") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A function z3 does not decide in the first of its steps is run on inputs
// before z3 makes the rest, and once an input breaks it z3 is asked no more.
func TestVerifyTriesBeforeZ3MakesAllItsSteps(t *testing.T) {
	t.Parallel()
	needTrial(t)
	z3, err := verify.FindSolver()
	if err != nil {
		t.Fatal(err)
	}
	// z3 needs some 22 million steps.
	prog, errs := whisker.Parse("fn square(n Int) Int\n  requires n > -46341 && n < 46341\n  ensures result >= n\n{\n  n * n\n}\n", "a.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	info, cerrs := checker.New().Check(prog)
	if len(cerrs) > 0 {
		t.Fatal(cerrs)
	}
	fn := prog.Stmts[len(prog.Stmts)-1].(*ast.FuncStmt)
	for _, breaks := range []bool{true, false} {
		tried := 0
		out, err := verifyAll(prog, info, []*ast.FuncStmt{fn}, z3, verify.Limit{Steps: 1_000_000}, &goComparer{}, nil, func(_ *ast.FuncStmt, o *outcome) {
			tried++
			if breaks {
				o.brokeOn(rttesting.ContractTrial{Func: "square", Args: "n = 0"})
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		o := out["square"]
		if want := map[bool]verify.Status{true: verify.Counterexample, false: verify.Unknown}[breaks]; tried != 1 || o.rep.Status != want {
			t.Errorf("breaks %v: tried %d times, %+v", breaks, tried, o.rep)
		}
	}
}

// What a string's length is compared with is the length of another: z3 decides
// it by integers, where the bits of the lengths took it all its steps.
func TestVerifyProvesTheLengthOfAString(t *testing.T) {
	t.Parallel()
	needTrial(t)
	out, code := verifyFile(t, dialect.Whisker, "fn tagged(s String) String\n  ensures len(result) > len(s)\n{\n  s + \"!\"\n}\n\n"+
		"fn bare(s String) String\n  ensures len(result) <= len(s)\n{\n  trim(s)\n}\n", "-steps", "2M", "-no-try")
	if code != 0 || out != "proved: tagged\nproved: bare\n" {
		t.Errorf("code %d:\n%s", code, out)
	}
	// The integers have a part of the steps alone, which is enough for these.
	for _, fn := range []string{
		"fn twice(s String) String\n  ensures len(result) <= len(s)\n{\n  trim(trim(s))\n}\n",
		"fn joined(s String, t String) String\n  requires len(s) <= 1000 && len(t) <= 1000\n  ensures len(result) <= len(s) + len(t)\n{\n  trim(trim(s) + trim(t))\n}\n",
	} {
		if out, code = verifyFile(t, dialect.Whisker, fn, "-no-try"); code != 0 || !strings.HasPrefix(out, "proved: ") {
			t.Errorf("code %d:\n%s", code, out)
		}
	}
	// Whether a branch is reached is asked with a share of the steps, all of
	// which the integers have.
	out, code = verifyFile(t, dialect.Whisker, "fn dead(s String) Int\n  requires len(s) <= 10\n  ensures result >= 0\n{\n  if len(trim(trim(s))) > 10 { 1 } else { 3 }\n}\n", "-strict", "-no-try")
	if code != 1 || !strings.Contains(out, "unreachable: ") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A function z3 needs more than the first of its steps for is proved with all
// of them, whichever question ran out of the first, and one with no input is
// said to have none.
func TestATryBeforeTheProofLosesNoProof(t *testing.T) {
	t.Parallel()
	needTrial(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"invariant lib.countPos at \"lib/lib.go:5\"\n  c >= 0 && c <= i && i >= 0 && i <= len(xs)\n\n"+
		"fn f(xs List[Int]) Int\n  ensures result >= 0 && result <= len(xs)\n{\n  lib.countPos(xs)\n}\n\n"+
		"print(f([1]))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", "package lib\n\nfunc CountPos(xs []int) int {\n\tc, i := 0, 0\n\tfor i < len(xs) {\n\t\tif xs[i] > 0 {\n\t\t\tc++\n\t\t}\n\t\ti++\n\t}\n\treturn c\n}\n")
	for _, steps := range []string{"1M", "2M"} {
		out, errs, code := verifyIn(t, "-steps", steps, path)
		if code != 0 || !strings.Contains(out, "proved: f\n") {
			t.Errorf("with %s steps: code %d\n%s%s", steps, code, out, errs)
		}
	}
	const none = "fn f(n Int, m Int) Int\n  requires n > 1 && m > 1 && n < 60000 && m < 60000\n  requires n * m == 104729\n  ensures result == n\n{\n  n\n}\n"
	tried, _ := verifyFile(t, dialect.Whisker, none, "-steps", "1M")
	untried, _ := verifyFile(t, dialect.Whisker, none, "-steps", "1M", "-no-try")
	if tried != untried || !strings.Contains(tried, "no input meets requires") {
		t.Errorf("%s\nand with -no-try:\n%s", tried, untried)
	}
}

// A function z3 does not decide with all its steps either is not run on its
// inputs again: what the first trial came to is said.
func TestATryBeforeTheProofIsMadeOnce(t *testing.T) {
	// Not parallel: it stands in every trial.
	needTrial(t)
	made, saved := 0, tryContracts
	t.Cleanup(func() { tryContracts = saved })
	tryContracts = func(path string, source readAs, fns []string, seed uint64, count, goRunCases int, limit verify.Limit) (*compiler.ContractTrials, error) {
		made++
		return saved(path, source, fns, seed, count, goRunCases, limit)
	}
	const hard = "fn f(a Int, b Int, c Int) Int\n  requires a > 0 && b > 0 && c > 0 && a < 999 && b < 999 && c < 999\n  ensures result != 0\n{\n  a * a * a + b * b * b - c * c * c\n}\n"
	out, _ := verifyFile(t, dialect.Whisker, hard, "-steps", "100000")
	if made != 1 || !strings.Contains(out, "unknown: f ") || !strings.Contains(out, "did not break it, ") {
		t.Errorf("%d trials\n%s", made, out)
	}
}
