package compiler_test

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/goenv"
)

var update = flag.Bool("update", false, "update golden files")

// A function that is not marked effect cannot print.
func TestEffectsAreChecked(t *testing.T) {
	t.Parallel()
	const src = "fn f(x Int) Int {\n  print(x)\n  x\n}\nprint(f(1))\n"
	_, err := whiskerCompiler().CompileToGo(src, "e.wsk")
	if err == nil || !strings.Contains(err.Error(), "function f is pure, so it cannot call print") {
		t.Fatalf("expected an effect error, got: %v", err)
	}
	const marked = "effect fn f(x Int) Int {\n  print(x)\n  x\n}\nprint(f(1))\n"
	if _, err := whiskerCompiler().CompileToGo(marked, "e.wsk"); err != nil {
		t.Fatalf("an effect function may print, got: %v", err)
	}
}

func TestParseErrors(t *testing.T) {
	t.Parallel()
	c := whiskerCompiler()
	_, err := c.CompileToGo(`let = 42`, "bad.wsk")
	if err == nil {
		t.Fatal("expected error for bad syntax")
	}
	if !strings.Contains(err.Error(), "bad.wsk:1:") {
		t.Errorf("expected an error at its position, got: %s", err)
	}
}

// A program's exit status is how it tells a shell, cron or a CI step what it
// found, so it has to survive being compiled and run. The golden files cannot
// cover this: their harness treats a non-zero status as a failed run.
func TestExitSetsTheExitStatus(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		source string
		want   int
	}{
		{"a status", "print(\"checked\")\nexit(3)\n", 3},
		{"success", "print(\"checked\")\nexit(0)\n", 0},
		{"no argument means success", "exit()\n", 0},
		// Reaching the end is success, the same as a process that ran out of
		// statements.
		{"never exited", "print(\"checked\")\n", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := runSource(t, tt.source); got != tt.want {
				t.Errorf("exited with %d, want %d", got, tt.want)
			}
		})
	}
}

// What follows exit must not run: a check that decided it is done has decided.
func TestExitStopsTheProgram(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "prog.wsk")
	source := "print(\"before\")\nexit(0)\nprint(\"after\")\n"
	if err := os.WriteFile(srcPath, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(dir, goenv.Exe("prog"))
	if err := whiskerCompiler().Build(srcPath, binPath); err != nil {
		t.Fatalf("build failed: %v", err)
	}

	out, err := exec.Command(binPath).Output()
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}

	if string(out) != "before\n" {
		t.Errorf("got %q, want %q", string(out), "before\n")
	}
}

// os.args holds what the program was started with, so a program can be told
// what to work on rather than having it written into its source.
func TestArgsReadTheCommandLine(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "prog.wsk")
	source := "import go \"os\"\neach(tail(os.args), fn(a) { print(a) })\n"
	if err := os.WriteFile(srcPath, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(dir, goenv.Exe("prog"))
	if err := whiskerCompiler().Build(srcPath, binPath); err != nil {
		t.Fatalf("build failed: %v", err)
	}

	// -v among them because a program is entitled to its own flags.
	out, err := exec.Command(binPath, "--target", "https://example.test", "-v").Output()
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}

	want := "--target\nhttps://example.test\n-v\n"
	if string(out) != want {
		t.Errorf("got %q, want %q", string(out), want)
	}
}

// runSource builds source and reports the status the program exited with.
func runSource(t *testing.T, source string) int {
	t.Helper()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "prog.wsk")
	if err := os.WriteFile(srcPath, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(dir, goenv.Exe("prog"))
	if err := whiskerCompiler().Build(srcPath, binPath); err != nil {
		t.Fatalf("build failed: %v", err)
	}

	cmd := exec.Command(binPath)
	err := cmd.Run()
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode()
	}
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	return 0
}

// Run is what `whisker run` calls, and it is the piece that hands the program its
// arguments and reports back the status it ended on. Running the binary
// directly, as the tests above do, would leave both untested.
func TestRunForwardsArgumentsAndReportsTheStatus(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "prog.wsk")
	// Ends on the number of arguments it was handed, so one run proves both
	// that they arrived and that the status came back.
	source := "import go \"os\"\nexit(len(tail(os.args)))\n"
	if err := os.WriteFile(srcPath, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	err := whiskerCompiler().Run(srcPath, "--target", "https://example.test", "-v")

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("got %v, want an exit status", err)
	}
	if exitErr.ExitCode() != 3 {
		t.Errorf("exited with %d, want 3", exitErr.ExitCode())
	}
}

// A program that ends well is not an error, so nothing is reported.
func TestRunReportsNoErrorWhenTheProgramSucceeds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "prog.wsk")
	if err := os.WriteFile(srcPath, []byte("exit(0)\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := whiskerCompiler().Run(srcPath); err != nil {
		t.Errorf("got %v, want no error", err)
	}
}

