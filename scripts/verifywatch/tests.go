package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// testTimes compares how long the slow tests take with how long they took
// before. The prover's heaviest work is in the tests, not in the corpus. Each is
// run alone, since what a test takes beside hundreds of others says more of
// them than of it. The two were measured on different runs of a shared runner,
// so the limit is wide.
type testTimes struct {
	out              io.Writer
	report, baseline string
	update           bool
	// measure runs one test, named by its package and name, and answers what
	// go test -json wrote.
	measure func(name string) ([]byte, error)
}

// slowTest is how long a test must take in a run of all the tests to be
// written to the baseline.
const slowTest = 20 * time.Second

var testLimit = limit{ratio: 2, added: 30 * time.Second}

// goTest runs the test name alone.
func goTest(name string) ([]byte, error) {
	dot := strings.LastIndex(name, ".")
	// A name comes from a file or a report: what is not a package of this
	// module is not handed to go, which could read it as a flag.
	if dot < 0 || !strings.HasPrefix(name, "github.com/135yshr/whisker/") {
		return nil, fmt.Errorf("%q does not name a package and a test", name)
	}
	cmd := exec.Command("go", "test", "-count=1", "-json", "-timeout", "30m",
		"-run", "^"+regexp.QuoteMeta(name[dot+1:])+"$", name[:dot])
	cmd.Stderr = os.Stderr
	return cmd.Output()
}

func (t testTimes) run() error {
	before, err := t.tests()
	if err != nil {
		return err
	}
	took := map[string]time.Duration{}
	slower, gone, failed := 0, 0, 0
	for _, name := range slices.Sorted(maps.Keys(before)) {
		report, runErr := t.measure(name)
		times, whole, err := testDurations(bytes.NewReader(report))
		if err != nil {
			return err
		}
		// The time of the package's run, which the test alone is all of: the
		// test's own Elapsed leaves its parallel subtests out.
		_, ran := times[name]
		now := whole
		var exit *exec.ExitError
		switch {
		case errors.As(runErr, &exit):
			failed++
			fmt.Fprintf(t.out, "FAIL %s\n", name)
			continue
		case runErr != nil:
			return fmt.Errorf("cannot run %s: %w", name, runErr)
		case !ran:
			gone++
			fmt.Fprintf(t.out, "GONE %s: it did not run\n", name)
			continue
		}
		took[name] = now
		// The log says how long each took, so that the baseline can be written
		// from it where no report can be downloaded.
		fmt.Fprintf(t.out, "took %s %.0f\n", name, now.Seconds())
		if !t.update && testLimit.exceeded(before[name], now) {
			slower++
			fmt.Fprintf(t.out, "SLOWER %s: %.0fs, was %.0fs\n", name, now.Seconds(), before[name].Seconds())
		}
	}
	fmt.Fprintf(t.out, "%d slow tests timed, %d slower, %d gone, %d failed\n", len(took), slower, gone, failed)
	if failed > 0 || gone > 0 || !t.update && slower > 0 {
		return errChanged
	}
	if !t.update {
		return nil
	}
	var b strings.Builder
	b.WriteString("# Seconds each slow test took alone on a GitHub runner, written by\n# go run ./scripts/verifywatch tests -update (see docs/verification-watch.md).\n")
	for _, name := range slices.Sorted(maps.Keys(took)) {
		fmt.Fprintf(&b, "%s %.0f\n", name, took[name].Seconds())
	}
	return os.WriteFile(t.baseline, []byte(b.String()), 0o644)
}

// tests answers the tests to time: those of the baseline, with what they took,
// or, with a report of all the tests, the slow ones of that.
func (t testTimes) tests() (map[string]time.Duration, error) {
	if t.report != "" {
		if !t.update {
			return nil, errors.New("-report is for -update: it says which tests are slow")
		}
		f, err := os.Open(t.report)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		all, _, err := testDurations(f)
		if err != nil {
			return nil, err
		}
		maps.DeleteFunc(all, func(_ string, d time.Duration) bool { return d < slowTest })
		// A test the baseline names stays in it, whether or not the report has
		// it: one that did not run says so when it is timed.
		named, err := t.named()
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		maps.Copy(all, named)
		if len(all) == 0 {
			return nil, fmt.Errorf("%s has no slow test", t.report)
		}
		return all, nil
	}
	return t.named()
}

// named answers the tests the baseline names.
func (t testTimes) named() (map[string]time.Duration, error) {
	data, err := os.ReadFile(t.baseline)
	if err != nil {
		return nil, fmt.Errorf("cannot read the baseline: %w", err)
	}
	out := map[string]time.Duration{}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, seconds, _ := strings.Cut(line, " ")
		n, err := strconv.ParseFloat(seconds, 64)
		if err != nil {
			return nil, fmt.Errorf("%s: cannot read the line %q", t.baseline, line)
		}
		out[name] = time.Duration(n * float64(time.Second))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s names no test", t.baseline)
	}
	return out, nil
}

// testDurations reads the time of each top-level test that passed or failed,
// named by its package and name, and the time of the package that ran last. A
// test's time is its own or that of its subtests added up, whichever is more:
// go test leaves parallel subtests out of their parent's.
func testDurations(r io.Reader) (map[string]time.Duration, time.Duration, error) {
	// Each test and subtest that ended, by package, then by its name with "/".
	ended := map[string]map[string]time.Duration{}
	var whole time.Duration
	lines := bufio.NewScanner(r)
	lines.Buffer(nil, 16<<20)
	for lines.Scan() {
		var event struct {
			Action, Package, Test string
			Elapsed               float64
		}
		// go test writes what is not an event too, such as a build's errors.
		if json.Unmarshal(lines.Bytes(), &event) != nil {
			continue
		}
		if event.Action != "pass" && event.Action != "fail" {
			continue
		}
		took := time.Duration(event.Elapsed * float64(time.Second))
		if event.Test == "" {
			whole = took
			continue
		}
		if ended[event.Package] == nil {
			ended[event.Package] = map[string]time.Duration{}
		}
		ended[event.Package][event.Test] = took
	}
	out := map[string]time.Duration{}
	for pkg, tests := range ended {
		// Longest names first, so that a test has all its subtests' time when
		// it is added to its own parent's.
		names := slices.SortedFunc(maps.Keys(tests), func(a, b string) int {
			return strings.Count(b, "/") - strings.Count(a, "/")
		})
		parts := map[string]time.Duration{}
		for _, name := range names {
			took := max(tests[name], parts[name])
			if i := strings.LastIndex(name, "/"); i >= 0 {
				parts[name[:i]] += took
			} else {
				out[pkg+"."+name] = took
			}
		}
	}
	return out, whole, lines.Err()
}
