package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/leanprove"
)

const (
	// defaultAI is the command prove asks when -ai is not given: Claude Code,
	// answering once and leaving.
	defaultAI = "claude -p"
	// defaultTries is how many times the AI is asked when -tries is not given.
	defaultTries = 5
	// aiTimeout and leanTimeout bound one answer of the AI and one check of
	// Lean's, so that a command that hangs does not hold prove for ever.
	aiTimeout   = 15 * time.Minute
	leanTimeout = 10 * time.Minute
	// askTimeout bounds asking Lean which toolchain and version it is.
	askTimeout = time.Minute
)

// The AI and Lean that prove uses; a test gives its own (see runEnv).
var (
	// proveAI runs the AI command in dir, a temporary folder, so that what it
	// does with files of its own is done there and not among the user's.
	proveAI = func(command, dir string) (leanprove.AI, error) {
		ai, err := leanprove.RunCommand(command, dir)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, prompt string) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, aiTimeout)
			defer cancel()
			return ai(ctx, prompt)
		}, nil
	}
	proveLean = func(bin, dir string, stderr io.Writer) (leanSetup, error) {
		path, leanVersion, lib, err := leanLibrary(bin, stderr)
		if err != nil {
			return leanSetup{}, err
		}
		// Lean runs in dir, where a path relative to here would lead nowhere.
		lean := leanprove.RunLean(path, dir, lib.Path)
		return leanSetup{
			check: func(ctx context.Context, src, exported string) (leanprove.Run, error) {
				ctx, cancel := context.WithTimeout(ctx, leanTimeout)
				defer cancel()
				return lean(ctx, src, exported)
			},
			version: leanVersion,
			lib:     lib.Path,
		}, nil
	}
	// leanCache is the folder Whisker's Lean library is built in: the user's
	// cache folder's whisker/lean when "". A test puts a folder of its own.
	leanCache string
)

// leanLibrary finds the lean program bin, settles its toolchain and asks its
// version, as prove does, and answers the program's path, its version and
// Whisker's Lean library built with it (see leanprove.BuildLibrary): built the
// first time and kept, and a note of that goes to stderr. A Lean outside the
// range the library supports is refused, and so is a library that did not
// build.
func leanLibrary(bin string, stderr io.Writer) (path, leanVersion string, lib leanprove.Library, err error) {
	path, err = exec.LookPath(bin)
	if err != nil {
		return "", "", leanprove.Library{}, fmt.Errorf("lean is not installed (%s was not found): install Lean %s, or give its path with -lean", bin, leanprove.SupportedRange())
	}
	// Lean runs in a folder of its own, where a path relative to here would
	// lead nowhere, and where elan would not find the project's
	// lean-toolchain: the toolchain is settled here.
	if path, err = filepath.Abs(path); err != nil {
		return "", "", leanprove.Library{}, err
	}
	ask, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	path = leanprove.ResolveLean(ask, path)
	leanVersion = leanprove.LeanVersion(ask, path)
	build, cancelBuild := context.WithTimeout(context.Background(), leanTimeout)
	defer cancelBuild()
	lib, err = leanprove.BuildLibrary(build, leanprove.LibraryOptions{Lean: path, LeanVersion: leanVersion, Version: version, Cache: leanCache})
	if err != nil {
		return "", "", leanprove.Library{}, err
	}
	if lib.Built {
		fmt.Fprintf(stderr, "note: whisker's Lean library was built for this Lean in %s, where it is kept from now on\n", lib.Path)
	}
	return path, leanVersion, lib, nil
}

// leanSetup is the Lean prove runs: check has it check a file, version is
// what it says it is, and lib is the folder of Whisker's Lean library built
// with it, which the file imports.
type leanSetup struct {
	check   leanprove.Lean
	version string
	lib     string
}

func runProveCommand(args []string) {
	os.Exit(runProve(&runEnv{}, args, os.Stdout, errOut))
}

