package compiler_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/135yshr/whisker/internal/goenv"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/interpreter"
	"github.com/135yshr/whisker/pkg/whisker"
)

// A broken contract is a defect: nothing in the language catches it, and the
// program ends with the report and status 3 (#240). These tests run a program
// both ways, as a binary and as the playground interpreter, and hold the two to
// the same report.

type defectOutcome struct {
	stdout, stderr string
	status         int
}

// progFile is the name the programs of these tests are read and run under.
const progFile = "prog.wsk"

func parseFor(t *testing.T, src string) *ast.Program {
	t.Helper()
	prog, errs := whisker.Parse(src, progFile)
	if len(errs) > 0 {
		t.Fatalf("parse errors: %v", errs)
	}
	return prog
}

// runBinary builds src and runs it, giving what it printed, what it reported
// from the file name on, and the status it ended with.
func runBinary(t *testing.T, src string) defectOutcome {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, progFile)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, goenv.Exe("prog"))
	c := whiskerCompiler()
	if err := c.Build(path, bin); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	cmd := exec.Command(bin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	out := defectOutcome{stdout: stdout.String()}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		out.status = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	out.stderr = strings.TrimSpace(strings.ReplaceAll(stderr.String(), dir+string(filepath.Separator), ""))
	return out
}

// interpreting lets one program at a time run in the interpreter. The
// interpreter records where a program is in the runtime's one process-wide
// position (rt.Here), and a failure is reported at the position recorded last,
// so programs run at once by tests in parallel would be blamed on each other's
// lines.
var interpreting sync.Mutex

// runInterp runs src the way the playground does.
func runInterp(t *testing.T, src string) defectOutcome {
	t.Helper()
	prog := parseFor(t, src)
	ti, errs := checker.New().Check(prog)
	if len(errs) > 0 {
		t.Fatalf("checker errors: %v", errs)
	}
	var stdout bytes.Buffer
	in := interpreter.New(&stdout)
	in.SetTypeInfo(ti)
	interpreting.Lock()
	defer interpreting.Unlock()
	err := in.RunSafe(prog)
	out := defectOutcome{stdout: stdout.String(), status: in.ExitCode()}
	if err != nil {
		out.stderr = err.Error()
		if _, isDefect := errors.AsType[*interpreter.ViolationError](err); !isDefect {
			out.status = 1
		}
	}
	return out
}

func TestABrokenContractEndsTheProgramWithStatus3(t *testing.T) {
	t.Parallel()
	const clamp = `fn clamp(x Int, lo Int, hi Int) Int
  requires lo <= hi
{
  x
}
`
	tests := []struct {
		name   string
		src    string
		stdout string
		stderr string
	}{
		{"a requires ignored", clamp + "print(\"before\")\nprint(clamp(1, 5, 2))\nprint(\"after\")\n",
			"before\n",
			"prog.wsk:7:7: contract violated: clamp requires lo <= hi\n  lo = 5\n  hi = 2"},
		{"an ensures is the function's", "fn abs(x Int) Int\n  ensures result >= 0\n{\n  x\n}\nprint(abs(-3))\n",
			"",
			"prog.wsk:1:1: contract violated: abs ensures result >= 0\n  result = -3"},
		{"clause builtins", "fn f(xs List) Int\n  requires len(filter(xs, fn(x) { x > 0 })) > 1\n{\n  1\n}\nprint(f([1]))\n",
			"",
			"prog.wsk:6:7: contract violated: f requires len(filter(xs, …)) > 1\n  xs = [1]"},
		{"a boxed function", "fn first(xs List) Int\n  requires len(xs) > 0\n{\n  unwrapOr(head(xs), 0)\n}\nprint(first([]))\n",
			"",
			"prog.wsk:6:7: contract violated: first requires len(xs) > 0\n  xs = []"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for name, run := range map[string]func(*testing.T, string) defectOutcome{"compiled": runBinary, "interpreted": runInterp} {
				got := run(t, tt.src)
				if got.status != 3 {
					t.Errorf("%s: status %d, want 3", name, got.status)
				}
				if got.stdout != tt.stdout {
					t.Errorf("%s: stdout %q, want %q", name, got.stdout, tt.stdout)
				}
				if got.stderr != tt.stderr {
					t.Errorf("%s: stderr:\n%s\nwant:\n%s", name, got.stderr, tt.stderr)
				}
			}
		})
	}
}

// Status 1 stays the status of a failure `?` passed to the top of the program;
// an operation that cannot be done is a defect, and ends with status 3.
func TestAnUnhandledErrorStillEndsWithStatus1(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		src    string
		status int
	}{
		{"fn f() Result[Int, String] {\n  Err(\"nope\")\n}\nprint(f()?)\n", 1},
		{"print(1 / 0)\n", 3},
	} {
		got := runBinary(t, tt.src)
		if got.status != tt.status {
			t.Errorf("%q: status %d, want %d (stderr %q)", tt.src, got.status, tt.status, got.stderr)
		}
	}
}

// A returned error is an ordinary value: it is read where it is used.
func TestErrorsAreOrdinaryValues(t *testing.T) {
	t.Parallel()
	const src = "fn z() Result[Int, String] {\n  Err(\"zero\")\n}\nprint(unwrapOr(z(), 7))\n"
	for name, run := range map[string]func(*testing.T, string) defectOutcome{"compiled": runBinary, "interpreted": runInterp} {
		got := run(t, src)
		if got.status != 0 || got.stdout != "7\n" {
			t.Errorf("%s: status %d, stdout %q, want %q (stderr %q)", name, got.status, got.stdout, "7\n", got.stderr)
		}
	}
}

// assertViolates is how a program looks at a defect: it passes when the
// function breaks a contract and reads as the five fields of the report.
func TestAssertViolatesReadsTheReport(t *testing.T) {
	t.Parallel()
	const src = `fn clamp(x Int, lo Int, hi Int) Int
  requires lo <= hi
{
  x
}
v := assertViolates(fn() { clamp(1, 5, 2) })
print(v.kind)
print(v.function)
print(v.clause)
print(v.values)
print(v.position)
print(assertViolates(fn() { clamp(1, 5, 2) }).values["lo"])
`
	for name, run := range map[string]func(*testing.T, string) defectOutcome{"compiled": runBinary, "interpreted": runInterp} {
		got := run(t, src)
		if want := "requires\nclamp\nlo <= hi\n{hi: 2, lo: 5}\nprog.wsk:6:28\n5\n"; got.status != 0 || got.stdout != want {
			t.Errorf("%s: status %d stdout %q, want %q (stderr %q)", name, got.status, got.stdout, want, got.stderr)
		}
	}
}

func TestAssertViolatesFailsWhenNothingIsBroken(t *testing.T) {
	t.Parallel()
	const src = "fn clamp(x Int, lo Int, hi Int) Int\n  requires lo <= hi\n{\n  x\n}\nassertViolates(fn() { clamp(5, 0, 10) })\nprint(\"unreachable\")\n"
	const want = "assertViolates expected the function to break a contract, but it ran to the end"
	for name, run := range map[string]func(*testing.T, string) defectOutcome{"compiled": runBinary, "interpreted": runInterp} {
		got := run(t, src)
		if got.status != 1 || !strings.Contains(got.stderr, want) || strings.Contains(got.stdout, "unreachable") {
			t.Errorf("%s: status %d stdout %q stderr %q, want status 1 and %q", name, got.status, got.stdout, got.stderr, want)
		}
	}
}
