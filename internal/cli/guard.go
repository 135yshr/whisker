package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/135yshr/whisker-site/pkg/ast"
	"github.com/135yshr/whisker-site/pkg/checker"
	"github.com/135yshr/whisker-site/pkg/dialect"
	"github.com/135yshr/whisker-site/pkg/verify"
)

func runGuardCommand(args []string) {
	os.Exit(runGuard(args, outOut, errOut))
}

// guardTarget is one file to compare.
type guardTarget struct {
	name string // as shown
	dir  string // where git runs
	spec string // the path git reads the old version by, relative to dir
	path string // the current file, which may no longer exist
}

// runGuard compares the declarations of each file with the ones it had at a git
// revision, and reports each that was loosened: a contract clause removed or
// changed, a pure function made effectful, a function with a contract removed,
// a Go import added. Those are what a person reviews; everything else is left
// to the checks. It answers the exit status: 1 when something was loosened or a
// file could not be compared.
func runGuard(args []string, stdout, stderr io.Writer) int {
	since := ""
	var patterns []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-since":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, say("Hiss! -since needs a revision, nya~"))
				return 1
			}
			i++
			since = args[i]
		case strings.HasPrefix(args[i], "-since="):
			since = strings.TrimPrefix(args[i], "-since=")
		case strings.HasPrefix(args[i], "-"):
			sayf(stderr, "Hiss! Unknown flag for guard: %s, nya~\n", args[i])
			return 1
		default:
			patterns = append(patterns, args[i])
		}
	}
	if since == "" {
		fmt.Fprintln(stderr, say("Hiss! guard needs -since <rev>, the revision to compare with, nya~"))
		return 1
	}

	var targets []guardTarget
	if len(patterns) == 0 {
		top, err := gitOutput(".", "rev-parse", "--show-toplevel")
		if err != nil {
			sayf(stderr, "Hiss! guard needs a git repository: %v, nya~\n", err)
			return 1
		}
		top = strings.TrimSpace(top)
		if _, err = gitOutput(top, "rev-parse", "--verify", "--quiet", since+"^{commit}"); err != nil {
			sayf(stderr, "Hiss! %s is not a revision of this repository, nya~\n", since)
			return 1
		}
		changed, err := gitOutput(top, "diff", "--name-only", "--no-renames", since)
		if err != nil {
			sayf(stderr, "Hiss! git cannot compare with %s: %v, nya~\n", since, err)
			return 1
		}
		fresh, err := gitOutput(top, "ls-files", "--others", "--exclude-standard")
		if err != nil {
			sayf(stderr, "Hiss! git cannot list files: %v, nya~\n", err)
			return 1
		}
		seen := map[string]bool{}
		for _, name := range strings.Split(changed+fresh, "\n") {
			name = strings.TrimSpace(name)
			if name == "" || seen[name] || !strings.HasSuffix(name, d.Ext) {
				continue
			}
			seen[name] = true
			targets = append(targets, guardTarget{name: name, dir: top, spec: name, path: filepath.Join(top, filepath.FromSlash(name))})
		}
		slices.SortFunc(targets, func(a, b guardTarget) int { return strings.Compare(a.name, b.name) })
	} else {
		files, err := resolveLintPaths(patterns)
		if err != nil {
			report(stderr, err)
			return 1
		}
		if len(files) == 0 {
			fmt.Fprintln(stderr, say("Hiss! No .nyan files found, nya~"))
			return 1
		}
		for _, f := range files {
			checkSource(f)
			dir := filepath.Dir(f)
			if _, err := gitOutput(dir, "rev-parse", "--verify", "--quiet", since+"^{commit}"); err != nil {
				sayf(stderr, "Hiss! %s is not a revision of the repository of %s, nya~\n", since, f)
				return 1
			}
			targets = append(targets, guardTarget{name: f, dir: dir, spec: "./" + filepath.Base(f), path: f})
		}
	}

	status := 0
	for _, t := range targets {
		oldSrc, err := gitFileAt(t.dir, since, t.spec)
		if err != nil {
			sayf(stderr, "Hiss! cannot read %s at %s: %v, nya~\n", t.name, since, err)
			return 1
		}
		newSrc := ""
		if data, err := os.ReadFile(t.path); err == nil {
			newSrc = string(data)
		} else if !os.IsNotExist(err) {
			cannotRead(stderr, t.name, err)
			return 1
		}
		oldProg, perrs := parseFile(oldSrc, t.name)
		if len(perrs) > 0 {
			sayf(stderr, "Hiss! %s at %s does not parse, nya~\n", t.name, since)
			for _, e := range perrs {
				fmt.Fprintln(stderr, e)
			}
			status = 1
			continue
		}
		newProg, perrs := parseFile(newSrc, t.name)
		if len(perrs) > 0 {
			for _, e := range perrs {
				fmt.Fprintln(stderr, e)
			}
			status = 1
			continue
		}
		lines, notes := guardCompareWith(d, t.name, oldProg, newProg, solverProver(oldProg, newProg))
		for _, line := range lines {
			fmt.Fprintln(stdout, line)
			status = 1
		}
		for _, note := range notes {
			fmt.Fprintln(stdout, note)
		}
	}
	if status != 0 {
		sayf(stderr, "Hiss! guard found declarations that were loosened since %s, a person should review them, nya~\n", since)
		return 1
	}
	sayf(stdout, "No declarations loosened since %s, nya~\n", since)
	return 0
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
// clause is compared as source text, so a rewritten clause counts as loosened:
// whether it is weaker cannot be told, and the check fails closed.
func guardCompare(dl *dialect.Dialect, file string, oldProg, newProg *ast.Program) []string {
	lines, _ := guardCompareWith(dl, file, oldProg, newProg, nil)
	return lines
}

