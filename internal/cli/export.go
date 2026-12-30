package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/link"
	"github.com/135yshr/whisker/pkg/scope"
	"github.com/135yshr/whisker/pkg/types"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

// exportFormats are the formats `export` can write.
var exportFormats = []string{"lean", "go"}

func runExportCommand(args []string) {
	os.Exit(runExport(args, os.Stdout, errOut))
}

// runExport writes the pure functions of a file in another language: as Lean,
// with the theorems their contracts state, or as a Go package for a Go module
// to import. It answers the exit status.
func runExport(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, "error: Please say which format to export to (%s)\n", strings.Join(exportFormats, ", "))
		return 1
	}
	format := args[0]
	if format == "go" {
		return runExportGo(args[1:], stderr)
	}
	if format != "lean" {
		fmt.Fprintf(stderr, "error: Cannot export to %q: the formats are %s\n", format, strings.Join(exportFormats, ", "))
		return 1
	}

	var file, out string
	for i := 1; i < len(args); i++ {
		switch {
		case args[i] == "-o":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "error: -o needs a file name")
				return 1
			}
			i++
			out = args[i]
		case strings.HasPrefix(args[i], "-o="):
			out = strings.TrimPrefix(args[i], "-o=")
		case strings.HasPrefix(args[i], "-"):
			fmt.Fprintf(stderr, "error: Unknown flag for export: %s\n", args[i])
			return 1
		case file != "":
			fmt.Fprintln(stderr, "error: export takes one file")
			return 1
		default:
			file = args[i]
		}
	}
	if file == "" {
		fmt.Fprintln(stderr, "error: Please specify a .wsk file")
		return 1
	}

	res, ok := exportLean(file, stderr)
	if !ok {
		return 1
	}
	if out != "" {
		if err := os.WriteFile(out, []byte(res.Source), 0o644); err != nil {
			fmt.Fprintf(stderr, "error: Cannot write %s: %v\n", out, err)
			return 1
		}
		return 0
	}
	// A destination that cannot take the whole file leaves a partial one, which
	// must not pass for an export that worked.
	if _, err := fmt.Fprint(stdout, res.Source); err != nil {
		fmt.Fprintf(stderr, "error: Cannot write the Lean file: %v\n", err)
		return 1
	}
	return 0
}

// exportLean writes a file's pure functions and their contracts as Lean,
// telling stderr what was skipped and why nothing could be written. ok is
// false when there is nothing to show for it.
func exportLean(file string, stderr io.Writer) (res *leanexport.Result, ok bool) {
	ex, release, ok := exportLeanKeeping(file, stderr)
	release()
	return ex.res, ok
}

// leanExport is a file export lean wrote: what it wrote, the bytes of the
// file it read, the program as it was parsed and checked, and the Go packages
// it was checked with.
type leanExport struct {
	res    *leanexport.Result
	source []byte
	prog   *ast.Program
	info   *checker.TypeInfo
	gp     types.GoPackages
	// under are the bytes of the file that source, a test file, tests, when
	// the two were read as one, and nil otherwise.
	under []byte
	// files are the bytes of every file read, and imports says that the
	// program is of files that others import too.
	files   *reader
	imports bool
}

// errSaid is an error that stderr was told already.
var errSaid = errors.New("said")

