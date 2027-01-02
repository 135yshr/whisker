package cli

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/cleanup"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/compare"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/gopkg"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/suggest"
	"github.com/135yshr/whisker/runtime/observe"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// The exit statuses of compare.
const (
	compareSame    = 0
	compareDiffers = 1
	// compareFailed is a comparison that could not be made, or a command line
	// that asks for none.
	compareFailed = 2
)

// compareArgs are what the command line of compare says.
type compareArgs struct {
	path, older, newer string
	names              []string
	seed               *uint64
	count, show        int
	// timeout is how long the functions may be run for, all of them together.
	timeout time.Duration
}

// compareTimeout is how long the functions of one run are run for where
// -timeout says nothing else.
const compareTimeout = 10 * time.Minute

func parseCompareArgs(args []string) (compareArgs, error) {
	out := compareArgs{timeout: compareTimeout}
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			rest = append(rest, a)
			continue
		}
		name, v, joined := strings.Cut(a, "=")
		if name != "-seed" && name != "-prop-count" && name != "-show" && name != "-timeout" {
			return out, fmt.Errorf("error: Unknown flag for compare: %s", a)
		}
		if !joined {
			if i+1 >= len(args) {
				return out, fmt.Errorf("error: %s needs a value", name)
			}
			i++
			v = args[i]
		}
		if name == "-seed" {
			n, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				return out, fmt.Errorf("error: -seed must be a non-negative whole number, got %q", v)
			}
			out.seed = &n
			continue
		}
		if name == "-timeout" {
			d, err := time.ParseDuration(v)
			if err != nil || d <= 0 {
				return out, fmt.Errorf("error: -timeout must be a time such as 90s or 20m, got %q", v)
			}
			out.timeout = d
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return out, fmt.Errorf("error: %s must be 1 or more, got %q", name, v)
		}
		if name == "-show" {
			out.show = n
			continue
		}
		out.count = n
	}
	if len(rest) < 3 {
		return out, errors.New("error: compare takes the import path of a Go package and two versions of its module: whisker compare <package> <old> <new> [function...]")
	}
	out.path, out.older, out.newer, out.names = rest[0], rest[1], rest[2], rest[3:]
	if first, _, _ := strings.Cut(out.path, "/"); !strings.Contains(first, ".") {
		return out, fmt.Errorf("error: %s is not a package of a module, so it has no versions", out.path)
	}
	if out.older == "" || out.newer == "" {
		return out, errors.New("error: a version is empty: name each as a go.mod does, as v1.2.0")
	}
	if strings.Contains(out.path, "@") {
		return out, fmt.Errorf("error: name the versions after the path, not in it: %s", out.path)
	}
	return out, nil
}

func runCompareCommand(args []string) {
	cleanup.OnInterrupt()
	os.Exit(compareStatus(os.Stdout, errOut, args))
}

// compareStatus is compare with its exit status.
func compareStatus(out, notes io.Writer, args []string) int {
	differs, err := compareVersions(out, notes, args)
	switch {
	case err != nil:
		report(notes, err)
		return compareFailed
	case differs:
		return compareDiffers
	}
	return compareSame
}

// comparedSide is one version of the package compare reads.
type comparedSide struct {
	label   string
	version *compiler.GoVersion
	keys    []string
	seeds   *compiler.Seeds
}

