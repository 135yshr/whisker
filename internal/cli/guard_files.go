package cli

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/link"
	"github.com/135yshr/whisker/pkg/scope"
	"github.com/135yshr/whisker/pkg/whisker"
)

// A file that imports others is compared with them: what its promises use of
// another file is compared as what they use of its own, and a declaration that
// another file has now moved there. Each file imported is compared itself too,
// as verify verifies it. See link.Apart for how the names are told apart.

// guardFiles are the files compared of one repository.
type guardFiles struct {
	gs      *goSince
	targets map[string]guardTarget // by rel
	// verified are those verify reads when it is given the same files, which
	// a declaration can have moved to.
	verified map[string]bool
	// was and now are the files read, "" for one that is not there.
	was, now map[string]string
	moves    link.Moves
	// movedIn are the names each file has now that another had, with that.
	movedIn map[string]map[string]string
}

func newGuardFiles(gs *goSince) *guardFiles {
	return &guardFiles{
		gs: gs, targets: map[string]guardTarget{}, verified: map[string]bool{},
		was: map[string]string{}, now: map[string]string{},
		moves: link.Moves{}, movedIn: map[string]map[string]string{},
	}
}

// text is the file at rel, a path from the top of the repository, as it was at
// the revision or as it is now, and "" when it is not there.
func (g *guardFiles) text(rel string, old bool) string {
	read := g.now
	if old {
		read = g.was
	}
	if text, ok := read[rel]; ok {
		return text
	}
	var text string
	if old {
		text, _ = gitFileAt(g.gs.top, g.gs.since, rel)
	} else if data, err := os.ReadFile(filepath.Join(g.gs.top, filepath.FromSlash(rel))); err == nil {
		text = string(data)
	}
	read[rel] = text
	return text
}

// has reports whether the file at rel is there, which an empty one is.
func (g *guardFiles) has(rel string, old bool) bool {
	if g.text(rel, old) != "" {
		return true
	}
	if old {
		_, err := gitOutput(g.gs.top, "cat-file", "-e", g.gs.since+":"+rel)
		return err == nil
	}
	info, err := os.Stat(filepath.Join(g.gs.top, filepath.FromSlash(rel)))
	return err == nil && !info.IsDir()
}

// real is where the file at rel is, with no symbolic link in it, as the linker
// reads it. It is "" for one that is not in the repository: not there, outside
// it, or in another repository inside it.
func (g *guardFiles) real(rel string, old bool) string {
	top, err := g.tree(old)
	if err != nil {
		return ""
	}
	at, err := filepath.EvalSymlinks(filepath.Join(top, filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	in, err := filepath.Rel(realPath(top), at)
	if err != nil || !filepath.IsLocal(in) {
		return ""
	}
	for dir := filepath.Dir(in); dir != "."; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(top, dir, ".git")); err == nil {
			return ""
		}
	}
	return filepath.ToSlash(in)
}

// parse is the file at rel; nil when it is not there or does not parse.
func (g *guardFiles) parse(rel string, old bool) *ast.Program {
	if !g.has(rel, old) {
		return nil
	}
	text := g.text(rel, old)
	prog, errs := whisker.Parse(text, rel)
	if len(errs) > 0 {
		return nil
	}
	return prog
}

// imported are the files that those at rels import, directly or through others,
// where they are in the repository. lost is set when one is not.
func (g *guardFiles) imported(old bool, rels ...string) (out []string, lost bool) {
	for _, i := range g.imports(old, rels...) {
		if i.at == "" {
			lost = true
		} else if !slices.Contains(rels, i.at) && !slices.Contains(out, i.at) {
			out = append(out, i.at)
		}
	}
	return out, lost
}

// guardImport is an import of a file: the file that writes it, the path it writes
// and where that is, "" when it is not in the repository.
type guardImport struct{ from, path, at string }

// imports are the imports of the files at rels and of those they import.
func (g *guardFiles) imports(old bool, rels ...string) []guardImport {
	var out []guardImport
	seen := map[string]bool{}
	left := slices.Clone(rels)
	for len(left) > 0 {
		rel := left[0]
		left = left[1:]
		prog := g.parse(rel, old)
		if prog == nil {
			continue
		}
		for _, s := range prog.Stmts {
			f, ok := s.(*ast.FetchStmt)
			if !ok || f.Go {
				continue
			}
			at := g.real(path.Join(path.Dir(rel), f.Path+dialect.Whisker.Ext), old)
			out = append(out, guardImport{from: rel, path: f.Path, at: at})
			if at != "" && !seen[at] {
				seen[at] = true
				left = append(left, at)
			}
		}
	}
	return out
}

