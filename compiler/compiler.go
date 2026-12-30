package compiler

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/internal/goenv"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/gopkg"
	"github.com/135yshr/whisker/pkg/link"
	"github.com/135yshr/whisker/pkg/mutation"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/verify"
)

// Compiler orchestrates the compilation pipeline.
type Compiler struct {
	logger *slog.Logger
	// sources is the text of each file read, by the name its positions carry,
	// for an error to show the line it is about.
	sources map[string]string
	// tested, when set, is the file under test (see SetTested).
	tested []byte
	// calls is ast.Program.Calls of the program linked last.
	calls map[string]map[string]string
	// files, when set, holds the files a program imports (see SetFiles).
	files        func(path string) ([]byte, error)
	coverEnabled bool
	coverProfile string
	// propSeed and propCount, when set, are handed to the test binary for its
	// prop_ functions.
	propSeed  *uint64
	propCount int
	// solver is the path of z3, when the trials of contracts run the inputs
	// it finds first (see SetSolver).
	solver string
	// solveLimit is what the solver is given for one function's inputs (see
	// SetSolveLimit).
	solveLimit verify.Limit
	// goRunCases is how many inputs the trial of a function that calls Go that
	// is not read is given (see SetGoRunCases).
	goRunCases int
	// trialMemory is how many MiB a run of a trial may hold, 0 for no bound.
	trialMemory int
	// solveStopped says, of each function whose inputs z3 was interrupted
	// at finding, why.
	solveStopped map[string]string
	// goPins holds the versions the program pinned its Go imports to, by
	// import path. It is read where the program is, and used where the build's
	// go.mod is written. An import with no pin is left for the toolchain to
	// resolve like any other.
	goPins map[string]string
	// onModules is told the modules each build reads its Go imports from.
	onModules func([]GoModule)
	// asIs is set for a compiler that reads a revision's tree (see
	// ReadAsRevision).
	asIs bool
	// newGoSource, when set, replaces the go list reader of the build
	// directory, so that a test can see when the directory is read from and
	// answer without a toolchain.
	newGoSource func(dir string) gopkg.Source
	// offline sends the Go commands that read types (go get, go mod tidy, go
	// list) out with no network, no toolchain download and no word on the
	// screen. It is for `whisker fmt`; builds leave it off.
	offline bool
	// goStderr, when set, takes what the Go commands write to the error stream,
	// so that the caller can say it as part of an error (see GoPackages).
	goStderr *bytes.Buffer
	// onCheck, when set, is told of each checker the compiler makes, so that a
	// test can see what the checker was given.
	onCheck func(*checker.Checker)
	// env, when not nil, is the environment the compiler's commands start
	// from in place of the process's own (see SetEnv).
	env []string
	// dir, when set, is the directory the compiler works from in place of the
	// process's working directory (see SetDir).
	dir string
	// stdout and stderr, when set, take what goes to the process's standard
	// output and error streams (see SetOutput).
	stdout, stderr io.Writer
}

// New creates a new Compiler.
func New(logger *slog.Logger) *Compiler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Compiler{logger: logger}
}

// propEnv is the seed and the number of cases a test binary is given for its
// prop_ functions, as the environment it reads them from. It is whatever
// -seed and -prop-count set, and nothing when they were not given.
func (c *Compiler) propEnv() []string {
	var env []string
	if c.propSeed != nil {
		env = append(env, "WHISKER_PROP_SEED="+strconv.FormatUint(*c.propSeed, 10))
	}
	if c.propCount > 0 {
		env = append(env, "WHISKER_PROP_COUNT="+strconv.Itoa(c.propCount))
	}
	return env
}

// SetEnv makes env the environment the compiler's commands start from, in
// place of the process's own: the Go commands, which find the go command on
// its PATH and are not given its GOROOT (see package goenv), and the programs
// and test binaries Run and RunTest start. A nil env is the process's own, as
// it is for exec.Cmd.Env. The mutants of RunMutationTest, and the runs of
// BuildCalls, RunCall and TryContracts, which pass on next to nothing of the
// environment, still take what they pass on from the process.
func (c *Compiler) SetEnv(env []string) { c.env = env }

// SetDir makes dir the directory the compiler works from in place of the
// process's working directory: where the Go packages of a program that is only
// transpiled are read, and where the search for Whisker's own source tree
// starts. Paths handed to the compiler are still read as they are given. An
// empty dir is the working directory.
func (c *Compiler) SetDir(dir string) { c.dir = dir }

// SetFiles makes read answer the bytes of each file that a program imports, in
// place of the file as it is, so that a program read before is built as it was.
func (c *Compiler) SetFiles(read func(path string) ([]byte, error)) { c.files = read }

// SetOutput makes stdout and stderr take what the compiler would write to the
// process's standard output and error streams: what a program or a test run
// says, what the Go commands of a build say, and the compiler's own reports.
// A nil writer leaves that stream the process's own.
func (c *Compiler) SetOutput(stdout, stderr io.Writer) { c.stdout, c.stderr = stdout, stderr }