// runProve exports a file as Lean, asks an AI for the proofs of its theorems,
// and writes the file with the proofs Lean took, a sorry for each other when
// it did not take every one, and reports each theorem. The proofs of the file
// of -o that Lean still takes are kept, and the AI is asked only for the
// others. A theorem a counterexample shows false is not asked for, unless
// -no-try leaves the search out. With -check, the proofs of a file written
// before are checked again, and no AI is asked. It answers the exit status.
// The AI, the Lean and the settings of the inputs are e's.
func runProve(e *runEnv, args []string, stdout, stderr io.Writer) int {
	var file, out, check string
	aiCommand, leanBin, tries, try := defaultAI, "lean", defaultTries, true
	settings := e.propSettings(nil)
	given := map[string]bool{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-no-try" {
			given[a], try = true, false
			continue
		}
		flag, value, hasValue := strings.Cut(a, "=")
		switch flag {
		case "-o", "-ai", "-lean", "-tries", "-seed", "-check":
			given[flag] = true
			if !hasValue {
				if i+1 >= len(args) {
					fmt.Fprintf(stderr, "error: %s needs a value\n", flag)
					return 1
				}
				i++
				value = args[i]
			}
			switch flag {
			case "-check":
				// An empty file is turned away here: a -check that went on
				// with none would ask the AI and write proofs.
				if value == "" {
					fmt.Fprintln(stderr, "error: -check needs the proof file to check")
					return 1
				}
				check = value
			case "-o":
				out = value
			case "-ai":
				aiCommand = value
			case "-lean":
				leanBin = value
			case "-tries":
				n, err := strconv.Atoi(value)
				if err != nil || n < 1 {
					fmt.Fprintf(stderr, "error: -tries must be 1 or more, got %q\n", value)
					return 1
				}
				tries = n
			case "-seed":
				n, err := strconv.ParseUint(value, 10, 64)
				if err != nil {
					fmt.Fprintf(stderr, "error: -seed must be a non-negative whole number, got %q\n", value)
					return 1
				}
				settings.given = &n
			}
			continue
		}
		switch {
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(stderr, "error: Unknown flag for prove: %s\n", a)
			return 1
		case file != "":
			fmt.Fprintln(stderr, "error: prove takes one file")
			return 1
		default:
			file = a
		}
	}
	if file == "" {
		fmt.Fprintln(stderr, "error: Please specify a .wsk file")
		return 1
	}
	if check != "" {
		for _, flag := range []string{"-o", "-ai", "-tries", "-no-try"} {
			if given[flag] {
				fmt.Fprintf(stderr, "error: -check takes no %s: it asks no AI and writes nothing\n", flag)
				return 1
			}
		}
	}

	// The Go sources are taken as they are before export lean reads them:
	// each step that builds them again stops prove when they changed.
	sources, snapErr := compiler.New(nil).SnapshotGoSources(file)
	ex, release, ok := exportLeanKeeping(file, stderr)
	defer release()
	if !ok {
		return 1
	}
	switch {
	case ex.gp == nil || !sources.ImportedBy(ex.prog):
		sources = nil
	case snapErr != nil:
		report(stderr, snapErr)
		return 1
	}
	res := ex.res
	f, err := leanprove.Read(res.Source)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if len(f.Theorems) == 0 {
		fmt.Fprintln(stderr, "error: No theorems to prove: a function needs an ensures clause that Lean can say, or the file a property it can")
		return 1
	}
	// The proofs of a file written before are read first: a file that
	// cannot give them is reported before anything is run.
	var kept *leanprove.Proofs
	var committed string
	switch {
	case check != "":
		var proofs leanprove.Proofs
		if proofs, committed, ok = proofsToCheck(check, f, stderr); !ok {
			return 1
		}
		kept = &proofs
	case out != "":
		if kept, ok = proofsToKeep(out, f, stderr); !ok {
			return 1
		}
	}
	dir, err := os.MkdirTemp("", "whisker-prove-")
	if err != nil {
		fmt.Fprintf(stderr, "error: Cannot make a folder for Lean: %v\n", err)
		return 1
	}
	defer os.RemoveAll(dir)
	// The AI and Lean each have a folder of their own: nothing the AI leaves
	// in its folder is where Lean reads.
	aiDir, leanDir := filepath.Join(dir, "ai"), filepath.Join(dir, "lean")
	for _, d := range []string{aiDir, leanDir} {
		err = os.Mkdir(d, 0o700)
		if err != nil {
			fmt.Fprintf(stderr, "error: Cannot make a folder for Lean: %v\n", err)
			return 1
		}
	}
	setup, err := e.proveLean()(leanBin, leanDir, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	lean := setup.check
	// A proof is about the model: one that differs from the program would
	// prove what the program does not do, so the two are compared first.
	if !unchangedThrough(sources, stderr, func(stderr io.Writer) bool {
		return e.proveCompare()(model{path: file, source: ex.source, under: ex.under, files: ex.files, prog: ex.prog, res: res, f: f, gp: ex.gp, leanBin: leanBin, lib: setup.lib, dir: leanDir, settings: settings, plant: e.plantLean(), perInput: e.comparePerInput(), goPerCall: e.goPerCall}, stderr)
	}) {
		return 1
	}
	if check != "" {
		code := checkProofs(check, f, *kept, committed, lean, stderr)
		if code == 0 {
			noteOutside(file, ex.prog, res, stderr)
		}
		return code
	}
	// The AI command is looked for when the AI is first asked: with every
	// proof of the file of -o kept, or each theorem without one refused, it
	// is not asked, and need not be there.
	var asker leanprove.AI
	var noAI error
	ai := func(ctx context.Context, prompt string) (string, error) {
		if asker == nil {
			if asker, noAI = e.proveAI()(aiCommand, aiDir); noAI != nil {
				return "", noAI
			}
		}
		return asker(ctx, prompt)
	}
	// A theorem the program breaks cannot be proved: verify looks for a
	// counterexample to each first, and the AI is not asked for one a run
	// confirms.
	var found searched
	if try && !unchangedThrough(sources, stderr, func(stderr io.Writer) bool {
		found, ok = e.proveSearch()(search{path: file, ex: ex, settings: settings}, stderr)
		if changed := ex.files.changed(); ok && ex.imports && changed != "" {
			// The runs of the search read the files imported again.
			fmt.Fprintf(stderr, "error: %s changed while prove ran, so what it found may not be of the theorems: run prove again\n", changed)
			return false
		}
		return ok
	}) {
		return 1
	}

	outcome, err := leanprove.Prove(context.Background(), f, ai, lean, leanprove.Options{
		Tries:       tries,
		LeanVersion: setup.version,
		Log:         stderr,
		Kept:        kept,
		Refused:     found.refused,
	})
	// An error after the search would leave the theorems it refused unsaid,
	// and what shows each false: they are said before it.
	fail := func(msg string) int {
		reportRefused(found, stderr)
		fmt.Fprintln(stderr, msg)
		return 1
	}
	if noAI != nil {
		return fail("error: " + noAI.Error())
	}
	if err != nil {
		return fail("error: " + err.Error())
	}
	// When Lean took the proofs of some theorems and not of the others, the
	// file is written with those it took, and a sorry for each other.
	if outcome.Source != "" {
		if out != "" {
			if err := writeWhole(out, outcome.Source); err != nil {
				return fail("error: Cannot write " + out + ": " + err.Error())
			}
		} else if _, err := fmt.Fprint(stdout, outcome.Source); err != nil {
			return fail("error: Cannot write the Lean file: " + err.Error())
		}
	}
	reportTheorems(outcome, out, found.found, restsOf(res), stderr)
	noteOutside(file, ex.prog, res, stderr)
	if outcome.Proved {
		if outcome.Tries == 0 {
			fmt.Fprintf(stderr, "note: every proof was kept from %s; the AI was not asked\n", out)
		}
		return 0
	}
	var refused, left []string
	for _, t := range outcome.Theorems {
		switch {
		case t.Refused:
			refused = append(refused, t.Name)
		case !t.Proved:
			left = append(left, t.Name)
		}
	}
	written := "nothing is written"
	switch {
	case outcome.Source == "":
	case out != "":
		written = out + " is written with the proofs Lean took and a sorry for each other"
	default:
		written = "the file is written with the proofs Lean took and a sorry for each other"
	}
	if len(refused) > 0 {
		msg := "error: A counterexample shows " + strings.Join(refused, ", ") + " false, so no proof was asked for"
		if len(left) == 0 {
			msg += "; " + written
		}
		fmt.Fprintln(stderr, msg)
	}
	switch {
	case len(left) == 0:
	case outcome.Source == "":
		fmt.Fprintf(stderr, "error: Lean did not take the proofs after %s; nothing is written\n", triesOf(outcome.Tries))
	case out != "":
		fmt.Fprintf(stderr, "error: Lean did not take a proof of %s after %s; %s\n  whisker prove -o %s asks the AI for those alone\n",
			strings.Join(left, ", "), triesOf(outcome.Tries), written, out)
	default:
		fmt.Fprintf(stderr, "error: Lean did not take a proof of %s after %s; %s\n",
			strings.Join(left, ", "), triesOf(outcome.Tries), written)
	}
	return 1
}

