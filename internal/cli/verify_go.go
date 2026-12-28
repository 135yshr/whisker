package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
	"github.com/135yshr/whisker/pkg/verify"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// newGoRun builds what runs the Go functions a proof read, compiled, to be
// compared with their model. A test stands in Go with a bug planted.
var newGoRun = func(b verify.GoBuild, funcs []*goreader.Func) (verify.GoRun, error) {
	run, err := verify.BuildGoRunner(b, funcs)
	if err != nil {
		return nil, err
	}
	return run, nil
}

// toolchainUnicode answers the unicode.Version of the Go toolchain that
// builds the program, which is not always the one on PATH (see
// compiler.GoRoot).
// A test stands in another version.
var toolchainUnicode = func() (string, error) {
	root, err := compiler.New(nil).GoRoot()
	if err != nil {
		return "", err
	}
	return verify.GoRootUnicode(root)
}

// readAs is a file as it was read, and the file it tests where it is a test
// file read with that one.
type readAs struct{ text, tested []byte }

// compiler is one that reads the file so.
func (r readAs) compiler() *compiler.Compiler {
	c := compiler.New(nil)
	if r.tested != nil {
		c.SetTested(r.tested)
	}
	return c
}

// runCall runs the function fn of source, the program of the file at path
// as it was read, on args (see verify.Report.Raw for raw and
// verify.Report.Runes for runes), built as `whisker run` builds it (see
// compiler.RunCall). A test stands in a run.
var runCall = func(path string, source readAs, fn string, args []string, raw map[string]string, runes map[rune]rune) (string, error) {
	return source.compiler().RunCall(path, source.text, fn, args, raw, runes)
}

// runProperty runs the property fn of source and test, its test file, as they
// were read, on args (see compiler.RunProperty). path is the test file when
// test is not nil. A test stands in a run.
var runProperty = func(path string, source, test []byte, fn string, args []string, raw map[string]string, runes map[rune]rune) (string, error) {
	if test != nil {
		path = inferSourceFile(path)
	}
	return compiler.New(nil).RunProperty(path, source, test, fn, args, raw, runes)
}

// cannotMake says why the arguments of the input of o cannot be made, or
// answers "" when they can, or when no parameter holds a value of a type with
// requires clauses, so that there is nothing to ask. A run that breaks before
// the arguments are made says nothing of the function. It is asked by a run of
// their own, since the function may make a value of the same type itself. One
// that was interrupted leaves o undecided.
func cannotMake(path string, source readAs, fn string, o *outcome) string {
	if !o.rep.ClauseArgs {
		return ""
	}
	return o.whyNotMade(source.compiler().RunArguments(path, source.text, fn, o.rep.Args, o.rep.Raw, o.rep.Runes))
}

// cannotMakeProperty is cannotMake of a property of p.
func cannotMakeProperty(p program, fn string, o *outcome) string {
	if !o.rep.ClauseArgs {
		return ""
	}
	path := p.path
	if p.test != nil {
		path = inferSourceFile(path)
	}
	return o.whyNotMade(compiler.New(nil).RunPropertyArguments(path, p.source, p.test, fn, o.rep.Args, o.rep.Raw, o.rep.Runes))
}

// whyNotMade reads what a run of the arguments alone answered.
func (o *outcome) whyNotMade(said string, err error) string {
	o.interruptedBy(err)
	if err != nil {
		return firstLine(err.Error())
	}
	return firstLine(said)
}

// interruptedBy makes o undecided when err is that a run was interrupted, and
// reports whether it is: what the run would have come to is not known, and
// another run of verify may tell.
func (o *outcome) interruptedBy(err error) bool {
	stopped, ok := errors.AsType[*verify.Interrupted](err)
	if ok {
		o.skipped, o.rep = "", verify.Report{Func: o.rep.Func, Status: verify.Undecided, Detail: stopped.Detail()}
	}
	return ok
}