// environ is the environment the compiler's commands start from: the one
// SetEnv gave, or the process's own.
func (c *Compiler) environ() []string {
	if c.env != nil {
		return c.env
	}
	return os.Environ()
}

// outStream is where the compiler writes what goes to standard output.
func (c *Compiler) outStream() io.Writer {
	if c.stdout != nil {
		return c.stdout
	}
	return os.Stdout
}

// errStream is where the compiler writes what goes to standard error.
func (c *Compiler) errStream() io.Writer {
	if c.stderr != nil {
		return c.stderr
	}
	return os.Stderr
}

// SetPropSeed fixes the seed the prop_ functions of a test run draw their
// inputs from.
func (c *Compiler) SetPropSeed(seed uint64) { c.propSeed = &seed }

// SetPropCount sets how many inputs each prop_ function is run on.
func (c *Compiler) SetPropCount(n int) { c.propCount = n }

// EnableCoverage activates statement coverage for test runs.
func (c *Compiler) EnableCoverage(profile string) {
	c.coverEnabled = true
	c.coverProfile = profile
}

// CompileToGo compiles a .wsk file to Go source code. The files it imports are
// found from filename.
func (c *Compiler) CompileToGo(source, filename string) (string, error) {
	return c.compileToGo(sourceFile{filename, source, filename}, nil)
}

// compileToGo is CompileToGo, reading the names of the program's Go packages
// from site when there is one (see goPackages).
func (c *Compiler) compileToGo(file sourceFile, site *buildSite) (string, error) {
	filename := file.name
	prog, err := c.program(file)
	if err != nil {
		return "", err
	}
	return c.compileProgToGo(prog, filename, site)
}

// compileProgToGo is compileToGo of a program already read.
func (c *Compiler) compileProgToGo(prog *ast.Program, filename string, site *buildSite) (string, error) {
	return c.compileProgWith(prog, filename, site, (*codegen.Generator).Generate)
}

// compileProgWith is compileProgToGo with the Go written by write, given the
// generator set up for the program.
func (c *Compiler) compileProgWith(prog *ast.Program, filename string, site *buildSite, write func(*codegen.Generator, *ast.Program) (string, error)) (string, error) {
	// A program that imports its own Go module, or whose pure functions call
	// the Go of another, is read the way a build reads it, in a build directory
	// that is removed again, so that what is pure is the same for transpile as
	// for run and check. Any other program is only shown, and keeps the lenient
	// reading.
	if site == nil && (c.importsUserModule(prog, filename) || pureCallsModule(prog)) {
		own, siteErr := newBuildSite("whisker-transpile-*", filename)
		if siteErr != nil {
			return "", siteErr
		}
		defer os.RemoveAll(own.dir)
		site = own
	}

	typeInfo, goSrc, err := c.check(prog, site)
	if err != nil {
		return "", err
	}
	return c.generate(filename, typeInfo, goSrc, prog, write)
}

// generate writes the Go of a checked program with write, given the generator
// set up for it, and formats it.
func (c *Compiler) generate(filename string, typeInfo *checker.TypeInfo, goSrc goEnv, prog *ast.Program, write func(*codegen.Generator, *ast.Program) (string, error)) (string, error) {
	c.logger.Debug("generating Go code", "file", filename)
	gen := codegen.New()
	gen.SetTypeInfo(typeInfo)
	gen.SetGoPackages(goSrc.src)
	raw, err := write(gen, prog)
	if err != nil {
		return "", err
	}
	formatted, err := format.Source([]byte(raw))
	if err != nil {
		// If formatting fails, return raw code for debugging
		return raw, nil
	}
	return string(formatted), nil
}

// OnGoModules has f told the modules that each program built from here reads its
// Go imports from.
func (c *Compiler) OnGoModules(f func([]GoModule)) { c.onModules = f }

// ReadAsRevision has c read a program of an earlier revision, to compare with:
// what it reads is not refused for Go files beside it (see refuseCopyBeside),
// which is said of the program as it is now.
func (c *Compiler) ReadAsRevision() { c.asIs = true }

// recordGoPins reads the versions the program pinned its Go imports to.
//
// One path pinned twice to two versions is a mistake rather than a choice,
// since a build holds one version of a module. Saying so beats keeping
// whichever came last.
func (c *Compiler) recordGoPins(prog *ast.Program) error {
	pins := make(map[string]string)
	for _, stmt := range prog.Stmts {
		fs, ok := stmt.(*ast.FetchStmt)
		if !ok || !fs.Go || fs.Version == "" {
			continue
		}
		if had, pinned := pins[fs.Path]; pinned && had != fs.Version {
			return fmt.Errorf("error: %s is pinned to both %s and %s", fs.Path, had, fs.Version)
		}
		pins[fs.Path] = fs.Version
	}
	c.goPins = pins
	return nil
}