// A fully typed function returns a native Go type and cannot pass an Err
// back, so a refused status is raised there rather than dropped. Emitting a
// bare call left the program running as if nothing had been asked: this printed
// 7 and succeeded.
func TestExitRefusedInsideATypedFunction(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "prog.wsk")
	source := "effect fn f() Int {\n  exit(300)\n  7\n}\nprint(toString(f()))\n"
	if err := os.WriteFile(srcPath, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(dir, goenv.Exe("prog"))
	if err := whiskerCompiler().Build(srcPath, binPath); err != nil {
		t.Fatalf("build failed: %v", err)
	}

	out, err := exec.Command(binPath).CombinedOutput()

	if _, ok := errors.AsType[*exec.ExitError](err); !ok {
		t.Fatalf("got %v and output %q, want a failure", err, string(out))
	}
	if !strings.Contains(string(out), "0 to 255") {
		t.Errorf("output %q, want the reason the status was refused", string(out))
	}
}

// A failure says what went wrong; without a position it does not say where, and
// finding which of two hundred lines asked for that number is the reader's
// problem. The golden harness cannot cover this: it captures stdout, and a
// failure is reported on stderr.
func TestAFailureSaysWhereItHappened(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			"a runtime failure at the top level",
			"print(\"starting\")\nzero := 0\nprint(toString(1 / zero))\n",
			"prog.wsk:3:1: error: Division by zero",
		},
		{
			// Inside a fully typed function, where failure travels as a panic
			// rather than as a value.
			"a failure inside a typed function",
			"fn ratio(a Int, b Int) Result[Float, String] {\n  if b == 0 {\n    Err(\"cannot divide by zero\")\n  } else {\n    Ok(toFloat(a) / toFloat(b))\n  }\n}\nprint(toString(ratio(1, 0)?))\n",
			"prog.wsk:8:1: error: cannot divide by zero",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			srcPath := filepath.Join(dir, "prog.wsk")
			if err := os.WriteFile(srcPath, []byte(tt.source), 0o644); err != nil {
				t.Fatal(err)
			}
			binPath := filepath.Join(dir, goenv.Exe("prog"))
			if err := whiskerCompiler().Build(srcPath, binPath); err != nil {
				t.Fatalf("build failed: %v", err)
			}

			cmd := exec.Command(binPath)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Run(); err == nil {
				t.Fatal("expected the program to fail")
			}

			// The path is the temporary directory's, so only the file name and
			// position are compared.
			got := strings.TrimSpace(stderr.String())
			if !strings.HasSuffix(got, tt.want) {
				t.Errorf("got %q, want it to end with %q", got, tt.want)
			}
		})
	}
}

// A call that comes back must leave the program where the call was made, and a
// call that fails must not. Both are checked here because the position is a
// single note the runtime keeps, and a call is what can leave it stale.
func TestAFailureIsBlamedOnTheRightLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			// The call succeeds; the failure is in the next argument.
			"after a call that succeeded",
			"fn ok(n Int) Int {\n  doubled := n * 2\n  doubled\n}\nprint(\"starting\")\nprint(toString(ok(1)), toString(1 / 0))\n",
			"prog.wsk:6:1: error: Division by zero",
		},
		{
			// The failure is inside the call, so that is the line to report.
			"inside a call",
			"effect fn bad(n Int) Int {\n  print(\"dividing\")\n  10 / n\n}\nprint(bad(0))\n",
			"prog.wsk:3:6: error: Division by zero",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			srcPath := filepath.Join(dir, "prog.wsk")
			if err := os.WriteFile(srcPath, []byte(tt.source), 0o644); err != nil {
				t.Fatal(err)
			}
			binPath := filepath.Join(dir, goenv.Exe("prog"))
			if err := whiskerCompiler().Build(srcPath, binPath); err != nil {
				t.Fatalf("build failed: %v", err)
			}

			cmd := exec.Command(binPath)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Run(); err == nil {
				t.Fatal("expected the program to fail")
			}

			if got := strings.TrimSpace(stderr.String()); !strings.HasSuffix(got, tt.want) {
				t.Errorf("got %q, want it to end with %q", got, tt.want)
			}
		})
	}
}

