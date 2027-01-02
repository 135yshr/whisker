package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/diag"
	"github.com/135yshr/whisker/pkg/token"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/linter"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

// The build this CLI reports.
var (
	version string
	commit  string
	date    string
)

// BuildInfo is what the release build stamps into a binary.
type BuildInfo struct {
	Version, Commit, Date string
}

// Main runs the command line of the whisker tool.
func Main(b BuildInfo) {
	version, commit, date = b.Version, b.Commit, b.Date

	// Let the compiler pin the runtime module to this binary's version when it
	// generates a go.mod outside the whisker source tree.
	compiler.Version = version

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	// Anything after the .wsk file of a run belongs to the program, so whisker's
	// own flags are only looked for ahead of it. A program is entitled to its
	// own -v, and reading it here would leave os.args unable to see it.
	args := os.Args[1:]
	ours, theirs := splitAtRunTarget(args)
	programArguments = theirs

	verbose := false
	filtered := make([]string, 0, len(ours))
	for _, a := range ours {
		if a == "--verbose" || a == "-v" {
			verbose = true
		} else {
			filtered = append(filtered, a)
		}
	}
	args = filtered

	logLevel := slog.LevelInfo
	if verbose {
		logLevel = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: logLevel}))

	c := compiler.New(logger)

	switch args[0] {
	case "help":
		topic, err := helpTopic(args[1:])
		if err != nil {
			report(errOut, err)
			os.Exit(1)
		}
		if len(args) == 1 {
			printUsage()
		} else {
			printSubcommandHelp(topic)
		}
	case "version":
		if len(args) > 1 {
			fmt.Fprintf(errOut, "error: version takes no argument, got %q\n", args[1])
			os.Exit(1)
		}
		built, _ := debug.ReadBuildInfo()
		v := described(BuildInfo{Version: version, Commit: commit, Date: date}, built)
		fmt.Printf("%s version %s (commit: %s, built: %s)\n", dialect.Whisker.Name, v.Version, v.Commit, v.Date)
	case "run":
		if len(args) < 2 {
			fmt.Fprintln(errOut, "error: Please specify a .wsk file")
			os.Exit(1)
		}
		if strings.HasPrefix(args[1], "-") {
			fmt.Fprintf(errOut, "error: Unknown flag for run: %s\n", args[1])
			os.Exit(1)
		}
		runProgram(c, args[1])
	case "build":
		file, output, err := parseBuildArgs(args[1:])
		if err != nil {
			report(errOut, err)
			os.Exit(1)
		}
		if err := c.Build(file, output); err != nil {
			report(errOut, err)
			os.Exit(1)
		}
		fmt.Fprintln(outOut, "Build complete!")
	case "transpile":
		file, err := parseFileArg("transpile", args[1:])
		if err != nil {
			report(errOut, err)
			os.Exit(1)
		}
		source, err := os.ReadFile(file)
		if err != nil {
			cannotRead(errOut, file, err)
			os.Exit(1)
		}
		code, err := c.CompileToGo(string(source), file)
		if err != nil {
			report(errOut, err)
			os.Exit(1)
		}
		fmt.Print(code)
	case "test":
		runTestCommand(c, args[1:])
	case "fmt":
		runFmtCommand(args[1:])
	case "lint":
		runLintCommand(args[1:])
	case "verify":
		runVerifyCommand(args[1:])
	case "guard":
		runGuardCommand(args[1:])
	case "check":
		runCheckCommand(args[1:])
	case "suggest":
		runSuggestCommand(args[1:])
	case "compare":
		runCompareCommand(args[1:])
	case "export":
		runExportCommand(args[1:])
	case "prove":
		runProveCommand(args[1:])
	case "lean":
		runLeanCommand(args[1:])
	default:
		// Treat as "run" if the argument looks like a file
		if len(args) >= 1 && args[0] != "" && args[0][0] != '-' {
			runProgram(c, args[0])
		} else {
			printUsage()
			os.Exit(1)
		}
	}
}

// runProgram compiles and runs a .wsk file, handing it everything typed after
// its path and answering with the status it ended on.
//
// A program's status is how it tells a shell, cron or a CI step what it found,
// so passing it through matters as much as running the program at all. A
// failure to build reports 1, since nothing ran to have a status of its own.
func runProgram(c *compiler.Compiler, srcPath string) {
	if err := c.Run(srcPath, programArguments...); err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			// The program has already said whatever it had to say.
			os.Exit(exit.ExitCode())
		}
		report(errOut, err)
		os.Exit(1)
	}
}

// programArguments holds what was typed after the .wsk file of a run, for the
// program to read through os.args.
var programArguments []string

// splitAtRunTarget divides a command line into whisker's own arguments and the
// ones belonging to a program it is being asked to run.
//
// Only `whisker run prog.wsk ...` and the bare `whisker prog.wsk ...` form have a
// program to hand arguments to; every other subcommand takes .wsk paths as its
// own arguments and is left whole.
func splitAtRunTarget(args []string) (ours, theirs []string) {
	command := ""
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			command = a
			break
		}
	}
	if command != "run" && !strings.HasSuffix(command, dialect.Whisker.Ext) {
		return args, nil
	}
	for i, a := range args {
		if strings.HasSuffix(a, dialect.Whisker.Ext) {
			return args[:i+1], args[i+1:]
		}
	}
	return args, nil
}