// fetchGoPins asks for the exact versions the program named, before the rest
// is left to the toolchain.
//
// It is `go get` rather than a require line written by hand because a pin
// names an import path, and only the toolchain knows which module provides
// one — the module is often a prefix of the path, and sometimes the whole of
// it. All the pins go in one call, in a settled order, so that two packages
// of one module are a conflict the toolchain reports rather than a race
// between two calls whose winner is whatever the map handed over first.
func (c *Compiler) fetchGoPins(dir string) (said string, err error) {
	if len(c.goPins) == 0 {
		return "", nil
	}
	specs := make([]string, 0, len(c.goPins))
	for path, version := range c.goPins {
		specs = append(specs, path+"@"+version)
	}
	sort.Strings(specs)

	c.logger.Debug("fetching pinned packages", "specs", specs)
	cmd := c.goCommand(dir, append([]string{"get"}, specs...)...)
	if said, err := runSaying(cmd); err != nil {
		return said, fmt.Errorf("error: Cannot fetch %s: %w", strings.Join(specs, " "), err)
	}
	return "", nil
}

// ReadError is a file the compiler could not read.
type ReadError struct {
	What string // what the file is, as "companion ", or empty
	Path string
	Err  error
}

func (e *ReadError) Error() string {
	return fmt.Sprintf("error: Cannot read %s%s: %v", e.What, e.Path, e.Err)
}

func (e *ReadError) Unwrap() error { return e.Err }