// mostSaid bounds how many of the problems of a theorem, or of those in no
// theorem's proof, are shown.
const mostSaid = 20

// restsOf is, of each theorem of res by its name, the theorems it rests on
// (see leanexport.Theorem.Rests).
func restsOf(res *leanexport.Result) map[string][]string {
	rests := map[string][]string{}
	for _, t := range res.Theorems {
		rests[t.Name] = t.Rests
	}
	return rests
}

// reportTheorems writes how each theorem ended, on a line of its own, as
// verify writes how each function did: proved, kept from the file of -o,
// keptFrom, refused, with the counterexample that shows it false, or failed
// after the tries, with what Lean said last of its proof and what verify
// found of its function (found, see searched). A theorem that rests on one
// with no proof (rests, see leanexport.Theorem.Rests) is not said to be
// proved, though Lean took its own: it says nothing of the program until the
// others are. The problems of the last try that are in no theorem's proof
// follow.
func reportTheorems(o leanprove.Outcome, keptFrom string, found, rests map[string][]string, stderr io.Writer) {
	unproved := map[string]bool{}
	for _, t := range o.Theorems {
		unproved[t.Name] = !t.Proved
	}
	for _, t := range o.Theorems {
		var on []string
		for _, r := range rests[t.Name] {
			if unproved[r] {
				on = append(on, r)
			}
		}
		if t.Inherits && len(on) == 0 {
			// Its proof uses one, which Lean says without naming it.
			for _, other := range o.Theorems {
				if !other.Proved {
					on = append(on, other.Name)
				}
			}
			fmt.Fprintf(stderr, "failed: %s (its proof rests on a theorem not proved, of %s)\n", t.Name, strings.Join(on, ", "))
			fmt.Fprintln(stderr, "  Lean took its proof, which is kept")
			continue
		}
		switch {
		case t.Proved && len(on) > 0:
			fmt.Fprintf(stderr, "failed: %s (it rests on %s, which %s not proved)\n", t.Name, strings.Join(on, ", "), isAre(len(on)))
			fmt.Fprintln(stderr, "  Lean took its proof, which is kept")
		case t.Kept:
			fmt.Fprintf(stderr, "proved: %s (kept from %s)\n", t.Name, keptFrom)
		case t.Proved:
			fmt.Fprintf(stderr, "proved: %s\n", t.Name)
		case t.Refused:
			fmt.Fprintf(stderr, "refused: %s (counterexample)\n", t.Name)
			writeSaid(stderr, found[t.Name])
		default:
			fmt.Fprintf(stderr, "failed: %s (after %s)\n", t.Name, triesOf(o.Tries))
			writeSaid(stderr, t.Said)
			writeSaid(stderr, found[t.Name])
		}
	}
	if len(o.Other) > 0 {
		fmt.Fprintln(stderr, "in the last try:")
		writeSaid(stderr, o.Other)
	}
}

