package cli

import (
	"bytes"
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
	"github.com/135yshr/whisker/pkg/link"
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
		listed[realPath(f)] = true
	}
	var units []verifyUnit
	at := map[string]int{}
	add := func(u verifyUnit) {
		key := realPath(u.source)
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
				add(verifyUnit{source: src, test: f, listed: listed[realPath(src)]})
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
	modules *moduleNotes
	// builds are the programs verified so far that import Go, or may be part
	// of one that does (see sameGo).
	builds []built
	// units is how many files the run reports on.
	units          int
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
	// tried counts those reported as tried and not proved, for the Go that
	// they call.
	tried int
	// typesAtRun are the types counted in it, each with its file.
	typesAtRun                 map[string]bool
	refused, refusedProperties bool
	// unreachable is set when -strict refuses a branch no input reaches.
	unreachable bool
	// files are those read, and said what was said to be wrong with them.
	files reader
	said  map[string]bool
	// imports is set when a file verified imports another.
	imports bool
	// info is what the checker knows of the program being verified, prog.
	info *checker.TypeInfo
	prog *ast.Program
	// inTestFile reports whether a statement of prog is one of a test file.
	inTestFile func(ast.Stmt) bool
}

// withImports is units and, after them, one for each file they import that is
// not one of them: what a file rests on is always verified with it, and whether
// it is does not depend on what the command line names. A file that cannot be
// read as a program is left for its own unit to report.
func (v *verification) withImports(units []verifyUnit) []verifyUnit {
	at := map[string]int{}
	for i, u := range units {
		at[realPath(u.source)] = i
	}
	for _, u := range units {
		paths := []string{u.source}
		if u.test != "" {
			paths = append(paths, u.test)
		}
		read, err := v.files.program(paths...)
		if err != nil {
			continue
		}
		if len(read.imported) > 0 && !v.imports {
			v.imports = true
			// Each file asks again what those it imports ask.
			v.limit = v.limit.Remembering()
		}
		for _, imported := range read.imported {
			key := realPath(imported.source)
			if i, ok := at[key]; ok {
				units[i].listed = true
				continue
			}
			at[key] = len(units)
			units = append(units, imported)
		}
	}
	return units
}

// withImported is files and, after them, those they import.
func withImported(files []string) []string {
	var units []verifyUnit
	for _, f := range files {
		units = append(units, verifyUnit{source: f})
	}
	var out []string
	for _, u := range (&verification{}).withImports(units) {
		out = append(out, u.source)
	}
	return out
}

// program is what verify reads at once: a file, or a file and its test file.
type program struct {
	// path is the file read, the test file when there is one, and source
	// what the file under test, or the only file, holds.
	path   string
	source []byte
	// test is the test file read with source, nil when there is none.
	test []byte
	*linked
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
	// by is set to the file reported on where the type is one of a file it
	// imports.
	by string
	// inTest is set where the makers are those of a test file.
	inTest bool
}

// reader reads files as programs, each with the files it imports.
type reader struct {
	// read are the bytes of each file read, by where it is.
	read map[string][]byte
	// links is where each path of a file read, or of an import in one, led.
	links map[string]string
}

// realPath is where the file at path is, with no symbolic link in it.
func realPath(path string) string {
	at := absPath(path)
	if whole, err := filepath.EvalSymlinks(at); err == nil {
		return whole
	}
	return at
}

// changed is a file that is not as it was read, or a path that leads to another, "" for none. A run made to
// confirm a counterexample reads the files that a program imports again.
func (r *reader) changed() string {
	for _, path := range slices.Sorted(maps.Keys(r.read)) {
		if text, err := os.ReadFile(path); err != nil || !bytes.Equal(text, r.read[path]) {
			return path
		}
	}
	for _, path := range slices.Sorted(maps.Keys(r.links)) {
		if realPath(path) != r.links[path] {
			return path
		}
	}
	return ""
}