// importsChanged reports whether a file that the one at rel or its test file
// imports, directly or through others, changed since the revision, or may have:
// one that is gone, or is not in the repository, or that the import did not lead
// to then, through a symbolic link or as one that git leaves out.
func (g *guardFiles) importsChanged(rel string) bool {
	now := g.imports(false, rel, companionPath(rel))
	return len(now) > 0 && (slices.ContainsFunc(now, func(i guardImport) bool { return i.at == "" || slices.Contains(g.gs.changed, i.at) }) ||
		!slices.Equal(now, g.imports(true, rel, companionPath(rel))))
}

// importsGo reports whether the file at rel, or one it imports, imports Go.
func (g *guardFiles) importsGo(rel string) bool {
	files, _ := g.imported(false, rel)
	return slices.ContainsFunc(append(files, rel), func(at string) bool {
		prog := g.parse(at, false)
		return prog != nil && len(guardGoImports(prog)) > 0
	})
}

// verify marks the file at rel, one that verify is given, and those it imports.
func (g *guardFiles) verify(rel string) {
	files, _ := g.imported(false, rel)
	for _, at := range append(files, rel) {
		g.verified[at] = true
	}
}

// addImported adds the files that t, one of those compared, and its test file
// import or imported, and answers those that were not among them.
func (g *guardFiles) addImported(t guardTarget) []guardTarget {
	var out []guardTarget
	for _, old := range []bool{false, true} {
		files, _ := g.imported(old, t.rel, companionPath(t.rel))
		for _, rel := range files {
			if _, had := g.targets[rel]; had {
				continue
			}
			name := rel
			if from, err := filepath.Rel(filepath.FromSlash(path.Dir(t.rel)), filepath.FromSlash(rel)); err == nil {
				name = filepath.Join(filepath.Dir(t.name), from)
			}
			g.targets[rel] = guardTarget{name: name, dir: g.gs.top, spec: rel, path: filepath.Join(g.gs.top, filepath.FromSlash(rel)), top: t.top, rel: rel, forGo: t.forGo}
			out = append(out, g.targets[rel])
		}
	}
	return out
}

// findMoves finds the names of the top level that one of the files compared had
// and exactly one other has now, which did not. A name that two files had is
// not said to have moved, but for a type that a test file repeats of the file it
// tests. Nor is one that went where its Go is that of another module, or where
// the test runner no longer runs it.
func (g *guardFiles) findMoves() {
	gone, come := map[string][]string{}, map[string][]string{}
	names := func(rel string, old bool) map[string]bool {
		prog := g.parse(rel, old)
		if prog == nil {
			return nil
		}
		return nameSet(link.TopNames(prog))
	}
	for rel := range g.targets {
		if g.has(rel, false) && g.parse(rel, false) == nil {
			continue // it is reported
		}
		was, now := names(rel, true), names(rel, false)
		for name := range was {
			if !now[name] {
				gone[name] = append(gone[name], rel)
			}
		}
		for name := range now {
			if !was[name] && g.verified[rel] {
				come[name] = append(come[name], rel)
			}
		}
	}
	for name, from := range gone {
		to := come[name]
		from = slices.DeleteFunc(from, func(rel string) bool { return isTestFile(rel) && slices.Contains(from, companionPath(rel)) })
		if len(from) != 1 || len(to) != 1 || g.moduleOf(from[0], true) != g.moduleOf(to[0], false) ||
			isTestFile(from[0]) && !isTestFile(to[0]) && link.IsTestEntry(name) {
			continue
		}
		if g.moves[from[0]] == nil {
			g.moves[from[0]] = map[string]string{}
		}
		if g.movedIn[to[0]] == nil {
			g.movedIn[to[0]] = map[string]string{}
		}
		g.moves[from[0]][name], g.movedIn[to[0]][name] = to[0], from[0]
	}
}

// moduleOf is the directory of the go.mod that the file at rel is under, "" for
// none.
func (g *guardFiles) moduleOf(rel string, old bool) string {
	for dir := path.Dir(rel); ; dir = path.Dir(dir) {
		if g.has(path.Join(dir, "go.mod"), old) {
			return dir
		}
		if dir == "." {
			return ""
		}
	}
}

