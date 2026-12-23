package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

// verifyUnit is a file to verify, with the test file read for its properties.
type verifyUnit struct {
	// source is the file under test, or a test file that has none.
	source string
	// test is the test file of source, "" when none is read.
	test string
	// listed is whether source was asked for. When it was not, the test
	// file alone was named, and source is read for what it declares.
	listed bool
}

// pairTests pairs each test file of files with the file it tests, as
// `whisker test` does: foo_test.wsk with foo.wsk. A test file is read only
// when it is one of files, and one with no file to test is verified on its
// own. The units are in the order their first file is in.
func pairTests(files []string) []verifyUnit {
	listed := map[string]bool{}
	for _, f := range files {
		listed[filepath.Clean(f)] = true
	}
	var units []verifyUnit
	at := map[string]int{}
	add := func(u verifyUnit) {
		key := filepath.Clean(u.source)
		i, ok := at[key]
		switch {
		case !ok:
			at[key] = len(units)
			units = append(units, u)
		default:
			units[i].listed = units[i].listed || u.listed
			if u.test != "" {
				units[i].test = u.test
			}
		}
	}
	for _, f := range files {
		if isTestFile(f) {
			src := inferSourceFile(f)
			if info, err := os.Stat(src); err == nil && !info.IsDir() {
				add(verifyUnit{source: src, test: f, listed: listed[filepath.Clean(src)]})
				continue
			}
		}
		add(verifyUnit{source: f, listed: true})
	}
	return units
}

// isTestFile reports whether path names a test file.
func isTestFile(path string) bool {
	return strings.HasSuffix(filepath.Base(path), "_test"+dialect.Whisker.Ext)
}

// verification is one run of verify.
type verification struct {
	z3             string
	strict, try    bool
	timeout        time.Duration
	settings       *propSettings
	stdout, stderr io.Writer

	status, verified           int
	refused, refusedProperties bool
}

// program is what verify reads at once: a file, or a file and its test file.
type program struct {
	// path is the file read, the test file when there is one, and source
	// what the file under test, or the only file, holds.
	path   string
	source []byte
	// test is the test file read with source, nil when there is none.
	test []byte
	prog *ast.Program
}

// unit verifies one file and, after it, the properties of its test file. The
// error is one that stops the whole run, which has been reported.
func (v *verification) unit(u verifyUnit) error {
	source, err := os.ReadFile(u.source)
	if err != nil {
		cannotRead(v.stderr, u.source, err)
		return err
	}
	prog, perrs := whisker.Parse(string(source), u.source)
	if len(perrs) > 0 {
		for _, e := range perrs {
			v.fail(e)
		}
		return nil
	}
	// What the pass over the file alone found of its functions, which the
	// pass over the two does not prove again.
	var known map[string]*outcome
	if u.listed {
		var opts []checker.Option
		if isTestFile(u.source) {
			opts = append(opts, checker.WithTestFile())
		}
		done, ok, verr := v.verify(program{path: u.source, source: source, prog: prog}, nil, v.target, opts...)
		if verr != nil || !ok {
			return verr
		}
		known = done
	}
	if u.test == "" {
		return nil
	}
	test, err := os.ReadFile(u.test)
	if err != nil {
		cannotRead(v.stderr, u.test, err)
		return err
	}
	// The checker rewrites what it reads, so the file is parsed again.
	prog, perrs = whisker.Parse(string(source), u.source)
	tests, terrs := whisker.Parse(string(test), u.test)
	if perrs = append(perrs, terrs...); len(perrs) > 0 {
		for _, e := range perrs {
			v.fail(e)
		}
		return nil
	}
	fromSource := map[ast.Stmt]bool{}
	for _, s := range prog.Stmts {
		fromSource[s] = true
	}
	prog.Stmts = compiler.JoinTest(prog.Stmts, tests.Stmts)
	// The properties of the file itself are reported with it, when it was
	// asked for; otherwise they are part of what its test file runs.
	target := func(fn *ast.FuncStmt) bool {
		if fromSource[fn] {
			return !u.listed && verify.IsProperty(fn)
		}
		return v.target(fn)
	}
	_, _, err = v.verify(program{path: u.test, source: source, test: test, prog: prog}, known, target, checker.WithTestFile())
	return err
}

