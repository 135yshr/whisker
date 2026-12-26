package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// testTimes compares how long the slow tests took with how long they took
// before. The prover's heaviest work is in the tests, not in the corpus. The
// two were measured on different runs of a shared runner, so the limit is wide.
type testTimes struct {
	out              io.Writer
	report, baseline string
	update           bool
}

// slowTest is how long a test must take to be written to the baseline.
const slowTest = 20 * time.Second

var testLimit = limit{ratio: 2, added: 30 * time.Second}

func (t testTimes) run() error {
	if t.report == "" {
		return errors.New("-report names the output of go test -json")
	}
	f, err := os.Open(t.report)
	if err != nil {
		return err
	}
	defer f.Close()
	took, err := testDurations(f)
	if err != nil {
		return err
	}
	if len(took) == 0 {
		return fmt.Errorf("%s has no test that ran", t.report)
	}
	// The log says how long each slow test took, so that the baseline can be
	// written from it where the report cannot be downloaded.
	for _, name := range slices.Sorted(maps.Keys(took)) {
		if took[name] >= slowTest {
			fmt.Fprintf(t.out, "took %s %.0f\n", name, took[name].Seconds())
		}
	}
	if t.update {
		var b strings.Builder
		b.WriteString("# Seconds each slow test took on a GitHub runner, written by\n# go run ./scripts/verifywatch tests -update (see docs/verification-watch.md).\n")
		for _, name := range slices.Sorted(maps.Keys(took)) {
			if took[name] >= slowTest {
				fmt.Fprintf(&b, "%s %.0f\n", name, took[name].Seconds())
			}
		}
		return os.WriteFile(t.baseline, []byte(b.String()), 0o644)
	}
	data, err := os.ReadFile(t.baseline)
	if err != nil {
		return fmt.Errorf("cannot read the baseline: %w", err)
	}
	slower, gone, compared := 0, 0, 0
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, seconds, _ := strings.Cut(line, " ")
		n, err := strconv.ParseFloat(seconds, 64)
		if err != nil {
			return fmt.Errorf("%s: cannot read the line %q", t.baseline, line)
		}
		now, ran := took[name]
		if !ran {
			gone++
			fmt.Fprintf(t.out, "GONE %s: the baseline has it, and it did not run\n", name)
			continue
		}
		compared++
		before := time.Duration(n * float64(time.Second))
		if testLimit.exceeded(before, now) {
			slower++
			fmt.Fprintf(t.out, "SLOWER %s: %.0fs, was %.0fs\n", name, now.Seconds(), before.Seconds())
		}
	}
	// A new slow test is not slower than anything, but is worth a look.
	fmt.Fprintf(t.out, "%d slow tests compared, %d slower, %d gone\n", compared, slower, gone)
	if compared == 0 {
		return errors.New("none of the baseline's tests ran")
	}
	if slower > 0 || gone > 0 {
		return errChanged
	}
	return nil
}

// testDurations reads the time of each top-level test that passed or failed,
// named by its package and name.
func testDurations(r io.Reader) (map[string]time.Duration, error) {
	out := map[string]time.Duration{}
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
		if (event.Action == "pass" || event.Action == "fail") && event.Test != "" && !strings.Contains(event.Test, "/") {
			out[event.Package+"."+event.Test] = time.Duration(event.Elapsed * float64(time.Second))
		}
	}
	return out, lines.Err()
}
