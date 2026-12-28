package cli

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/diag"
	"github.com/135yshr/whisker/pkg/token"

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
	limit          verify.Limit
	settings       *propSettings
	stdout, stderr io.Writer

	status, verified int
	// unread is set when a file could not be read as a program.
	unread bool
	// atRun counts the contracts reported as checked only when they run.
	atRun int
	// typesAtRun are the types counted in it, each with its file.
	typesAtRun                 map[string]bool
	refused, refusedProperties bool
	// unreachable is set when -strict refuses a branch no input reaches.
	unreachable bool
	// info is what the checker knows of the program being verified, prog.
	info *checker.TypeInfo
	prog *ast.Program
	// inTestFile reports whether a statement of prog is one of a test file.
	inTestFile func(ast.Stmt) bool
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
	// inTestFile reports whether a statement of prog is one of a test file.
	inTestFile func(ast.Stmt) bool
	// own reports whether a statement of prog is one this program is read to
	// report, and not one reported with the file it is of.
	own func(ast.Stmt) bool
}

// typeReport says how a type with requires clauses is reported.
type typeReport struct {
	// file is the one that declares the type.
	file string
	// makers answers whether what a statement makes of the type is reported
	// here; nil for every statement.
	makers func(ast.Stmt) bool
	// onlyUnproved prints nothing where all of those are proved.
	onlyUnproved bool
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
		v.failParse(perrs, diag.File(u.source, string(source)))
		return nil
	}
	if u.listed {
		var opts []checker.Option
		if isTestFile(u.source) {
			opts = append(opts, checker.WithTestFile())
		}
		every := func(*ast.StructStmt) typeReport { return typeReport{file: u.source} }
		inTestFile := func(ast.Stmt) bool { return isTestFile(u.source) }
		p := program{path: u.source, source: source, prog: prog, inTestFile: inTestFile, own: func(ast.Stmt) bool { return true }}
		ok, verr := v.verify(p, v.target, every, opts...)
		if verr != nil || !ok {
			return verr
		}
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
		v.failParse(perrs, func(file string) (string, bool) {
			if file == u.test {
				return string(test), true
			}
			return string(source), file == u.source
		})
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
	// What was proved of the file alone is proved again where a property rests
	// on it: a name the test file declares, that of a builtin say, is what the
	// functions of the file call too.
	// The types of the file itself are reported with it, but for what the test
	// file, or a property proved here, makes of them: that is reported here,
	// when it is not proved.
	types := func(ks *ast.StructStmt) typeReport {
		if !fromSource[ks] {
			return typeReport{file: u.test}
		}
		here := func(s ast.Stmt) bool {
			fn, isFunc := s.(*ast.FuncStmt)
			return !fromSource[s] || isFunc && target(fn)
		}
		return typeReport{file: u.source, makers: here, onlyUnproved: true}
	}
	inTestFile := func(s ast.Stmt) bool { return !fromSource[s] }
	p := program{path: u.test, source: source, test: test, prog: prog, inTestFile: inTestFile, own: inTestFile}
	_, err = v.verify(p, target, types, checker.WithTestFile())
	return err
}

// target reports whether fn is one of what verify proves: a property, or a
// pure function with a contract or that makes a value of a type with requires
// clauses, or with -strict any pure function.
func (v *verification) target(fn *ast.FuncStmt) bool {
	return verify.IsProperty(fn) || !fn.Effect && (v.strict || hasContract(fn) ||
		!v.runByTests(fn) && len(verify.Makes(v.prog, v.info, fn)) > 0)
}

// fail reports an error of a file that cannot be verified.
func (v *verification) fail(err error) {
	report(v.stderr, err)
	v.status = 1
}

// failParse reports the syntax errors of a file, with their lines.
func (v *verification) failParse(errs []*whisker.ParseError, source func(string) (string, bool)) {
	at := func(e *whisker.ParseError) token.Position { return e.Pos }
	v.fail(errors.New(diag.Lines(errs, at, source)))
	v.unread = true
}

