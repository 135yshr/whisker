// Command testshard runs one share of the tests, so that CI can run them side
// by side and each job ends within three minutes. It is run from the root of
// the repository, in place of go test:
//
//	testshard -shard 1 -of 14 [-short] PACKAGE...
//	testshard -weigh REPORT > scripts/testshard/weights.txt
//
// The tests are those go test -list names, dealt out anew by every job from
// the same list: each is in exactly one share, and a new test needs nothing
// written down for it. weights.txt says how long the slow ones take, to make
// the shares even; a test it does not name counts as a short one. REPORT is
// what go test -json wrote.
package main

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	weightsFile = "scripts/testshard/weights.txt"
	// unnamed is the weight of a test weights.txt does not name, and least
	// the weight from which -weigh names one, both in seconds.
	unnamed = 0.3
	least   = 1.0
)

type test struct{ pkg, name string }

// event is a line of go test -json.
type event struct {
	Action, Package, Test, Output string
	Elapsed                       float64
}

func main() {
	shard := flag.Int("shard", 0, "the share to run, from 1")
	of := flag.Int("of", 0, "how many shares there are")
	short := flag.Bool("short", false, "pass -short to go test")
	// Under CI's three minutes a job, so that a test that hangs is named by go
	// test rather than lost when the job is canceled.
	timeout := flag.String("timeout", "2m", "go test's -timeout")
	report := flag.String("weigh", "", "write weights.txt from this go test -json report")
	flag.Parse()
	var err error
	if *report != "" {
		err = weigh(*report, os.Stdout)
	} else {
		err = run(*shard, *of, *short, *timeout, flag.Args())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "testshard:", err)
		os.Exit(1)
	}
}

func run(shard, of int, short bool, timeout string, patterns []string) error {
	if of < 1 || shard < 1 || shard > of || len(patterns) == 0 {
		return errors.New("usage: testshard -shard I -of N [-short] PACKAGE..., with 1 <= I <= N")
	}
	tests, err := list(patterns)
	if err != nil {
		return err
	}
	f, err := os.Open(weightsFile)
	if err != nil {
		return err
	}
	defer f.Close()
	weights, err := readWeights(f)
	if err != nil {
		return err
	}
	share := deal(tests, weights, of)[shard-1]
	names := map[string][]string{}
	for _, t := range share {
		names[t.pkg] = append(names[t.pkg], t.name)
	}
	fmt.Printf("testshard: share %d of %d, %d of %d tests\n", shard, of, len(share), len(tests))

	// The packages run side by side, as many at once as go test would run,
	// those with most to do first. Each one's output is kept until it ends,
	// so that two are not mixed.
	load := map[string]float64{}
	for _, t := range share {
		load[t.pkg] += max(weights[t], unnamed)
	}
	pkgs := slices.SortedFunc(maps.Keys(names), func(a, b string) int {
		return cmp.Or(cmp.Compare(load[b], load[a]), cmp.Compare(a, b))
	})
	free := make(chan struct{}, runtime.GOMAXPROCS(0))
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed []string
	)
	for _, pkg := range pkgs {
		in := names[pkg]
		free <- struct{}{}
		wg.Go(func() {
			defer func() { <-free }()
			slices.Sort(in)
			args := []string{"test", "-count=1", "-timeout", timeout, "-short=" + strconv.FormatBool(short),
				"-run", "^(" + strings.Join(in, "|") + ")$", pkg}
			out, err := exec.Command("go", args...).CombinedOutput()
			mu.Lock()
			defer mu.Unlock()
			_, _ = os.Stdout.Write(out)
			if err != nil {
				fmt.Printf("testshard: go test %s: %v\n", pkg, err)
				failed = append(failed, pkg)
			}
		})
	}
	wg.Wait()
	if len(failed) > 0 {
		slices.Sort(failed)
		return fmt.Errorf("failed: %s", strings.Join(failed, " "))
	}
	return nil
}