// several reports whether the file at rel, or its companion, imports or imported
// others, or something moved from it or to it.
func (g *guardFiles) several(rel string) bool {
	both := []string{rel, companionPath(rel)}
	for _, at := range both {
		for _, old := range []bool{false, true} {
			if prog := g.parse(at, old); prog != nil && link.ImportsFiles(prog) {
				return true
			}
		}
	}
	return len(g.moves[both[0]])+len(g.moves[both[1]])+len(g.movedIn[both[0]])+len(g.movedIn[both[1]]) > 0
}

// guardState is a file, its companion and the files the two import, as they
// were or as they are.
type guardState struct {
	own, other *ast.Program
	files      []*link.File
}

func (s *guardState) file(rel string) *link.File {
	for _, f := range s.files {
		if f.Name == rel {
			return f
		}
	}
	return nil
}

// around is every declaration of the files but those of own. A Go package is
// imported there once.
func (s *guardState) around(own *ast.Program) *ast.Program {
	out := &ast.Program{}
	mine, imports := map[ast.Stmt]bool{}, map[string]bool{}
	for _, st := range own.Stmts {
		mine[st] = true
		if f, ok := st.(*ast.FetchStmt); ok {
			imports[f.Name()] = true
		}
	}
	for _, f := range s.files {
		for _, st := range f.Prog.Stmts {
			if mine[st] {
				continue
			}
			if f, ok := st.(*ast.FetchStmt); ok {
				if imports[f.Name()] {
					continue
				}
				imports[f.Name()] = true
			}
			out.Stmts = append(out.Stmts, st)
		}
	}
	return out
}

// all is every declaration of the files.
func (s *guardState) all() *ast.Program { return s.around(&ast.Program{}) }

// tree is the top of the repository as it was, or as it is.
func (g *guardFiles) tree(old bool) (string, error) {
	if !old {
		return g.gs.top, nil
	}
	tree, err := g.gs.oldTree()
	if err != nil {
		return "", fmt.Errorf("cannot read the tree at %s: %v", g.gs.since, err)
	}
	return tree, nil
}

// roots are the files at rels that are there, to be put together. Of a test
// file the types that repeat those of the file it tests are left out.
func (g *guardFiles) roots(old bool, rels ...string) (dir string, roots []link.Root, err error) {
	dir, err = g.tree(old)
	if err != nil {
		return "", nil, err
	}
	for _, rel := range rels {
		prog := g.parse(rel, old)
		if prog == nil {
			continue
		}
		for _, r := range roots {
			if r.Name == companionPath(rel) && isTestFile(rel) {
				prog.Stmts = compiler.JoinTest(r.Prog.Stmts, prog.Stmts)[len(r.Prog.Stmts):]
			}
		}
		roots = append(roots, link.Root{Path: filepath.Join(dir, filepath.FromSlash(rel)), Name: rel, Prog: prog})
	}
	return dir, roots, nil
}

func parseGuarded(at, name string) (*ast.Program, error) {
	text, err := os.ReadFile(at)
	if err != nil {
		return nil, fmt.Errorf("error: cannot read %s: %v", name, err)
	}
	prog, errs := whisker.Parse(string(text), name)
	if len(errs) > 0 {
		return nil, errs[0]
	}
	return prog, nil
}

func linkErrors(errs []*link.Error) error {
	lines := make([]string, len(errs))
	for i, e := range errs {
		lines[i] = e.Error()
	}
	return fmt.Errorf("%s", strings.Join(lines, "\n"))
}

// state reads the file at rel as it was or as it is.
func (g *guardFiles) state(rel string, old bool) (*guardState, error) {
	source, test := rel, companionPath(rel)
	if isTestFile(rel) {
		source, test = test, source
	}
	rels := []string{source, test}
	var moves link.Moves
	if old {
		moves = g.moves
	} else {
		// What moved is read where it is now.
		for _, from := range []string{source, test} {
			for _, to := range g.moves[from] {
				rels = append(rels, to)
				if isTestFile(to) {
					rels = append(rels, companionPath(to)) // whose names it uses
				}
			}
		}
		// A file is before its test file, as order.wsk is before
		// order_test.wsk but for the directory of the two.
		slices.SortFunc(rels[2:], func(a, b string) int {
			return cmp.Or(strings.Compare(strings.TrimSuffix(a, "_test"+dialect.Whisker.Ext), strings.TrimSuffix(b, "_test"+dialect.Whisker.Ext)), strings.Compare(b, a))
		})
		seen := map[string]bool{}
		rels = slices.DeleteFunc(rels, func(rel string) bool {
			had := seen[rel]
			seen[rel] = true
			return had
		})
	}
	dir, roots, err := g.roots(old, rels...)
	if err != nil {
		return nil, err
	}
	files, errs, err := link.Apart(dir, roots, moves, parseGuarded)
	if err == nil && len(errs) > 0 {
		err = linkErrors(errs)
	}
	if err != nil {
		return nil, err
	}
	s := &guardState{files: files}
	s.own, s.other = g.own(s, rel, old), g.own(s, companionPath(rel), old)
	return s, nil
}