// defaultOutput names the binary of srcPath when none is named, as go build
// would: .exe is added when the program is built for Windows. The go command is
// asked in dir, the build directory, what it builds for: GOOS may be set in its
// own settings (go env -w) as well as in the environment.
func (c *Compiler) defaultOutput(dir, srcPath string) string {
	name := strings.TrimSuffix(filepath.Base(srcPath), dialect.Whisker.Ext)
	goos := runtime.GOOS
	if out, err := c.goCommand(dir, "env", "GOOS").Output(); err == nil {
		goos = strings.TrimSpace(string(out))
	}
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

// Build compiles a .wsk file to an executable binary.
func (c *Compiler) Build(srcPath, outputPath string) error {
	source, err := os.ReadFile(srcPath)
	if err != nil {
		return &ReadError{Path: srcPath, Err: err}
	}

	// The directory comes first: the names a Go package exports are read from
	// it while the Go is being made.
	site, err := newBuildSite("whisker-build-*", srcPath)
	if err != nil {
		return err
	}
	defer os.RemoveAll(site.dir)
	tmpDir := site.dir

	c.sources = nil // of what was built before
	goCode, err := c.compileToGo(fileAt(srcPath, source), site)
	if err != nil {
		return err
	}
	err = c.finishBuildDir(site, buildFile{"main.go", goCode})
	if err != nil {
		return err
	}

	if outputPath == "" {
		outputPath = c.defaultOutput(tmpDir, srcPath)
	}

	absOutput, _ := filepath.Abs(outputPath)

	c.logger.Debug("building", "output", absOutput)
	cmd := c.goCommand(tmpDir, "build", "-o", absOutput, ".")
	var buildOut bytes.Buffer
	cmd.Stderr = &buildOut
	err = cmd.Run()
	if buildOut.Len() > 0 {
		fmt.Fprint(c.errStream(), explainBuildErrors(buildOut.String(), goCode, c.sources, c.calls, filepath.Base(srcPath)))
	}
	if err != nil {
		return site.withGoWorkNote(fmt.Errorf("error: go build failed: %w", err))
	}

	return nil
}

// Run compiles and runs a .wsk file, passing args on to the program.
//
// The arguments are what os.args holds, so `whisker run prog.wsk --verbose` and
// running the built binary the same way agree. The program's exit status comes
// back as an *exec.ExitError, which the caller reports as its own — a program
// that exits with 3 is no use if the tool that ran it answers 1.
func (c *Compiler) Run(srcPath string, args ...string) error {
	tmpBin, err := os.CreateTemp("", goenv.Exe("whisker-run-*"))
	if err != nil {
		return err
	}
	tmpBin.Close()
	defer os.Remove(tmpBin.Name())

	if err := c.Build(srcPath, tmpBin.Name()); err != nil {
		// A build that fails because `go` exited non-zero is still a failure to
		// build. Handed up as it came, it would be taken for the program's own
		// exit status, which the caller passes through without a word.
		if _, ok := errors.AsType[*exec.ExitError](err); ok {
			return errors.New(err.Error())
		}
		return err
	}

	cmd := exec.Command(tmpBin.Name(), args...)
	cmd.Stdout = c.outStream()
	cmd.Stderr = c.errStream()
	cmd.Stdin = os.Stdin
	cmd.Env = c.env
	return cmd.Run()
}

// CompileTestToGo compiles a .wsk file to Go source in test mode.
func (c *Compiler) CompileTestToGo(source, filename string) (string, error) {
	return c.compileTestFiles(nil, sourceFile{filename, source, filename}, nil)
}

// sourceFile is one .wsk source together with the name its positions carry and
// the path its imports are found from.
type sourceFile struct {
	name string
	text string
	path string
}

// fileAt is the source read at path, whose positions carry its base name.
func fileAt(path string, source []byte) sourceFile {
	return sourceFile{name: filepath.Base(path), text: string(source), path: path}
}

// compileTestFiles compiles a test file, optionally preceded by the companion
// source it tests. Each file is lexed and parsed on its own, so every position
// (compile errors, runtime locations, coverage blocks) names the file and line
// it really came from; only the parsed statements are joined, companion first.
func (c *Compiler) compileTestFiles(companion *sourceFile, test sourceFile, site *buildSite) (string, error) {
	files := []sourceFile{test}
	if companion != nil {
		files = []sourceFile{*companion, test}
	}

	// First pass: extract the Output: expectations of output-comparing tests from comments.
	c.logger.Debug("extracting test outputs", "file", test.name)
	exampleOutputs := codegen.ExampleOutput{}
	for _, f := range files {
		maps.Copy(exampleOutputs, codegen.ExtractOutputs(c.lexer(f.text, f.name).Tokens()))
	}

	// Second pass: normal lex + parse.
	roots, err := c.roots(companion, test)
	if err != nil {
		return "", err
	}
	prog, err := c.link(roots...)
	if err != nil {
		return "", err
	}
	// The functions of the source under test: their contracts are tried on
	// generated inputs, with no property written for them.
	var contractTargets []string
	if companion != nil {
		for _, st := range roots[0].Prog.Stmts {
			if fn, ok := st.(*ast.FuncStmt); ok {
				contractTargets = append(contractTargets, fn.Name)
			}
		}
	}
	filename := test.name

	typeInfo, goSrc, err := c.check(prog, site, checker.WithTestFile())
	if err != nil {
		return "", err
	}

	c.logger.Debug("generating test Go code", "file", filename)
	gen := codegen.NewTest()
	gen.SetTypeInfo(typeInfo)
	gen.SetGoPackages(goSrc.src)
	gen.SetContractTargets(contractTargets)
	gen.SetInputSolver(c.inputSolver(prog))
	if c.coverEnabled {
		gen.EnableCoverage(filename)
	}
	// Always set, even when empty: an output-comparing test function with no Output: block
	// is an error, and the generator can only tell if it knows the (empty) set.
	gen.SetExampleOutput(exampleOutputs)
	raw, err := gen.GenerateTest(prog)
	if err != nil {
		return "", err
	}
	formatted, err := format.Source([]byte(raw))
	if err != nil {
		return raw, nil
	}
	return string(formatted), nil
}

// BuildTest compiles a _test.wsk file to an executable binary.
// If a companion source file exists (e.g. math.wsk for math_test.wsk),
// it is automatically prepended so the test can call its functions.
func (c *Compiler) BuildTest(srcPath, outputPath string) error {
	c.solveStopped = nil
	source, err := os.ReadFile(srcPath)
	if err != nil {
		return &ReadError{Path: srcPath, Err: err}
	}

	var companion *sourceFile
	if companionPath := companionSourcePath(srcPath, dialect.Whisker.Ext); companionPath != "" {
		companionData, readErr := os.ReadFile(companionPath)
		if readErr == nil {
			c.logger.Debug("including companion source", "file", companionPath)
			file := fileAt(companionPath, companionData)
			companion = &file
		} else if !os.IsNotExist(readErr) {
			return &ReadError{What: "companion ", Path: companionPath, Err: readErr}
		}
	}

	site, err := newBuildSite("whisker-test-build-*", srcPath)
	if err != nil {
		return err
	}
	defer os.RemoveAll(site.dir)
	tmpDir := site.dir

	goCode, err := c.compileTestFiles(companion, fileAt(srcPath, source), site)
	if err != nil {
		return err
	}
	if err := c.finishBuildDir(site, buildFile{"main.go", goCode}); err != nil {
		return err
	}

	if outputPath == "" {
		outputPath = c.defaultOutput(tmpDir, srcPath)
	}

	absOutput, _ := filepath.Abs(outputPath)

	c.logger.Debug("building test", "output", absOutput)
	cmd := c.goCommand(tmpDir, "build", "-o", absOutput, ".")
	cmd.Stderr = c.errStream()
	if err := cmd.Run(); err != nil {
		return site.withGoWorkNote(fmt.Errorf("error: go build failed: %w", err))
	}

	return nil
}

// CompileFuzzToGo compiles a .wsk file to fuzz test Go source.
// Returns helper code and fuzz test code separately.
func (c *Compiler) CompileFuzzToGo(source, filename string) (helpers, fuzzTests string, fuzzNames []string, err error) {
	return c.compileFuzzToGo(sourceFile{filename, source, filename}, nil)
}

// compileFuzzToGo is CompileFuzzToGo, reading the names of the program's Go
// packages from site when there is one (see goPackages).
func (c *Compiler) compileFuzzToGo(file sourceFile, site *buildSite) (helpers, fuzzTests string, fuzzNames []string, err error) {
	prog, perr := c.program(file)
	if perr != nil {
		return "", "", nil, perr
	}

	typeInfo, goSrc, err := c.check(prog, site, checker.WithTestFile())
	if err != nil {
		return "", "", nil, err
	}

	c.logger.Debug("generating fuzz Go code", "file", file.name)
	gen := codegen.New()
	gen.SetTypeInfo(typeInfo)
	gen.SetGoPackages(goSrc.src)
	helpers, fuzzTests, fuzzNames, err = gen.GenerateFuzz(prog)
	if err != nil {
		return "", "", nil, err
	}

	if formatted, fmtErr := format.Source([]byte(helpers)); fmtErr == nil {
		helpers = string(formatted)
	}
	if formatted, fmtErr := format.Source([]byte(fuzzTests)); fmtErr == nil {
		fuzzTests = string(formatted)
	}
	return helpers, fuzzTests, fuzzNames, nil
}

// RunFuzz compiles a .wsk file and runs Go fuzz testing.
// Each fuzz function in the file is executed individually.
func (c *Compiler) RunFuzz(srcPath, fuzzTime string) error {
	source, err := os.ReadFile(srcPath)
	if err != nil {
		return &ReadError{Path: srcPath, Err: err}
	}

	site, err := newBuildSite("whisker-fuzz-*", srcPath)
	if err != nil {
		return err
	}
	defer os.RemoveAll(site.dir)
	tmpDir := site.dir

	helpers, fuzzTests, fuzzNames, err := c.compileFuzzToGo(fileAt(srcPath, source), site)
	if err != nil {
		return err
	}

	if len(fuzzNames) == 0 {
		return fmt.Errorf("error: No %s functions found in %s", dialect.Whisker.Prefixes.Fuzz, srcPath)
	}

	if err := c.finishBuildDir(site, buildFile{"main.go", helpers}, buildFile{"main_test.go", fuzzTests}); err != nil {
		return err
	}

	if fuzzTime == "" {
		fuzzTime = "10s"
	}

	// Run each fuzz function individually (Go requires -fuzz to match exactly one target)
	for _, name := range fuzzNames {
		c.logger.Debug("running fuzz", "target", name, "fuzztime", fuzzTime)
		fmt.Fprintf(c.outStream(), "  --- %s ---\n", name)
		cmd := c.goCommand(tmpDir, "test",
			// -run keeps the other targets' seed corpora out of this run: without
			// it a failing seed of FuzzB is reported as FuzzA's failure.
			fmt.Sprintf("-run=^%s$", regexp.QuoteMeta(name)),
			fmt.Sprintf("-fuzz=^%s$", regexp.QuoteMeta(name)), fmt.Sprintf("-fuzztime=%s", fuzzTime))
		cmd.Stdout = c.outStream()
		cmd.Stderr = c.errStream()
		if err := cmd.Run(); err != nil {
			return site.withGoWorkNote(fmt.Errorf("error: fuzz %s failed: %w", name, err))
		}
	}
	return nil
}

// TestsFailed is how RunTest says the test binary ran and came back unhappy,
// as opposed to never having got that far.
//
// The binary names the tests it failed and counts them on its way out, so a
// caller has nothing to add. Everything else that can go wrong does need
// saying, and there are two ways to arrive at the same silence from here: a
// `go build` fails with an exit status of its own, and a binary that never
// starts — a TMPDIR mounted noexec, an executable bit that did not survive —
// fails with something that is not an exit status at all. Only a process that
// really ran is quiet.
type TestsFailed struct{ Err error }

func (e *TestsFailed) Error() string { return e.Err.Error() }
func (e *TestsFailed) Unwrap() error { return e.Err }

// RunTest compiles and runs a _test.wsk file.
func (c *Compiler) RunTest(srcPath string) error {
	tmpBin, err := os.CreateTemp("", goenv.Exe("whisker-test-run-*"))
	if err != nil {
		return err
	}
	tmpBin.Close()
	defer os.Remove(tmpBin.Name())

	if err := c.BuildTest(srcPath, tmpBin.Name()); err != nil {
		return err
	}

	cmd := exec.Command(tmpBin.Name())
	cmd.Stdout = c.outStream()
	cmd.Stderr = c.errStream()
	cmd.Stdin = os.Stdin
	cmd.Env = c.environ()
	if c.coverProfile != "" {
		cmd.Env = append(cmd.Env, "WHISKER_COVERPROFILE="+c.coverProfile)
	}
	cmd.Env = append(cmd.Env, c.propEnv()...)
	if err := cmd.Run(); err != nil {
		// An exit status means the binary ran and spoke for itself. Anything
		// else means it never started, and only this says so.
		if _, ok := errors.AsType[*exec.ExitError](err); ok {
			return &TestsFailed{Err: err}
		}
		return err
	}
	return nil
}

// RunMutationTest runs mutation testing on a source file using the given test files.
func (c *Compiler) RunMutationTest(sourcePath string, testPaths []string) error {
	// Read and parse the source file
	source, err := os.ReadFile(sourcePath)
	if err != nil {
		return &ReadError{Path: sourcePath, Err: err}
	}

	prog, err := c.parse(string(source), filepath.Base(sourcePath))
	if err != nil {
		return err
	}

	// Parse test files and combine ASTs (source AST nodes are shared so mutant closures remain valid)
	roots := []link.Root{{Path: sourcePath, Name: filepath.Base(sourcePath), Prog: prog}}
	for _, tp := range testPaths {
		data, readErr := os.ReadFile(tp)
		if readErr != nil {
			return &ReadError{Path: tp, Err: readErr}
		}
		testProg, parseErr := c.parse(string(data), filepath.Base(tp))
		if parseErr != nil {
			return parseErr
		}
		roots = append(roots, link.Root{Path: tp, Name: filepath.Base(tp), Prog: testProg})
	}
	combinedProg, err := c.link(roots...)
	if err != nil {
		return err
	}

	// The program is checked before any code is made from it, as it is for every
	// other way of running it: the checker rewrites what the generator reads
	// (a dialect's builtin names, a returned error that is a failure) and holds
	// the types it generates from.
	//
	// The build directory is made first, because the checker reads the Go
	// packages the program imports from it.
	site, err := newBuildSite("whisker-mutate-*", sourcePath)
	if err != nil {
		return err
	}
	defer os.RemoveAll(site.dir)
	tmpDir := site.dir
	typeInfo, goSrc, err := c.check(combinedProg, site, checker.WithTestFile())
	if err != nil {
		return err
	}

	// Enumerate mutations. This is after the check, which rewrites a returned
	// error into the failure it is: a mutant that undoes itself restores what
	// it saw, so it has to see the rewritten tree.
	mutants := mutation.Enumerate(prog)
	if len(mutants) == 0 {
		fmt.Println("No mutations found")
		return nil
	}
	fmt.Printf("Found %d mutations\n", len(mutants))

	// Build schema using source-only mutants to avoid mutating test code
	schema := mutation.BuildSchema(combinedProg, mutants)

	// Generate mutated test binary
	gen := codegen.NewTest()
	gen.SetTypeInfo(typeInfo)
	gen.SetGoPackages(goSrc.src)
	gen.SetMutations(schema)
	gen.SetListMutations(mutation.BuildListSchema(mutants))
	raw, err := gen.GenerateTest(combinedProg)
	if err != nil {
		return err
	}

	formatted, fmtErr := format.Source([]byte(raw))
	if fmtErr != nil {
		formatted = []byte(raw)
	}

	// Build the mutated binary
	if err := c.finishBuildDir(site, buildFile{"main.go", string(formatted)}); err != nil {
		return err
	}

	binPath := filepath.Join(tmpDir, goenv.Exe("mutant_test"))
	buildCmd := c.goCommand(tmpDir, "build", "-o", binPath, ".")
	buildCmd.Stderr = c.errStream()
	if err := buildCmd.Run(); err != nil {
		return site.withGoWorkNote(fmt.Errorf("error: go build failed: %w", err))
	}

	// Run mutation tests
	runner := mutation.NewRunner(binPath, 10*time.Second)
	runner.Env = c.propEnv()
	results := runner.RunAll(mutants)

	// Report
	mutation.Report(c.outStream(), mutants, results)
	return nil
}

var validGoVersion = regexp.MustCompile(`^\d+\.\d+(\.\d+)?$`)

// defaultGoVersion is the go directive used when no whisker source tree is in
// scope to read one from.
const defaultGoVersion = "1.27"

// goVersionFor returns the go directive for the generated module. Inside the
// whisker source tree it mirrors that tree's go.mod; outside it there is no go.mod
// to consult, so the compiler's own baseline is used.
func goVersionFor(modRoot string) string {
	if modRoot == "" {
		return defaultGoVersion
	}
	return readGoVersion(filepath.Join(modRoot, "go.mod"))
}

// readGoVersion parses a go.mod file and returns the Go version directive.
// Falls back to defaultGoVersion if the file cannot be read or parsed.
func readGoVersion(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return defaultGoVersion
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(line, "go "); ok {
			fields := strings.Fields(after)
			if len(fields) > 0 && validGoVersion.MatchString(fields[0]) {
				return fields[0]
			}
			return defaultGoVersion
		}
	}
	return defaultGoVersion
}

