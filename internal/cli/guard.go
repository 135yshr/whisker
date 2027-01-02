package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/scope"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

func runGuardCommand(args []string) {
	os.Exit(runGuard(&runEnv{}, args, outOut, errOut))
}

// guardTarget is one file to compare.
type guardTarget struct {
	name string // as shown
	dir  string // where git runs
	spec string // the path git reads the old version by, relative to dir
	path string // the current file, which may no longer exist
	top  string // the top of its repository
	rel  string // its path relative to top, slash separated
	// forGo is set when the file is compared only because the Go of its
	// module changed (see guardgo.go).
	forGo bool
}

// runGuard compares the declarations of each file with the ones it had at a git
// revision, and reports each that was loosened: a contract clause removed or
// changed, a requires added to a function that had a contract, something its
// clauses use changed (see guardUses), a pure function made effectful, a
// function with a contract removed,
// a Go import added, a model of a Go interface added, removed or changed (see
// guard_model.go); and, where the Go of the file's module changed, a Go
// function its proofs read that is no longer pure or depends on a Go package
// it did not (see guardgo.go); and the proof file of a file that still has a
// contract removed. With no files named, the files compared are the .wsk files
// changed since the revision, those whose module's Go changed, and those whose
// proof file changed. A directory, or a pattern with /..., names the .wsk files
// it had at the revision too.
// Those are what a person reviews; everything else is left to the checks. It
// answers the exit status: 1 when something was loosened or a file could not
// be compared.
func runGuard(e *runEnv, args []string, stdout, stderr io.Writer) int {
	since := ""
	var limit verify.Limit
	var patterns []string
	for i := 0; i < len(args); i++ {
		if n, err := limitFlag(&limit, args, i); err != nil {
			report(stderr, err)
			return 1
		} else if n > 0 {
			i += n - 1
			continue
		}
		switch {
		case args[i] == "-since":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "error: -since needs a revision")
				return 1
			}
			i++
			since = args[i]
		case strings.HasPrefix(args[i], "-since="):
			since = strings.TrimPrefix(args[i], "-since=")
		case strings.HasPrefix(args[i], "-"):
			fmt.Fprintf(stderr, "error: Unknown flag for guard: %s\n", args[i])
			return 1
		default:
			patterns = append(patterns, args[i])
		}
	}
	if since == "" {
		fmt.Fprintln(stderr, "error: guard needs -since <rev>, the revision to compare with")
		return 1
	}

	// What changed, and the revision's tree, are read once per repository.
	sinces := map[string]*goSince{}
	sinceAt := func(top string) (*goSince, error) {
		if g, ok := sinces[top]; ok {
			return g, nil
		}
		g, err := newGoSince(top, since)
		if err != nil {
			return nil, err
		}
		g.said = func(read []compiler.GoModule, old bool) {
			sayModules(&e.modules, stderr, since, g.trees(), read, old)
		}
		sinces[top] = g
		return g, nil
	}
	defer func() {
		for _, g := range sinces {
			g.letGo()
			g.release()
		}
	}()

	repos := map[string]*guardFiles{}
	filesAt := func(top string) (*guardFiles, error) {
		if repos[top] == nil {
			gs, err := sinceAt(top)
			if err != nil {
				return nil, err
			}
			repos[top] = newGuardFiles(gs)
		}
		return repos[top], nil
	}

	var targets []guardTarget
	under := "" // what check verifies with no files named
	if len(patterns) == 0 {
		from := e.gitDir
		if from == "" {
			from = "."
		}
		top, err := gitOutput(from, "rev-parse", "--show-toplevel")
		if err != nil {
			fmt.Fprintf(stderr, "error: guard needs a git repository: %v\n", err)
			return 1
		}
		top = strings.TrimSpace(top)
		if _, err = gitOutput(top, "rev-parse", "--verify", "--quiet", since+"^{commit}"); err != nil {
			fmt.Fprintf(stderr, "error: %s is not a revision of this repository\n", since)
			return 1
		}
		if under, err = gitOutput(from, "rev-parse", "--show-prefix"); err != nil {
			fmt.Fprintf(stderr, "error: guard needs a git repository: %v\n", err)
			return 1
		}
		under = strings.TrimSuffix(under, "\n")
		among, err := filesAt(top)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		gs := among.gs
		seen := map[string]bool{}
		for _, name := range gs.changed {
			if !strings.HasSuffix(name, dialect.Whisker.Ext) {
				continue
			}
			seen[name] = true
			targets = append(targets, guardTarget{name: name, dir: top, spec: name, path: filepath.Join(top, filepath.FromSlash(name)), top: top, rel: name})
		}
		// A program whose module's Go changed is compared too, though it did
		// not change itself: what its proofs read of Go may have.
		tracked, err := gitOutput(top, "ls-files", "-z", "--", "*"+dialect.Whisker.Ext)
		if err != nil {
			fmt.Fprintf(stderr, "error: git cannot list files: %v\n", err)
			return 1
		}
		for _, name := range append(gitPaths(tracked), gs.changed...) {
			if seen[name] || !strings.HasSuffix(name, dialect.Whisker.Ext) {
				continue
			}
			seen[name] = true
			path := filepath.Join(top, filepath.FromSlash(name))
			switch {
			case among.importsChanged(name):
				targets = append(targets, guardTarget{name: name, dir: top, spec: name, path: path, top: top, rel: name})
			case len(gs.goChanged(path)) > 0 && among.importsGo(name):
				targets = append(targets, guardTarget{name: name, dir: top, spec: name, path: path, top: top, rel: name, forGo: true})
			case slices.Contains(gs.changed, proofFile(name)):
				// Its proof file changed, and may be gone.
				targets = append(targets, guardTarget{name: name, dir: top, spec: name, path: path, top: top, rel: name})
			}
		}
	} else {
		files, err := resolveLintPaths(patterns)
		if err != nil {
			report(stderr, err)
			return 1
		}
		gone, err := goneTargets(patterns, since)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if len(files)+len(gone) == 0 {
			fmt.Fprintln(stderr, "error: No .wsk files found")
			return 1
		}
		targets = gone
		for _, f := range files {
			dir := filepath.Dir(f)
			if _, err := gitOutput(dir, "rev-parse", "--verify", "--quiet", since+"^{commit}"); err != nil {
				fmt.Fprintf(stderr, "error: %s is not a revision of the repository of %s\n", since, f)
				return 1
			}
			top, err := gitOutput(dir, "rev-parse", "--show-toplevel")
			if err != nil {
				fmt.Fprintf(stderr, "error: guard needs a git repository: %v\n", err)
				return 1
			}
			prefix, err := gitOutput(dir, "rev-parse", "--show-prefix")
			if err != nil {
				fmt.Fprintf(stderr, "error: guard needs a git repository: %v\n", err)
				return 1
			}
			rel := strings.TrimSpace(prefix) + filepath.Base(f)
			targets = append(targets, guardTarget{name: f, dir: dir, spec: "./" + filepath.Base(f), path: f, top: strings.TrimSpace(top), rel: rel})
		}
	}

	// What a file rests on is compared with it, as verify verifies it, whatever
	// the command line names.
	for _, t := range targets {
		g, err := filesAt(t.top)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		g.targets[t.rel] = t
		if strings.HasPrefix(t.rel, under) {
			g.verify(t.rel)
		}
	}
	for _, t := range slices.Clone(targets) {
		targets = append(targets, repos[t.top].addImported(t)...)
	}
	if len(patterns) == 0 {
		slices.SortFunc(targets, func(a, b guardTarget) int { return strings.Compare(a.name, b.name) })
	}
	for _, g := range repos {
		g.findMoves()
	}

	if _, err := verify.FindSolver(); unsupportedSolver(err) && len(targets) > 0 {
		fmt.Fprintf(stderr, "note: %s, so every change to a clause is reported as text\n", solverReason(err))
	}

	status := 0
	for _, t := range targets {
		oldSrc, err := gitFileAt(t.dir, since, t.spec)
		if err != nil {
			fmt.Fprintf(stderr, "error: cannot read %s at %s: %v\n", t.name, since, err)
			return 1
		}
		newSrc := ""
		if data, readErr := os.ReadFile(t.path); readErr == nil {
			newSrc = string(data)
		} else if !os.IsNotExist(readErr) {
			cannotRead(stderr, t.name, readErr)
			return 1
		}
		oldProg, perrs := whisker.Parse(oldSrc, t.name)
		if len(perrs) > 0 {
			fmt.Fprintf(stderr, "error: %s at %s does not parse\n", t.name, since)
			for _, e := range perrs {
				fmt.Fprintln(stderr, e)
			}
			status = 1
			continue
		}
		newProg, perrs := whisker.Parse(newSrc, t.name)
		if len(perrs) > 0 {
			for _, e := range perrs {
				fmt.Fprintln(stderr, e)
			}
			status = 1
			continue
		}
		// A file and its test file are one program. What is compared of the
		// two together is compared by the source file when both are.
		among := repos[t.top]
		_, otherTargeted := among.targets[companionPath(t.rel)]
		said := stderr
		if otherTargeted {
			said = io.Discard // it is compared itself, and reports this
		}
		oldOther, newOther, ok, err := guardCompanion(t, since, said)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if !ok && !otherTargeted {
			status = 1
		}
		isTest := isTestFile(t.path)
		several := among.several(t.rel)
		readGo := among.gs.goSides(t.rel, t.path)
		var lines, notes []string
		if several {
			prove := among.prover(t.rel, func(was, now *ast.Program) tightenProver {
				z3, noSolver := verify.FindSolver()
				if noSolver != nil {
					return nil
				}
				return programProver(z3, was, now, limit, readGo, stderr)
			})
			lines, notes, err = among.guardSeveral(t, ok && !otherTargeted, prove)
			if err != nil {
				fmt.Fprintln(stderr, err)
				status = 1
				continue
			}
		} else {
			lines, notes = guardDecls(t.name, oldProg, newProg, solverProver(oldSrc, newSrc, limit, readGo, stderr))
		}
		if !several && !isTest {
			lines = append(lines, guardUses(t.name, oldProg, newProg, nil, nil)...)
		}
		if ok && !several {
			switch {
			case isTest:
				lines = append(lines, guardUses(t.name, oldProg, newProg, oldOther, newOther)...)
			case !otherTargeted:
				// The test file did not change, but what it uses may have.
				lines = append(lines, guardUses(companionPath(t.name), oldOther, newOther, oldProg, newProg)...)
			}
			switch {
			case !isTest:
				lines = append(lines, guardModels(t.name, joinTest(oldProg, oldOther), joinTest(newProg, newOther))...)
			case !otherTargeted:
				lines = append(lines, guardModels(t.name, joinTest(oldOther, oldProg), joinTest(newOther, newProg))...)
			}
		}
		if newSrc != "" || len(among.moves[t.rel]) > 0 {
			gs, err := sinceAt(t.top)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			if changed := gs.goChanged(among.pathNow(t.rel)); len(changed) > 0 {
				if t.forGo {
					notes = append(notes, fmt.Sprintf("%s: compared because the Go of its module changed since %s (%s)", t.name, since, shortList(changed)))
				}
				files := []goFile{{name: t.name, rel: t.rel, path: t.path, prog: oldProg, reads: true}}
				if ok && isTest {
					files[0].tested = oldOther
				}
				if ok && !isTest && !otherTargeted && len(newOther.Stmts) > 0 {
					files = append(files, goFile{name: companionPath(t.name), rel: companionPath(t.rel), path: companionPath(t.path), prog: oldOther, tested: oldProg})
				}
				for i, f := range files {
					if several {
						var err error
						if files[i], err = among.goFileOf(f.name, f.rel, f.reads); err != nil {
							fmt.Fprintf(stderr, "error: %s at %s cannot be read with what it imports:\n%v\n", f.name, since, err)
							status = 1
							continue
						}
						f = files[i]
					}
					goLines, err := gs.guardGo(f)
					if err != nil {
						fmt.Fprintf(stderr, "error: %v\n", err)
						status = 1
					}
					lines = append(lines, goLines...)
				}
			}
		}
		if newSrc != "" {
			line, err := guardProofFile(t, since, newProg)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				status = 1
			}
			if line != "" {
				lines = append(lines, line)
			}
		}
		for _, line := range lines {
			fmt.Fprintln(stdout, line)
			status = 1
		}
		for _, note := range notes {
			fmt.Fprintln(stdout, note)
		}
	}
	if status != 0 {
		fmt.Fprintf(stderr, "error: guard found declarations that were loosened since %s, a person should review them\n", since)
		return 1
	}
	fmt.Fprintf(stdout, "No declarations loosened since %s\n", since)
	return 0
}