// leanProgram reads the program of the file at path with the files it imports,
// and with the file it tests, as verify does, when it is a test file that holds
// a property or names what that file declares: foo.wsk for foo_test.wsk, whose
// bytes under is, nil when it is not read. A name of foo.wsk may stand for a
// builtin, and be read as the builtin without it. The error is one said to
// stderr.
//
// A program that imports Go is not joined: prove would build the two from
// less than it read.
func leanProgram(files *reader, path string, stderr io.Writer) (read *linked, under []byte, err error) {
	readAll := func(paths ...string) (*linked, error) {
		whole, readErr := files.program(paths...)
		if bad, ok := errors.AsType[*unreadable](readErr); ok {
			cannotRead(stderr, bad.path, bad.err)
			return nil, errSaid
		}
		if readErr != nil {
			fmt.Fprintln(stderr, readErr)
			return nil, errSaid
		}
		return whole, nil
	}
	read, err = readAll(path)
	if err != nil || !isTestFile(path) {
		return read, nil, err
	}
	src := inferSourceFile(path)
	if info, statErr := os.Stat(src); statErr != nil || info.IsDir() {
		return read, nil, nil
	}
	under, err = files.file(src)
	if err != nil {
		cannotRead(stderr, src, err)
		return nil, nil, errSaid
	}
	property := slices.ContainsFunc(read.roots[0], func(s ast.Stmt) bool {
		fn, isFunc := s.(*ast.FuncStmt)
		return isFunc && verify.IsProperty(fn)
	})
	tested, perrs := whisker.Parse(string(under), src)
	if len(perrs) > 0 && !property {
		return read, nil, nil
	}
	if len(perrs) > 0 {
		writeParseErrors(stderr, perrs, src, under)
		return nil, nil, errSaid
	}
	named := namedIn(path, read, link.TopNames(tested))
	if !property && len(named) == 0 {
		return read, nil, nil
	}
	both, err := readAll(src, path)
	if err != nil {
		return nil, nil, err
	}
	if slices.ContainsFunc(both.prog.Stmts, func(s ast.Stmt) bool {
		f, is := s.(*ast.FetchStmt)
		return is && f.Go
	}) {
		if i := slices.IndexFunc(named, builtins.Known); i >= 0 {
			fmt.Fprintf(stderr, "error: %s declares a %s of its own, which %s calls: export lean does not yet join a test file to a program that imports Go\n", src, named[i], path)
			return nil, nil, errSaid
		}
		fmt.Fprintf(stderr, "note: %s is not read with %s: export lean does not yet join a test file to a program that imports Go\n", src, path)
		return read, nil, nil
	}
	return both, under, nil
}

// namedIn is those of names that file, one of read, writes for something it
// does not bind itself where it does, or declares too.
func namedIn(file string, read *linked, names []string) []string {
	text, _ := read.source(file)
	prog, _ := whisker.Parse(text, file)
	named := map[string]bool{}
	for _, name := range link.TopNames(prog) {
		named[name] = true
	}
	for _, s := range prog.Stmts {
		scope.Walk(s, nil, func(key string, name *string, in *scope.Bound) {
			if in.Find(key) == nil {
				named[*name] = true
			}
		}, nil)
	}
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !named[n] })
}

// sameGoImported holds the files that file imports to the Go it is built with,
// as verify does (see sameGo): a theorem is of the file as this program builds
// it, and the theorems of a file it imports, which are its own export's, are of
// that file alone.
func sameGoImported(files *reader, read *linked, file string, deps map[string]string, stderr io.Writer) bool {
	for _, u := range read.imported {
		alone, err := files.program(u.source)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return false
		}
		written, typed := promisesAlone(alone)
		if !written && !typed {
			continue // nothing of it is proved, so nothing is proved with other Go
		}
		gp, release, err := compiler.New(nil).GoPackages(alone.prog, u.source)
		if err != nil {
			report(stderr, err)
			return false
		}
		if !written {
			written = makesTyped(alone, gp)
		}
		release()
		if !written {
			continue
		}
		if why := differentGo(u.source, compiler.GoDeps(gp), file, deps); why != nil {
			report(stderr, why)
			return false
		}
	}
	return true
}

// promisesAlone says whether the file of p, its imports aside, writes
// something that is proved of it alone: a contract, a property or a type with
// requires clauses. typed says that it may still make a value of such a type
// that is declared in a file it imports (see makesTyped).
func promisesAlone(p *linked) (written, typed bool) {
	constrained := func(s ast.Stmt) bool {
		ks, isStruct := s.(*ast.StructStmt)
		return isStruct && len(ks.Requires) > 0
	}
	written = slices.ContainsFunc(p.prog.Stmts, func(s ast.Stmt) bool {
		fn, isFunc := s.(*ast.FuncStmt)
		return p.own(s) && (constrained(s) || isFunc && (hasContract(fn) || verify.IsProperty(fn)))
	})
	return written, slices.ContainsFunc(p.prog.Stmts, constrained)
}