// list is every test, example and fuzz target of the packages.
func list(patterns []string) ([]test, error) {
	cmd := exec.Command("go", append([]string{"test", "-json", "-list", "."}, patterns...)...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		// What did not build is said in the JSON, not on stderr.
		for e := range events(bytes.NewReader(out)) {
			fmt.Fprint(os.Stderr, e.Output)
		}
		return nil, fmt.Errorf("go test -list: %w", err)
	}
	var tests []test
	for e := range events(bytes.NewReader(out)) {
		name := strings.TrimSuffix(e.Output, "\n")
		if e.Action != "output" || strings.ContainsAny(name, " \t") {
			continue
		}
		for _, kind := range []string{"Test", "Example", "Fuzz"} {
			if strings.HasPrefix(name, kind) {
				tests = append(tests, test{e.Package, name})
			}
		}
	}
	if len(tests) == 0 {
		return nil, fmt.Errorf("no tests in %s", strings.Join(patterns, " "))
	}
	return tests, nil
}

// events are the lines of a go test -json report that can be read.
func events(r io.Reader) func(func(event) bool) {
	return func(yield func(event) bool) {
		s := bufio.NewScanner(r)
		s.Buffer(nil, 1<<26)
		for s.Scan() {
			var e event
			if json.Unmarshal(s.Bytes(), &e) == nil && !yield(e) {
				return
			}
		}
	}
}

// deal shares the tests among n: the heaviest first, each to the share that
// is lightest then. The same tests and weights give the same shares.
func deal(tests []test, weights map[test]float64, n int) [][]test {
	weight := func(t test) float64 {
		if w, ok := weights[t]; ok {
			return w
		}
		return unnamed
	}
	sorted := slices.Clone(tests)
	slices.SortFunc(sorted, func(a, b test) int {
		return cmp.Or(cmp.Compare(weight(b), weight(a)), cmp.Compare(a.pkg, b.pkg), cmp.Compare(a.name, b.name))
	})
	shares, loads := make([][]test, n), make([]float64, n)
	for _, t := range sorted {
		i := 0
		for j := range loads {
			if loads[j] < loads[i] {
				i = j
			}
		}
		shares[i] = append(shares[i], t)
		loads[i] += weight(t)
	}
	return shares
}

// readWeights reads lines of "PACKAGE TEST SECONDS".
func readWeights(r io.Reader) (map[test]float64, error) {
	weights := map[test]float64{}
	s := bufio.NewScanner(r)
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if len(f) != 3 {
			return nil, fmt.Errorf("%s: not PACKAGE TEST SECONDS: %q", weightsFile, s.Text())
		}
		w, err := strconv.ParseFloat(f[2], 64)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", weightsFile, err)
		}
		weights[test{f[0], f[1]}] = w
	}
	return weights, s.Err()
}

// weigh writes weights.txt from a report. A test's weight is the time of what
// it runs: its subtests' when it has them, as a test that only starts parallel
// ones is said to take no time.
func weigh(report string, out io.Writer) error {
	f, err := os.Open(report)
	if err != nil {
		return err
	}
	defer f.Close()
	elapsed := map[test]float64{}
	for e := range events(f) {
		if e.Test != "" && (e.Action == "pass" || e.Action == "fail") {
			elapsed[test{e.Package, e.Test}] = e.Elapsed
		}
	}
	parents := map[test]bool{}
	for t := range elapsed {
		for i := strings.LastIndexByte(t.name, '/'); i > 0; i = strings.LastIndexByte(t.name[:i], '/') {
			parents[test{t.pkg, t.name[:i]}] = true
		}
	}
	weights := map[test]float64{}
	for t, s := range elapsed {
		if !parents[t] {
			top, _, _ := strings.Cut(t.name, "/")
			weights[test{t.pkg, top}] += s
		}
	}
	var lines []string
	for t, w := range weights {
		if w >= least {
			lines = append(lines, fmt.Sprintf("%s %s %.1f\n", t.pkg, t.name, w))
		}
	}
	slices.Sort(lines)
	fmt.Fprintln(out, "# How long the slow tests take, to share them out evenly (see main.go).")
	_, err = io.WriteString(out, strings.Join(lines, ""))
	return err
}