// whiskerModulePath is the import path of the module that hosts runtime/*, which
// generated programs link against.
const whiskerModulePath = "github.com/135yshr/whisker"

// Version is the version of the whisker compiler, used to pin the runtime module
// when compiling from outside the whisker source tree. cmd/whisker overwrites it with
// the value baked in at release time; when it is left at "dev" (a plain
// `go build`) the version is recovered from the embedded build info instead.
var Version = "dev"

// runtimeRequirement returns the module version generated programs should
// require, and whether one is known at all. It prefers the release version
// baked into the binary and falls back to the version recorded by `go install`.
func runtimeRequirement() (string, bool) {
	if v, ok := asModuleVersion(Version); ok {
		return v, true
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		// A build made from a checkout is stamped with a version derived from the
		// commit, which the proxy knows nothing of unless that commit was pushed,
		// and with +dirty when the tree was modified. Requiring one fails the
		// build of every program, so such a binary leaves the requirement to be
		// resolved, as one with no version at all does.
		if v, ok := asModuleVersion(bi.Main.Version); ok && !isDevelopmentVersion(v) {
			return v, true
		}
		for _, dep := range bi.Deps {
			if dep.Path != whiskerModulePath {
				continue
			}
			if v, ok := asModuleVersion(dep.Version); ok {
				return v, true
			}
		}
	}
	return "", false
}

