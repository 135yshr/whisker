package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// verifyFile writes src to a file of the dialect's extension and runs verify on
// it, answering the output and the exit status.
func verifyFile(t *testing.T, dl *dialect.Dialect, src string, flags ...string) (output string, code int) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f"+dialect.Whisker.Ext)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code = runVerify(envOf(t), append(flags, path), &out, &errOut)
	return out.String() + errOut.String(), code
}

func needZ3(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("z3"); err != nil {
		t.Skip("z3 is not installed")
	}
}

// absWhisker is a contract that holds: it needs the first requires to rule out
// the overflow of negating the smallest integer.
const absWhisker = `fn abs(x Int) Int
  requires x > 0 - 9223372036854775807
  ensures result >= 0
{
  if x < 0 { 0 - x } else { x }
}
`

// absOverflowWhisker is the same function without that requires, so negating
// the smallest integer overflows.
const absOverflowWhisker = `fn abs(x Int) Int
  ensures result >= 0
{
  if x < 0 { -x } else { x }
}
`

func TestVerifyProvesAContractThatHolds(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, absWhisker)
	if code != 0 || !strings.Contains(out, "proved: abs") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

func TestVerifyFindsTheOverflow(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, absOverflowWhisker)
	if code == 0 || !strings.Contains(out, "counterexample: abs (x = -9223372036854775808)") ||
		!strings.Contains(out, "breaks: -x does not overflow") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

func TestVerifySkipsWhatItCannotTranslate(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, skipWhisker)
	if code != 0 || !strings.Contains(out, "skipped: f (") || !strings.Contains(out, "builtin") {
		t.Errorf("a skip has a reason and no effect on the status; code %d:\n%s", code, out)
	}
}

// Its contract holds, so a run on generated inputs does not break it: the
// skip alone decides the status.
const skipWhisker = "fn f(n Int) Int\n  ensures result == n\n{\n  t := toString(n)\n  n\n}\n"

func TestVerifyStrictRefusesSkippedFunctions(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, skipWhisker, "-strict")
	if code != 1 || !strings.Contains(out, "skipped: f (") || !strings.Contains(out, "-strict refuses") {
		t.Errorf("-strict counts a skip as a failure; code %d:\n%s", code, out)
	}
}

func TestVerifyStrictWithOnlyProvedFunctionsIsFine(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, absWhisker, "-strict")
	if code != 0 || !strings.Contains(out, "proved: abs") || strings.Contains(out, "-strict") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

func TestVerifyStrictChecksPurityStrictly(t *testing.T) {
	t.Parallel()
	needZ3(t)
	wsk := "fn f(g Dynamic, x Int) Int\n  ensures result >= 0\n{\n  _ := g(x)\n  if x < 0 { 0 } else { x }\n}\n"
	out, code := verifyFile(t, dialect.Whisker, wsk, "-strict")
	if code != 1 || !strings.Contains(out, "cannot call g, whose type is not known") {
		t.Errorf("-strict refuses a pure function that calls a value of no known type; code %d:\n%s", code, out)
	}
	out, _ = verifyFile(t, dialect.Whisker, wsk)
	if strings.Contains(out, "whose type is not known") {
		t.Errorf("without -strict the call is let through:\n%s", out)
	}
}

func TestVerifyHasNothingToDoWithoutContracts(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, "fn f(x Int) Int {\n  x\n}\nfn g(x Int) Int {\n  x\n}\n")
	if code != 0 || !strings.Contains(out, "No functions to verify") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

const guardrailWsk = `fn inWindow(d Int, today Int) Bool
  requires today >= 7
  ensures result == (d >= 0 && d <= today && d > today - 7)
{
  d >= 0 && d <= today && d > today - 7
}

fn limitReached(newest Int, second Int, today Int) Bool
  requires today >= 7
  ensures result == (inWindow(newest, today) && inWindow(second, today))
{
  inWindow(newest, today) && inWindow(second, today)
}

fn canApprove(verified Bool, newest Int, second Int, today Int) Bool
  requires today >= 7
  ensures !result || verified
  ensures !result || !limitReached(newest, second, today)
{
  verified %s !limitReached(newest, second, today)
}
`