// goneTargets are the .wsk files that a pattern (a directory, or one with /...)
// stood for at the revision and that are not there now: all they declared is
// gone, or moved, which a pattern of the files there are does not show.
func goneTargets(patterns []string, since string) ([]guardTarget, error) {
	var out []guardTarget
	seen := map[string]bool{}
	for _, p := range patterns {
		root, deep := strings.CutSuffix(p, "/...")
		if !deep {
			root, deep = strings.CutSuffix(p, string(filepath.Separator)+"...")
		}
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			continue
		}
		top, err := gitOutput(root, "rev-parse", "--show-toplevel")
		if err != nil {
			return nil, fmt.Errorf("guard needs a git repository: %v", err)
		}
		top = strings.TrimSpace(top)
		if _, err = gitOutput(root, "rev-parse", "--verify", "--quiet", since+"^{commit}"); err != nil {
			return nil, fmt.Errorf("%s is not a revision of the repository of %s", since, root)
		}
		prefix, err := gitOutput(root, "rev-parse", "--show-prefix")
		if err != nil {
			return nil, fmt.Errorf("guard needs a git repository: %v", err)
		}
		args := []string{"ls-tree", "-z", "--name-only"}
		if deep {
			args = append(args, "-r")
		}
		// The names are relative to root, and are those under it.
		listed, err := gitOutput(root, append(args, since)...)
		if err != nil {
			return nil, fmt.Errorf("git cannot list the files at %s: %v", since, err)
		}
		for _, name := range gitPaths(listed) {
			path := filepath.Join(root, filepath.FromSlash(name))
			if !strings.HasSuffix(name, dialect.Whisker.Ext) || seen[absPath(path)] {
				continue
			}
			if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
				continue
			}
			seen[absPath(path)] = true
			rel := strings.TrimSuffix(prefix, "\n") + name
			// Its directory may be gone too, so git runs at the top.
			out = append(out, guardTarget{name: path, dir: top, spec: rel, path: path, top: top, rel: rel})
		}
	}
	return out, nil
}