// asModuleVersion normalizes a version string into a go.mod requirement.
// Release tooling stamps the tag without its "v" prefix, so it is restored
// here; anything that is not a semantic version ("dev", "(devel)", "") is
// rejected so the caller can fall back.
func asModuleVersion(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", false
	}
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	if !semverLike.MatchString(v) {
		return "", false
	}
	return v, true
}

// pseudoVersion matches a version Go derives from a commit, such as
// v0.0.0-20261123001255-2fa51f44a78d.
var pseudoVersion = regexp.MustCompile(`[-.]\d{14}-[0-9a-f]{12}(\+|$)`)

// isDevelopmentVersion reports whether a version names a working copy rather
// than a release: one derived from a commit, or one with local modifications.
func isDevelopmentVersion(v string) bool {
	return strings.Contains(v, "+dirty") || pseudoVersion.MatchString(v)
}

var semverLike = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.\-]+)?(\+[0-9A-Za-z.\-]+)?$`)

// buildModContent generates go.mod content for a temporary build directory.
//
// modRoot is the whisker source tree to link against, or "" when the compiler is
// running outside it. With a source tree we point at it with a `replace` so the
// working copy of runtime/* is used; without one we pin the published module by
// version, which is what lets a .wsk file anywhere on disk compile.
//
// The build module is named buildModuleName; see buildModContentFor for one
// named otherwise.
func buildModContent(goVersion, modRoot string) (string, error) {
	return buildModContentFor(buildModuleName, goVersion, modRoot)
}

// buildModuleName is the module path of the build module, unless the user's
// own module is added to it (see userModule.buildModulePath).
const buildModuleName = "whisker_build"

// buildModContentFor is buildModContent for a build module whose path is
// module.
func buildModContentFor(module, goVersion, modRoot string) (string, error) {
	if strings.ContainsAny(modRoot, "\n\r") {
		return "", fmt.Errorf("error: module root path contains invalid characters")
	}
	if modRoot == "" {
		version, ok := runtimeRequirement()
		if !ok {
			// No version is known, so there is nothing meaningful to pin —
			// "latest" is not a version and does not belong in a go.mod. Leave
			// the requirement out entirely and let `go mod tidy` resolve the
			// import it finds in the generated source.
			return fmt.Sprintf("module %s\n\ngo %s\n", module, goVersion), nil
		}
		return fmt.Sprintf("module %s\n\ngo %s\n\nrequire %s %s\n",
			module, goVersion, whiskerModulePath, version), nil
	}
	// go.mod tokenises on whitespace, so a path containing a space has to be
	// quoted to stay parseable.
	return fmt.Sprintf("module %s\n\ngo %s\n\nrequire %s v0.0.0\n\nreplace %s => %s\n",
		module, goVersion, whiskerModulePath, whiskerModulePath, strconv.Quote(modRoot)), nil
}

// companionSourcePath returns the inferred source file path for a test file.
// e.g. "testdata/math_test.wsk" → "testdata/math.wsk", for the extension
// of the compiler's dialect.
func companionSourcePath(testPath, ext string) string {
	dir := filepath.Dir(testPath)
	base := filepath.Base(testPath)
	if !strings.HasSuffix(base, "_test"+ext) {
		return ""
	}
	name := strings.TrimSuffix(base, "_test"+ext)
	return filepath.Join(dir, name+ext)
}

// findModuleRoot locates the whisker source tree to compile against, or returns ""
// when there is none in scope.
//
// It searches upward from the working directory (the one SetDir gave, if any)
// and from the compiler binary's own location, so both `whisker run` inside a
// checkout and `go run ./cmd/whisker` are covered. Crucially it only accepts a
// directory that really is the whisker module: any other go.mod (the user's own
// project, or a parent directory that merely happens to have one) is ignored,
// because pointing the generated `replace` at it produces a go.mod that cannot
// resolve runtime/rt.
func (c *Compiler) findModuleRoot() string {
	var starts []string
	if c.dir != "" {
		starts = append(starts, c.dir)
	} else if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		starts = append(starts, filepath.Dir(exe))
	}
	for _, start := range starts {
		if root := findWhiskerModuleFrom(start); root != "" {
			return root
		}
	}
	return ""
}

// findWhiskerModuleFrom walks up from dir looking for the root of the whisker module.
func findWhiskerModuleFrom(dir string) string {
	for {
		if isWhiskerModuleRoot(dir) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// isWhiskerModuleRoot reports whether dir is the root of the whisker module: its
// go.mod must declare the whisker module path, and it must actually carry the
// runtime package that generated code imports.
func isWhiskerModuleRoot(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return false
	}
	if modulePath(string(data)) != whiskerModulePath {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, "runtime", "rt"))
	return err == nil && info.IsDir()
}

// modulePath extracts the module path from go.mod content, reading the module
// line as go.mod does: fields split on any white space, a trailing // comment
// left out, and the path quoted or not. The line may also be written as a block,
// `module (` with the path on a line of its own before the closing `)`; an empty
// block names no module, and the next module line is read instead.
func modulePath(content string) string {
	inBlock := false
	for line := range strings.SplitSeq(content, "\n") {
		line = strings.TrimSpace(stripLineComment(line))
		if inBlock {
			if line == ")" {
				inBlock = false
				continue
			}
			if fields := strings.Fields(line); len(fields) > 0 {
				return unquoteModulePath(fields[0])
			}
			continue
		}
		if rest, ok := strings.CutPrefix(line, "module"); ok && strings.TrimSpace(rest) == "(" {
			inBlock = true
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "module" {
			continue
		}
		return unquoteModulePath(fields[1])
	}
	return ""
}

// unquoteModulePath answers a module path as go.mod reads it, quoted or not.
func unquoteModulePath(path string) string {
	if unquoted, err := strconv.Unquote(path); err == nil {
		return unquoted
	}
	return path
}

// stripLineComment cuts a // comment off a go.mod line, leaving a // inside
// a quoted string alone.
func stripLineComment(line string) string {
	quote := byte(0)
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '`':
			quote = c
		case c == '/' && i+1 < len(line) && line[i+1] == '/':
			return line[:i]
		}
	}
	return line
}