// verify proves the functions of p that target answers, and reports them and
// the types with requires clauses, each as reported says. ok is false when p
// does not check. The error is one that stops the whole run.
func (v *verification) verify(p program, target func(*ast.FuncStmt) bool, reported func(*ast.StructStmt) typeReport, opts ...checker.Option) (ok bool, err error) {
	if v.strict {
		opts = append(opts, checker.WithStrict())
	}
	// A program that imports Go has the packages read as a build reads
	// them, since what it calls cannot be checked without. When they
	// cannot be read the file fails, and says why.
	gp, release, gerr := compiler.New(nil).GoPackages(p.prog, p.path)
	if gerr != nil {
		v.fail(gerr)
		return false, nil
	}
	if gp != nil {
		opts = append(opts, checker.WithGoPackages(gp), checker.WithGoMemberErrors())
	}
	// The packages are kept until the proofs are done: the Go functions
	// they read are built where they were read, to be compared.
	info, terrs := checker.New(opts...).Check(p.prog)
	if len(terrs) > 0 {
		release()
		at := func(e *checker.TypeError) token.Position { return e.Pos }
		source := func(file string) (string, bool) {
			if p.test != nil && file == p.path {
				return string(p.test), true
			}
			// A test file is checked with the file it tests.
			return string(p.source), p.test != nil || file == p.path
		}
		fmt.Fprintln(v.stderr, diag.Lines(terrs, at, source))
		v.status = 1
		v.unread = true
		return false, nil
	}
	v.info, v.prog, v.inTestFile = info, p.prog, p.inTestFile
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
	cmp := &goComparer{gp: gp, z3: v.z3, settings: v.settings, limit: v.limit}
	// A run of a function of a test file is made of that file alone.
	source := p.source
	if p.test != nil {
		source = p.test
	}
	var tryFirst func(*ast.FuncStmt, *outcome)
	if v.try {
		tryFirst = func(fn *ast.FuncStmt, o *outcome) { tryBeforeProving(p.path, source, fn, o, v.settings, v.limit) }
	}
	confirm := func(fn *ast.FuncStmt, o *outcome) {
		confirmInGo(p.path, source, []*ast.FuncStmt{fn}, map[string]*outcome{fn.Name: o})
	}
	outcomes, fatal := verifyAll(p.prog, info, order, v.z3, v.limit, cmp, confirm, tryFirst)
	release()
	if fatal != nil {
		fmt.Fprintln(v.stderr, fatal)
		return false, fatal
	}
	confirmInGo(p.path, source, functions, outcomes)
	confirmProperties(p, order, outcomes, v.try)
	if v.try {
		runCandidates(p.path, source, functions, outcomes)
		if err := tryUnproved(p.path, source, functions, outcomes, v.settings, v.limit); err != nil {
			report(v.stderr, err)
			return false, err
		}
	}
	// A requirement ID may be that of a clause of a type.
	named := slices.Clone(order)
	for _, stmt := range p.prog.Stmts {
		if ks, isStruct := stmt.(*ast.StructStmt); isStruct && len(ks.Requires) > 0 {
			named = append(named, ks.ClauseFunc())
		}
	}
	for _, fn := range order {
		v.print(fn, named, outcomes[fn.Name])
	}
	for _, stmt := range p.prog.Stmts {
		if ks, isStruct := stmt.(*ast.StructStmt); isStruct && len(ks.Requires) > 0 {
			v.reportType(ks, named, outcomes, reported(ks))
		}
	}
	v.reportUnproved(p)
	return true, nil
}

// reportUnproved names the contracts of p that no proof is asked of, so that
// none passes unsaid: that of an effect fn, which is checked when it runs, and
// that of a function declared inside another, which is not translated. The
// second is a skip as any other: a function at the top level is proved, so
// -strict refuses it.
func (v *verification) reportUnproved(p program) {
	own := &ast.Program{}
	for _, stmt := range p.prog.Stmts {
		if p.own(stmt) {
			own.Stmts = append(own.Stmts, stmt)
		}
	}
	top := map[*ast.FuncStmt]bool{}
	for _, stmt := range own.Stmts {
		if fn, ok := stmt.(*ast.FuncStmt); ok {
			top[fn] = true
		}
	}
	fns, order := guardFuncs(own)
	for _, name := range order {
		fn := fns[name]
		switch {
		case !hasContract(fn):
		case fn.Effect:
			fmt.Fprintf(v.stdout, "not proved: %s (an effect fn: its contract is checked only when it runs)\n", name)
			v.atRun++
			v.verified++
		case !top[fn]:
			fmt.Fprintf(v.stdout, "skipped: %s (it is declared inside another function: declare it at the top level to have its contract proved)\n", name)
			v.verified++
			if v.strict {
				v.status, v.refused = 1, true
			}
		}
	}
}

// label is how the report names fn.
func label(fn *ast.FuncStmt) string {
	if verify.IsProperty(fn) {
		return "property " + fn.Name
	}
	return fn.Name
}