// guardCompanion reads the companion of the target (see companionPath) as it
// was at the revision and as it is now; a file that is not there is an empty
// program. ok is false when either does not parse, which is reported, unless
// the companion is compared itself and reports it.
func guardCompanion(t guardTarget, since string, stderr io.Writer) (oldProg, newProg *ast.Program, ok bool, err error) {
	path := companionPath(t.path)
	// spec is relative to where git runs, and keeps its ./ when it has one.
	oldSrc, err := gitFileAt(t.dir, since, companionPath(t.spec))
	if err != nil {
		return nil, nil, false, fmt.Errorf("cannot read %s at %s: %v", companionPath(t.name), since, err)
	}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, nil, false, fmt.Errorf("cannot read %s: %v", companionPath(t.name), err)
	}
	name := companionPath(t.name)
	oldProg, oldErrs := whisker.Parse(oldSrc, name)
	newProg, newErrs := whisker.Parse(string(data), name)
	if len(oldErrs)+len(newErrs) == 0 {
		return oldProg, newProg, true, nil
	}
	if len(oldErrs) > 0 {
		fmt.Fprintf(stderr, "error: %s at %s does not parse\n", name, since)
	}
	for _, e := range append(oldErrs, newErrs...) {
		fmt.Fprintln(stderr, e)
	}
	return nil, nil, false, nil
}

func absPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return abs
}

// guardProofFile reports the proof file of the target (see proofFile) as a
// loosening when it was there at the revision and is gone now, while the file
// still has a contract: its Lean proofs are then no longer checked by check.
func guardProofFile(t guardTarget, since string, newProg *ast.Program) (string, error) {
	contracts := false
	fns, _ := guardFuncs(newProg)
	for _, fn := range fns {
		contracts = contracts || len(fn.Requires)+len(fn.Ensures) > 0
	}
	if !contracts {
		return "", nil
	}
	if _, err := os.Stat(proofFile(t.path)); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return "", fmt.Errorf("cannot read %s: %v", proofFile(t.name), err)
		}
		return "", nil
	}
	if _, err := gitOutput(t.dir, "cat-file", "-e", since+":"+proofFile(t.spec)); err != nil {
		return "", nil // it was not there either
	}
	return fmt.Sprintf("%s: proof file %s removed, and the file still has contracts: check no longer checks their Lean proofs", t.name, proofFile(t.name)), nil
}

// gitOutput runs git in dir and answers its standard output.
func gitOutput(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(errb.String()); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return "", err
	}
	return out.String(), nil
}

// gitFileAt answers the contents of spec (a path relative to dir) at rev, or
// "" when the file did not exist then. Any other failure is an error: reading
// it as empty would hide every declaration the file had.
func gitFileAt(dir, rev, spec string) (string, error) {
	if _, err := gitOutput(dir, "cat-file", "-e", rev+":"+spec); err != nil {
		return "", nil
	}
	return gitOutput(dir, "show", rev+":"+spec)
}

// guardCompare lists, one line each, what the new program loosened of the old
// one's declarations; file is the name shown in front of each line. A contract
// clause is compared as it is written (see clauseKey), so a rewritten clause counts
// as loosened: whether it is weaker cannot be told, and the check fails closed.
func guardCompare(file string, oldProg, newProg *ast.Program) []string {
	lines, _ := guardCompareWith(file, oldProg, newProg, nil)
	return lines
}

// tightenProver answers whether the contract of newFn is proved to be no looser
// than oldFn's, both being the function called name.
type tightenProver func(name string, oldFn, newFn *ast.FuncStmt) bool