// compareVersions is `whisker compare`: it runs the functions of two versions
// of a Go package on the same inputs, and prints where they give different
// results. No solver is asked, and nothing it says is proved. The error is a
// comparison that could not be made, as one of which nothing was compared.
func compareVersions(out, notes io.Writer, args []string) (differs bool, err error) {
	a, err := parseCompareArgs(args)
	if err != nil {
		return false, err
	}
	seed, _, err := (&propSettings{given: a.seed}).get()
	if err != nil {
		return false, err
	}
	if a.count == 0 {
		a.count = goRunCases
	}
	// Each version is read on its own, not through a go.mod of where the
	// command runs, which holds one of them at most.
	dir, remove, err := cleanup.MkdirTemp("whisker-compare-*")
	if err != nil {
		return false, fmt.Errorf("error: Cannot create a directory to read in: %w", err)
	}
	defer remove()
	src := filepath.Join(dir, "compare"+dialect.Whisker.Ext)

	older, err := readSide(notes, src, a.path, a.older)
	if err != nil {
		return false, err
	}
	defer older.version.Close()
	newer, err := readSide(notes, src, a.path, a.newer)
	if err != nil {
		return false, err
	}
	defer newer.version.Close()
	if older.label == newer.label {
		older.label, newer.label = older.label+" (old)", newer.label+" (new)"
	}

	keys := slices.Concat(older.keys, newer.keys)
	slices.Sort(keys)
	keys = slices.Compact(keys)
	picked, unknown := pickKeys(keys, a.names)

	result := compare.Report{What: a.path, Old: older.label, New: newer.label, Seed: seed, Count: a.count}
	for _, name := range unknown {
		result.Results = append(result.Results, compare.Result{Key: name.name, Status: compare.NotCompared, Why: a.path + " has no exported function of that name" + name.hint})
	}
	var run []compared
	for _, key := range picked {
		switch {
		case !slices.Contains(newer.keys, key):
			result.OldOnly = append(result.OldOnly, key)
		case !slices.Contains(older.keys, key):
			result.NewOnly = append(result.NewOnly, key)
		default:
			c, r := prepare(older, newer, key)
			if r != nil {
				result.Results = append(result.Results, *r)
				continue
			}
			run = append(run, c)
		}
	}
	if len(run) > 0 {
		sofar := &partial{report: result, run: run}
		// An interrupt still says what was found before it.
		drop := cleanup.Add(func() { sofar.write(out) })
		show := progress(notes)
		at := func(i, n int, key string) {
			sofar.start(i + 1)
			show(i, n, key)
		}
		results, err := runCompared(older.version, newer.version, run, compare.Options{Seed: seed, Count: a.count, Show: a.show}, a.timeout, sofar.add, at)
		drop()
		if err != nil {
			return false, err
		}
		result.Results = append(result.Results, results...)
		result.Results = underMaker(result.Results, run)
	}
	result.Write(out)
	if !result.Compared() {
		return false, fmt.Errorf("error: nothing of %s could be compared", a.path)
	}
	// A version that does not finish where the other does is not found to be
	// the same.
	if !result.Differs() && result.Unfinished() {
		return false, fmt.Errorf("error: no difference is found in %s, and one version alone did not finish some calls", a.path)
	}
	return result.Differs(), nil
}

// readSide reads the package path at version, as a program at src would.
func readSide(notes io.Writer, src, path, version string) (comparedSide, error) {
	c := compiler.New(nil)
	c.SetOutput(os.Stdout, &withoutNoise{w: notes})
	v, err := c.ReadGoVersion(src, path, version)
	if err != nil {
		return comparedSide{}, fmt.Errorf("error: Cannot read %s at %s: %s", path, version, strings.TrimPrefix(err.Error(), "error: "))
	}
	side := comparedSide{label: version, version: v, keys: v.Funcs(), seeds: v.Seeds()}
	if v.Version != "" && v.Version != version {
		side.label = fmt.Sprintf("%s (%s)", version, v.Version)
	}
	return side, nil
}

// unknownName is a name no function of either version has, and what to say it
// may have been meant for.
type unknownName struct{ name, hint string }

// pickKeys are the functions of keys that names ask for, all of them where
// none is named, and the names that ask for none.
func pickKeys(keys, names []string) (picked []string, unknown []unknownName) {
	if len(names) == 0 {
		return keys, nil
	}
	want := map[string]bool{}
	for _, name := range names {
		pick, candidates := gopkg.Match(name, keys)
		if pick != "" {
			want[pick] = true
			continue
		}
		if len(candidates) == 0 {
			candidates = checker.Nearest(name, keys)
		}
		hint := ""
		if len(candidates) > 0 {
			hint = "; did you mean " + strings.Join(candidates, " or ") + "?"
		}
		unknown = append(unknown, unknownName{name, hint})
	}
	return slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return !want[k] }), unknown
}