// tightenProver answers whether the contract of newFn is proved to be no looser
// than oldFn's, both being the function called name.
type tightenProver func(name string, oldFn, newFn *ast.FuncStmt) bool

// solverProver asks z3 (see verify.Tightens) about the functions of two
// programs the checker accepts. It answers nil, so that every change to a
// clause is reported as text, when z3 is missing or a program does not check.
func solverProver(oldProg, newProg *ast.Program) tightenProver {
	z3, err := verify.FindSolver()
	if err != nil {
		return nil
	}
	oldInfo, errs := checker.NewWithDialect(d).Check(oldProg)
	if len(errs) > 0 {
		return nil
	}
	newInfo, errs := checker.NewWithDialect(d).Check(newProg)
	if len(errs) > 0 {
		return nil
	}
	return func(name string, oldFn, newFn *ast.FuncStmt) bool {
		if strings.Contains(name, ".") {
			return false // a nested function is not translated alone
		}
		return verify.Tightens(oldProg, oldInfo, oldFn, newProg, newInfo, newFn, z3, verify.DefaultTimeout, verify.WithDialect(d))
	}
}

// guardCompareWith is guardCompare, and also asks prove (when not nil) about a
// function whose clauses changed: when its new contract is proved no looser,
// the changed clauses are not reported as lines but as notes, which are
// information and not something to review.
func guardCompareWith(dl *dialect.Dialect, file string, oldProg, newProg *ast.Program, prove tightenProver) (out, notes []string) {
	req, ens, eff := dl.Term("beg"), dl.Term("vow"), dl.Term("pounce")
	oldFns, order := guardFuncs(oldProg)
	newFns, newOrder := guardFuncs(newProg)
	renames := guardRenames(dl, oldFns, order, newFns, newOrder, prove)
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
			} else if len(of.Requires) > 0 || len(of.Ensures) > 0 {
				out = append(out, fmt.Sprintf("%s: %s: removed, it had a contract", file, name))
			}
			continue
		}
		lostReq := lostClauses(dl, of.Requires, nf.Requires)
		lostEns := lostClauses(dl, of.Ensures, nf.Ensures)
		if len(lostReq)+len(lostEns) > 0 && prove != nil && prove(name, of, nf) {
			notes = append(notes, fmt.Sprintf("%s: %s: contract tightened: the new %s and %s were proved to ask no more and promise no less",
				file, name, req, ens))
			lostReq, lostEns = nil, nil
		}
		for _, c := range lostReq {
			out = append(out, fmt.Sprintf("%s: %s: %s removed or changed: %s", file, name, req, c))
		}
		for _, c := range lostEns {
			out = append(out, fmt.Sprintf("%s: %s: %s removed or changed: %s", file, name, ens, c))
		}
		if !of.Effect && nf.Effect {
			out = append(out, fmt.Sprintf("%s: %s: was pure, now %s", file, name, eff))
		}
	}
	had := map[string]bool{}
	for _, p := range guardGoImports(oldProg) {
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
func lostClauses(dl *dialect.Dialect, old, now []ast.Expr) []string {
	left := map[string]int{}
	for _, e := range now {
		left[ast.ExprStringIn(e, dl)]++
	}
	var lost []string
	for _, e := range old {
		s := ast.ExprStringIn(e, dl)
		if left[s] > 0 {
			left[s]--
			continue
		}
		lost = append(lost, s)
	}
	return lost
}

// guardFuncs answers the functions of the program by name, and the names in the
// order written. There are no methods in the language (a function takes the
// value as its first parameter), so nothing is keyed by a type; a function
// declared inside another is named outer.inner.
func guardFuncs(p *ast.Program) (byName map[string]*ast.FuncStmt, order []string) {
	byName = map[string]*ast.FuncStmt{}
	collectFuncs(p.Stmts, "", byName, &order)
	return byName, order
}

func collectFuncs(stmts []ast.Stmt, prefix string, m map[string]*ast.FuncStmt, order *[]string) {
	for _, s := range stmts {
		fn, ok := s.(*ast.FuncStmt)
		if !ok {
			continue
		}
		name := prefix + fn.Name
		if _, dup := m[name]; !dup {
			*order = append(*order, name)
		}
		m[name] = fn
		collectFuncs(fn.Body, name+".", m, order)
	}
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
func guardRenames(dl *dialect.Dialect, oldFns map[string]*ast.FuncStmt, order []string, newFns map[string]*ast.FuncStmt, newOrder []string, prove tightenProver) map[string]guardRename {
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
			if sameClauses(dl, of, nf) || (prove != nil && prove(name, of, nf)) {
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
func sameClauses(dl *dialect.Dialect, a, b *ast.FuncStmt) bool {
	return len(a.Requires) == len(b.Requires) && len(a.Ensures) == len(b.Ensures) &&
		len(lostClauses(dl, a.Requires, b.Requires)) == 0 && len(lostClauses(dl, a.Ensures, b.Ensures)) == 0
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