// runByTests reports whether fn is a function `whisker test` runs that verify
// does not prove: a test, a fuzz target or an example. Those are names of a
// test file only: elsewhere a function of such a name is like any other.
func (v *verification) runByTests(fn *ast.FuncStmt) bool {
	if !v.inTestFile(fn) {
		return false
	}
	p := dialect.Whisker.Prefixes
	for _, prefix := range []string{p.Test, p.Fuzz, p.Output} {
		if prefix != "" && dialect.HasPrefix(fn.Name, prefix) {
			return true
		}
	}
	return false
}

// reportType reports what became of ks, a struct with requires clauses: its
// clauses by themselves, and then the pure functions that make a value of it,
// which all have to be proved. What else makes one is checked only when it
// runs, and is named as such.
func (v *verification) reportType(ks *ast.StructStmt, named []*ast.FuncStmt, outcomes map[string]*outcome, how typeReport) {
	stdout := v.stdout
	ofType := func(name string) []*outcome {
		var out []*outcome
		for _, key := range slices.Sorted(maps.Keys(outcomes)) {
			if o := outcomes[key]; o.typ != nil && o.typ.Name == name {
				out = append(out, o)
			}
		}
		return out
	}
	// effects are those of atRun that are an effect fn, and no test.
	var makers, atRun, effects []string
	// made is what became of the makers: what the type is reported as rests
	// on them.
	var made []*outcome
	// failed and skipped are the first maker that is not proved.
	failed, skipped := "", ""
	maker := func(name, called string, of ...*outcome) {
		makers = append(makers, name)
		if len(of) == 0 {
			// The clauses of a generic type that nothing verified uses are
			// proved at no type.
			skipped = orElse(skipped, called+", which makes one, is skipped")
		}
		for _, o := range of {
			if o != nil {
				made = append(made, o)
			}
			switch {
			case o == nil || o.err != nil:
				failed = orElse(failed, called+", which makes one, is not proved")
			case o.skipped != "":
				skipped = orElse(skipped, called+", which makes one, is skipped")
			case o.rep.Status == verify.Counterexample:
				failed = orElse(failed, called+", which makes one, has a counterexample")
			case o.rep.Status != verify.Proved:
				failed = orElse(failed, called+", which makes one, is "+o.notProved())
			}
		}
	}
	for _, stmt := range v.prog.Stmts {
		if how.makers != nil && !how.makers(stmt) || !slices.Contains(verify.Makes(v.prog, v.info, stmt), ks.Name) {
			// A clause of another type may make one.
			continue
		}
		switch s := stmt.(type) {
		case *ast.FuncStmt:
			switch {
			case s.Effect || v.runByTests(s):
				atRun = append(atRun, s.Name)
				if !v.runByTests(s) {
					effects = append(effects, s.Name)
				}
			default:
				maker(s.Name, s.Name, outcomes[s.Name])
			}
		case *ast.StructStmt:
			if len(s.Requires) > 0 {
				maker("the clauses of "+s.Name, "a clause of "+s.Name, ofType(s.Name)...)
			}
		default:
			atRun = append(atRun, fmt.Sprintf("the top level (line %d)", s.Pos().Line))
		}
	}

	label := "type " + ks.Name
	own := ofType(ks.Name)
	if how.onlyUnproved {
		// The clauses themselves are reported with their own file.
		// What an effect fn of the test file makes is checked only when it
		// runs, though what the file itself makes is proved.
		if len(effects) > 0 && v.countAtRun(how.file, ks.Name) {
			fmt.Fprintf(stdout, "not proved: %s (made in %s, an effect fn of the test file: its clauses are checked only when it runs)\n", label, strings.Join(effects, ", "))
		}
		if failed == "" && skipped == "" {
			return
		}
		own = nil
	}
	v.verified++
	first := func(match func(*outcome) bool) *outcome {
		if i := slices.IndexFunc(own, match); i >= 0 {
			return own[i]
		}
		return nil
	}
	skip := func(why string) {
		fmt.Fprintf(stdout, "skipped: %s (%s)\n", label, why)
		if v.strict {
			v.status, v.refused = 1, true
		}
	}
	stopped := first(func(o *outcome) bool { return o.skipped == "" && o.rep.Status == verify.Counterexample })
	unproved := first(func(o *outcome) bool { return o.skipped == "" && o.rep.Status != verify.Proved })
	untranslated := first(func(o *outcome) bool { return o.skipped != "" })
	broke := first(func(o *outcome) bool { return o.err != nil })
	switch {
	case broke != nil:
		v.fail(broke.err)
	case stopped != nil:
		lines := counterexampleLines(ks.ClauseFunc(), named, stopped)
		lines[0] = fmt.Sprintf("counterexample: %s (%s)", label, stopped.rep.Detail)
		fmt.Fprintln(stdout, strings.Join(lines, "\n  "))
		v.status = 1
	case unproved != nil:
		word := "unknown"
		if unproved.rep.Status == verify.Undecided {
			word = "undecided"
		}
		fmt.Fprintf(stdout, "%s: %s (%s)\n", word, label, unproved.rep.Detail)
		v.status = 1
	case untranslated != nil:
		skip(untranslated.skipped)
	case len(own) == 0 && !how.onlyUnproved:
		skip("it is generic, and nothing verified makes or reads a value of it to prove its clauses at")
	case failed != "":
		fmt.Fprintf(stdout, "unknown: %s (%s)\n", label, failed)
		v.status = 1
	case skipped != "":
		// As a skipped function: not proved, and a failure under -strict.
		fmt.Fprintf(stdout, "unknown: %s (%s)\n", label, skipped)
		if v.strict {
			v.status, v.refused = 1, true
		}
	default:
		fmt.Fprintf(stdout, "proved: %s\n", label)
		if len(makers) == 0 {
			fmt.Fprintln(stdout, "  no pure function of its file makes one: only that its clauses do not stop is proved")
		} else {
			fmt.Fprintf(stdout, "  made in %s\n", strings.Join(makers, ", "))
		}
	}
	var models []string
	for _, o := range slices.Concat(own, made) {
		for _, m := range o.models {
			if !slices.Contains(models, m) {
				models = append(models, m)
			}
		}
	}
	printModels(stdout, models)
	if len(atRun) > 0 {
		v.countAtRun(how.file, ks.Name)
		fmt.Fprintf(stdout, "  checked when it runs, not proved: %s\n", strings.Join(atRun, ", "))
	}
}