// compared is a function to run on both sides.
type compared struct {
	f        compare.Func
	observed compiler.Observed
}

// prepare is how the function key, which both sides have, is run, or what is
// said of it without running it.
func prepare(older, newer comparedSide, key string) (compared, *compare.Result) {
	not := func(why string) (compared, *compare.Result) {
		return compared{}, &compare.Result{Key: key, Status: compare.NotCompared, Why: why}
	}
	was, now := older.version.Effect(key), newer.version.Effect(key)
	if was != "" && now != "" {
		// An argument nothing is made for says more of why than what is made
		// of it by the judge of effects.
		if _, why := compiler.Plan(older.version, newer.version, key); why != "" {
			return not(why)
		}
		return not("it may reach outside the program, so it is not run: " + was)
	}
	before, after := older.version.Function(key), newer.version.Function(key)
	if before.Signature != after.Signature {
		return not(fmt.Sprintf("its type changed, from %s to %s", before.Signature, after.Signature))
	}
	call, why := compiler.Plan(older.version, newer.version, key)
	if why != "" {
		return not(why)
	}
	switch {
	case was != "":
		return compared{}, &compare.Result{Key: key, Status: compare.Differs, Why: "it may reach outside the program in " + older.label + " alone, so it is not run: " + was}
	case now != "":
		return compared{}, &compare.Result{Key: key, Status: compare.Differs, Why: "it may reach outside the program in " + newer.label + " alone, so it is not run: " + now}
	}

	_, _, method := strings.Cut(key, ".")
	c := compared{observed: call.Observed, f: compare.Func{Key: key, Method: method,
		Operands: call.Operands, Params: call.Params, Shapes: call.Shapes, Variadic: call.Variadic}}

	// The code is the same where every part of it is known to be, and built
	// with the same of everything else.
	same := older.version.Language == newer.version.Language && slices.Equal(older.version.Others, newer.version.Others)
	var named rttesting.TrialValues
	// A function whose own code is the same is not run for what is only called
	// before or after it, which is compared by itself.
	own := c.own()
	for _, k := range c.runs() {
		x, y := older.version.Function(k), newer.version.Function(k)
		if slices.Contains(own, k) {
			same = same && x.Source != "" && x.Source == y.Source
		}
		for _, g := range []compiler.GoFunction{x, y} {
			named.Strings, named.Runes, named.Ints = append(named.Strings, g.Strings...), append(named.Runes, g.Runes...), append(named.Ints, g.Ints...)
		}
	}
	if same {
		return compared{}, &compare.Result{Key: key, Status: compare.SameCode}
	}
	// What a call made first leaves behind, or breaks, the whole does.
	for _, k := range c.runs() {
		x, y := newer.version.Function(k), older.version.Function(k)
		c.f.Keeps, c.f.Unsafe = cmp.Or(c.f.Keeps, x.Keeps, y.Keeps), cmp.Or(c.f.Unsafe, x.Unsafe, y.Unsafe)
		c.f.Varies, c.f.Seeded = cmp.Or(c.f.Varies, x.Varies, y.Varies), cmp.Or(c.f.Seeded, x.Seeded, y.Seeded)
	}
	slices.Sort(named.Strings)
	slices.Sort(named.Runes)
	slices.Sort(named.Ints)
	named.Strings, named.Runes, named.Ints = slices.Compact(named.Strings), slices.Compact(named.Runes), slices.Compact(named.Ints)
	literals := append(slices.Clone(older.version.Package.Literals), newer.version.Package.Literals...)
	slices.Sort(literals)
	c.f.Values = compiler.InputValues(named, slices.Compact(literals))
	c.f.Values.Wide = true
	changed := compiler.ChangedTexts(older.version, newer.version)
	c.f.Values.Strings = slices.Concat(c.f.Values.Strings, compare.NumberTexts, changed)
	c.f.Seeds = append(older.seeds.For(call, older.label), newer.seeds.For(call, newer.label)...)
	c.f.Seeds = append(c.f.Seeds, textSeeds(c.f, changed)...)
	c.f.Flags = compiler.Flags(older.version, newer.version, key, call)
	c.f.Alphabet = compiler.Alphabet(named)
	return c, nil
}