// own is what the file at rel declares in s: now, with what moved from it to
// another, and without what moved to it, which is compared where it was.
func (g *guardFiles) own(s *guardState, rel string, old bool) *ast.Program {
	out := &ast.Program{}
	if f := s.file(rel); f != nil {
		out.Stmts = append(out.Stmts, f.Prog.Stmts...)
	}
	if old {
		return out
	}
	declares := func(st ast.Stmt, file string, names map[string]string, to string) bool {
		return slices.ContainsFunc(link.TopNames(&ast.Program{Stmts: []ast.Stmt{st}}), func(name string) bool {
			written := dialect.Unqualified(name)
			return names[written] != "" && (to == "" || names[written] == to) && name == link.ApartName(file, written)
		})
	}
	out.Stmts = slices.DeleteFunc(out.Stmts, func(st ast.Stmt) bool { return declares(st, rel, g.movedIn[rel], "") })
	for _, f := range s.files {
		if f.Name == rel {
			continue
		}
		for _, st := range f.Prog.Stmts {
			if declares(st, f.Name, g.moves[rel], f.Name) {
				out.Stmts = append(out.Stmts, st)
			}
		}
	}
	return out
}

// linked is the file at rel and those it imports as the one program verify reads.
// Its own statements are those whose positions are of rel.
func (g *guardFiles) linked(old bool, rels ...string) (*ast.Program, error) {
	_, roots, err := g.roots(old, rels...)
	if err != nil {
		return nil, err
	}
	prog, errs, err := link.Program(roots, parseGuarded)
	if err == nil && len(errs) > 0 {
		err = linkErrors(errs)
	}
	return prog, err
}

// ofFile are the statements of prog written in the file of that name.
func ofFile(prog *ast.Program, file string) *ast.Program {
	out := &ast.Program{}
	for _, s := range prog.Stmts {
		if s.Pos().File == file {
			out.Stmts = append(out.Stmts, s)
		}
	}
	return out
}

// guardSeveral is what guard compares of a program of several files, for t, one
// of them; companion says that the companion of t is compared here too: its
// uses, since it is not compared itself.
func (g *guardFiles) guardSeveral(t guardTarget, companion bool, prove tightenProver) (lines, notes []string, err error) {
	was, err := g.state(t.rel, true)
	if err != nil {
		return nil, nil, fmt.Errorf("error: %s at %s cannot be read with what it imports:\n%s", t.name, g.gs.since, err)
	}
	now, err := g.state(t.rel, false)
	if err != nil {
		return nil, nil, err
	}
	var had []string
	for name, from := range g.movedIn[t.rel] {
		had = append(had, g.goOf(from, name)...)
	}
	lines, notes = guardDecls(t.name, was.own, now.own, prove, had...)
	for _, name := range guardedNames(was.own) {
		written := dialect.Unqualified(name)
		if to := g.moves[t.rel][written]; to != "" && name == link.ApartName(to, written) {
			notes = append(notes, fmt.Sprintf("%s: %s: moved to %s", t.name, written, g.targets[to].name))
			if g.has(proofFile(t.rel), true) && !g.has(proofFile(to), false) {
				lines = append(lines, fmt.Sprintf("%s: %s: moved to %s, which has no proof file: check no longer checks the Lean proofs of %s", t.name, written, g.targets[to].name, proofFile(t.name)))
			}
		}
	}
	isTest := isTestFile(t.rel)
	lines = append(lines, guardUsesAmong(t.name, was.own, now.own, was.around(was.own), now.around(now.own), isTest)...)
	if companion && !isTest {
		lines = append(lines, guardUsesAmong(companionPath(t.name), was.other, now.other, was.around(was.other), now.around(now.other), true)...)
	}
	if !isTest || companion {
		lines = append(lines, guardModelsAmong(t.name, joinTest(was.own, was.other), joinTest(now.own, now.other), was.all(), now.all())...)
	}
	var shows []func(string) string
	for _, s := range []*guardState{now, was} {
		if f := s.file(t.rel); f != nil {
			shows = append(shows, f.Show)
		}
	}
	if now.file(t.rel) == nil && len(now.files) > 0 {
		// What moved out of a file that is gone can use a file that is new.
		shows = append(shows, now.files[0].ShowApart)
	}
	for _, show := range shows {
		for i := range lines {
			lines[i] = show(lines[i])
		}
		for i := range notes {
			notes[i] = show(notes[i])
		}
	}
	return lines, notes, nil
}