// A guardrail built on the contracts of the functions it calls is proved when
// it holds, and disproved with an input when it does not: the input is run, so
// that what the callees promise cannot make it a false alarm.
func TestVerifyGuardrailThroughCalleeContracts(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, strings.Replace(guardrailWsk, "%s", "&&", 1), "-strict")
	for _, fn := range []string{"inWindow", "limitReached", "canApprove"} {
		if !strings.Contains(out, "proved: "+fn+"\n") {
			t.Errorf("%s should be proved:\n%s", fn, out)
		}
	}
	if code != 0 {
		t.Errorf("code %d:\n%s", code, out)
	}
	out, code = verifyFile(t, dialect.Whisker, strings.Replace(guardrailWsk, "%s", "||", 1), "-strict")
	if code != 1 || !strings.Contains(out, "counterexample: canApprove (") || strings.Contains(out, "unknown:") {
		t.Errorf("a broken guardrail has a counterexample; code %d:\n%s", code, out)
	}
}

// A count over a list, with an if inside the arm and bounded by the list's
// length, is proved.
func TestVerifyACountBoundedByLen(t *testing.T) {
	t.Parallel()
	needZ3(t)
	wsk := "fn count(dates List[Int]) Int\n  ensures result >= 0\n  ensures result <= len(dates)\n{\n  match dates {\n    [] => 0\n    [d, ..rest] => count(rest) + (if d > 0 { 1 } else { 0 })\n  }\n}\n"
	out, code := verifyFile(t, dialect.Whisker, wsk, "-strict")
	if code != 0 || !strings.Contains(out, "proved: count") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

func TestVerifyTimeoutFlag(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	if code := runVerify(envOf(t), []string{"-timeout", "soon"}, &out, &errOut); code == 0 || !strings.Contains(errOut.String(), "-timeout") {
		t.Errorf("a bad -timeout is an error:\n%s", errOut.String())
	}
	if _, err := parseTimeout("30"); err != nil {
		t.Errorf("a bare number is seconds: %v", err)
	}
	if got, _ := parseTimeout("500ms"); got.Milliseconds() != 500 {
		t.Errorf("500ms parsed as %v", got)
	}
}

func TestVerifyStepsFlag(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]uint32{"1": 1, "250000": 250_000, "50M": 50_000_000, "4294M": 4_294_000_000, "4294967295": 4_294_967_295} {
		if got, err := parseSteps(text); err != nil || got != want {
			t.Errorf("%s: %d, %v, want %d", text, got, err, want)
		}
	}
	for _, args := range [][]string{{"-steps", "0"}, {"-steps", "0M"}, {"-steps", "-1"}, {"-steps", "M"}, {"-steps", "1.5M"}, {"-steps", "10s"}, {"-steps", "4295M"}, {"-steps", "4294967296"}, {"-steps", "99999999999999999999M"}, {"-steps="}, {"-steps"}, {"-steps=many"}} {
		var out, errOut bytes.Buffer
		if code := runVerify(envOf(t), args, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "error: -steps ") {
			t.Errorf("verify %q: code %d, %s", args, code, errOut.String())
		}
		if _, errs, code := checkIn(t, args...); code != 1 || !strings.Contains(errs, "error: -steps ") {
			t.Errorf("check %q: code %d, %s", args, code, errs)
		}
	}
}

// What is proved depends on -steps, in verify and in check alike, and not on
// the time it takes.
func TestStepsDecideWhatIsProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	path := filepath.Join(t.TempDir(), "a.wsk")
	src := "fn f(x Int) Int\n  requires x > -1000 && x < 1000\n  ensures result >= 0\n{\n  x * x\n}\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, steps := range []string{"-steps=100", "-steps=50M"} {
		want, status := "proved: f\n", 0
		if steps == "-steps=100" {
			want, status = "unknown: f (the solver did not decide it in 100 steps)\n", 1
		}
		if out, errs, code := verifyIn(t, "-no-try", steps, path); code != status || !strings.Contains(out, want) {
			t.Errorf("verify %s: code %d\n%s%s", steps, code, out, errs)
		}
		if out, errs, code := checkIn(t, "-no-try", steps, path); code != status || !strings.Contains(out, want) {
			t.Errorf("check %s: code %d\n%s%s", steps, code, out, errs)
		}
	}
}

func TestVerifyWithoutZ3TellsHowToInstallIt(t *testing.T) {
	// Not parallel: sets PATH, which the lookups of go, z3 and lean in every test read.
	t.Setenv("PATH", t.TempDir())
	var out, errBuf bytes.Buffer
	errOut := &errBuf
	code := runVerify(envOf(t), []string{"anything.wsk"}, &out, errOut)
	if code == 0 || !strings.Contains(errBuf.String(), "error:") || !strings.Contains(errBuf.String(), "z3") ||
		!strings.Contains(errBuf.String(), "pip install z3-solver") {
		t.Errorf("code %d:\n%s", code, errBuf.String())
	}
}