// makesTyped says whether a pure function of the file of p makes, or may make,
// a value of a type with requires clauses, which verify proves it for. A
// program that does not check counts as one that does.
func makesTyped(p *linked, gp types.GoPackages) bool {
	var opts []checker.Option
	if gp != nil {
		opts = append(opts, checker.WithGoPackages(gp), checker.WithGoMemberErrors())
	}
	info, errs := checker.New(opts...).Check(p.prog)
	return len(errs) > 0 || slices.ContainsFunc(p.prog.Stmts, func(s ast.Stmt) bool {
		fn, isFunc := s.(*ast.FuncStmt)
		return isFunc && p.own(s) && !fn.Effect && len(verify.Makes(p.prog, info, fn)) > 0
	})
}

// exportLeanKeeping is exportLean, answering as well the bytes of the files it
// read, the program and the Go packages it was checked with, which are kept
// until release is called: prove builds the Whisker functions from the same
// bytes, and the Go functions where they were read, and verifies the
// functions the theorems are about. release is never nil, and ex neither.
func exportLeanKeeping(file string, stderr io.Writer) (ex *leanExport, release func(), ok bool) {
	return exportLeanReading(file, stderr, false)
}

// exportLeanReading is exportLeanKeeping, where old says that file is in the
// tree of a revision, whose Go is read as guard reads it (see ReadAsRevision),
// and only to compare definitions, not to report a theorem.
func exportLeanReading(file string, stderr io.Writer, old bool) (ex *leanExport, release func(), ok bool) {
	ex, release = &leanExport{files: &reader{}}, func() {}
	read, under, err := leanProgram(ex.files, file, stderr)
	if err != nil {
		return ex, release, false
	}
	prog := read.prog
	source, err := ex.files.file(file)
	if err != nil {
		cannotRead(stderr, file, err)
		return ex, release, false
	}
	// Of a program of several files, the contracts written are those of the
	// file named: the others are theorems of the export of their own file.
	var contract func(*ast.FuncStmt) bool
	ex.imports = len(read.imported) > 0
	if under != nil || ex.imports {
		mine := map[ast.Stmt]bool{}
		for _, s := range read.roots[len(read.roots)-1] {
			mine[s] = true
		}
		contract = func(fn *ast.FuncStmt) bool { return mine[fn] }
	}
	// A program that imports Go has the packages read as a build reads them,
	// as check and verify do: whether what it calls is pure, and what the
	// pure Go functions of the user's module say, is known only from them.
	c := compiler.New(nil)
	if old {
		c.ReadAsRevision()
	}
	gp, rel, gerr := c.GoPackages(prog, file)
	if gerr != nil {
		report(stderr, gerr)
		return ex, release, false
	}
	keep := false
	defer func() {
		if !keep {
			rel()
		}
	}()
	var opts []checker.Option
	if isTestFile(file) {
		opts = append(opts, checker.WithTestFile())
	}
	if gp != nil {
		opts = append(opts, checker.WithGoPackages(gp), checker.WithGoMemberErrors())
	}
	new(moduleNotes).say(stderr, compiler.GoModulesRead(gp))
	if !old && !sameGoImported(ex.files, read, file, compiler.GoDeps(gp), stderr) {
		return ex, release, false
	}
	info, terrs := checker.New(opts...).Check(prog)
	if len(terrs) > 0 {
		for _, e := range terrs {
			fmt.Fprintln(stderr, e)
		}
		return ex, release, false
	}

	res := leanexport.Export(prog, info, leanexport.Options{
		Theorems: true,
		Language: strings.ToUpper(dialect.Whisker.Name[:1]) + dialect.Whisker.Name[1:],
		Tool:     dialect.Whisker.Name,
		Contract: contract,
	})
	imported := map[string]bool{}
	for s := range prog.Imported {
		if fn, isFunc := s.(*ast.FuncStmt); isFunc {
			imported[fn.Name] = true
		}
	}
	for _, s := range res.Skipped {
		if imported[s.Func] {
			continue // of a file imported, whose own export says it
		}
		fmt.Fprintln(stderr, prog.Shown(file, fmt.Sprintf("skipped: %s (%s)", s.Func, s.Reason)))
	}
	ex.res = res
	if len(res.Exported) == 0 && len(res.Theorems) == 0 {
		fmt.Fprintln(stderr, "error: No functions to export: a function needs to be pure and to use only what Lean can say")
		return ex, release, false
	}
	keep = true
	ex.source, ex.under, ex.prog, ex.info, ex.gp = source, under, prog, info, gp
	return ex, rel, true
}