// propSettings is the seed and the number of inputs that the Go functions of
// every file are compared on, read once, when a Go function is first compared:
// a verify that compares none does not fail on a variable it never uses. A
// seed given with -seed is the one used, and the environment's is not read;
// WHISKER_PROP_COUNT is read either way.
type propSettings struct {
	given *uint64
	// getenv reads the environment the settings are taken from: the
	// process's own when nil (see runEnv).
	getenv func(string) string

	read  bool
	seed  uint64
	count int
	err   error
}

// get reads the settings the first time it is called, and answers them.
func (s *propSettings) get() (seed uint64, count int, err error) {
	if !s.read {
		s.read = true
		s.count, s.err = s.propCount()
		switch {
		case s.err != nil:
		case s.given != nil:
			s.seed = *s.given
		default:
			s.seed, s.err = s.envSeed()
		}
	}
	return s.seed, s.count, s.err
}

// goRunCases is how many inputs the trial of a function that calls Go that is
// not read is given: the cases asked for, or when none are, many more than a
// proof is tried by, since only running it tells anything of it.
func (s *propSettings) goRunCases() int {
	getenv := s.getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	if getenv(rttesting.EnvPropCount) != "" {
		return 0
	}
	return defaultGoRunCases
}

const defaultGoRunCases = 10_000

// propCount is rttesting.PropCount, read from the settings' environment.
func (s *propSettings) propCount() (int, error) {
	if s.getenv == nil {
		return rttesting.PropCount()
	}
	v := s.getenv(rttesting.EnvPropCount)
	if v == "" {
		return rttesting.DefaultPropCount, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("error: the number of cases must be 1 or more, got %q", v)
	}
	return n, nil
}

// envSeed is the seed of the settings' environment, rttesting.FixedSeed when it
// names none.
func (s *propSettings) envSeed() (uint64, error) {
	getenv := s.getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	v := getenv(rttesting.EnvPropSeed)
	if v == "" {
		return rttesting.FixedSeed, nil
	}
	n, err := strconv.ParseUint(v, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("error: the seed must be a non-negative whole number, got %q", v)
	}
	return n, nil
}

// goComparer compares the Go functions the proofs of a file read with their
// model: each once, on inputs drawn as settings say. One program runs them
// all, built in the build directory gp was read in, and built again only for
// a proof that reads a function it was not built for.
type goComparer struct {
	gp       types.GoPackages
	z3       string
	settings *propSettings
	// limit is what the solver is given for a proof (-steps, -timeout): the
	// models are evaluated in it too when it is more than their own (see
	// verify.DiffGoWithin).
	limit verify.Limit

	run      verify.GoRun
	builtFor []*goreader.Func
	compared map[*goreader.Func]*verify.GoMismatch

	// toolchain is the unicode.Version of the Go toolchain, read once (see
	// unicodeOf).
	toolchainRead bool
	toolchain     string
	toolchainErr  error
}

// buildDir is what the compiler's Go packages say of where they were read.
type buildDir interface {
	BuildDir() (string, func(dir string, args ...string) *exec.Cmd)
}

// apply compares the Go functions a proof read, and takes the proof back
// when the model of one of them differs from Go, or when they could not be
// compared: what was proved is a fact about the model, and the model has to
// be Go's. A counterexample stands: a run of the function decides it (see
// confirmInGo). The error is a setting of the inputs that is not valid, which
// stops the whole run.
func (c *goComparer) apply(o *outcome, funcs []*goreader.Func) error {
	// A function that takes a modeled interface is not compared: what it
	// does with the interface is not Go that can be run on its own.
	funcs = slices.DeleteFunc(slices.Clone(funcs), (*goreader.Func).TakesModel)
	if len(funcs) == 0 {
		return nil
	}
	if _, _, err := c.settings.get(); err != nil {
		return err
	}
	var differ []string
	for _, f := range funcs {
		m, err := c.compare(funcs, f)
		if err != nil {
			if o.rep.Status == verify.Proved || o.rep.NoInput {
				if o.interruptedBy(err) {
					return nil
				}
				o.rep = verify.Report{Func: o.rep.Func, Status: verify.Unknown,
					Detail: "the Go functions it reads could not be compared with Go: " + firstLine(err.Error())}
			}
			return nil
		}
		if m != nil {
			o.differs = append(o.differs, m.String())
			differ = append(differ, f.Qualified)
		}
	}
	if len(differ) > 0 && (o.rep.Status == verify.Proved || o.rep.NoInput) {
		o.rep = verify.Report{Func: o.rep.Func, Status: verify.Unknown,
			Detail: fmt.Sprintf("its proof rests on the model of %s, which differs from Go", strings.Join(differ, ", "))}
	}
	return nil
}

