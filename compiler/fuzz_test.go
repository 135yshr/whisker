package compiler_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/short"
)

// fuzzOutput runs c.RunFuzz with c's standard output and error streams going
// to one buffer, and answers everything written there. RunFuzz reports through
// those streams — it hands them to the `go test` it spawns — so this is how to
// read what a fuzz run said, and it keeps the noise out of `go test`'s own
// output.
func fuzzOutput(c *compiler.Compiler, path, fuzzTime string) (string, error) {
	var out syncBuffer
	c.SetOutput(&out, &out)
	err := c.RunFuzz(path, fuzzTime)
	return out.String(), err
}

// syncBuffer is a bytes.Buffer that takes one write at a time, for the
// streams of commands that may write at once.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// fuzzTime keeps the fuzzer to a handful of executions: enough to run every
// seed and a few mutations, not enough to be worth waiting for. The count form
// rather than a duration, so a slow machine does not run longer.
const fuzzTime = "10x"

// Nothing else in the Go test suite builds a fuzz target, which is how
// `whisker test -fuzz` came to ship generating Go that did not compile (#143).
// This drives the whole path: generate, build, and run the targets in
// testdata/whisker/fuzz_arithmetic.wsk.
func TestFuzzTargetsBuildAndRun(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	c := whiskerCompiler()

	out, err := fuzzOutput(c, filepath.Join("..", "testdata", "whisker", "fuzz_arithmetic.wsk"), fuzzTime)

	if err != nil {
		t.Fatalf("fuzz run failed: %v\n%s", err, out)
	}
	for _, target := range []string{"FuzzAddCommutative", "FuzzAddIdentity", "FuzzAbsNonNegative"} {
		if !strings.Contains(out, target) {
			t.Errorf("expected %s to have been run, got:\n%s", target, out)
		}
	}
}

// A failing assertion inside a fuzz target fails the fuzz case, and says which
// target, which input and which assertion.
func TestAFuzzFailureIsReported(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := `fn half(x Int) Int {
  x / 2
}

fn fuzzHalfRoundTrip(x Int) {
  seed(7)

  assertEq(half(x) * 2, x)
}
`
	path := filepath.Join(dir, "fuzz_half.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	c := whiskerCompiler()

	out, err := fuzzOutput(c, path, fuzzTime)

	if err == nil {
		t.Fatalf("expected the fuzz run to fail, got:\n%s", out)
	}
	// The fuzzer may try another odd number before the seed, so the input is
	// matched as a number and checked against what the assertion says.
	report := regexp.MustCompile(`fuzzHalfRoundTrip\(x=(-?\d+)\) failed[^:]*: expected (-?\d+), got (-?\d+)`).FindStringSubmatch(out)
	if len(report) != 4 || report[1] != report[2] {
		t.Errorf("expected the report to name the input and the assertion, got:\n%s", out)
	}
	if !strings.Contains(out, "FAIL: FuzzHalfRoundTrip") {
		t.Errorf("expected the report to name the target, got:\n%s", out)
	}
}
