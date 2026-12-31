package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/cleanup"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/gopkg"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/suggest"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// suggestMemory is how many MiB a run of suggest may hold before it is ended.
const suggestMemory = 2048

// suggestArgs are what the command line of suggest says.
type suggestArgs struct {
	path  string
	names []string
	write string
	seed  *uint64
	count int
	// code asks for the code of the claims that held, of the functions named.
	code bool
}

func parseSuggestArgs(args []string) (suggestArgs, error) {
	out := suggestArgs{}
	value := func(i *int, name string) (string, bool, error) {
		a := args[*i]
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v, true, nil
		}
		if a != name {
			return "", false, nil
		}
		if *i+1 >= len(args) {
			return "", false, fmt.Errorf("error: %s needs a value", name)
		}
		*i++
		return args[*i], true, nil
	}
	for i := 0; i < len(args); i++ {
		if args[i] == "-code" {
			out.code = true
			continue
		}
		if v, ok, err := value(&i, "-write"); err != nil {
			return out, err
		} else if ok {
			out.write = v
			continue
		}
		if v, ok, err := value(&i, "-seed"); err != nil {
			return out, err
		} else if ok {
			n, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				return out, fmt.Errorf("error: -seed must be a non-negative whole number, got %q", v)
			}
			out.seed = &n
			continue
		}
		if v, ok, err := value(&i, "-prop-count"); err != nil {
			return out, err
		} else if ok {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return out, fmt.Errorf("error: -prop-count must be 1 or more, got %q", v)
			}
			out.count = n
			continue
		}
		switch {
		case strings.HasPrefix(args[i], "-"):
			return out, fmt.Errorf("error: Unknown flag for suggest: %s", args[i])
		case out.path == "":
			out.path = args[i]
		default:
			out.names = append(out.names, args[i])
		}
	}
	if out.path == "" {
		return out, errors.New("error: Please specify the import path of a Go package")
	}
	if out.code && len(out.names) == 0 {
		return out, errors.New("error: -code takes the name of a function: -write puts the code of every claim in a file")
	}
	if out.write != "" && !strings.HasSuffix(out.write, dialect.Whisker.Ext) {
		return out, fmt.Errorf("error: -write takes the name of a %s file, got %q", dialect.Whisker.Ext, out.write)
	}
	return out, nil
}

func runSuggestCommand(args []string) {
	cleanup.OnInterrupt()
	if err := suggestContracts(os.Stdout, errOut, "", args); err != nil {
		report(errOut, err)
		os.Exit(1)
	}
}