// unicodeOf takes the proof back when it rests on the tables of the unicode
// package (see verify.VC.Unicode) and the Go toolchain's are of another
// version: what was proved holds of a Go that classifies and maps runes as the
// tables do, and Go's tables change with each version of Unicode. The
// toolchain's version is read once.
func (c *goComparer) unicodeOf(o *outcome, version string) {
	if version == "" || o.rep.Status != verify.Proved && !o.rep.NoInput {
		return
	}
	if !c.toolchainRead {
		c.toolchainRead = true
		c.toolchain, c.toolchainErr = toolchainUnicode()
	}
	switch {
	case c.toolchainErr != nil:
		o.rep = verify.Report{Func: o.rep.Func, Status: verify.Unknown,
			Detail: fmt.Sprintf("its proof rests on the tables of Unicode %s, and the Go toolchain's version of Unicode could not be read: %s", version, firstLine(c.toolchainErr.Error()))}
	case c.toolchain != version:
		o.rep = verify.Report{Func: o.rep.Func, Status: verify.Unknown,
			Detail: fmt.Sprintf("its proof rests on the tables of Unicode %s, and the Go toolchain's are of Unicode %s, so what was proved may not hold of the program Go builds", version, c.toolchain)}
	}
}

// compare compares f, one of funcs, building the program for them first
// when it was not built for f.
func (c *goComparer) compare(funcs []*goreader.Func, f *goreader.Func) (*verify.GoMismatch, error) {
	if m, ok := c.compared[f]; ok {
		return m, nil
	}
	if !slices.Contains(c.builtFor, f) {
		all := slices.Clone(c.builtFor)
		for _, g := range funcs {
			if !slices.Contains(all, g) {
				all = append(all, g)
			}
		}
		run, err := c.build(all)
		if err != nil {
			return nil, err
		}
		c.run, c.builtFor = run, all
	}
	seed, count, err := c.settings.get()
	if err != nil {
		return nil, err
	}
	m, err := verify.DiffGoWithin(f, c.run, c.z3, seed, count, c.limit)
	if err != nil {
		return nil, err
	}
	if c.compared == nil {
		c.compared = map[*goreader.Func]*verify.GoMismatch{}
	}
	c.compared[f] = m
	return m, nil
}

// build builds the program for funcs.
func (c *goComparer) build(funcs []*goreader.Func) (verify.GoRun, error) {
	bd, ok := c.gp.(buildDir)
	if !ok {
		return nil, errors.New("the Go packages were not read in a build directory")
	}
	dir, goCmd := bd.BuildDir()
	if dir == "" {
		return nil, errors.New("the Go packages were not read in a build directory")
	}
	return newGoRun(verify.GoBuild{Dir: dir, Go: goCmd}, funcs)
}

// confirmInGo runs each function of source, the file at path as it was
// read, that reads Go, and has a counterexample, on it, built as `whisker run` builds it but with none of
// the effects of the file's top level (see compiler.RunCall): the counterexample
// is one only if the run breaks too, on a contract or a defect. One the run
// does not break, or that could not be run, is unknown.
func confirmInGo(path string, source readAs, order []*ast.FuncStmt, outcomes map[string]*outcome) {
	confirmByRun(path, source, order, outcomes, false)
}