// target reports whether fn is one of what verify proves: a property, or a
// pure function with a contract, or with -strict any pure function.
func (v *verification) target(fn *ast.FuncStmt) bool {
	return verify.IsProperty(fn) || !fn.Effect && (v.strict || hasContract(fn))
}

// fail reports an error of a file that cannot be verified.
func (v *verification) fail(err error) {
	report(v.stderr, err)
	v.status = 1
}

// verify proves the functions of p that target answers, and reports them. It
// answers what became of each function read, and false when p does not check.
// The error is one that stops the whole run.
func (v *verification) verify(p program, known map[string]*outcome, target func(*ast.FuncStmt) bool, opts ...checker.Option) (done map[string]*outcome, ok bool, err error) {
	if v.strict {
		opts = append(opts, checker.WithStrict())
	}
	// A program that imports Go has the packages read as a build reads
	// them, since what it calls cannot be checked without. When they
	// cannot be read the file fails, and says why.
	gp, release, gerr := compiler.New(nil).GoPackages(p.prog, p.path)
	if gerr != nil {
		v.fail(gerr)
		return nil, false, nil
	}
	if gp != nil {
		opts = append(opts, checker.WithGoPackages(gp), checker.WithGoMemberErrors())
	}
	// The packages are kept until the proofs are done: the Go functions
	// they read are built where they were read, to be compared.
	info, terrs := checker.New(opts...).Check(p.prog)
	if len(terrs) > 0 {
		release()
		for _, e := range terrs {
			fmt.Fprintln(v.stderr, e)
		}
		v.status = 1
		return nil, false, nil
	}
	var order, functions []*ast.FuncStmt
	for _, stmt := range p.prog.Stmts {
		fn, ok := stmt.(*ast.FuncStmt)
		if !ok || !target(fn) {
			continue
		}
		order = append(order, fn)
		if !verify.IsProperty(fn) {
			functions = append(functions, fn)
		}
	}
	v.verified += len(order)
	cmp := &goComparer{gp: gp, z3: v.z3, settings: v.settings, timeout: v.timeout}
	outcomes, fatal := verifyAll(p.prog, info, order, v.z3, v.timeout, cmp, known)
	release()
	if fatal != nil {
		fmt.Fprintln(v.stderr, fatal)
		return nil, false, fatal
	}
	// A run of a function of a test file is made of that file alone.
	source := p.source
	if p.test != nil {
		source = p.test
	}
	confirmInGo(p.path, source, functions, outcomes)
	confirmProperties(p, order, outcomes, v.try)
	if v.try {
		runCandidates(p.path, source, functions, outcomes)
		if err := tryUnproved(p.path, source, functions, outcomes, v.settings); err != nil {
			report(v.stderr, err)
			return nil, false, err
		}
	}
	for _, fn := range order {
		v.print(fn, order, outcomes[fn.Name])
	}
	return outcomes, true, nil
}

// label is how the report names fn.
func label(fn *ast.FuncStmt) string {
	if verify.IsProperty(fn) {
		return "property " + fn.Name
	}
	return fn.Name
}