// solverProver asks z3 (see verify.Tightens) about the functions of two
// programs, given as source. It answers nil, so that every change to a clause is
// reported as text, when z3 is missing or a program does not parse. It parses
// them itself: the checker rewrites what it reads,
// and what guard compares has to stay as written. Each
// question is given limit. That z3 was interrupted is said on stderr.
func solverProver(oldSrc, newSrc string, limit verify.Limit, readGo goSides, stderr io.Writer) tightenProver {
	z3, err := verify.FindSolver()
	if err != nil {
		return nil
	}
	oldProg, oldErrs := whisker.Parse(oldSrc, "")
	newProg, newErrs := whisker.Parse(newSrc, "")
	if len(oldErrs)+len(newErrs) > 0 {
		return nil
	}
	return programProver(z3, oldProg, newProg, limit, readGo, stderr)
}

// programProver is solverProver of programs read already, which are the
// checker's to rewrite. Each is checked, when the first question is asked, with
// the Go it imports as readGo reads it for its side: the old one with the Go of
// the revision, the new one with the Go as it is, as check reads it. When either
// cannot be read or does not check, nothing is proved.
func programProver(z3 string, oldProg, newProg *ast.Program, limit verify.Limit, readGo goSides, stderr io.Writer) tightenProver {
	var oldInfo, newInfo *checker.TypeInfo
	var oldFns, newFns map[string]*ast.FuncStmt
	checked := false
	check := func(prog *ast.Program, old bool) (*checker.TypeInfo, error) {
		var opts []checker.Option
		if len(guardGoImports(prog)) > 0 && readGo != nil {
			gp, err := readGo(prog, old)
			if err != nil {
				return nil, err
			}
			opts = append(opts, checker.WithGoPackages(gp), checker.WithGoMemberErrors())
		}
		info, errs := checker.New(opts...).Check(prog)
		if len(errs) > 0 {
			return nil, nil
		}
		return info, nil
	}
	return func(name string, oldFn, newFn *ast.FuncStmt) bool {
		unknown := func(why string) {
			// The change is reported as one that was not proved, and why.
			fmt.Fprintf(stderr, "note: whether the contract of %s was only tightened is not known: %s\n", name, strings.TrimPrefix(why, "error: "))
		}
		if !checked {
			checked = true
			var err error
			if oldInfo, err = check(oldProg, true); err != nil {
				unknown("the Go as it was cannot be read: " + err.Error())
			} else if newInfo, err = check(newProg, false); err != nil {
				unknown("the Go cannot be read: " + err.Error())
			}
			oldFns, _ = guardFuncs(oldProg)
			newFns, _ = guardFuncs(newProg)
		}
		if oldInfo == nil || newInfo == nil || strings.Contains(name, ".") {
			return false // a nested function is not translated alone
		}
		oldFn, newFn = oldFns[oldFn.Name], newFns[newFn.Name]
		if oldFn == nil || newFn == nil {
			return false
		}
		tight, err := verify.Tightens(oldProg, oldInfo, oldFn, newProg, newInfo, newFn, z3, limit)
		if err != nil {
			unknown(err.Error())
		}
		return tight
	}
}

// guardCompareWith is guardCompare, and also asks prove (when not nil) about a
// function whose clauses changed: when its new contract is proved no looser,
// the changed clauses are not reported as lines but as notes, which are
// information and not something to review.
func guardCompareWith(file string, oldProg, newProg *ast.Program, prove tightenProver) (out, notes []string) {
	out, notes = guardDecls(file, oldProg, newProg, prove)
	out = append(out, guardUses(file, oldProg, newProg, nil, nil)...)
	return append(out, guardModels(file, oldProg, newProg)...), notes
}

