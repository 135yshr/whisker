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
//
// A test too long for one share is split: weights.txt names its subtests too,
// each is dealt out as a test is, and the test's own share runs the rest of it,
// the subtests not named included.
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
	"regexp"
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
	// split is the weight from which -weigh splits a test into its subtests.
	split = 60.0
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
	timeout := flag.String("timeout", "150s", "go test's -timeout")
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
	// The weights are of a run of everything: under -short the slow tests
	// skip, and shares made even by them would be uneven.
	if short {
		weights = map[test]float64{}
	}
	all := units(tests, weights)
	share := deal(all, weights, of)[shard-1]
	runs := plan(share, all)
	fmt.Printf("testshard: share %d of %d, %d of %d tests and parts\n", shard, of, len(share), len(all))

	// The runs go side by side, as many at once as go test would run
	// packages, those with most to do first. Each one's output is kept until
	// it ends, so that two are not mixed.
	for i := range runs {
		for _, t := range runs[i].units {
			runs[i].load += cmp.Or(weights[t], unnamed)
		}
	}
	slices.SortStableFunc(runs, func(a, b goTest) int { return cmp.Compare(b.load, a.load) })
	free := make(chan struct{}, runtime.GOMAXPROCS(0))
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed []string
	)
	for _, r := range runs {
		free <- struct{}{}
		wg.Go(func() {
			defer func() { <-free }()
			args := append([]string{"test", "-count=1", "-timeout", timeout, "-short=" + strconv.FormatBool(short)}, r.args...)
			out, err := exec.Command("go", append(args, r.pkg)...).CombinedOutput()
			mu.Lock()
			defer mu.Unlock()
			_, _ = os.Stdout.Write(out)
			if err != nil {
				fmt.Printf("testshard: go test %s %s: %v\n", strings.Join(r.args, " "), r.pkg, err)
				failed = append(failed, r.pkg)
			}
		})
	}
	wg.Wait()
	if len(failed) > 0 {
		slices.Sort(failed)
		return fmt.Errorf("failed: %s", strings.Join(slices.Compact(failed), " "))
	}
	return nil
}

// units are what is dealt out: each test, and the subtests weights names of
// one, each under the name TEST/SUBTEST.
func units(tests []test, weights map[test]float64) []test {
	listed := map[test]bool{}
	for _, t := range tests {
		listed[t] = true
	}
	all := slices.Clone(tests)
	for t := range weights {
		if top, _, ok := strings.Cut(t.name, "/"); ok && listed[test{t.pkg, top}] {
			all = append(all, t)
		}
	}
	return all
}

// goTest is one run of go test: its flags, its package and what it covers.
type goTest struct {
	pkg   string
	args  []string
	units []test
	load  float64
}

// plan is the runs that cover a share of all. The whole tests of a package run
// together. A split test runs by itself: the share that has the test itself
// runs all of it but the subtests other shares have, so that a subtest nothing
// names yet is run too, and another share runs its own subtests alone.
func plan(share, all []test) []goTest {
	mine := map[test]bool{}
	for _, t := range share {
		mine[t] = true
	}
	subs := map[test][]string{}
	for _, t := range all {
		if top, sub, ok := strings.Cut(t.name, "/"); ok {
			k := test{t.pkg, top}
			subs[k] = append(subs[k], sub)
		}
	}
	whole := map[string][]test{}
	var runs []goTest
	done := map[test]bool{}
	for _, t := range share {
		top, _, _ := strings.Cut(t.name, "/")
		k := test{t.pkg, top}
		if subs[k] == nil {
			whole[t.pkg] = append(whole[t.pkg], t)
			continue
		}
		if done[k] {
			continue
		}
		done[k] = true
		r := goTest{pkg: t.pkg}
		var in, out []string
		for _, sub := range subs[k] {
			if u := (test{t.pkg, top + "/" + sub}); mine[u] {
				in = append(in, sub)
				r.units = append(r.units, u)
			} else {
				out = append(out, sub)
			}
		}
		switch {
		case !mine[k]:
			r.args = []string{"-run", "^" + top + "$/" + anyOf(in)}
		case len(out) == 0:
			r.args = []string{"-run", "^" + top + "$"}
			r.units = append(r.units, k)
		default:
			r.args = []string{"-run", "^" + top + "$", "-skip", "^" + top + "$/" + anyOf(out)}
			r.units = append(r.units, k)
		}
		runs = append(runs, r)
	}
	for _, pkg := range slices.Sorted(maps.Keys(whole)) {
		var names []string
		for _, t := range whole[pkg] {
			names = append(names, t.name)
		}
		runs = append(runs, goTest{pkg: pkg, args: []string{"-run", anyOf(names)}, units: whole[pkg]})
	}
	return runs
}

// anyOf matches any of the names and nothing else.
func anyOf(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = regexp.QuoteMeta(n)
	}
	slices.Sort(quoted)
	return "^(" + strings.Join(quoted, "|") + ")$"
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
// it runs: that of its subtests, as a test that only starts parallel ones is
// said to take little, or its own when that is more, as it is when the test
// does work before them. A heavy test's subtests are named as well, and the
// test is left with what they do not come to.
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
	// The time of each test and of each of its own subtests.
	weights := map[test]float64{}
	for t, s := range elapsed {
		if parents[t] {
			continue
		}
		top, rest, ok := strings.Cut(t.name, "/")
		weights[test{t.pkg, top}] += s
		if ok {
			sub, _, _ := strings.Cut(rest, "/")
			weights[test{t.pkg, top + "/" + sub}] += s
		}
	}
	for t, s := range elapsed {
		if w, ok := weights[t]; ok {
			weights[t] = max(w, s)
		}
	}
	total := maps.Clone(weights)
	for t, w := range total {
		top, _, ok := strings.Cut(t.name, "/")
		k := test{t.pkg, top}
		switch {
		case !ok:
		case total[k] < split:
			delete(weights, t)
		default:
			weights[k] -= w
		}
	}
	var lines []string
	for t, w := range weights {
		_, _, sub := strings.Cut(t.name, "/")
		if w >= least || !sub && total[t] >= split {
			lines = append(lines, fmt.Sprintf("%s %s %.1f\n", t.pkg, t.name, max(w, 0.1)))
		}
	}
	slices.Sort(lines)
	fmt.Fprintln(out, "# How long the slow tests take, to share them out evenly (see main.go).")
	_, err = io.WriteString(out, strings.Join(lines, ""))
	return err
}