func runTestCommand(c *compiler.Compiler, args []string) {
	parsed, err := parseTestArgs(args)
	if err != nil {
		report(errOut, err)
		os.Exit(1)
	}
	files, coverProfile := parsed.files, parsed.coverProfile
	if parsed.cover {
		c.EnableCoverage(coverProfile)
	}
	if parsed.count != nil {
		c.SetPropCount(*parsed.count)
	}
	if parsed.seed != nil {
		c.SetPropSeed(*parsed.seed)
	}

	var modules moduleNotes
	c.OnGoModules(func(read []compiler.GoModule) { modules.say(errOut, read) })
	if parsed.fuzz {
		if len(files) == 0 {
			var err error
			files, err = discoverFuzzFiles(".")
			if err != nil {
				report(errOut, err)
				os.Exit(1)
			}
		} else {
			var err error
			files, err = resolveFuzzPaths(files)
			if err != nil {
				report(errOut, err)
				os.Exit(1)
			}
		}
		if len(files) == 0 {
			fmt.Fprintln(errOut, "error: No fuzz files found")
			os.Exit(1)
		}
		for _, f := range files {
			fmt.Fprintf(os.Stdout, "=== Fuzzing %s ===\n", f)
			if err := c.RunFuzz(f, parsed.fuzzTime); err != nil {
				report(errOut, err)
				os.Exit(1)
			}
		}
		return
	}

	if parsed.mutate {
		runMutateCommand(c, files)
		return
	}

	if len(files) == 0 {
		var err error
		files, err = discoverTestFiles(".")
		if err != nil {
			report(errOut, err)
			os.Exit(1)
		}
	} else {
		var err error
		files, err = resolveTestPaths(files)
		if err != nil {
			report(errOut, err)
			os.Exit(1)
		}
	}

	if len(files) == 0 {
		fmt.Fprintln(errOut, "error: No test files found")
		os.Exit(1)
	}

	if coverProfile != "" {
		if err := os.WriteFile(coverProfile, []byte("mode: set\n"), 0o644); err != nil {
			fmt.Fprintf(errOut, "error: Cannot write coverage profile header: %v\n", err)
			os.Exit(1)
		}
	}

	if err := useSolver(c); unsupportedSolver(err) {
		fmt.Fprintf(errOut, "note: %s, so the contracts are tried on generated inputs alone\n", solverReason(err))
	}
	hasFailure := false
	for _, f := range files {
		fmt.Fprintf(os.Stdout, "=== Testing %s ===\n", f)
		if err := c.RunTest(f); err != nil {
			hasFailure = true
			reportTestError(errOut, err)
		}
		stopped := c.SolveStopped()
		for _, fn := range slices.Sorted(maps.Keys(stopped)) {
			fmt.Fprintf(errOut, "note: the contract of %s is tried on fewer inputs than z3 can find: %s\n", fn, stopped[fn])
		}
	}
	if hasFailure {
		os.Exit(1)
	}
}

// useSolver has the contracts c tries run first the inputs z3 finds to
// satisfy each function's requires, when a z3 that can be used is on the PATH
// (see verify.FindSolver). Without one they run generated inputs alone, as
// they do on a machine with no z3, and why is returned.
func useSolver(c *compiler.Compiler) error {
	z3, err := verify.FindSolver()
	if err != nil {
		return err
	}
	c.SetSolver(z3)
	return nil
}

// unsupportedSolver says whether err is that the z3 on the PATH is of a
// release that is not used.
func unsupportedSolver(err error) bool {
	_, ok := errors.AsType[*verify.UnsupportedSolver](err)
	return ok
}

// solverReason is why verify.FindSolver gave err, in a few words.
func solverReason(err error) string {
	if u, ok := errors.AsType[*verify.UnsupportedSolver](err); ok {
		return fmt.Sprintf("z3 %s is not supported (only %s is)", cmp.Or(u.Version, "of an unknown version"), verify.SolverVersions)
	}
	return "z3 was not found on your PATH"
}

// reportTestError says what went wrong with a test file, unless the file's own
// test binary has already said it.
//
// A binary that ran and failed has named the tests it failed and counted them,
// so its exit status adds nothing. Everything else — a file the checker turned
// down, a build that never finished — stopped before the binary existed, and
// saying nothing left the file failing without a word about why.
//
// The two are told apart by which stage failed, not by the kind of error: a
// `go build` that dies also comes back as an exit status, and one that dies
// without a word of its own has to be reported or nothing is.
func reportTestError(stderr io.Writer, err error) {
	if err == nil {
		return
	}
	if _, ok := errors.AsType[*compiler.TestsFailed](err); ok {
		return
	}
	report(stderr, err)
}

func discoverFiles(dir, pattern string) ([]string, error) {
	matches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		return nil, fmt.Errorf("error: Cannot search for files: %w", err)
	}
	return matches, nil
}

func discoverFilesRecursive(root string, match func(string) bool) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && match(d.Name()) {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("error: Cannot search for files: %w", err)
	}
	return files, nil
}

func resolvePaths(patterns []string, discover, discoverRecursive func(string) ([]string, error)) ([]string, error) {
	var result []string
	seen := make(map[string]struct{})
	add := func(paths []string) {
		for _, p := range paths {
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			result = append(result, p)
		}
	}
	for _, p := range patterns {
		if strings.HasSuffix(p, "/...") || strings.HasSuffix(p, string(filepath.Separator)+"...") {
			root := strings.TrimSuffix(p, "/...")
			root = strings.TrimSuffix(root, string(filepath.Separator)+"...")
			if root == "." || root == "" {
				root = "."
			}
			found, err := discoverRecursive(root)
			if err != nil {
				return nil, err
			}
			add(found)
		} else {
			info, err := os.Stat(p)
			if err != nil {
				add([]string{p})
				continue
			}
			if info.IsDir() {
				found, err := discover(p)
				if err != nil {
					return nil, err
				}
				add(found)
			} else {
				add([]string{p})
			}
		}
	}
	return result, nil
}

func discoverTestFiles(dir string) ([]string, error) {
	return discoverFiles(dir, "*_test"+dialect.Whisker.Ext)
}

func discoverTestFilesRecursive(root string) ([]string, error) {
	return discoverFilesRecursive(root, func(name string) bool {
		return strings.HasSuffix(name, "_test"+dialect.Whisker.Ext)
	})
}

func resolveTestPaths(patterns []string) ([]string, error) {
	return resolvePaths(patterns, discoverTestFiles, discoverTestFilesRecursive)
}

func discoverFuzzFiles(dir string) ([]string, error) {
	return discoverFiles(dir, dialect.Whisker.Prefixes.Fuzz+"*"+dialect.Whisker.Ext)
}

func discoverFuzzFilesRecursive(root string) ([]string, error) {
	return discoverFilesRecursive(root, func(name string) bool {
		return strings.HasPrefix(name, dialect.Whisker.Prefixes.Fuzz) && strings.HasSuffix(name, dialect.Whisker.Ext)
	})
}

func resolveFuzzPaths(patterns []string) ([]string, error) {
	return resolvePaths(patterns, discoverFuzzFiles, discoverFuzzFilesRecursive)
}

