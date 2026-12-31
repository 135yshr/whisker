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

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/cleanup"
	"github.com/135yshr/whisker/pkg/compare"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/suggest"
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
	count              int
}

func parseCompareArgs(args []string) (compareArgs, error) {
	out := compareArgs{}
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			rest = append(rest, a)
			continue
		}
		name, v, joined := strings.Cut(a, "=")
		if name != "-seed" && name != "-prop-count" {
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
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return out, fmt.Errorf("error: -prop-count must be 1 or more, got %q", v)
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
	funcs   map[string]suggest.Func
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

	var all []suggest.Func
	all = append(all, older.version.Package.Funcs...)
	for _, f := range newer.version.Package.Funcs {
		if _, both := older.funcs[f.Key()]; !both {
			all = append(all, f)
		}
	}
	slices.SortStableFunc(all, func(x, y suggest.Func) int { return strings.Compare(x.Key(), y.Key()) })
	picked, err := pickFuncs(a.path, all, a.names)
	if err != nil {
		return false, err
	}

	result := compare.Report{What: a.path, Old: older.label, New: newer.label, Seed: seed, Count: a.count}
	var run []compared
	for _, f := range picked {
		key := f.Key()
		was, inOld := older.funcs[key]
		now, inNew := newer.funcs[key]
		switch {
		case !inNew:
			result.OldOnly = append(result.OldOnly, key)
		case !inOld:
			result.NewOnly = append(result.NewOnly, key)
		default:
			c, r := prepare(older, newer, was, now)
			if r != nil {
				result.Results = append(result.Results, *r)
				continue
			}
			run = append(run, c)
		}
	}
	if len(run) > 0 {
		results, err := runCompared(older.version, newer.version, run, compare.Options{Seed: seed, Count: a.count}, progress(notes))
		if err != nil {
			return false, err
		}
		result.Results = append(result.Results, results...)
	}
	result.Write(out)
	if !result.Compared() {
		return false, fmt.Errorf("error: nothing of %s could be compared", a.path)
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
	side := comparedSide{label: version, version: v, funcs: map[string]suggest.Func{}}
	if v.Version != "" && v.Version != version {
		side.label = fmt.Sprintf("%s (%s)", version, v.Version)
	}
	for _, f := range v.Package.Funcs {
		side.funcs[f.Key()] = f
	}
	return side, nil
}

// compared is a function to run on both sides.
type compared struct {
	f        compare.Func
	observed compiler.Observed
}

// prepare is how the function both sides have is run, or what is said of it
// without running it.
func prepare(older, newer comparedSide, was, now suggest.Func) (compared, *compare.Result) {
	key := was.Key()
	not := func(why string) (compared, *compare.Result) {
		return compared{}, &compare.Result{Key: key, Status: compare.NotCompared, Why: why}
	}
	effects := func(f suggest.Func) bool { return f.LeftOut == suggest.MayHaveEffects }
	reaches := func(side comparedSide) string { return side.version.Function(key).Effect }
	switch {
	case effects(was) && now.LeftOut == "":
		return compared{}, &compare.Result{Key: key, Status: compare.Differs, Why: "it may reach outside the program in " + older.label + " alone, so it is not run: " + reaches(older)}
	case effects(now) && was.LeftOut == "":
		return compared{}, &compare.Result{Key: key, Status: compare.Differs, Why: "it may reach outside the program in " + newer.label + " alone, so it is not run: " + reaches(newer)}
	case effects(was):
		return not("it may reach outside the program, so it is not run: " + reaches(older))
	case effects(now):
		return not("it may reach outside the program, so it is not run: " + reaches(newer))
	case was.LeftOut != "":
		return not(string(was.LeftOut))
	case now.LeftOut != "":
		return not(string(now.LeftOut))
	}
	before, after := older.version.Function(key), newer.version.Function(key)
	if before.Signature != after.Signature || !slices.Equal(was.Params, now.Params) {
		return not(fmt.Sprintf("its type changed, from %s to %s", before.Signature, after.Signature))
	}

	c := compared{f: compare.Func{Key: key, Method: was.Recv != ""}, observed: compiler.Observed{Key: key}}
	operands := was.Params
	if was.Recv != "" {
		operands = append([]suggest.Type{{Kind: suggest.Object, Object: was.Recv}}, operands...)
	}
	befores, afters := []compiler.GoFunction{before}, []compiler.GoFunction{after}
	for _, t := range operands {
		if t.Kind != suggest.Object {
			c.f.Operands = append(c.f.Operands, compare.Operand{})
			c.f.Params = append(c.f.Params, t)
			c.observed.Makers, c.observed.MakerValues = append(c.observed.Makers, ""), append(c.observed.MakerValues, 0)
			continue
		}
		maker, ok := sharedMaker(older, newer, t.Object)
		if !ok {
			return not("no one function makes the " + t.Object + " it takes on both sides")
		}
		name := maker.Name
		c.f.Operands = append(c.f.Operands, compare.Operand{Maker: name, N: len(maker.Params)})
		c.f.Params = append(c.f.Params, maker.Params...)
		c.observed.Makers, c.observed.MakerValues = append(c.observed.Makers, name), append(c.observed.MakerValues, len(maker.Params))
		befores, afters = append(befores, older.version.Function(name)), append(afters, newer.version.Function(name))
	}

	// The code is the same where every part of it is known to be, and built
	// with the same of everything else.
	same := older.version.Language == newer.version.Language && slices.Equal(older.version.Others, newer.version.Others)
	var named rttesting.TrialValues
	for i := range befores {
		x, y := befores[i], afters[i]
		same = same && x.Source != "" && x.Source == y.Source
		for _, g := range []compiler.GoFunction{x, y} {
			named.Strings, named.Runes, named.Ints = append(named.Strings, g.Strings...), append(named.Runes, g.Runes...), append(named.Ints, g.Ints...)
		}
	}
	if same {
		return compared{}, &compare.Result{Key: key, Status: compare.SameCode}
	}
	c.f.Keeps = cmp.Or(after.Keeps, before.Keeps)
	slices.Sort(named.Strings)
	slices.Sort(named.Runes)
	slices.Sort(named.Ints)
	named.Strings, named.Runes, named.Ints = slices.Compact(named.Strings), slices.Compact(named.Runes), slices.Compact(named.Ints)
	literals := append(slices.Clone(older.version.Package.Literals), newer.version.Package.Literals...)
	slices.Sort(literals)
	c.f.Values = compiler.InputValues(named, slices.Compact(literals))
	c.f.Values.Wide = true
	return c, nil
}

// sharedMaker is a function that makes a value of the type typ on both sides,
// from the same values: the one the older side would take, or the newer.
func sharedMaker(older, newer comparedSide, typ string) (suggest.Func, bool) {
	for _, side := range []comparedSide{older, newer} {
		maker, ok := side.version.Package.Makers[typ]
		if !ok {
			continue
		}
		was, now := older.funcs[maker.Name], newer.funcs[maker.Name]
		if was.Name == "" || now.Name == "" || was.LeftOut != "" || now.LeftOut != "" || !slices.Equal(was.Params, now.Params) {
			continue
		}
		if older.version.Function(maker.Name).Signature == newer.version.Function(maker.Name).Signature {
			return maker, true
		}
	}
	return suggest.Func{}, false
}

// runCompared builds both sides and runs the functions of run on them.
func runCompared(older, newer *compiler.GoVersion, run []compared, opt compare.Options, at func(i, n int, key string)) ([]compare.Result, error) {
	var observed []compiler.Observed
	var keys []string
	for _, c := range run {
		observed = append(observed, c.observed)
		keys = append(keys, c.f.Key)
		keys = append(keys, slices.DeleteFunc(slices.Clone(c.observed.Makers), func(m string) bool { return m == "" })...)
	}
	newShown := newer.Shown(keys)
	said := slices.DeleteFunc(older.Shown(keys), func(t string) bool { return !slices.Contains(newShown, t) })
	olderRun, err := observe(older, observed, said)
	if err != nil {
		return nil, err
	}
	defer olderRun.Close()
	newerRun, err := observe(newer, observed, said)
	if err != nil {
		return nil, err
	}
	defer newerRun.Close()
	out := make([]compare.Result, len(run))
	for i, c := range run {
		at(i, len(run), c.f.Key)
		out[i] = compare.Run(c.f, olderRun, newerRun, opt)
	}
	at(len(run), len(run), "")
	return out, nil
}

// observe builds the program of the version v and runs it.
func observe(v *compiler.GoVersion, fns []compiler.Observed, said []string) (*compiler.Observer, error) {
	bin, err := v.Build(fns, said)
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