// goOf are the Go packages that what the top level of the file at rel declared
// by that name uses, by their paths.
func (g *guardFiles) goOf(rel, name string) []string {
	prog := g.parse(rel, true)
	if prog == nil {
		return nil
	}
	imports := map[string]string{}
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FetchStmt); ok && f.Go {
			imports[f.Name()] = f.Path
		}
	}
	var out []string
	add := func(pkg string) {
		if p := imports[pkg]; p != "" {
			out = append(out, p)
		}
	}
	for _, s := range prog.Stmts {
		if !slices.Contains(link.TopNames(&ast.Program{Stmts: []ast.Stmt{s}}), name) {
			continue
		}
		scope.EachNode(reflect.ValueOf(s), func(id *ast.Ident) bool { add(id.Name); return true })
		scope.EachNode(reflect.ValueOf(s), func(t *ast.NamedType) bool { add(t.Pkg); return true })
	}
	return out
}

// guardedProperty is verify.IsProperty of a function named as it is among files
// apart, or as its file names it.
func guardedProperty(fn *ast.FuncStmt) bool {
	return dialect.HasPrefix(dialect.Unqualified(fn.Name), dialect.Whisker.Prefixes.Prop)
}

// guardedNames are the functions with a contract, the properties and the types
// with clauses that the top level of p declares.
func guardedNames(p *ast.Program) []string {
	var out []string
	for _, s := range p.Stmts {
		switch s := s.(type) {
		case *ast.FuncStmt:
			if hasContract(s) || guardedProperty(s) {
				out = append(out, s.Name)
			}
		case *ast.StructStmt:
			if len(s.Requires) > 0 {
				out = append(out, s.Name)
			}
		}
	}
	return out
}

// prover is solverProver of the file at rel, whose functions it is asked about
// by their names among the files.
func (g *guardFiles) prover(rel string, prove func(oldProg, newProg *ast.Program) tightenProver) tightenProver {
	if !g.has(rel, true) || !g.has(rel, false) {
		return nil
	}
	oldProg, err := g.linked(true, rel)
	if err != nil {
		return nil
	}
	newProg, err := g.linked(false, rel)
	if err != nil {
		return nil
	}
	// Among the files it is read with a function can have another name.
	names := func(prog *ast.Program) map[string]string {
		out := map[string]string{}
		for _, s := range ofFile(prog, rel).Stmts {
			if fn, ok := s.(*ast.FuncStmt); ok {
				out[dialect.Unqualified(fn.Name)] = fn.Name
			}
		}
		return out
	}
	oldNames, newNames := names(oldProg), names(newProg)
	ask := prove(oldProg, newProg)
	if ask == nil {
		return nil
	}
	return func(name string, oldFn, newFn *ast.FuncStmt) bool {
		linked := func(fn *ast.FuncStmt, names map[string]string) *ast.FuncStmt {
			out := *fn
			out.Name = names[dialect.Unqualified(fn.Name)]
			return &out
		}
		for _, fn := range []*ast.FuncStmt{oldFn, newFn} {
			if fn.Name != link.ApartName(rel, dialect.Unqualified(fn.Name)) {
				return false // it moved
			}
		}
		return ask(dialect.Unqualified(name), linked(oldFn, oldNames), linked(newFn, newNames))
	}
}

// goFileOf is the Go to compare of the file at rel, called name, with the files
// it imports. The Go now is that of the module of the file, where another has what
// it declared.
func (g *guardFiles) goFileOf(name, rel string, reads bool) (goFile, error) {
	rels := []string{rel}
	if isTestFile(rel) {
		rels = []string{companionPath(rel), rel}
	}
	all, err := g.linked(true, rels...)
	if err != nil {
		return goFile{}, err
	}
	return goFile{name: name, rel: rel, path: g.pathNow(rel), prog: ofFile(all, rel), all: all, reads: reads}, nil
}

// pathNow is where the file at rel is, and where what it declared moved to when
// it is gone: the module is the same.
func (g *guardFiles) pathNow(rel string) string {
	if !g.has(rel, false) {
		if moved := slices.Sorted(maps.Values(g.moves[rel])); len(moved) > 0 {
			rel = moved[0]
		}
	}
	return filepath.Join(g.gs.top, filepath.FromSlash(rel))
}