// textSeeds give each text that is written as it is each of the texts.
func textSeeds(f compare.Func, texts []string) (out []compare.Seed) {
	for n, p := range f.Params {
		if p.Kind != suggest.String || n < len(f.Shapes) && f.Shapes[n] != nil {
			continue
		}
		for _, text := range texts {
			args := make([]rt.Value, len(f.Params))
			args[n] = rt.NewString(text)
			out = append(out, compare.Seed{Args: args, From: "a text one version alone names"})
		}
	}
	return out
}

// own are the functions of runs that the call is of.
func (c compared) own() []string {
	out := c.runs()[:0:0]
	out = append(out, c.observed.Key)
	for _, m := range c.observed.Makers {
		if m != "" && !strings.HasPrefix(m, ".") {
			out = append(out, m)
		}
	}
	for _, u := range c.observed.Uses {
		if !u.Aside && u.Key != "" {
			out = append(out, u.Key)
		}
	}
	return out
}

// runs are the functions of the package a call of c runs: its own, and those
// that make what it is given.
func (c compared) runs() []string {
	out := []string{c.observed.Key}
	for _, m := range c.observed.Makers {
		if m != "" {
			out = append(out, m)
		}
	}
	for _, u := range slices.Concat(c.observed.Uses, c.observed.Reads) {
		if u.Key != "" {
			out = append(out, u.Key)
		}
	}
	return out
}

// underMaker takes what differs only in that no value could be made for it on
// one side, and says it under the function that makes the value, where that
// one was run and differs: it is one change, and not one of each function.
func underMaker(results []compare.Result, run []compared) []compare.Result {
	makers := map[string][]string{}
	for _, c := range run {
		makers[c.f.Key] = c.runs()[1:]
	}
	differs := map[string]bool{}
	for _, r := range results {
		differs[r.Key] = r.Status == compare.Differs
	}
	// under is the function each is said under.
	under := map[string]string{}
	for _, r := range results {
		if m := madeBy(r, makers[r.Key], differs); m != "" {
			under[r.Key] = m
		}
	}
	// That one may be said under another itself. Of those that lead back to one
	// another the first stays.
	last := func(key string) string {
		for range under {
			m, ok := under[key]
			if !ok {
				break
			}
			key = m
		}
		return key
	}
	folded := map[string][]string{}
	results = slices.DeleteFunc(results, func(r compare.Result) bool {
		if _, ok := under[r.Key]; !ok {
			return false
		}
		m := last(under[r.Key])
		if _, circles := under[m]; circles || m == r.Key {
			delete(under, r.Key)
			return false
		}
		folded[m] = append(folded[m], r.Key)
		return true
	})
	for i := range results {
		if under := folded[results[i].Key]; len(under) > 0 {
			results[i].Notes = append(results[i].Notes, "what it makes is given to "+strings.Join(under, ", ")+", which differ only in that it cannot be made on one side")
		}
	}
	return results
}

// madeBy is the one of makers that differs, where r differs only in that no value
// could be made for it on one side, or "".
func madeBy(r compare.Result, makers []string, differs map[string]bool) string {
	if r.Status != compare.Differs || len(r.Kinds) == 0 || r.MoreKinds > 0 {
		return ""
	}
	for _, k := range r.Kinds {
		if k.Old != observe.Unmade && k.New != observe.Unmade {
			return ""
		}
	}
	for _, m := range makers {
		if m != r.Key && differs[m] {
			return m
		}
	}
	return ""
}

// partial is a report while its functions are being run.
type partial struct {
	mu     sync.Mutex
	report compare.Report
	run    []compared
	done   []compare.Result
	// started is how many of run were begun.
	started int
}

func (p *partial) start(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.started = n
}

func (p *partial) add(r compare.Result) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.done = append(p.done, r)
}

