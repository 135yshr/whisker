package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/link"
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
}

// readUnder reads the file that the test file at path tests, as verify does,
// when tests holds a property: foo.wsk for foo_test.wsk. under is nil when
// there is none to read. ok is false, with stderr told why, when the file is
// there and cannot be read, and, whatever tests holds, when it imports a file:
// a name of its own may stand for a builtin that tests calls.
//
// A program that imports Go is not joined: prove would build the two from
// less than it read.
func readUnder(path string, tests *ast.Program, stderr io.Writer) (under []byte, prog *ast.Program, ok bool) {
	if !isTestFile(path) {
		return nil, nil, true
	}
	src := inferSourceFile(path)
	if info, err := os.Stat(src); err != nil || info.IsDir() {
		return nil, nil, true
	}
	under, err := os.ReadFile(src)
	if err != nil {
		cannotRead(stderr, src, err)
		return nil, nil, false
	}
	prog, perrs := whisker.Parse(string(under), src)
	properties := slices.ContainsFunc(tests.Stmts, func(s ast.Stmt) bool {
		fn, isFunc := s.(*ast.FuncStmt)
		return isFunc && verify.IsProperty(fn)
	})
	if len(perrs) > 0 {
		if !properties {
			return nil, nil, true
		}
		writeParseErrors(stderr, perrs, src, under)
		return nil, nil, false
	}
	if link.ImportsFiles(prog) {
		fmt.Fprintf(stderr, "error: %s, which %s tests, imports another file, and export lean and prove do not read a program of several files yet\n", src, path)
		return nil, nil, false
	}
	if !properties {
		return nil, nil, true
	}
	imports := func(s ast.Stmt) bool {
		_, is := s.(*ast.FetchStmt)
		return is
	}
	if slices.ContainsFunc(prog.Stmts, imports) || slices.ContainsFunc(tests.Stmts, imports) {
		fmt.Fprintf(stderr, "note: %s is not read with %s: export lean does not yet join a test file to a program that imports Go\n", src, path)
		return nil, nil, true
	}
	return under, prog, true
}

// exportLeanKeeping is exportLean, answering as well the bytes of the file it
// read, the program and the Go packages it was checked with, which are kept
// until release is called: prove builds the Whisker functions from the same
// bytes, and the Go functions where they were read, and verifies the
// functions the theorems are about. release is never nil, and ex neither.
func exportLeanKeeping(file string, stderr io.Writer) (ex *leanExport, release func(), ok bool) {
	ex, release = &leanExport{}, func() {}
	source, err := os.ReadFile(file)
	if err != nil {
		cannotRead(stderr, file, err)
		return ex, release, false
	}
	prog, perrs := whisker.Parse(string(source), file)
	if len(perrs) > 0 {
		writeParseErrors(stderr, perrs, file, source)
		return ex, release, false
	}
	under, tested, ok := readUnder(file, prog, stderr)
	if !ok {
		return ex, release, false
	}
	// Of a test file read with the file it tests, the contracts written are
	// its own: the others are theorems of that file's export.
	var contract func(*ast.FuncStmt) bool
	if under != nil {
		mine := map[*ast.FuncStmt]bool{}
		for _, s := range prog.Stmts {
			if fn, isFunc := s.(*ast.FuncStmt); isFunc {
				mine[fn] = true
			}
		}
		contract = func(fn *ast.FuncStmt) bool { return mine[fn] }
		prog.Stmts = compiler.JoinTest(tested.Stmts, prog.Stmts)
	}
	// A program that imports Go has the packages read as a build reads them,
	// as check and verify do: whether what it calls is pure, and what the
	// pure Go functions of the user's module say, is known only from them.
	gp, rel, gerr := compiler.New(nil).GoPackages(prog, file)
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
	for _, s := range res.Skipped {
		fmt.Fprintf(stderr, "skipped: %s (%s)\n", s.Func, s.Reason)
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