// file is the bytes of the file at path, as they were when it was first read.
func (r *reader) file(path string) ([]byte, error) {
	at := realPath(path)
	if text, ok := r.read[at]; ok {
		return text, nil
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if r.read == nil {
		r.read, r.links = map[string][]byte{}, map[string]string{}
	}
	r.read[at], r.links[absPath(path)] = text, at
	if prog, errs := whisker.Parse(string(text), path); len(errs) == 0 {
		for _, s := range prog.Stmts {
			if f, ok := s.(*ast.FetchStmt); ok && !f.Go {
				to := filepath.Join(filepath.Dir(at), filepath.FromSlash(f.Path)+dialect.Whisker.Ext)
				r.links[to] = realPath(to)
			}
		}
	}
	return text, nil
}

// unreadable is a file that cannot be read.
type unreadable struct {
	path string
	err  error
}

func (e *unreadable) Error() string { return e.err.Error() }

// badSource are the errors of files that cannot be read as one program, said
// with their lines.
type badSource struct {
	said string
	// of is what is wrong, whatever the files are called by.
	of string
}

// newBadSource is errs, said with the lines of source.
func newBadSource[E error](errs []E, at func(E) token.Position, source func(string) (string, bool)) *badSource {
	bad := &badSource{said: diag.Lines(errs, at, source)}
	for _, e := range errs {
		bad.of += atRealPath(at(e), e) + "\n"
	}
	return bad
}

// atRealPath is err, said of pos, whatever its file is called by.
func atRealPath(pos token.Position, err error) string {
	return realPath(pos.File) + ": " + strings.ReplaceAll(err.Error(), pos.File, "")
}

func (e *badSource) Error() string { return e.said }

// linked is a program read, with the files it was read of.
type linked struct {
	prog *ast.Program
	// roots are the statements of the files read without an import, one list a
	// file, and imported the files the others import, as they are shown.
	roots    [][]ast.Stmt
	imported []verifyUnit
	// source is the text of a file, by the name it is shown by.
	source func(file string) (string, bool)
}

// program reads the files at paths, a file or a file and its test file, with
// all they import, as one program. The error is an *unreadable or a *badSource.
func (r *reader) program(paths ...string) (*linked, error) {
	texts := map[string]string{}
	out := &linked{source: func(file string) (string, bool) {
		text, ok := texts[file]
		return text, ok
	}}
	var perrs []*whisker.ParseError
	parse := func(path, name string) (*ast.Program, error) {
		text, err := r.file(path)
		if err != nil {
			return nil, &unreadable{name, err}
		}
		texts[name] = string(text)
		prog, errs := whisker.Parse(string(text), name)
		perrs = append(perrs, errs...)
		return prog, nil
	}
	syntax := func() error {
		at := func(e *whisker.ParseError) token.Position { return e.Pos }
		return newBadSource(perrs, at, out.source)
	}
	var roots []link.Root
	for _, path := range paths {
		prog, err := parse(path, path)
		if err != nil {
			return nil, err
		}
		if len(perrs) == 0 && len(roots) > 0 {
			under := roots[0].Prog.Stmts
			prog.Stmts = compiler.JoinTest(under, prog.Stmts)[len(under):]
		}
		roots = append(roots, link.Root{Path: path, Name: path, Prog: prog})
	}
	if len(perrs) > 0 {
		return nil, syntax()
	}
	prog, errs, err := link.Program(roots, func(path, name string) (*ast.Program, error) {
		if realPath(name) != path {
			out.imported = append(out.imported, verifyUnit{source: path, listed: true}) // reached by a link
		} else {
			out.imported = append(out.imported, verifyUnit{source: name, listed: true})
		}
		prog, err := parse(path, name)
		if err == nil && len(perrs) > 0 {
			err = syntax()
		}
		if err == nil && imports(path, prog, paths[0]) {
			// Read already, and what is imported is verified all the same.
			out.imported = append(out.imported, verifyUnit{source: paths[0], listed: true})
		}
		return prog, err
	})
	if err != nil {
		return nil, err
	}
	if len(errs) > 0 {
		at := func(e *link.Error) token.Position { return e.Pos }
		return nil, newBadSource(errs, at, out.source)
	}
	out.prog = prog
	for _, root := range roots {
		out.roots = append(out.roots, root.Prog.Stmts)
	}
	return out, nil
}

// imports reports whether prog, the file at path, imports the one at to.
func imports(path string, prog *ast.Program, to string) bool {
	return slices.ContainsFunc(prog.Stmts, func(s ast.Stmt) bool {
		f, ok := s.(*ast.FetchStmt)
		return ok && !f.Go && realPath(filepath.Join(filepath.Dir(path), filepath.FromSlash(f.Path)+dialect.Whisker.Ext)) == realPath(to)
	})
}

// unit verifies one file and, after it, the properties of its test file. The
// error is one that stops the whole run, which has been reported.
//
// What a file imports is part of the program it is read as, and a proof that
// rests on it proves it again there; it is reported with its own file alone, a
// unit of its own, so that nothing said of a file depends on what imports it.
func (v *verification) unit(u verifyUnit) error {
	if u.listed {
		read, err := v.read(u.source)
		if read == nil {
			return err
		}
		var opts []checker.Option
		if isTestFile(u.source) {
			opts = append(opts, checker.WithTestFile())
		}
		types := func(ks *ast.StructStmt) typeReport {
			if read.prog.Imported[ks] {
				return typeReport{file: ks.Token.Pos.File, makers: read.own, onlyUnproved: true, by: u.source}
			}
			return typeReport{file: u.source}
		}
		target := func(fn *ast.FuncStmt) bool { return read.own(fn) && v.target(fn) }
		inTestFile := func(ast.Stmt) bool { return isTestFile(u.source) }
		p := program{path: u.source, source: read.text(u.source), linked: read, inTestFile: inTestFile, own: read.own}
		ok, verr := v.verify(p, target, types, opts...)
		if verr != nil || !ok {
			return verr
		}
	}
	if u.test == "" {
		return nil
	}
	// The checker rewrites what it reads, so the file is parsed again.
	read, err := v.read(u.source, u.test)
	if read == nil {
		return err
	}
	fromSource := map[ast.Stmt]bool{}
	for _, s := range read.roots[0] {
		fromSource[s] = true
	}
	// The properties of the file itself are reported with it, when it was
	// asked for; otherwise they are part of what its test file runs.
	target := func(fn *ast.FuncStmt) bool {
		switch {
		case read.prog.Imported[fn]:
			return false
		case fromSource[fn]:
			return !u.listed && verify.IsProperty(fn)
		}
		return v.target(fn)
	}
	inTestFile := func(s ast.Stmt) bool { return !fromSource[s] && !read.prog.Imported[s] }
	// What was proved of the file alone is proved again where a property rests
	// on it: a name the test file declares, that of a builtin say, is what the
	// functions of the file call too.
	// The types of the file itself are reported with it, but for what the test
	// file, or a property proved here, makes of them: that is reported here,
	// when it is not proved.
	types := func(ks *ast.StructStmt) typeReport {
		if inTestFile(ks) {
			return typeReport{file: u.test}
		}
		here := func(s ast.Stmt) bool {
			fn, isFunc := s.(*ast.FuncStmt)
			return inTestFile(s) || isFunc && target(fn)
		}
		how := typeReport{file: ks.Token.Pos.File, makers: here, onlyUnproved: true, inTest: true}
		if read.prog.Imported[ks] {
			how.by = u.test
		}
		return how
	}
	p := program{path: u.test, source: read.text(u.source), test: read.text(u.test), linked: read, inTestFile: inTestFile, own: inTestFile}
	_, err = v.verify(p, target, types, checker.WithTestFile())
	return err
}

// text is the text of a file, by the name it is shown by.
func (l *linked) text(file string) []byte {
	text, _ := l.source(file)
	return []byte(text)
}

// own reports whether s is of a file read without an import.
func (l *linked) own(s ast.Stmt) bool { return !l.prog.Imported[s] }

// read is reader.program, which reports what is wrong with the files: it is nil
// then, and the error is one that stops the whole run.
func (v *verification) read(paths ...string) (*linked, error) {
	read, err := v.files.program(paths...)
	if bad, ok := errors.AsType[*unreadable](err); ok {
		cannotRead(v.stderr, bad.path, bad.err)
		return nil, err
	}
	if err != nil {
		of := err.Error()
		if bad, ok := errors.AsType[*badSource](err); ok {
			of = bad.of
		}
		v.failSource(err.Error(), of)
		return nil, nil
	}
	return read, nil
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

// failSource reports what is wrong with the text of a file. A file is read with
// each that imports it, and what is wrong with it is said once: of is what is
// wrong, whatever the file is called by.
func (v *verification) failSource(said, of string) {
	v.status, v.unread = 1, true
	if !v.said[of] {
		fmt.Fprintln(v.stderr, said)
	}
	v.saying(of)
}

func (v *verification) saying(said string) {
	if v.said == nil {
		v.said = map[string]bool{}
	}
	v.said[said] = true
}

// built is a program verified and the Go it was built with: the file read, the
// test file when there is one, and the files it imports, by where they are.
type built struct {
	path, shown string
	// tested is the file that path tests, where the two were read together.
	tested  string
	imports []verifyUnit
	deps    map[string]string
	// reports says that something of the file was proved, tried or named in
	// the report: a file of which nothing is says nothing that could be
	// false of another build.
	reports bool
}

// builtWith records what p was built with (see compiler.GoDeps).
func (v *verification) builtWith(p program, deps map[string]string) {
	b := built{path: realPath(p.path), shown: p.path, imports: p.imported, deps: deps}
	if p.test != nil {
		b.tested = realPath(inferSourceFile(p.path))
	}
	v.builds = append(v.builds, b)
}

// sameGo refuses a run where a file was proved with other Go than a program it
// is part of is built with. What is proved of a file that is imported, or
// tested, is proved in a build of its own, with the versions that build settles
// on; the program that imports it has all their Go in one build, which may
// settle on others, and then runs what nothing was proved of.
func (v *verification) sameGo() {
	alone := map[string]built{}
	for _, b := range v.builds {
		if b.tested == "" {
			alone[b.path] = b
		}
	}
	for _, whole := range v.builds {
		var parts []string
		for _, u := range whole.imports {
			parts = append(parts, realPath(u.source))
		}
		if whole.tested != "" {
			parts = append(parts, whole.tested)
		}
		for _, at := range parts {
			part, ok := alone[at]
			if !ok || !part.reports {
				continue // unread, which has failed the run, or nothing said of it
			}
			if why := differentGo(part.shown, part.deps, whole.shown, whole.deps); why != nil {
				v.fail(why)
				// The report says proved, so it says this too.
				fmt.Fprintf(v.stdout, "not proved for %s: %s (other Go)\n", whole.shown, part.shown)
			}
		}
	}
}

// differentGo says why what is proved of the file part, built with the packages
// deps, is not proved of the program whole, built with those of wholeDeps, or
// nil when it has each of them from the same place.
func differentGo(part string, deps map[string]string, whole string, wholeDeps map[string]string) error {
	for _, pkg := range slices.Sorted(maps.Keys(deps)) {
		other, ok := wholeDeps[pkg]
		if ok && other == deps[pkg] {
			continue
		}
		if !ok {
			other = "nothing"
		}
		return fmt.Errorf("error: %s is proved with other Go than %s is built with: the package %s is from %s for %s, and from %s for %s, so what is proved of %s is not proved of the program\n"+
			"error: have both read one version: require it in go.mod, or name it with the same @version in each file",
			part, whole, pkg, deps[pkg], part, other, whole, part)
	}
	return nil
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
		v.unread = true
		return false, nil
	}
	if gp != nil {
		opts = append(opts, checker.WithGoPackages(gp), checker.WithGoMemberErrors())
	}
	v.modules.say(v.stderr, compiler.GoModulesRead(gp))
	v.builtWith(p, compiler.GoDeps(gp))
	build, verified := len(v.builds)-1, v.verified
	// The packages are kept until the proofs are done: the Go functions
	// they read are built where they were read, to be compared.
	info, terrs := checker.New(opts...).Check(p.prog)
	if len(terrs) > 0 {
		release()
		at := func(e *checker.TypeError) token.Position { return e.Pos }
		terrs = slices.DeleteFunc(terrs, func(e *checker.TypeError) bool {
			of := atRealPath(e.Pos, e)
			said := v.said[of]
			v.saying(of)
			return said
		})
		v.status, v.unread = 1, true
		if len(terrs) > 0 {
			fmt.Fprintln(v.stderr, diag.Lines(terrs, at, p.linked.source))
		}
		return false, nil
	}
	v.info, v.prog, v.inTestFile = info, p.prog, p.inTestFile
	stdout, stderr := v.stdout, v.stderr
	defer func() { v.stdout, v.stderr = stdout, stderr }()
	out := &shownWriter{p: p, to: stdout}
	if v.units > 1 {
		out.header = "in " + p.path + ":\n"
	}
	v.stdout, v.stderr = out, &shownWriter{p: p, to: stderr}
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
	// A function is run in the program it was proved in: one of a test file
	// with the file it tests.
	source := readAs{text: p.source}
	if p.test != nil {
		source = readAs{text: p.test, tested: p.source}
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
		if err := tryProperties(p, order, outcomes, v.settings); err != nil {
			report(v.stderr, err)
			return false, err
		}
	}
	skipNewlyUnknown(outcomes)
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
	v.builds[build].reports = v.verified > verified || slices.ContainsFunc(p.prog.Stmts, func(s ast.Stmt) bool {
		ks, isStruct := s.(*ast.StructStmt)
		return isStruct && len(ks.Requires) > 0 && p.own(s)
	})
	return true, nil
}

// newlyUnknown says that o is one skipNewlyUnknown reports as skipped.
func (o *outcome) newlyUnknown() bool {
	// One z3 was interrupted at is not this: it is undecided, as anything is.
	return o.newly && !o.held && o.err == nil && o.skipped == "" && o.rep.Status == verify.Unknown && !o.rep.NoInput && len(o.differs) == 0
}

// skipNewlyUnknown reports as skipped what translates something that was left
// out before (see verify.Verification.Newly) and is not decided, so it does not
// start to fail. A counterexample, of the solver or of a run, stands, and so
// does a model that differs from Go, which is a mistake to see. So does a
// requires that no input meets, which is decided and is a mistake too.
func skipNewlyUnknown(outcomes map[string]*outcome) {
	for _, o := range outcomes {
		if o != nil && o.newlyUnknown() {
			o.skipped = orElse(o.rep.Detail, "it is not decided")
		}
	}
}

// shownWriter writes what is said of p with the names of the files it imports
// as p writes them (see ast.Program.Shown). Each write is a whole line. header,
// when set, is written before the first: where more than one file is reported,
// it says which the lines after it are of, since two files can declare the
// same names.
type shownWriter struct {
	p      program
	to     io.Writer
	header string
}

func (w *shownWriter) Write(b []byte) (int, error) {
	if w.header != "" {
		if _, err := io.WriteString(w.to, w.header); err != nil {
			return 0, err
		}
		w.header = ""
	}
	if _, err := io.WriteString(w.to, w.p.prog.Shown(w.p.path, string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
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
		reportedOn := how.file
		if how.by != "" {
			reportedOn += " by " + how.by
		}
		if !how.inTest && len(atRun) > 0 && v.countAtRun(reportedOn, ks.Name) {
			fmt.Fprintf(stdout, "not proved: %s (made in %s: its clauses are checked only when it runs)\n", label, strings.Join(atRun, ", "))
		}
		if how.inTest && len(effects) > 0 && v.countAtRun(reportedOn, ks.Name) {
			fmt.Fprintf(stdout, "not proved: %s (made in %s, an effect fn of the test file: its clauses are checked only when it runs)\n", label, strings.Join(effects, ", "))
		}
		if len(ks.TypeParams) == 0 {
			own = nil
		}
		// Those of a generic type are proved at the types it is used at, which
		// are here.
		own = slices.DeleteFunc(own, func(o *outcome) bool {
			return o.err == nil && o.skipped == "" && o.rep.Status == verify.Proved
		})
		if failed == "" && skipped == "" && len(own) == 0 {
			return
		}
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
	case o.held && (o.skipped != "" || o.rep.Status == verify.Unknown):
		fmt.Fprintf(stdout, "not proved: %s (%s)\n", label(fn), orElse(o.skipped, o.rep.Detail))
		v.tried++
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
				Detail: fmt.Sprintf("the solver found %s, which breaks %s, but %s", verify.Found(o.rep.Detail), o.rep.Violates, why)}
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