// write writes the report of what was found as the run is interrupted, and
// nothing where nothing was.
func (p *partial) write(w io.Writer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started == 0 && len(p.done)+len(p.report.Results)+len(p.report.OldOnly)+len(p.report.NewOnly) == 0 {
		return
	}
	out := p.report
	out.Results = slices.Concat(out.Results, p.done)
	for i, c := range p.run[len(p.done):] {
		why := "the run was interrupted before it was reached"
		if len(p.done)+i < p.started {
			why = "the run was interrupted while it was compared"
		}
		out.Results = append(out.Results, compare.Result{Key: c.f.Key, Status: compare.NotCompared, Why: why})
	}
	out.Results = underMaker(out.Results, p.run)
	out.Write(w)
}

// runCompared builds both sides and runs the functions of run on them.
func runCompared(older, newer *compiler.GoVersion, run []compared, opt compare.Options, timeout time.Duration, done func(compare.Result), at func(i, n int, key string)) ([]compare.Result, error) {
	var observed []compiler.Observed
	var keys []string
	for _, c := range run {
		observed = append(observed, c.observed)
		keys = append(keys, c.runs()...)
	}
	newShown := newer.Shown(keys)
	said := slices.DeleteFunc(older.Shown(keys), func(t string) bool { return !slices.Contains(newShown, t) })
	looks, errs := compiler.Looks(older, newer), compiler.SharedErrors(older, newer)
	olderRun, err := buildSide(older, observed, said, looks, errs)
	if err != nil {
		return nil, err
	}
	defer olderRun.Close()
	newerRun, err := buildSide(newer, observed, said, looks, errs)
	if err != nil {
		return nil, err
	}
	defer newerRun.Close()
	out := make([]compare.Result, len(run))
	end := time.Now().Add(timeout)
	for i, c := range run {
		// The first is run whatever the time.
		if i > 0 && time.Now().After(end) {
			out[i] = compare.Result{Key: c.f.Key, Status: compare.NotCompared, Why: fmt.Sprintf("the %s of the run were over before it was reached: name it, or give -timeout more", timeout)}
		} else {
			at(i, len(run), c.f.Key)
			out[i] = compare.Run(c.f, olderRun, newerRun, opt)
		}
		done(out[i])
	}
	at(len(run), len(run), "")
	return out, nil
}

// buildSide builds the program of the version v and runs it.
func buildSide(v *compiler.GoVersion, fns []compiler.Observed, said []string, looks map[string][]string, errs compiler.ErrorNames) (*compiler.Observer, error) {
	bin, err := v.Build(fns, said, looks, errs)
	if code, ok := errors.AsType[*goreader.InitCode](err); ok {
		return nil, fmt.Errorf("error: %s (%s) has initialization code that may reach outside the program, so nothing of it is run: %s", code.Pkg, code.At, cmp.Or(code.Why, "what it does is not known"))
	}
	if err != nil {
		return nil, err
	}
	return compiler.NewObserver(bin)
}

// progress answers what says which function is being run: one line that is
// written over, where notes is a terminal, and nothing anywhere else.
func progress(notes io.Writer) func(i, n int, key string) {
	f, ok := notes.(*os.File)
	if ok {
		info, err := f.Stat()
		ok = err == nil && info.Mode()&os.ModeCharDevice != 0
	}
	return func(i, n int, key string) {
		switch {
		case !ok:
		case i == n:
			fmt.Fprint(notes, "\r\x1b[K")
		default:
			fmt.Fprintf(notes, "\r\x1b[Kcomparing %d of %d: %s", i+1, n, key)
		}
	}
}

// noise are the lines the go command writes of the modules it fetches and
// takes, which say nothing of what compare was asked.
var noise = regexp.MustCompile(`^go: (found|added|finding|downloading|upgraded|downgraded|removed) `)

// withoutNoise writes to w the lines it is given that are not noise. A line is
// written once it ends.
type withoutNoise struct {
	w    io.Writer
	rest []byte
}

func (n *withoutNoise) Write(p []byte) (int, error) {
	n.rest = append(n.rest, p...)
	for {
		i := bytes.IndexByte(n.rest, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := n.rest[:i+1]
		n.rest = n.rest[i+1:]
		if !noise.Match(line) {
			if _, err := n.w.Write(line); err != nil {
				return 0, err
			}
		}
	}
}