// guardDecls is guardCompareWith without what the declarations use and without
// the models, which are compared with the companion file read too. imported are
// Go packages whose import is not one added: what came from another file used
// them there.
func guardDecls(file string, oldProg, newProg *ast.Program, prove tightenProver, imported ...string) (out, notes []string) {
	req, ens, eff := "requires", "ensures", "effect"
	oldFns, order := guardFuncs(oldProg)
	newFns, newOrder := guardFuncs(newProg)
	renames := guardRenames(oldFns, order, newFns, newOrder, prove)
	// A requirement ID that changed on a clause that did not is information:
	// what the clause asks or promises is the same. It is named with the
	// function as it is called now.
	idNotes := func(name string, renamedReq, renamedEns []string) {
		for _, c := range renamedReq {
			notes = append(notes, fmt.Sprintf("%s: %s: %s %s", file, name, req, c))
		}
		for _, c := range renamedEns {
			notes = append(notes, fmt.Sprintf("%s: %s: %s %s", file, name, ens, c))
		}
	}
	for _, name := range order {
		of := oldFns[name]
		nf, ok := newFns[name]
		if !ok {
			if r, found := renames[name]; found {
				if r.loosened {
					out = append(out, fmt.Sprintf("%s: %s: renamed to %s, and its contract was loosened: it had a contract that the new one does not keep",
						file, name, r.to))
				} else {
					notes = append(notes, fmt.Sprintf("%s: %s: renamed to %s", file, name, r.to))
				}
				to := newFns[r.to]
				_, renamedReq := matchClauses(of.Requires, of.RequiresID, to.Requires, to.RequiresID)
				_, renamedEns := matchClauses(of.Ensures, of.EnsuresID, to.Ensures, to.EnsuresID)
				idNotes(r.to, renamedReq, renamedEns)
			} else if len(of.Requires) > 0 || len(of.Ensures) > 0 {
				out = append(out, fmt.Sprintf("%s: %s: removed, it had a contract", file, name))
			}
			continue
		}
		lostReq, renamedReq := matchClauses(of.Requires, of.RequiresID, nf.Requires, nf.RequiresID)
		lostEns, renamedEns := matchClauses(of.Ensures, of.EnsuresID, nf.Ensures, nf.EnsuresID)
		idNotes(name, renamedReq, renamedEns)
		// A requires added asks more of the callers of a function that had a
		// contract, so what it promises holds of fewer inputs. One that took
		// the place of another is reported as that one changed.
		var addedReq []string
		if hasContract(of) {
			if added, _ := matchClauses(nf.Requires, nf.RequiresID, of.Requires, of.RequiresID); len(added) > len(lostReq) {
				addedReq = added
			}
		}
		if len(lostReq)+len(lostEns)+len(addedReq) > 0 && prove != nil && prove(name, of, nf) {
			notes = append(notes, fmt.Sprintf("%s: %s: contract tightened: the new %s and %s were proved to ask no more and promise no less",
				file, name, req, ens))
			lostReq, lostEns, addedReq = nil, nil, nil
		}
		for _, c := range lostReq {
			out = append(out, fmt.Sprintf("%s: %s: %s removed or changed: %s", file, name, req, c))
		}
		for _, c := range addedReq {
			out = append(out, fmt.Sprintf("%s: %s: %s added: %s", file, name, req, c))
		}
		for _, c := range lostEns {
			out = append(out, fmt.Sprintf("%s: %s: %s removed or changed: %s", file, name, ens, c))
		}
		if !of.Effect && nf.Effect {
			out = append(out, fmt.Sprintf("%s: %s: was pure, now %s", file, name, eff))
		}
	}
	lostTypes, typeNotes := guardTypes(file, oldProg, newProg)
	out, notes = append(out, lostTypes...), append(notes, typeNotes...)
	lost, renamed := guardProperties(file, oldFns, order, newFns, newOrder)
	out, notes = append(out, lost...), append(notes, renamed...)
	out = append(out, guardInvariants(file, oldProg, newProg)...)
	had := map[string]bool{}
	for _, p := range append(guardGoImports(oldProg), imported...) {
		had[p] = true
	}
	for _, p := range guardGoImports(newProg) {
		if !had[p] {
			out = append(out, fmt.Sprintf("%s: go import added: %q", file, p))
			had[p] = true
		}
	}
	return out, notes
}

// lostClauses answers each old clause, as source text, that the new clauses do
// not have (counting repeats).
func lostClauses(old, now []ast.Expr) []string {
	lost, _ := matchClauses(old, noID, now, noID)
	return lost
}

func noID(int) string { return "" }

// clauseKey is what two clauses are compared by: the source text of one, or,
// where that leaves a part out (a match, a lambda, an if), its whole shape.
func clauseKey(e ast.Expr) string {
	s := ast.ExprStringSpelled(e)
	if strings.Contains(s, "…") {
		return "…" + shape(e)
	}
	return s
}

// clauseText is a clause as guard names it. It is for reading only: what is
// not written out is shown as …, so clauses are compared by clauseKey and never
// by this text.
func clauseText(e ast.Expr) string {
	s := ast.ExprStringSpelled(e)
	if strings.Contains(s, "…") {
		s = fmt.Sprintf("%s (line %d)", s, e.Pos().Line)
	}
	return s
}