// noteOutside says which ensures each theorem of res, the export of file, rests
// on that are not proved here: those of the file that a test file tests, and of
// a file imported, whose theorems are in the export of that file.
func noteOutside(file string, prog *ast.Program, res *leanexport.Result, stderr io.Writer) {
	in := map[string]string{}
	for _, s := range prog.Stmts {
		if fn, ok := s.(*ast.FuncStmt); ok {
			in[fn.Name] = fn.Pos().File
		}
	}
	for _, t := range res.Theorems {
		byFile := map[string][]string{}
		var files []string
		for _, fn := range t.RestsOutside {
			if byFile[in[fn]] == nil {
				files = append(files, in[fn])
			}
			byFile[in[fn]] = append(byFile[in[fn]], fn)
		}
		for _, f := range files {
			fmt.Fprintf(stderr, "note: %s rests on the ensures of %s, which this does not prove: whisker prove %s does\n",
				t.Name, prog.Shown(file, strings.Join(byFile[f], ", ")), f)
		}
	}
}

// isAre is the verb of n things.
func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// reportRefused writes, as reportTheorems does, each theorem the search
// refused, with the counterexample that shows it false: for an error that
// stops prove before it says how each theorem ended.
func reportRefused(s searched, stderr io.Writer) {
	for _, name := range s.refused {
		fmt.Fprintf(stderr, "refused: %s (counterexample)\n", name)
		writeSaid(stderr, s.found[name])
	}
}

// triesOf is n tries, as a message says it.
func triesOf(n int) string {
	if n == 1 {
		return "1 try"
	}
	return strconv.Itoa(n) + " tries"
}

// writeSaid writes problems, indented, at most mostSaid of them.
func writeSaid(stderr io.Writer, problems []string) {
	for i, p := range problems {
		if i == mostSaid {
			fmt.Fprintf(stderr, "  ... and %d more\n", len(problems)-mostSaid)
			break
		}
		fmt.Fprintf(stderr, "  %s\n", p)
	}
}

// writeWhole writes text to path. A file already there is replaced in one
// rename, by a temporary file beside it with its permissions, so that a write
// that fails half way leaves it whole: a proof written before is not lost to
// one that could not be written. A symbolic link is followed, so the file it
// points to is replaced and the link stays a link. A new file is made as
// os.WriteFile makes one, with what the umask leaves of 0644.
func writeWhole(path, text string) (err error) {
	target, err := filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		return writeNew(path, text)
	}
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	_, err = tmp.WriteString(text)
	if err != nil {
		return err
	}
	err = tmp.Chmod(info.Mode().Perm())
	if err != nil {
		return err
	}
	err = tmp.Close()
	if err != nil {
		return err
	}
	return renameFile(tmp.Name(), target)
}

// writeNew makes the file at path, which is not there yet, and writes text to
// it. A file that could not be written whole is removed.
func writeNew(path, text string) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(path)
		}
	}()
	_, err = f.WriteString(text)
	if err != nil {
		return err
	}
	return f.Close()
}