// suggestContracts is `whisker suggest`: it writes candidate contracts for
// the functions of a Go package, tries each on generated inputs, and prints
// those that held and those a few inputs broke. Nothing it says is proved, and
// no solver is asked. The package is read as a file in dir would read it, ""
// for the working directory.
func suggestContracts(out, notes io.Writer, dir string, args []string) error {
	a, err := parseSuggestArgs(args)
	if err != nil {
		return err
	}
	settings := &propSettings{given: a.seed}
	seed, _, err := settings.get()
	if err != nil {
		return err
	}
	if a.count == 0 {
		a.count = goRunCases
	}
	// The package is read, and the claims are checked, as those of a file of
	// this directory would be: the one -write names, or one here.
	src := a.write
	if src == "" {
		src = filepath.Join(dir, "suggest"+dialect.Whisker.Ext)
	}
	src, err = filepath.Abs(src)
	if err != nil {
		return err
	}
	if a.write != "" {
		if _, statErr := os.Lstat(a.write); !errors.Is(statErr, fs.ErrNotExist) {
			return fmt.Errorf("error: %s already exists, and suggest does not write over a file", a.write)
		}
		if info, statErr := os.Stat(filepath.Dir(src)); statErr != nil || !info.IsDir() {
			return fmt.Errorf("error: Cannot write %s: there is no directory %s", a.write, filepath.Dir(src))
		}
	}
	if first, _, _ := strings.Cut(a.path, "/"); strings.Contains(first, ".") && moduleAbove(filepath.Dir(src)) == "" {
		return fmt.Errorf("error: No go.mod in %s or above it. suggest reads %s as your module has it: run it in a module that requires the package (go mod init, then go get %s)", filepath.Dir(src), a.path, a.path)
	}

	c := compiler.New(nil)
	c.SetTrialMemory(suggestMemory)
	// Which version of the package's module was read is said, as check says it.
	var modules moduleNotes
	c.OnGoModules(func(read []compiler.GoModule) { modules.say(notes, read) })
	pkg, err := c.GoFunctions(src, a.path)
	if err != nil {
		return fmt.Errorf("error: Cannot read the Go package %q: %s", a.path, strings.TrimPrefix(err.Error(), "error: "))
	}
	funcs, err := pickFuncs(a.path, pkg.Funcs, a.names)
	if err != nil {
		return err
	}

	result := suggest.Result{Path: a.path, Seed: seed, Count: a.count, Code: a.code}
	asked := map[string]bool{}
	for _, f := range funcs {
		asked[f.Key()] = true
	}
	var all [][]suggest.Candidate
	var tried []suggest.Func
	for _, f := range pkg.Funcs {
		if f.LeftOut != "" {
			if asked[f.Key()] {
				result.LeftOut = append(result.LeftOut, f)
			}
			continue
		}
		cands := suggest.Candidates(pkg, f)
		// A claim of two functions is shown when either is asked for.
		if !asked[f.Key()] {
			cands = slices.DeleteFunc(cands, func(c suggest.Candidate) bool { return !asked[c.Partner] })
			if len(cands) == 0 {
				continue
			}
		}
		all = append(all, cands)
		tried = append(tried, f)
	}
	if len(tried) == 0 {
		result.Write(out)
		return fmt.Errorf("error: %s has no function suggest can try", a.path)
	}
	suggest.Unique(all)

	trials, dropped, err := tryCandidates(c, compiler.Suggestions{Path: src, Seed: seed, Count: a.count, Literals: pkg.Literals, Skip: skipImplied(all)}, all)
	var code *goreader.InitCode
	if errors.As(err, &code) {
		why := ""
		if code.Why != "" {
			why = "\nerror: it does more than give the variables of the package their values: " + code.Why
		}
		return fmt.Errorf("error: %s (%s) has initialization code, which suggest does not run: no function of %s is tried%s", code.Pkg, code.At, a.path, why)
	}
	if err != nil {
		return err
	}
	for i, f := range tried {
		if dropped[i] != "" {
			fmt.Fprintf(notes, "note: %s is left out: %s\n", f.Key(), dropped[i])
			f.LeftOut = suggest.NotChecked
			result.LeftOut = append(result.LeftOut, f)
			continue
		}
		t := suggest.Tried{Func: f, Candidates: all[i]}
		for _, cand := range all[i] {
			t.Trials = append(t.Trials, trialOfClaim(cand.Name, trials))
		}
		result.Tried = append(result.Tried, t)
	}
	slices.SortStableFunc(result.LeftOut, func(a, b suggest.Func) int { return strings.Compare(a.Key(), b.Key()) })
	result.Write(out)

	if a.write == "" {
		return nil
	}
	// What `whisker check` makes its inputs from, whatever -seed said of
	// these.
	checkSeed, _, err := (&propSettings{}).get()
	if err != nil {
		return err
	}
	passes, err := passingCheck(c, src, result, checkSeed)
	if err != nil {
		return err
	}
	text := result.File(passes)
	if text == "" {
		fmt.Fprintf(notes, "note: there is no claim to write, so %s is not made\n", a.write)
		return nil
	}
	return writeNewFile(a.write, text)
}

// skipImplied is the Skip of a run of all: a claim is not tried when a wider
// one of the same function held.
func skipImplied(all [][]suggest.Candidate) func(string, *compiler.ContractTrials) bool {
	claims := map[string]suggest.Candidate{}
	for _, group := range all {
		for _, c := range group {
			claims[c.Name] = c
		}
	}
	return func(name string, so *compiler.ContractTrials) bool {
		return slices.ContainsFunc(claims[name].Wider, func(wider string) bool {
			// One skipped had a wider one hold in turn.
			return so.Skipped[wider] || suggest.Classify(claims[wider], trialOfClaim(wider, so)) == suggest.Held
		})
	}
}

// passingCheck says which of the claims of result that held are passed on the
// inputs `whisker check` makes, which are not those suggest makes: a file
// written is one check passes.
func passingCheck(c *compiler.Compiler, src string, result suggest.Result, seed uint64) (func(string) bool, error) {
	kept := result.Kept()
	if len(kept) == 0 {
		return func(string) bool { return true }, nil
	}
	c.SetGoRunCases(goRunCases)
	trials, err := c.TryContracts(src, []byte(result.Program(kept)), kept, seed, rttesting.DefaultPropCount)
	if err != nil {
		return nil, fmt.Errorf("error: Cannot try the claims to write: %s", strings.TrimPrefix(err.Error(), "error: "))
	}
	return func(name string) bool {
		t, ok := trials.Trials[name]
		return ok && t.Outcome == rttesting.TrialPassed
	}, nil
}

// writeNewFile writes text to path, which must not exist.
func writeNewFile(path, text string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("error: %s already exists, and suggest does not write over a file", path)
	}
	if err != nil {
		return fmt.Errorf("error: Cannot write %s: %w", path, err)
	}
	_, err = f.WriteString(text)
	if failed := errors.Join(err, f.Close()); failed != nil {
		return fmt.Errorf("error: Cannot write %s: %w", path, failed)
	}
	return nil
}