// matchClauses pairs the old clauses with the new ones that say the same
// (see clauseKey), those with the same requirement ID first, then the rest in the order
// written. A requirement ID is no part of what a clause asks or promises, so
// it does not decide whether a clause was kept. lost answers each old clause
// left with no pair, with its ID in front as it is written
// (`"PASSWORD-2": result`); renamed answers, for each pair whose IDs differ,
// the clause and what became of its ID.
func matchClauses(old []ast.Expr, oldID func(int) string, now []ast.Expr, nowID func(int) string) (lost, renamed []string) {
	type clause struct {
		id   string
		used bool
	}
	left := map[string][]*clause{}
	for i, e := range now {
		k := clauseKey(e)
		left[k] = append(left[k], &clause{id: nowID(i)})
	}
	take := func(s string, ok func(*clause) bool) *clause {
		for _, c := range left[s] {
			if !c.used && ok(c) {
				c.used = true
				return c
			}
		}
		return nil
	}
	var rest []int
	for i, e := range old {
		if take(clauseKey(e), func(c *clause) bool { return c.id == oldID(i) }) == nil {
			rest = append(rest, i)
		}
	}
	for _, i := range rest {
		s, id := clauseText(old[i]), oldID(i)
		c := take(clauseKey(old[i]), func(*clause) bool { return true })
		switch {
		case c == nil && id != "":
			lost = append(lost, fmt.Sprintf("%q: %s", id, s))
		case c == nil:
			lost = append(lost, s)
		case id == "":
			renamed = append(renamed, fmt.Sprintf("%s: requirement ID %q added", s, c.id))
		case c.id == "":
			renamed = append(renamed, fmt.Sprintf("%s: requirement ID %q removed, the clause kept", s, id))
		default:
			renamed = append(renamed, fmt.Sprintf("%s: requirement ID changed from %q to %q", s, id, c.id))
		}
	}
	return lost, renamed
}

// guardFuncs answers the functions of the program by name, and the names in the
// order written. There are no methods in the language (a function takes the
// value as its first parameter), so nothing is keyed by a type; a function
// declared inside another, at any depth of its body, is named outer.inner, and
// the second of that name outer.inner#2.
func guardFuncs(p *ast.Program) (byName map[string]*ast.FuncStmt, order []string) {
	byName = map[string]*ast.FuncStmt{}
	collectFuncs(p.Stmts, "", byName, &order)
	return byName, order
}

func collectFuncs(stmts []ast.Stmt, prefix string, m map[string]*ast.FuncStmt, order *[]string) {
	in := func(node any, prefix string) {
		scope.EachNode(reflect.ValueOf(node), func(fn *ast.FuncStmt) bool {
			name := prefix + fn.Name
			for n := 2; m[name] != nil; n++ {
				name = fmt.Sprintf("%s%s#%d", prefix, fn.Name, n)
			}
			*order = append(*order, name)
			m[name] = fn
			collectFuncs(fn.Body, name+".", m, order)
			return false
		})
	}
	for _, s := range stmts {
		// One inside a statement of the top level that is no function is
		// not of the top level either.
		within := prefix
		if _, isFunc := s.(*ast.FuncStmt); !isFunc && prefix == "" {
			within = "(top level)."
			if v, ok := s.(*ast.VarStmt); ok {
				within = v.Name + "."
			}
		}
		in(s, within)
	}
}

// guardInvariants lists each invariant of a Go loop that the old program
// declares and the new one does not have as it was: removed, or written
// otherwise. What a run of verify takes on trust of a loop is what its
// invariant says, so a change is reported whether it loosens it or not, as a
// contract clause is; an invariant that moved with its loop (see
// ast.InvariantStmt.At) is one removed and another added.
func guardInvariants(file string, oldProg, newProg *ast.Program) []string {
	now := map[string]ast.Expr{}
	for _, s := range newProg.Stmts {
		if inv, ok := s.(*ast.InvariantStmt); ok {
			now[inv.Target()+" "+inv.At] = inv.Cond
		}
	}
	var out []string
	for _, s := range oldProg.Stmts {
		inv, ok := s.(*ast.InvariantStmt)
		if !ok {
			continue
		}
		was := clauseText(inv.Cond)
		switch cond, kept := now[inv.Target()+" "+inv.At]; {
		case !kept:
			out = append(out, fmt.Sprintf("%s: invariant %s at %q removed: %s", file, inv.Target(), inv.At, was))
		case clauseKey(cond) != clauseKey(inv.Cond):
			out = append(out, fmt.Sprintf("%s: invariant %s at %q changed: %s, now %s", file, inv.Target(), inv.At, was, clauseText(cond)))
		}
	}
	return out
}