// print reports what became of fn, one of order.
func (v *verification) print(fn *ast.FuncStmt, order []*ast.FuncStmt, o *outcome) {
	stdout := v.stdout
	switch {
	case o.err != nil:
		fmt.Fprintln(v.stderr, o.err)
		v.status = 1
	case o.skipped != "":
		fmt.Fprintf(stdout, "skipped: %s (%s)\n", label(fn), o.skipped)
		// A function with no contract has nothing that a skip would leave
		// unproved, so its skip is only reported. A property is all
		// something to prove.
		switch {
		case v.strict && verify.IsProperty(fn):
			v.status, v.refusedProperties = 1, true
		case v.strict && hasContract(fn):
			v.status, v.refused = 1, true
		}
	case o.rep.Status == verify.Proved:
		fmt.Fprintf(stdout, "proved: %s\n", label(fn))
	case o.rep.Status == verify.Counterexample:
		for i, line := range counterexampleLines(fn, order, o) {
			if i > 0 {
				line = "  " + line
			}
			fmt.Fprintln(stdout, line)
		}
		v.status = 1
	default:
		fmt.Fprintf(stdout, "unknown: %s (%s)\n", label(fn), o.rep.Detail)
		v.status = 1
	}
	// What a run on generated inputs found, or that none was made.
	if o.err == nil && o.trial != "" {
		fmt.Fprintf(stdout, "  %s\n", o.trial)
	}
	// What the proof rests on in Go is said whatever became of it.
	if o.skipped == "" && o.err == nil && len(o.reads) > 0 {
		fmt.Fprintf(stdout, "  reads Go: %s\n", strings.Join(o.reads, ", "))
	}
	// So is what it rests on of a Go function that calls itself.
	switch {
	case o.skipped != "" || o.err != nil || o.induction == "":
	case o.measure == "":
		fmt.Fprintf(stdout, "  a lemma of %s\n", o.induction)
	default:
		fmt.Fprintf(stdout, "  a lemma of %s, by induction on %s\n", o.induction, o.measure)
	}
	if o.skipped == "" && o.err == nil && len(o.lemmas) > 0 {
		fmt.Fprintf(stdout, "  uses lemmas: %s\n", strings.Join(o.lemmas, ", "))
	}
	for _, d := range o.differs {
		fmt.Fprintf(stdout, "  differs from Go: %s\n", d)
	}
}

// confirmProperties runs each property of order that has a counterexample on
// it, as `whisker test` runs a property: the counterexample is one only if the
// property fails there. With try set, so is one that is unknown with an input
// the solver found and could not confirm.
func confirmProperties(p program, order []*ast.FuncStmt, outcomes map[string]*outcome, try bool) {
	for _, fn := range order {
		o := outcomes[fn.Name]
		if o == nil || o.err != nil || o.skipped != "" || !verify.IsProperty(fn) {
			continue
		}
		found := o.rep.Status == verify.Counterexample
		candidate := try && o.rep.Status == verify.Unknown && len(o.rep.Args) > 0 && len(o.rep.Args) == len(fn.Params)
		if !found && !candidate {
			continue
		}
		shown := shownArgs(o.rep.Args, o.rep.Raw, o.rep.Runes)
		call := fmt.Sprintf("%s(%s)", fn.Name, strings.Join(shown, ", "))
		said, err := runProperty(p.path, p.source, p.test, fn.Name, o.rep.Args, o.rep.Raw, o.rep.Runes)
		unconfirmed := func(why string) {
			o.rep = verify.Report{Func: fn.Name, Status: verify.Unknown,
				Detail: fmt.Sprintf("the solver found %s, which breaks %s, but %s", o.rep.Detail, o.rep.Violates, why)}
		}
		switch {
		case err != nil:
			if found {
				unconfirmed(fmt.Sprintf("a run of %s could not be made to confirm it: %s", call, firstLine(err.Error())))
			}
		case said == "":
			if found {
				unconfirmed(fmt.Sprintf("the property holds when %s is run, so it is not reported as a counterexample", call))
			}
		default:
			if candidate {
				detail := make([]string, len(shown))
				for i, param := range fn.Params {
					detail[i] = param.Name + " = " + shown[i]
				}
				o.rep = verify.Report{Func: fn.Name, Status: verify.Counterexample, Detail: strings.Join(detail, ", "),
					Violates: o.rep.Violates, Args: o.rep.Args, Raw: o.rep.Raw, Runes: o.rep.Runes}
			}
			o.run = firstLine(said)
		}
	}
}