func runFmtCommand(args []string) {
	write := false
	var files []string
	for _, a := range args {
		switch {
		case a == "-w":
			write = true
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(errOut, "error: Unknown flag for fmt: %s\n", a)
			os.Exit(1)
		default:
			files = append(files, a)
		}
	}

	if len(files) == 0 {
		fmt.Fprintln(errOut, "error: Please specify .wsk files to format")
		os.Exit(1)
	}

	for _, f := range files {
		source, err := os.ReadFile(f)
		if err != nil {
			cannotRead(errOut, f, err)
			os.Exit(1)
		}
		// The syntax is migrated first, then Go struct fields written as
		// indexes become dots. Files with no `import go` never reach the toolchain.
		formatted := compiler.FormatWithGoFields(string(source), f)
		if write {
			if _, err := writeFormatted(f, string(source), formatted); err != nil {
				fmt.Fprintf(errOut, "error: Cannot write %s: %v\n", f, err)
				os.Exit(1)
			}
		} else {
			fmt.Print(formatted)
		}
	}
}

func runLintCommand(args []string) {
	var patterns []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			fmt.Fprintf(errOut, "error: Unknown flag for lint: %s\n", a)
			os.Exit(1)
		}
		patterns = append(patterns, a)
	}

	files, err := resolveLintPaths(patterns)
	if err != nil {
		report(errOut, err)
		os.Exit(1)
	}

	if len(files) == 0 {
		fmt.Fprintln(errOut, "error: No .wsk files found")
		os.Exit(1)
	}

	l := linter.New()
	hasIssues := false

	for _, f := range files {
		source, err := os.ReadFile(f)
		if err != nil {
			cannotRead(errOut, f, err)
			os.Exit(1)
		}
		prog, parseErrs := whisker.Parse(string(source), f)
		if len(parseErrs) > 0 {
			writeParseErrors(errOut, parseErrs, f, source)
			hasIssues = true
			continue
		}
		diags := l.Lint(prog)
		for _, d := range diags {
			fmt.Fprintln(errOut, d)
			hasIssues = true
		}
	}

	if hasIssues {
		os.Exit(1)
	}
}

// writeParseErrors writes the syntax errors of a file, with their lines.
func writeParseErrors(w io.Writer, errs []*whisker.ParseError, file string, source []byte) {
	at := func(e *whisker.ParseError) token.Position { return e.Pos }
	fmt.Fprintln(w, diag.Lines(errs, at, diag.File(file, string(source))))
}

func discoverSourceFiles(dir string) ([]string, error) {
	return discoverFiles(dir, "*"+dialect.Whisker.Ext)
}

func discoverSourceFilesRecursive(root string) ([]string, error) {
	return discoverFilesRecursive(root, func(name string) bool {
		return strings.HasSuffix(name, dialect.Whisker.Ext)
	})
}

func resolveLintPaths(patterns []string) ([]string, error) {
	if len(patterns) == 0 {
		return discoverSourceFiles(".")
	}
	return resolvePaths(patterns, discoverSourceFiles, discoverSourceFilesRecursive)
}

func runMutateCommand(c *compiler.Compiler, files []string) {
	// Explicit mode: first file is source, rest are test files.
	if len(files) >= 2 && !isPattern(files[0]) {
		if err := c.RunMutationTest(files[0], files[1:]); err != nil {
			report(errOut, err)
			os.Exit(1)
		}
		return
	}

	// Auto-discovery mode: resolve patterns to find test files,
	// then infer source files by stripping _test suffix.
	var testFiles []string
	if len(files) == 0 {
		var err error
		testFiles, err = discoverTestFiles(".")
		if err != nil {
			report(errOut, err)
			os.Exit(1)
		}
	} else {
		var err error
		testFiles, err = resolveTestPaths(files)
		if err != nil {
			report(errOut, err)
			os.Exit(1)
		}
	}

	if len(testFiles) == 0 {
		fmt.Fprintln(errOut, "error: No test files found")
		os.Exit(1)
	}

	// Group test files by their inferred source file.
	type mutationPair struct {
		source string
		tests  []string
	}
	pairMap := make(map[string]*mutationPair)
	var pairOrder []string
	var skipped []string

	for _, tf := range testFiles {
		src := inferSourceFile(tf)
		if _, err := os.Stat(src); err != nil {
			skipped = append(skipped, tf)
			continue
		}
		if p, ok := pairMap[src]; ok {
			p.tests = append(p.tests, tf)
		} else {
			pairMap[src] = &mutationPair{source: src, tests: []string{tf}}
			pairOrder = append(pairOrder, src)
		}
	}

	if len(pairOrder) == 0 {
		fmt.Fprintln(errOut, "error: No source files found for mutation testing")
		fmt.Fprintln(errOut, "  Each foo_test.wsk needs a matching foo.wsk source file.")
		if len(skipped) > 0 {
			fmt.Fprintf(errOut, "  Skipped %d test file(s) with no matching source.\n", len(skipped))
		}
		os.Exit(1)
	}

	hasFailure := false
	for _, src := range pairOrder {
		pair := pairMap[src]
		fmt.Fprintf(os.Stdout, "=== Mutating %s ===\n", src)
		if err := c.RunMutationTest(pair.source, pair.tests); err != nil {
			report(errOut, err)
			hasFailure = true
		}
	}
	if hasFailure {
		os.Exit(1)
	}
}

// inferSourceFile returns the source file path for a test file.
// e.g. "testdata/math_test.wsk" → "testdata/math.wsk"
func inferSourceFile(testFile string) string {
	dir := filepath.Dir(testFile)
	base := filepath.Base(testFile)
	name := strings.TrimSuffix(base, "_test"+dialect.Whisker.Ext)
	return filepath.Join(dir, name+dialect.Whisker.Ext)
}

// isPattern returns true if the path contains a glob/recursive pattern.
func isPattern(p string) bool {
	return strings.HasSuffix(p, "/...") ||
		strings.HasSuffix(p, string(filepath.Separator)+"...")
}

func printUsage() { writeUsage(errOut) }

// writeUsage writes the tool's usage to w.
func writeUsage(w io.Writer) {
	fmt.Fprintln(w, `Whisker Language Compiler

Usage:
  whisker <command> [arguments]

Commands:
  run <file.wsk> [args...]    Run a .wsk file, passing args to the program
  build <file.wsk> [-o name]  Build a binary
  transpile <file.wsk>        Show generated Go code
  test [files...]              Run _test.wsk files
  fmt [-w] <files...>          Format .wsk source files
  lint [files/patterns...]     Run static analysis
  verify [files...]            Prove contracts and properties with z3
  guard -since <rev> [files]   Report declarations loosened since a git revision
  check [-since <rev>] [files] Run verify -strict, guard and prove -check: the CI gate
  suggest <package> [func...]  Try candidate contracts on a Go package
  compare <package> <old> <new> [func...]
                               Show where two versions of a Go package differ
  export lean <file> [-o out]  Write pure functions and contracts as Lean 4
  export go <file> -o <dir>    Write pure functions as a Go package to import
  prove <file> [-o out]        Have an AI prove the contracts in Lean, checked by Lean
  lean path                    Build Whisker's Lean library, print the LEAN_PATH for lean
  version                      Show version info
  help [command]               Show help for a command

  whisker <file.wsk>             Shorthand for 'whisker run'

Flags:
  --verbose, -v                Enable debug logging

Use "whisker help <command>" for more information about a command.`)
}