func TestHelpVerify(t *testing.T) {
	t.Parallel()
	data := helpText(t, "verify")
	if !strings.Contains(data, "Usage: ") || !strings.Contains(data, "verify") {
		t.Errorf("help:\n%s", data)
	}
}

// helpText answers what `help <cmd>` prints.
func helpText(t *testing.T, cmd string) string {
	t.Helper()
	text, ok := subcommandHelp(cmd)
	if !ok {
		t.Fatalf("no help for %s", cmd)
	}
	return text + "\n"
}

// Whisker's help uses Whisker's words, not the retired ones.
func TestWhiskerHelpUsesWhiskersWords(t *testing.T) {
	t.Parallel()
	for _, cmd := range []string{"verify", "export"} {
		got := helpText(t, cmd)
		for _, word := range []string{"beg", "vow", "pounce", "litter", "basket", "nyan", "meow", "Meow"} {
			if strings.Contains(got, word) {
				t.Errorf("whisker help %s mentions %q:\n%s", cmd, word, got)
			}
		}
		if !strings.Contains(got, "requires / ensures") || !strings.Contains(got, "whisker "+cmd) {
			t.Errorf("whisker help %s:\n%s", cmd, got)
		}
	}
}

// An overflow is a counterexample like any other, and the contract is not what
// it breaks: the program stops on x + 1 before it returns anything.
func TestVerifyReportsAnOverflowCounterexample(t *testing.T) {
	t.Parallel()
	needZ3(t)
	wsk := "fn next(x Int) Int\n  ensures result > x\n{\n  x + 1\n}\n"
	out, code := verifyFile(t, dialect.Whisker, wsk, "-strict")
	want := "counterexample: next (x = 9223372036854775807)\n  breaks: x + 1 does not overflow\n"
	if code != 1 || !strings.Contains(withoutAt(out), want) {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// defaultScopeTree is a directory whose root holds a contract that holds and
// whose sub/ holds one that does not.
func defaultScopeTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeGuardFile(t, dir, "a.wsk", "fn clean(x Int) Int\n  requires x > 0 - 9223372036854775807\n  ensures result >= 0\n{\n  if x < 0 { 0 - x } else { x }\n}\n")
	writeGuardFile(t, dir, "sub/b.wsk", "fn broken(x Int) Int\n  ensures result >= 0\n{\n  if x < 0 { 0 - x } else { x }\n}\n")
	return dir
}

// inWorkingDir runs f with dir as the working directory.
func inWorkingDir(t *testing.T, dir string, f func()) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(wd) }()
	f()
}

// With no files, verify reads ./... : the subdirectory is read too.
func TestVerifyWithoutArgumentsReadsSubdirectories(t *testing.T) {
	// Not parallel: runs in dir as the working directory, which is the whole process's.
	needZ3(t)
	dir := defaultScopeTree(t)
	inWorkingDir(t, dir, func() {
		var out, errOut bytes.Buffer
		code := runVerify(envOf(t), nil, &out, &errOut)
		if code != 1 || !strings.Contains(out.String(), "proved: clean") || !strings.Contains(out.String(), "counterexample: broken") {
			t.Errorf("no arguments must read ./... ; code %d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errOut.String())
		}
	})
}

// An explicit "." still reads only the current directory.
func TestVerifyDotReadsOnlyTheCurrentDirectory(t *testing.T) {
	// Not parallel: runs in dir as the working directory, which is the whole process's.
	needZ3(t)
	dir := defaultScopeTree(t)
	inWorkingDir(t, dir, func() {
		var out, errOut bytes.Buffer
		code := runVerify(envOf(t), []string{"."}, &out, &errOut)
		if code != 0 || !strings.Contains(out.String(), "proved: clean") || strings.Contains(out.String(), "broken") {
			t.Errorf("'.' reads only the current directory; code %d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errOut.String())
		}
	})
}

// Two files with the same function are told apart by where each counterexample
// is said to be.
func TestVerifySaysWhereACounterexampleIs(t *testing.T) {
	t.Parallel()
	needZ3(t)
	src := "// doubled\nfn bad(x Int) Int\n  ensures result > x\n{\n  x * 2\n}\n"
	dir := writeFiles(t, map[string]string{"a.wsk": src, "b.wsk": src})
	out, code := verifyPaths(t, dir)
	for _, name := range []string{"a.wsk", "b.wsk"} {
		want := "counterexample: bad (x = 0)\n  at: " + filepath.Join(dir, name) + ":2\n  breaks: ensures result > x\n"
		if code != 1 || !strings.Contains(out, want) {
			t.Errorf("code %d, no %q in:\n%s", code, want, out)
		}
	}
}