// JoinTest is the program a test file is checked as: the statements of the
// file under test, source, then those of the test file, test, without the type
// declarations that repeat ones of source.
func JoinTest(source, test []ast.Stmt) []ast.Stmt {
	return slices.Concat(source, dropRepeatedTypeDecls(source, test))
}

// dropRepeatedTypeDecls removes from a test file the type declarations
// (struct, alias, newtype) that its companion already made exactly as
// written. A test file often restates the types it exercises; a declaration
// that differs is kept, so the checker reports the clash.
func dropRepeatedTypeDecls(earlier, stmts []ast.Stmt) []ast.Stmt {
	seen := map[string]string{}
	for _, st := range earlier {
		if name, shape, ok := typeDeclShape(st); ok {
			seen[name] = shape
		}
	}
	kept := stmts[:0:0]
	for _, st := range stmts {
		if name, shape, ok := typeDeclShape(st); ok && seen[name] == shape {
			continue
		}
		kept = append(kept, st)
	}
	return kept
}

// typeDeclShape names a type declaration and renders it without positions, so
// that two declarations written in different files can be compared.
func typeDeclShape(st ast.Stmt) (name, shape string, ok bool) {
	switch d := st.(type) {
	case *ast.StructStmt:
		name = d.Name
	case *ast.AliasStmt:
		name = d.Name
	case *ast.NewTypeStmt:
		name = d.Name
	default:
		return "", "", false
	}
	var b strings.Builder
	writeShape(&b, reflect.ValueOf(st))
	return name, b.String(), true
}

// writeShape renders a value's contents, following pointers and interfaces and
// leaving out token positions.
func writeShape(b *strings.Builder, v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			b.WriteString("nil")
			return
		}
		writeShape(b, v.Elem())
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[token.Position]() {
			return
		}
		b.WriteString(v.Type().String() + "{")
		for _, field := range v.Fields() {
			writeShape(b, field)
			b.WriteString(",")
		}
		b.WriteString("}")
	case reflect.Slice:
		b.WriteString("[")
		for i := range v.Len() {
			writeShape(b, v.Index(i))
			b.WriteString(",")
		}
		b.WriteString("]")
	default:
		fmt.Fprintf(b, "%v", v)
	}
}