// countAtRun counts the clauses of a type of file as checked only when they run,
// and answers whether they were not yet.
func (v *verification) countAtRun(file, name string) bool {
	key := file + "\x00" + name
	if v.typesAtRun[key] {
		return false
	}
	if v.typesAtRun == nil {
		v.typesAtRun = map[string]bool{}
	}
	v.typesAtRun[key] = true
	v.atRun++
	return true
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
	case o.rep.Status == verify.Undecided:
		fmt.Fprintf(stdout, "undecided: %s (%s)\n", label(fn), o.rep.Detail)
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
	if o.skipped == "" && o.err == nil {
		printModels(stdout, o.models)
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
	v.printDeadBranches(o)
}

// printDeadBranches reports the branches of the function of o that no input
// reaches, which -strict refuses. Nothing is said of them where o is skipped,
// where no input meets the requires, which is reported as such, or where the
// model of a Go function read differs from it, nor where z3 was interrupted at
// o itself.
func (v *verification) printDeadBranches(o *outcome) {
	if o.v == nil || o.err != nil || o.skipped != "" || o.rep.NoInput || o.rep.Status == verify.Undecided || len(o.differs) > 0 {
		return
	}
	dead, err := o.v.DeadBranches(v.z3, v.limit, o.rep.Status == verify.Proved)
	if stopped, ok := errors.AsType[*verify.Interrupted](err); ok {
		err = fmt.Errorf("error: whether an input reaches each branch of %s is not known: %s", o.rep.Func, stopped.Detail())
	}
	if err != nil {
		v.fail(err)
		return
	}
	for _, d := range dead {
		fmt.Fprintf(v.stdout, "unreachable: %s:%d: %s (no input reaches it)\n", d.Pos.File, d.Pos.Line, d.Branch)
		if v.strict {
			v.status, v.unreachable = 1, true
		}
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
		case o.interruptedBy(err):
		case err != nil:
			if found {
				unconfirmed(fmt.Sprintf("a run of %s could not be made to confirm it: %s", call, firstLine(err.Error())))
			}
		case said == "":
			if found {
				unconfirmed(fmt.Sprintf("the property holds when %s is run, so it is not reported as a counterexample", call))
			}
		default:
			if why := cannotMakeProperty(p, fn.Name, o); o.rep.Status == verify.Undecided {
				continue
			} else if why != "" {
				if found {
					unconfirmed(fmt.Sprintf("the arguments of %s cannot be made (%s), so it is not reported as a counterexample", call, why))
				}
				continue
			}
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

// orElse is a, or b when a is empty.
func orElse(a, b string) string {
	if a == "" {
		return b
	}
	return a
}