// pickFuncs are the functions of funcs that names asks for, all of them for no
// name, in the order of funcs. A method is asked for by its type and its name,
// as `Version.LessThan`.
func pickFuncs(path string, funcs []suggest.Func, names []string) ([]suggest.Func, error) {
	if len(names) == 0 {
		return funcs, nil
	}
	exported := make([]string, len(funcs))
	for i, f := range funcs {
		exported[i] = f.Key()
	}
	want := map[string]bool{}
	for _, name := range names {
		pick, candidates := gopkg.Match(name, exported)
		if pick == "" {
			hint := ""
			if len(candidates) == 0 {
				candidates = checker.Nearest(name, exported)
			}
			if len(candidates) > 0 {
				hint = "; did you mean " + strings.Join(candidates, " or ") + "?"
			}
			return nil, fmt.Errorf("error: %s has no exported function %s%s", path, name, hint)
		}
		want[pick] = true
	}
	return slices.DeleteFunc(slices.Clone(funcs), func(f suggest.Func) bool { return !want[f.Key()] }), nil
}

// tryCandidates tries the candidates of each function, those of all, in one
// program. When that program cannot be made, each function's are made alone,
// and dropped says why for one whose are not.
func tryCandidates(c *compiler.Compiler, run compiler.Suggestions, all [][]suggest.Candidate) (*compiler.ContractTrials, []string, error) {
	try := func(groups [][]suggest.Candidate) (*compiler.ContractTrials, error) {
		run.Groups = nil
		for _, g := range groups {
			var group []string
			for _, cand := range g {
				group = append(group, cand.Name)
			}
			run.Groups = append(run.Groups, group)
		}
		run.Source = []byte(suggest.Program(slices.Concat(groups...)))
		return c.TrySuggestions(run)
	}
	dropped := make([]string, len(all))
	trials, err := try(all)
	if err == nil {
		return trials, dropped, nil
	}
	// No program that links such a package is run, one of a function alone
	// neither.
	var code *goreader.InitCode
	if errors.As(err, &code) {
		return nil, nil, err
	}
	trials = &compiler.ContractTrials{Trials: map[string]rttesting.ContractTrial{}, Skipped: map[string]bool{}}
	made := 0
	var first error
	for i, group := range all {
		one, err := try([][]suggest.Candidate{group})
		if err != nil {
			first = errors.Join(first, err)
			dropped[i], _, _ = strings.Cut(err.Error(), "\n")
			continue
		}
		made++
		mergeTrials(trials, one)
	}
	if made == 0 {
		return nil, nil, first
	}
	return trials, dropped, nil
}

// mergeTrials puts what from holds into to.
func mergeTrials(to, from *compiler.ContractTrials) {
	for name, t := range from.Trials {
		to.Trials[name] = t
	}
	for name := range from.Skipped {
		to.Skipped[name] = true
	}
	if to.NotTried == nil {
		to.NotTried = from.NotTried
	} else {
		for name, why := range from.NotTried {
			to.NotTried[name] = why
		}
	}
	if to.Interrupted == nil {
		to.Interrupted = from.Interrupted
	} else {
		for name, why := range from.Interrupted {
			to.Interrupted[name] = why
		}
	}
}

// trialOfClaim is what trials says of the candidate name.
func trialOfClaim(name string, trials *compiler.ContractTrials) suggest.Trial {
	if trials.Skipped[name] {
		return suggest.Trial{Skipped: true}
	}
	if stopped := trials.Interrupted[name]; stopped != nil {
		return suggest.Trial{Undecided: stopped.Why}
	}
	if why := trials.NotTried[name]; why != "" {
		return suggest.Trial{Not: why}
	}
	t, ok := trials.Trials[name]
	if !ok {
		return suggest.Trial{Not: "no run of it gave a result"}
	}
	out := suggest.Trial{Cases: t.Cases, Broken: t.Broken, Stops: t.Stops, Slow: t.Slow}
	if t.Stop != nil {
		out.StopArgs, out.StopSaid = t.Stop.Args, t.Stop.Message
	}
	out.Grouped, out.Shapes = t.Grouped, t.Shapes
	for _, e := range t.Examples {
		out.Examples = append(out.Examples, suggest.Example{Args: e.Args, Argv: e.Argv, Gives: e.Gives, Of: e.Of})
	}
	// A claim few inputs met the requires of is told by their count; any other
	// reason it was not tried is said.
	if t.Outcome == rttesting.TrialError || t.Outcome == rttesting.TrialSkipped && !strings.HasPrefix(t.Message, "too few valid inputs") {
		out.Not = t.Message
	}
	return out
}

// moduleAbove is the directory of the nearest go.mod at dir or above it, and
// "" when there is none.
func moduleAbove(dir string) string {
	for {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