func printSubcommandHelp(cmd string) {
	text, ok := subcommandHelp(cmd)
	if !ok {
		fmt.Fprintf(errOut, "error: Unknown command %q\n\n", cmd)
		printUsage()
		os.Exit(1)
	}
	fmt.Fprintln(errOut, text)
}

// subcommandHelp answers the help of the command cmd, and false when there is
// no such command.
func subcommandHelp(cmd string) (string, bool) {
	helps := map[string]string{
		"compare": `Usage: whisker compare [-seed n] [-prop-count n] [-show n] [-timeout d] <package> <old> <new> [function...]

Run the exported functions of two versions of a Go package's module on the same
inputs, and show where the results differ, with the smallest input found for
each way they do. No contract is written and z3 is not needed. Use it before
upgrading a dependency. Nothing is proved: inputs that show no difference do not
say that there is none.

Only a function whose parameters can be made, by their types, and whose side
effects are judged to stay in the memory of the program in both versions is run;
the report names what could not be made, or what was seen. A function whose code
is the same in both is not run. A method is named by its type and name, as
Version.LessThan. The module's own tests and README are read, never run, for
what to give a function, and an input taken from them says so.

Flags:
  -seed n          Make other inputs, the same ones each time for one seed
  -prop-count n    Run each function on n inputs (default 10000)
  -show n          Show up to n inputs for each way of differing (default 1)
  -timeout d       Run no further function once d has passed, as 30m (default
                   10m); those not reached are told as not compared

An interrupt writes what was found before it.

Exit status: 0 no difference was found, 1 some function differs, 2 nothing could
be compared (as when the functions named are in one version alone), no difference
was found and one version alone did not finish some call in its time or memory,
or the command line asks for no comparison.

Examples:
  whisker compare golang.org/x/mod/semver v0.20.0 v0.30.0
  whisker compare golang.org/x/mod/semver v0.20.0 latest Canonical`,
		"suggest": `Usage: whisker suggest [-write file.wsk] [-code] [-seed n] [-prop-count n] <package> [function...]

Write candidate contracts for the exported functions of a Go package, from their
types, and try each on generated inputs. A claim that no input broke is shown as
held, one that 5% of inputs or fewer broke is shown with the input, for a person
to judge, and the rest are counted. Nothing is proved, and z3 is not needed.

Only a function that takes values Whisker can make and that has no side effects,
as check judges it, is run. Run it in a module that requires the package.

Flags:
  -code            Show the code of the claims that held too, not only of those to
                   be looked at; it takes the names of functions
  -write file.wsk  Write the claims to a new file, never over one
  -seed n          Make other inputs, the same ones each time for one seed
  -prop-count n    Try each claim on n inputs (default 10000)

Examples:
  whisker suggest golang.org/x/mod/semver
  whisker suggest -write semver.wsk golang.org/x/mod/semver Canonical`,

		"run": `Usage: whisker run <file.wsk> [program arguments...]

Run a .wsk program. The file is compiled to Go and executed immediately.

Everything after the .wsk file is passed to the program, where os.args (import go "os")
holds it, so a program may use flags of its own spelling — including -v. whisker exits
with whatever status the program ended on.

Examples:
  whisker run hello.wsk
  whisker run examples/hello.wsk
  whisker run check.wsk --target https://example.com`,

		"build": `Usage: whisker build <file.wsk> [-o name]

Compile a .wsk file into a standalone binary.

Flags:
  -o <name>  Set the output binary name

Examples:
  whisker build hello.wsk
  whisker build hello.wsk -o hello`,

		"transpile": `Usage: whisker transpile <file.wsk>

Show the generated Go source code without compiling or running it.

Examples:
  whisker transpile hello.wsk`,

		"test": `Usage: whisker test [flags] [files/patterns...]

Run test files. Without arguments, discovers and runs all *_test.wsk files
in the current directory. With -fuzz, the files discovered are fuzz*.wsk instead,
here and by the patterns below; name a _test.wsk file to fuzz the fuzzXxx
functions in it.

Patterns:
  ./...                  Recursively find all *_test.wsk in current directory
  dir/...                Recursively find all *_test.wsk under dir/
  dir/                   Find *_test.wsk in dir/ (non-recursive)
  file_test.wsk         Run a specific test file

Flags:
  -seed <n>              Seed for the inputs of propXxx functions (printed on failure)
  -prop-count <n>        Inputs per propXxx function (default: 100)
  -fuzz                  Run fuzz tests
  -fuzztime <duration>   Fuzz test duration (default: 10s)
  -mutate                Run mutation tests (explicit or auto-discover pairs)
  -cover                 Enable statement coverage
  -coverprofile=<file>   Write coverage profile to file (Go-compatible format)

Examples:
  whisker test
  whisker test ./...
  whisker test testdata/...
  whisker test testdata/
  whisker test math_test.wsk
  whisker test -seed 42 -prop-count 500 math_test.wsk
  whisker test -fuzz math_test.wsk
  whisker test -fuzz -fuzztime 30s math_test.wsk
  whisker test -mutate math.wsk math_test.wsk
  whisker test -mutate ./...
  whisker test -cover math_test.wsk
  whisker test -coverprofile=coverage.out ./...`,

		"fmt": `Usage: whisker fmt [-w] <files...>

Format .wsk source files. By default, prints the formatted output to stdout.

In a file with import go, fmt calls the Go toolchain to read the types of the Go
packages, so that v["x"] on a Go struct becomes v.x. It stays off the network:
it fetches no module and downloads no toolchain, so a module that is not in the
Go module cache is not read, and v["x"] is left as written. The toolchain's own
messages are not shown.

Flags:
  -w  Write the formatted output back to the file, through a temporary file and
      a rename. A file whose formatted text is the same is not written.

Examples:
  whisker fmt hello.wsk
  whisker fmt -w hello.wsk
  whisker fmt examples/fibonacci.wsk`,

		"export": `Usage: whisker export lean <file.wsk> [-o out.lean]
       whisker export go <file.wsk> -o <dir> [-package name]

export lean

Write the pure functions of a file (those not marked effect) as Lean 4, so that they
can be proved about there. Each function becomes a def, ordered so that every one comes after
those it calls; for each requires / ensures of a function, a theorem whose proof is left as
sorry:

  -- For every x such that x is greater than 0: abs(x) returns without stopping, and
  -- its result is at least 0.
  theorem abs_ensures_1 (x : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) (h1 : x > 0) :
    match abs x with | .ok result => (result >= 0) | .error _ => False := by sorry

The comment above each theorem, on one line in the file, says it in English, read off
the same clauses (each operator's words are listed in docs/spec.md); an ensures clause
with a requirement ID starts it with "requirement ID:" and the ID. Lean does not read it.

The output goes to standard output, or to the file given with -o. A function that
cannot be written (it uses len or keys of a dict, or a type that contains itself,
for instance) is reported on standard error as "skipped: f (reason)". So is
a function with side effects ("skipped: f (has side effects)"), in the order they appear in the file. None of
them changes the exit status; the command fails only when nothing can be written.

An Int is Lean's Int and a UInt a Nat, each kept in its 64-bit range: a function that
can divide by zero or overflow gives an Except, .error where the program stops, and
its theorem states that it gives .ok. A Go function's integers keep their Go width
and wrap around as Go's do. The file imports Whisker's Lean library (import Whisker),
which declares the defects and the bytes (whisker prove builds it; see whisker help
prove); a file of another namespace, or one that declares a name of the library,
declares them itself. A String is its bytes, Whisker.Bytes (List UInt8), so a
theorem about every string covers those that are not valid UTF-8; len("é") is 2. A
theorem assumes each String parameter is shorter than 2^63 bytes, as a Go string is
(2^31 where a Go len in the module gives a 32-bit int), and shorter than 2^47 where
it reaches Go code with a loop or a make.

len, map, parMap, filter and fold of a list are List.length, List.map, List.filter and
List.foldl (List.mapM, List.filterM and List.foldlM where the function handed to them
can stop), a lambda a fun of the types the checker gave it, toBytes(s) the bytes of s
as Ints, and xs[i] the element at i, .error .index where i is out of range (a UInt
index skips the function, as the program stops on every one). upper, lower, trim,
contains, split, join and replace are the Lean models of strings.ToUpper,
strings.ToLower, strings.TrimSpace, strings.Contains, strings.Split, strings.Join and
strings.ReplaceAll, and indexOf, slice and pad those of the runtime's own functions,
which count runes (rt.IndexOf, rt.Slice, rt.Pad); replace with nothing to search for
and pad wider than 2^20 give .error .panic, as the program stops there. toString (of
an Int, a UInt, a Bool, a String or a Rune), parseInt, toUInt, toInt, toRunes,
runesToString, runeToInt, intToRune and the get, put and remove of a Dict are written
too. Any other builtin, such as sort, append or parseFloat, is not written yet, and a
function that calls one is skipped, the builtin named.

A call of a function of strings, unicode or unicode/utf8 that verify models, from Go
or from Whisker, is a call of its Lean model (strings.Index s sub) in Whisker's Lean
library, which the file then imports (import Whisker.Std), with the models' lemmas
(strings.Join_Split proves join(split(s, sep), sep) == s). Each works on bytes as Go
does, strings that are not valid UTF-8 included. A call of regexp,
encoding/json or time skips the function: their models are left to issues of their
own.

A struct of the program is a Lean structure, a sum type an inductive, a new type a
structure of one field, value, Option[T] Lean's Option and Result[T, E] an inductive
of the file's with Ok and Err; each derives DecidableEq (but one that holds a Dict), so ==
compares field by field.
A Dict is Whisker.Dict of the library: get, put, remove, a literal and d[k], .error
.index where the key is not there. A Dict has no == there, so what compares one is
skipped, as are len and keys of one, a Dict that goes to Go or comes from it, and an
expression whose type the checker does not know where Lean needs it.
A type that contains itself, or holds a Float or a function, is not
written yet, and a function that uses one is skipped, with the type and field named.

A Go loop that verify reads is a def of its own (lib.F.loop1), recursive on its index
and then carrying its termination proof (a loop whose body always returns is not
recursive and needs none): a search gives what its body returns, a fold the
variables it assigns. A range over the runes of a string is a range over []rune(s).
s[i] of a Go string is its byte, a UInt8, and s[i:j] its bytes;
an index out of range gives .error .index. A Go slice or array is a List, and a
map[string]T an Option of its entries sorted by key; a write to a nil map gives
.error .nil.

A Go function of several results gives their product, and a Go error is GoError, an
inductive of nil and the module's sentinel errors it can return, which == compares. A
Whisker call of a value and an error is the Result the bridge makes: Ok where the error
is nil, Err of it otherwise; of an error alone, Ok () (Ok of the receiver for a
method) where it is nil. A method of a struct of the module takes its receiver
first, named as Go names it (password.Password.String).

export go

Write the file as a Go package, into <dir>, for the Go module <dir> is in to
import: its import path is that directory's within the module. The package is
named after the file, lower-cased and with what is not a letter or a digit left
out (order-rules.wsk is package orderrules), unless -package names it.

Every pure top-level function is exported, with the first letter of its name
upper-cased (checkPassword is CheckPassword). An effect fn is not, and is
reported on standard error as "skipped: f (has side effects, ...)": effects stay
in the Go service. The file is type-checked with purity checked strictly (run
whisker check to verify its contracts): a function that cannot be shown to have no side effects (it
calls a method of a Go value, or a value whose type is not known) is an error
until it is declared effect fn, and is then skipped. Nor is a generic function, reported as skipped too; the
exported functions can still call it. The top-level bindings run once, in
order, as the package is loaded, and one with side effects fails the command;
every other top-level statement, and every test, is left out and reported as
skipped. A Result[T, E] is returned as (T, error), a Result[Unit, E] as just
error. An Err is an *Error[E], which errors.As gives back given a pointer to an
*Error[E], whatever E is, and whose Value is the E; when E is a sum type (a Go
interface), errors.As also gives the E itself. A function that returns Unit
returns nothing. A broken contract, an overflow or a division by zero panics with a
*rt.Defect. A record is a Go struct with its fields upper-cased, a sum type an
interface with a struct for each variant, a tuple Tuple2 to Tuple8. A function
that takes or gives what Go cannot be handed, such as a function value, fails
the command, which names the function and the type.

The package imports github.com/135yshr/whisker/runtime/rt: the module requires
github.com/135yshr/whisker at the version of this whisker.

Formats:
  lean                   Lean 4
  go                     a Go package

Examples:
  whisker export lean abs.wsk
  whisker export lean abs.wsk -o Abs.lean
  whisker export go order-rules.wsk -o internal/rules
  whisker export go order-rules.wsk -o internal/rules -package rules`,

		"lean": leanPathHelp,

		"prove": `Usage: whisker prove <file.wsk> [-o out.lean] [-ai command] [-lean path] [-tries n] [-seed n] [-no-try]
       whisker prove -check <proofs.lean> <file.wsk> [-lean path] [-seed n]

Write the file as export lean does, then have an AI fill in each sorry, and check
every answer with Lean. When Lean takes a proof of every theorem, the file is
written, with the proofs in place, to standard output or to the file given with -o.
Each theorem is reported on a line of its own, as verify reports each function:

  proved: password1_ensures_1
  failed: password2_ensures_1 (after 5 tries)
    Proof.lean:31:2: error: unsolved goals     what Lean said of it last
    tried: 100 generated inputs did not break it, seed 42
  refused: password3_ensures_1 (counterexample)

A proof Lean takes is kept when another is not: the tries after it ask only for
the others. When a theorem is refused or the tries run out, and some theorems are
proved, the file is written all the same (to standard output or to -o), with the
proofs Lean took, a sorry for each other theorem, and a first line that says it
is incomplete; the exit status is 1. prove -o with that
file asks the AI only for the theorems left, and -check refuses it, as it has a
sorry.

The file written is one Lean file, which Lean checks as it is, with each proof
between two comments, the termination proofs and the lemmas marked the same way:

  theorem half_ensures_1 (x : Int) (y : Int) ... := by
    -- whisker: proof half_ensures_1 sha256:657a0648f639feae
    omega
    -- whisker: end

The marker of a proof records the hash of the statement it proves. Kept in the
repository, the file is checked again with -check, with no AI: the statements and
definitions are written from the source as it is, and only what is between the
markers is taken from the file. A theorem whose statement changed has no proof,
and the exit status is 1; a definition that changed is checked with the proofs as
they are, and a proof Lean refuses is named with what Lean said. When the file of
-o is there, the proofs in it that Lean still takes are kept, and the AI is asked
only for the others: none, when every one is kept.

A proof is about the model, so the model is held to the program first: before the
AI is asked, each definition is evaluated in Lean and run compiled in Go on 100
inputs (WHISKER_PROP_COUNT), the edges of its types first, then drawn from the seed.
Where Go returns, Lean must give the same value; where Go stops on a defect, Lean
must give .error of the same kind. Inputs its requires refuses, or that stop on a
contract or run past Go's stack or a million steps (calls and turns of loops), are
left out and counted. Where the
two differ, or Lean does not evaluate an input within 5 minutes (each input has its
own, after the 10 minutes Lean has to take the definitions), nothing is asked and
the smallest such input is reported:

  differs from Go: lib.Clamp (lib/clamp.go:4) on x = 11: Go returns 110, Lean returns 11 (seed 5)

Left out of the comparison, each named on a line with why, are: a Whisker function
that takes or gives a value of a Go type, or the empty value of a Go function
that gives only an error; a Go function that takes or
gives an error, or a value that holds one, or that gives no result or several; and
a definition of a type made of more than 1000 types.

To compare, prove builds the program and runs it, as verify does: its functions with
none of the top level's effects, and the Go functions of your module it calls. The
runs have your permissions and are not sandboxed, and the Whisker runtime the
compiler chose (a source tree of Whisker at or above the working directory) runs
too. Run prove only on a file, and in a checkout, you trust.

A theorem the program breaks cannot be proved: before the AI is asked, the
function each theorem is about is verified as verify does, z3 looking for a
counterexample and a run confirming it, and the contract of one z3 does not prove
tried on generated inputs from the seed, each run of the program as export lean
read it. A theorem whose function a run broke, on what the theorem states (its
ensures clause, or a defect in the body of a function that can stop, or in the
clause, when it can stop), is not asked for: it is refused, with the
counterexample as verify writes it under the line, and its sorry stays. Where the
body and a clause, or two clauses, could have stopped, the input is run again to
find which; where that cannot be found, a defect refuses nothing. A theorem the AI does not prove says what was found of
its function: that z3 proves it, or what the trial came to. With no z3 on the
PATH, the trial alone is run, and a note says so.

The AI is not trusted: Lean decides. The AI writes only the proofs, never the
statements, which stay as export lean wrote them, nor the termination proof of a Go
loop's recursive definition, which export lean writes. An answer that uses sorry, admit,
axiom or native_decide, or that adds a notation, an instance, an option or a
command, is turned away before Lean sees it. A proof is taken only when Lean ends
with status 0, reports no error and no sorry, and every theorem and definition
rests on Lean's own axioms
(propext, Classical.choice, Quot.sound) alone. When Lean turns an answer away, what
it said goes back to the AI, which tries again.

The AI is a command: the prompt goes to its standard input, and what it writes to
standard output is its answer. The command is split at spaces, and runs in a
temporary folder with your permissions. Lean 4 must be installed (under elan, the
toolchain this folder selects); the proofs use Lean's core and Whisker's Lean
library only, not Mathlib.

The file imports Whisker's Lean library (import Whisker), which declares the defects
and a string's bytes and holds lemmas and the tactic whisker for the proofs:
whisker [clamp, lib.Clamp] unfolds the definitions given and closes what is left of
the range checks and Go's integers with omega and grind, and whisker_norm only
rewrites. A file that calls a model of Go's strings, unicode or unicode/utf8 imports
Whisker.Std too. The library's sources are built into whisker: prove builds them with your Lean the
first time, with no network, in your cache folder (whisker/lean, one folder for each
version of whisker and each Lean, built once), and puts that folder on Lean's path.
It needs Lean 4.37.1 up to, but not including, 4.38.0: with another Lean, prove and
prove -check exit 1 and say so. A library that does not build is not kept, and no
proof is checked against it.

Flags:
  -o <file>        Write the proved file here instead of to standard output,
                   keeping the proofs of the file there that Lean still takes
  -check <file>    Check the proofs of a file prove wrote, with no AI; with
                   no -o, -ai, -tries or -no-try
  -ai <command>    The command that answers (default: claude -p, Claude Code)
  -lean <path>     The lean program (default: lean, found on the PATH)
  -tries <n>       How many times to ask the AI (default: 5)
  -seed <n>        Seed for the inputs the model is compared with Go on, and
                   the contracts are tried on (default: WHISKER_PROP_SEED, or
                   1, the same each time; printed with the count)
  -no-try          Look for no counterexample: the AI is asked for every theorem

The exit status is 0 when every theorem is proved, and 1 when the model differs
from Go, when a theorem is refused, when the tries run out, or when something
could not be run; nothing is
written then, but the proofs Lean took when a theorem is refused or the tries
run out. With -check, it is
1 when a theorem has no proof of its statement, when a marker is out of place (its
line is named), when a proof breaks the rules an answer is held to, or when Lean
does not take the file.

Examples:
  whisker prove sumto.wsk
  whisker prove sumto.wsk -o SumTo.lean
  whisker prove -check SumTo.lean sumto.wsk
  whisker prove sumto.wsk -ai "my-llm --model big" -tries 10`,

		"verify": `Usage: whisker verify [-strict] [-steps <n>] [-timeout <duration>] [-seed <n>] [-no-try] [files/patterns...]

Prove that no input breaks a contract. For each pure function that has a
contract (requires / ensures), whisker asks the z3 solver
whether some input satisfies every requires and still breaks an ensures. z3 4.13.3
or a later 4.13 must be on the PATH.

A property, a propXxx function, is proved too: that no input fails one of its
assert, assertNot or assertEq, or stops the run. A precondition is written as an
if around the assertions. Properties of foo_test.wsk are read with foo.wsk when
the test file is among the files (./... and directories include it; "verify
foo.wsk" reads foo.wsk alone). A property is reported by name, "proved:
property propX"; one with no assertion an input reaches is unknown. With
-strict, a property that is unknown or skipped exits 1 (one reported not proved,
as below, does not). An unknown
property is run on generated inputs, as a function that is not proved is below,
unless -no-try is given; there, unlike for a function, an input on which a callee
breaks its ensures fails the property. whisker test still runs a proved property.

With no files, every .wsk file of the current directory and its subdirectories
is verified, as with ./... ; "." reads only the current directory.

Where more than one file is reported on, imported ones among them (a file and
its test file count as one), the lines of each file follow "in <file>:".

Each function is reported as one of:
  proved: f                           no input breaks its contract
  counterexample: f (x = -128)        this input does; the exit status is 1
  unknown: f (reason)                 z3 did not decide it in the steps it is given
                                      (-steps); the exit status is 1
  undecided: f (reason)               z3 was stopped before it had made its steps,
                                      by -timeout or by the system, or a run of the
                                      program before its own: nothing is known
                                      of f, so run it again; the exit status is 1
  not proved: f (reason)              it calls Go that is not read, which only a
                                      run can try, and no generated input broke
                                      it; no effect on the exit status, even with
                                      -strict (with -no-try it is skipped)
  skipped: f (reason)                 outside what is translated, such as a call of
                                      sort or parseFloat, a list of floats, the
                                      length of a dict, or recursion other than
                                      on a part a pattern took off a parameter or
                                      by a measure verify finds, as an integer
                                      that falls or rises at every call; no effect
                                      on the exit status, unless -strict is given
                                      for a function with a contract

A branch of an if, or an arm of a match with a guard, that no input meeting the
requires reaches is named after the function's lines, and does not change the
exit status unless -strict is given:
  unreachable: a.wsk:3: else if x > 20 (no input reaches it)
One z3 does not decide is not named.

A counterexample names the clause it breaks on the line under it, after the
clause's requirement ID when it has one: breaks: PASSWORD-2 (ensures result).

Integers are bit vectors of their own width. Arithmetic on an Int adds a proof that it
does not overflow, where the program would stop, a division a proof that the divisor is
not zero, and xs[i] a proof that the index is in range.

A Go function of the module that a proof reads is also run, compiled, on 100
inputs (edges first) and compared with what the proof takes it to do; one that
differs leaves the proof unknown, with the input and the seed. A counterexample
through Go is reported only when a run of the function breaks on it too.

A function that is skipped or unknown and has an ensures is then run, built as
whisker run builds it but with none of its top level's effects. An input the
solver found and could not confirm is run first; then 100 generated inputs
(edges first) are tried, as whisker test tries a contract, with WHISKER_PROP_COUNT
inputs when it is set. A function that calls Go that is not read is tried on at
least 10,000, whatever WHISKER_PROP_COUNT says. Each function is tried in a run of its own, which ends after
a number of steps, calls and turns of loops, not after a time. An input on
which a function it calls breaks that function's ensures is dropped, as the
proof takes what a callee promises on trust. A run that breaks the contract,
or stops on a defect, is a counterexample, with the exit status 1:
  counterexample: f (x = 3)
    breaks: ensures result > x
    found by a run on generated inputs, seed 42
One no input broke keeps its status, since a run is not a proof, and says so
on the line under it ("tried: 100 generated inputs did not break it, seed 42"),
as does one that was not tried ("not tried: " and why).

Flags:
  -strict                Verify every pure function, not only those with a contract:
                         one with none is proved for its divisions and for the
                         requires of the functions it calls. A skipped function with
                         a contract is a failure, and the exit status is 1 (the skipped
                         lines are printed as before; one without a contract is only
                         reported). Check purity strictly too: a pure function may not
                         call a value of no known type, or a method of a Go value. A branch no
                         input reaches is a failure too
  -steps <n>             How much z3 may do on each question before it is unknown, in
                         steps z3 counts itself (default: 50M, for 50 million, on
                         integers and Bools alone, 25M on the rest, and 12M for a
                         contract that uses toString, parseInt, toUInt, toInt,
                         reverse, or Go such as a strings.Builder or a write through a
                         pointer, which fails nothing where not decided). The answer is
                         the same on a slow or busy machine, which takes longer over it
  -timeout <duration>    Time z3 may run on each question (default: 30m). It is there
                         for a z3 that does not end: one that runs into it is
                         undecided. To give a proof more, or less, use -steps
  -seed <n>              Seed for the inputs the Go functions read are compared on, and
                         for the inputs a contract is tried on (default: WHISKER_PROP_SEED,
                         or 1, the same each time; printed with a difference and
                         with a trial)
  -no-try                Run nothing to try a function that is not proved: the status is
                         the proof's alone, and nothing is built for it

Examples:
  whisker verify abs.wsk
  whisker verify -strict ./...
  whisker verify -steps 200M ./...`,

		"guard": `Usage: whisker guard -since <rev> [-steps <n>] [-timeout <duration>] [files/patterns...]

Report what a change loosened. A person reviews a program's declarations (what a
function promises and what it may do) and the machine checks the rest; guard
finds the declarations that changed for the worse, so that deleting or weakening
one cannot pass unseen. It reads each file as it was at the git revision and as
it is now, and prints one line for each of:
  - a requires / ensures clause removed or changed; a clause
    is compared as written, so a rewritten one counts, whether stronger or not
  - a requires added to a function that had a contract, unless z3 proves that it
    asks no more
  - something a clause uses changed, directly or through others: a function, a
    top-level binding, a type, a Go function of the module
  - the order or the types of the parameters, or the type of the result, of a
    function with a contract, and a type of its parameters that a requires was
    added to
  - a requires clause of a type removed or changed, and a type that had one
    removed (or renamed)
  - a pure function made an effect function
  - a function that had a contract removed (or renamed)
  - a property removed, or its parameters or an assertion of it changed
  - a Go import added
  - the proof file of a file that still has a contract removed (foo.lean
    beside foo.wsk, which check has Lean check)
Adding an ensures, removing an import and removing a function with no contract are
not reported. The exit status is 1 if anything is reported.

With no files, every .wsk file changed since the revision is compared,
including those deleted and those not yet added to git, and each whose proof
file changed.

Flags:
  -since <rev>           The git revision to compare with (required), such as
                         HEAD, main or a commit; -since=<rev> works too
  -steps <n>             As in verify: how much z3 may do to prove that a changed
                         contract asks no more and promises no less
  -timeout <duration>    As in verify: the time z3 may run on each question
                         (default: 30m)

Examples:
  whisker guard -since HEAD
  whisker guard -since main ./...
  whisker guard -since=v1.2.0 abs.wsk`,

		"check": `Usage: whisker check [-since <rev>] [-steps <n>] [-timeout <duration>] [-no-try] [-no-lean] [-allow-empty] [files/patterns...]

The one gate to put in CI or an agent hook. It runs three steps on the same files,
and always runs each, so every problem is shown and not only the first:
  1. verify -strict: each pure function must be proved, one with no contract too
     (for its divisions and the requires of what it calls), and no function with
     a contract may be skipped or count as a purity failure (see whisker verify),
     except that one calling Go that is not read passes when generated inputs do
     not break it, and is counted in the last line as not proved.
     A function that is not proved is tried on generated inputs, and one an input
     breaks is reported with it. z3 4.13.3 or a later 4.13 must be on the PATH.
  2. guard -since <rev>, when -since is given: no declaration may have been
     loosened since that git revision (see whisker guard).
  3. prove -check foo.lean foo.wsk, for each file foo.wsk with a proof file
     foo.lean beside it: Lean must take its proofs again, with no AI, and it
     must have a proof of every theorem the file states now (see whisker
     prove). Lean must be installed; -no-lean skips this step and says so.
     With -since, each theorem that reads a definition that changed since the
     revision is named first, as in
       foo.lean: clamp_ensures_1 reads Go lib.Clamp, which changed since HEAD~1
     A file with no proof file has no third step.

With no files, verify reads ./... (the current directory and its subdirectories),
and guard compares the .wsk files changed since the revision (see whisker guard).
The exit status is 1 if a step failed, and 0 if all passed. The last line says
which: "All checks passed" or "check refused this change". The contract of an
effect fn is never proved, only checked when it runs: each is named, and the last
line says how many there are ("All checks passed, but 1 contract is not proved").
With no files at
all, check refuses and says so once; -allow-empty makes that a pass.

Flags:
  -since <rev>           Also run guard against this git revision; -since=<rev> works too
  -steps <n>             As in verify: how much z3 may do on each question
                         (default: 50M on integers and Bools alone, 25M on the
                         rest, and 12M for a contract that fails nothing where not
                         decided, as whisker help verify says)
  -timeout <duration>    As in verify: the time z3 may run on each question
                         (default: 30m)
  -no-try                Pass -no-try to verify: a function that is not proved is not run
  -no-lean               Do not check the proof files, and say so (for a machine
                         with no Lean)
  -allow-empty           Pass, with a note, when there are no files (for an agent hook
                         in a project without .wsk files)

Examples:
  whisker check ./...
  whisker check -since main ./...
  whisker check -since=HEAD abs.wsk
  whisker check -allow-empty -since HEAD ./...`,

		"lint": `Usage: whisker lint [files/patterns...]

Run static analysis on .wsk files. Without arguments, checks all *.wsk files
in the current directory.

Patterns:
  ./...                  Recursively check all *.wsk files
  dir/...                Recursively check all *.wsk under dir/
  dir/                   Check *.wsk in dir/ (non-recursive)
  file.wsk              Check a specific file

Rules:
  unused-var             Declared variables must be used
  unreachable-arm        A match arm the arms before it already cover
  empty-block            Function/if bodies must not be empty
  shadows-builtin        A binding must not take the name of a builtin, or of a declared type
  shadows-outer          A := must not hide a name of an outer block in the function

Examples:
  whisker lint hello.wsk
  whisker lint ./...
  whisker lint examples/`,

		"version": `Usage: whisker version

Print the version, commit hash, and build date of the whisker compiler.`,

		"help": `Usage: whisker help [command]

Show help for the whisker compiler or a specific command.

Examples:
  whisker help
  whisker help run
  whisker help build`,
	}

	text, ok := helps[cmd]
	return text, ok
}

// stdWriter writes to the writer w gives at the time of writing, so that a
// test that replaces os.Stderr or os.Stdout sees what the tool writes.
type stdWriter struct{ w func() io.Writer }

func (s stdWriter) Write(p []byte) (int, error) {
	return s.w().Write(p)
}

// cannotRead reports a file the tool could not read.
func cannotRead(w io.Writer, name string, err error) {
	report(w, &compiler.ReadError{Path: name, Err: err})
}

// report writes err on a line of its own.
func report(w io.Writer, err error) {
	fmt.Fprintln(w, err)
}

// errOut is where the tool writes its messages: os.Stderr, as it is at the
// time of writing.
var errOut io.Writer = stdWriter{func() io.Writer { return os.Stderr }}

// outOut is errOut for the few messages the tool writes to stdout. Data the
// tool writes there (generated Go, formatted source, a Lean file) bypasses it.
var outOut io.Writer = stdWriter{func() io.Writer { return os.Stdout }}