// Only a test binary that really ran is allowed to be quiet about its failure,
// because only it has already named the tests it failed. A binary that never
// started fails with something that is not an exit status at all, and wrapping
// that as though the tests had run left `whisker test` with nothing to say.
func TestRunTestMarksOnlyABinaryThatRan(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	failing := filepath.Join(dir, "failing_test.wsk")
	if err := os.WriteFile(failing, []byte("testMath := test(\"test_math\", fn() {\n  assertEq(1 + 1, 3)\n})\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := whiskerCompiler().RunTest(failing)

	var ran *compiler.TestsFailed
	if !errors.As(err, &ran) {
		t.Fatalf("got %T (%v), want the tests to be marked as having run", err, err)
	}
	// What it carries is an exit status, and nothing else ever should be.
	if _, ok := errors.AsType[*exec.ExitError](err); !ok {
		t.Errorf("got %T underneath, want an exit status", ran.Err)
	}

	passing := filepath.Join(dir, "passing_test.wsk")
	if err := os.WriteFile(passing, []byte("testMath := test(\"test_math\", fn() {\n  assertEq(1 + 1, 2)\n})\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := whiskerCompiler().RunTest(passing); err != nil {
		t.Errorf("got %v, want no error", err)
	}
}

// A build holds one version of a module, so one path pinned to two versions
// is a mistake rather than a choice. Keeping whichever came last would build
// something the program did not ask for.
func TestAPathPinnedTwoWaysIsRefused(t *testing.T) {
	t.Parallel()
	c := whiskerCompiler()

	_, err := c.CompileToGo(
		"import go \"net/url@v1.2.3\"\nimport go u \"net/url@v1.3.0\"\nprint(1)",
		"pinned.wsk")

	if err == nil {
		t.Fatal("got no error, want one about the two versions")
	}
	for _, want := range []string{"net/url", "v1.2.3", "v1.3.0"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("says %q, want it to name %q", err, want)
		}
	}
}

// The same version written twice is agreement rather than conflict.
func TestAPathPinnedTheSameWayTwiceIsFine(t *testing.T) {
	t.Parallel()
	c := whiskerCompiler()

	if _, err := c.CompileToGo(
		"import go \"net/url@v1.2.3\"\nimport go u \"net/url@v1.2.3\"\nprint(1)",
		"pinned.wsk"); err != nil {
		t.Errorf("got %v, want no error", err)
	}
}

// The aws package was removed once `import go` could reach the SDK directly. A
// program that used it should be told where its package went rather than only
// that the name means nothing.
func TestAPackageWhiskerDoesNotHaveSaysWhatThereIs(t *testing.T) {
	t.Parallel()
	c := whiskerCompiler()

	_, err := c.CompileToGo("import \"aws\"\nprint(1)", "old.wsk")

	if err == nil {
		t.Fatal("got no error, want one about the package")
	}
	said := err.Error()
	if !strings.Contains(said, `"aws"`) {
		t.Errorf("says %q, want it to name what was asked for", said)
	}
	if !strings.Contains(said, "cannot find aws.wsk") || !strings.Contains(said, "import go") {
		t.Errorf("says %q, want it to say there is no such file and point at import go", said)
	}
}

// Calling a builtin with the wrong number of arguments used to reach the Go
// compiler, which answered `not enough arguments in call to rt.Lower` — a
// function the program never wrote, at a line of a file it cannot see. The
// playground meanwhile counted the arguments itself and answered with an
// Err `?` could catch, so the same program was a build failure on one
// backend and a recoverable value on the other (#155). Counted by the checker,
// it is refused in the language's own words before either backend is handed it.
func TestABuiltinCalledWithTheWrongNumberOfArgumentsIsRefused(t *testing.T) {
	t.Parallel()
	c := whiskerCompiler()

	_, err := c.CompileToGo(`print(lower())`, "wrong.wsk")

	if err == nil {
		t.Fatal("got no error, want one about the number of arguments")
	}
	said := err.Error()
	if !strings.Contains(said, "lower requires 1 argument(s), got 0") {
		t.Errorf("says %q, want it to say what lower takes and what it got", said)
	}
	if strings.Contains(said, "rt.Lower") {
		t.Errorf("says %q, want it to name lower rather than the Go function", said)
	}
	if !strings.Contains(said, "wrong.wsk:1:7") {
		t.Errorf("says %q, want the position of the call in the .wsk file", said)
	}
}

// A pipe hands the builtin on its right the value on its left, so that value
// counts: `|> replace` reaches replace with one argument where it wants three.
// This used to be `not enough arguments in call to rt.Replace` for the same
// reason.
func TestAPipeIntoABuiltinWantingMoreIsRefused(t *testing.T) {
	t.Parallel()
	c := whiskerCompiler()

	_, err := c.CompileToGo(`print("a-b" |> replace)`, "wrong.wsk")

	if err == nil {
		t.Fatal("got no error, want one about the number of arguments")
	}
	if said := err.Error(); !strings.Contains(said, "replace requires 3 argument(s), got 1") {
		t.Errorf("says %q, want it to count the piped value", said)
	}
}

// And the form the tutorial teaches still compiles: the piped value is the
// argument map is missing, not one too many.
func TestAPipedChainStillCompiles(t *testing.T) {
	t.Parallel()
	c := whiskerCompiler()

	src := "[1, 2, 3]\n  |> filter(fn(x) { x % 2 == 0 })\n  |> map(fn(x) { x * x })\n  |> print"
	if _, err := c.CompileToGo(src, "chain.wsk"); err != nil {
		t.Errorf("got %v, want the chain to compile", err)
	}
}