// guardGoImports answers the Go packages the program imports, in order.
func guardGoImports(p *ast.Program) []string {
	var paths []string
	for _, s := range p.Stmts {
		if f, ok := s.(*ast.FetchStmt); ok && f.Go {
			paths = append(paths, f.Path)
		}
	}
	return paths
}

// guardGoSpecs answers the Go packages the program imports, in order, each with
// the version it names after an @.
func guardGoSpecs(p *ast.Program) []string {
	var specs []string
	for _, s := range p.Stmts {
		if f, ok := s.(*ast.FetchStmt); ok && f.Go {
			spec := f.Path
			if f.Version != "" {
				spec += "@" + f.Version
			}
			specs = append(specs, spec)
		}
	}
	return specs
}

// guardRename is what became of a function with a contract that is gone.
type guardRename struct {
	to       string // the new function that took its place
	loosened bool   // its contract is not proved to be as strong
}

// guardRenames finds, for each top-level function with a contract that is gone,
// the one function of the new program that did not exist before and has the
// same parameters (names and types, in order), result and effect marker. It
// answers a rename only when that is unambiguous: exactly one new function
// keeps the contract (the same clauses as text, or proved no looser by prove),
// or, when none does, exactly one new function has the same signature, which is
// then reported as loosened. A new function claimed by more than one old
// function is not a rename of either.
func guardRenames(oldFns map[string]*ast.FuncStmt, order []string, newFns map[string]*ast.FuncStmt, newOrder []string, prove tightenProver) map[string]guardRename {
	found := map[string]guardRename{}
	claims := map[string]int{}
	for _, name := range order {
		of := oldFns[name]
		if _, ok := newFns[name]; ok || strings.Contains(name, ".") || (len(of.Requires) == 0 && len(of.Ensures) == 0) {
			continue
		}
		var same, kept []string
		for _, cand := range newOrder {
			nf := newFns[cand]
			if _, existed := oldFns[cand]; existed || strings.Contains(cand, ".") || !sameSignature(of, nf) {
				continue
			}
			same = append(same, cand)
			if sameClauses(of, nf) || (prove != nil && prove(name, of, nf)) {
				kept = append(kept, cand)
			}
		}
		switch {
		case len(kept) == 1:
			found[name] = guardRename{to: kept[0]}
			claims[kept[0]]++
		case len(kept) == 0 && len(same) == 1:
			found[name] = guardRename{to: same[0], loosened: true}
			claims[same[0]]++
		}
	}
	for name, r := range found {
		if claims[r.to] > 1 {
			delete(found, name)
		}
	}
	return found
}

// sameClauses reports whether both functions have the same clauses as source
// text (in any order).
func sameClauses(a, b *ast.FuncStmt) bool {
	return len(a.Requires) == len(b.Requires) && len(a.Ensures) == len(b.Ensures) &&
		len(lostClauses(a.Requires, b.Requires)) == 0 && len(lostClauses(a.Ensures, b.Ensures)) == 0
}

// sameSignature reports whether two functions have the same type parameters,
// parameters (names and types, in order), result type and effect marker.
func sameSignature(a, b *ast.FuncStmt) bool {
	if a.Effect != b.Effect || len(a.Params) != len(b.Params) || len(a.TypeParams) != len(b.TypeParams) ||
		typeText(a.ReturnType) != typeText(b.ReturnType) {
		return false
	}
	for i := range a.TypeParams {
		if a.TypeParams[i].Name != b.TypeParams[i].Name || a.TypeParams[i].Constraint != b.TypeParams[i].Constraint {
			return false
		}
	}
	for i, p := range a.Params {
		if p.Name != b.Params[i].Name || typeText(p.TypeAnn) != typeText(b.Params[i].TypeAnn) {
			return false
		}
	}
	return true
}

// typeText writes a type annotation structurally, so that two are equal when
// they are written alike whatever their positions.
func typeText(t ast.TypeExpr) string {
	list := func(ts []ast.TypeExpr) string {
		parts := make([]string, len(ts))
		for i, e := range ts {
			parts[i] = typeText(e)
		}
		return strings.Join(parts, ",")
	}
	switch t := t.(type) {
	case nil:
		return ""
	case *ast.BasicType:
		return t.Name + "[" + list(t.Args) + "]"
	case *ast.NamedType:
		return t.Pkg + "." + t.Name + "[" + list(t.Args) + "]"
	case *ast.FuncTypeExpr:
		return fmt.Sprintf("fn(%s)%s%t", list(t.Params), typeText(t.Return), t.Effect)
	case *ast.TupleTypeExpr:
		return "(" + list(t.Elems) + ")"
	default:
		return fmt.Sprintf("%T@%p", t, t) // not told apart, so never the same as another
	}
}