// confirmByRun is confirmInGo, for every function with a counterexample when
// all is set: prove refuses a theorem only on a counterexample a run broke on.
func confirmByRun(path string, source readAs, order []*ast.FuncStmt, outcomes map[string]*outcome, all bool) {
	for _, fn := range order {
		o := outcomes[fn.Name]
		if o != nil && o.ran != nil && o.rep.Status == verify.Counterexample && o.err == nil && o.skipped == "" {
			o.rep, o.run = o.ran.rep, o.ran.run
			continue
		}
		if o == nil || o.err != nil || o.skipped != "" || o.rep.Status != verify.Counterexample || o.found || len(o.reads) == 0 && !all {
			continue
		}
		call := showCall(fn.Name, o.rep.Args, o.rep.Raw, o.rep.Runes)
		said, err := runCall(path, source, fn.Name, o.rep.Args, o.rep.Raw, o.rep.Runes)
		switch {
		case o.interruptedBy(err):
		case err != nil:
			o.rep = verify.Report{Func: fn.Name, Status: verify.Unknown, InGo: o.rep.InGo,
				Detail: fmt.Sprintf("the solver found %s, which breaks %s, but a run of %s in Go could not be made to confirm it: %s",
					verify.Found(o.rep.Detail), o.rep.Violates, call, firstLine(err.Error()))}
		case said == "":
			o.rep = verify.Report{Func: fn.Name, Status: verify.Unknown,
				Detail: fmt.Sprintf("the solver found %s, which breaks %s, but a run of %s in Go returns, so it is not reported as a counterexample",
					verify.Found(o.rep.Detail), o.rep.Violates, call)}
		case strings.Contains(said, "contract violated: "+fn.Name+" requires "):
			// The run never got to the function's body: the input is one the
			// function is not given.
			o.rep = verify.Report{Func: fn.Name, Status: verify.Unknown,
				Detail: fmt.Sprintf("the solver found %s, which breaks %s, but a run of %s in Go stops on the requires of %s, which the input does not satisfy there, so it is not reported as a counterexample",
					verify.Found(o.rep.Detail), o.rep.Violates, call, fn.Name)}
		default:
			if why := cannotMake(path, source, fn.Name, o); o.rep.Status == verify.Undecided {
				continue
			} else if why != "" {
				o.rep = verify.Report{Func: fn.Name, Status: verify.Unknown,
					Detail: fmt.Sprintf("the solver found %s, which breaks %s, but the arguments of %s cannot be made (%s), so it is not reported as a counterexample",
						verify.Found(o.rep.Detail), o.rep.Violates, call, why)}
				continue
			}
			o.run = firstLine(said)
		}
	}
}

// showCall writes a call of fn on args as the user is shown it: a placeholder
// for bytes (see verify.Report.Raw), an argument or inside one, is the bytes,
// quoted, and one for a Rune that is no code point (see verify.Report.Runes)
// is the number it is, as the counterexample shows it.
func showCall(fn string, args []string, raw map[string]string, runes map[rune]rune) string {
	return fmt.Sprintf("%s(%s)", fn, strings.Join(shownArgs(args, raw, runes), ", "))
}

// shownArgs are args as showCall shows them.
func shownArgs(args []string, raw map[string]string, runes map[rune]rune) []string {
	shown := make([]string, len(args))
	for i, a := range args {
		for placeholder, value := range raw {
			a = strings.ReplaceAll(a, strconv.Quote(placeholder), strconv.Quote(value))
		}
		for placeholder, value := range runes {
			a = strings.ReplaceAll(a, token.QuoteRune(placeholder), strconv.Itoa(int(value)))
		}
		shown[i] = a
	}
	return shown
}

// firstLine is the first line of s.
func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}
