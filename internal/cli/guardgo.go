package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/types"
	"github.com/135yshr/whisker/pkg/verify"
)

// What a proof reads of Go is part of what it proves: a theorem about a pure
// Go function holds of that function as it was read. So guard also reads the
// Go of the revision, where a program's own Go changed since, and reports what
// a person reviews as they review a contract loosened:
//
//   - a Go function the proofs read as pure at the revision that is not pure
//     now, with why;
//   - a Go package that such a function, or one it calls, depends on now and
//     did not then, which is as an `import go` added;
//   - a Go function that a contract uses, which says what the contract says,
//     that does not do what it did, and a Go constant with another value.
//
// Whatever else changed in the Go is left to verify, which proves the theorems
// again against the Go as it is.

// goSince is what changed in the repository at top since a revision, and the
// revision's tree, read once, when it is needed.
type goSince struct {
	top, since string
	changed    []string // paths relative to top, slash separated
	tree       string   // the revision's tree, extracted; "" until read
	// written are every directory the revision was extracted to, and lent
	// those of them that were lent a go.mod, by where it is and what it says (see lendGoMod).
	written []string
	lent    map[string]string
	release func()
	held    []func() // the Go packages goSides read, and their release
	// said, when not nil, is told of the Go modules read, the revision's too.
	said func(read []compiler.GoModule, old bool)
}

// say tells said, when there is one, of the modules gp was read from.
func (g *goSince) say(gp types.GoPackages, old bool) {
	if g.said != nil {
		g.said(compiler.GoModulesRead(gp), old)
	}
}

// sayModules tells stderr of the modules read. Of the revision's side only the
// published ones are said, after the revision: its tree is written to a
// directory of its own, which is not named.
func sayModules(notes *moduleNotes, stderr io.Writer, since string, trees []string, read []compiler.GoModule, old bool) {
	if !old {
		notes.say(stderr, read)
		return
	}
	for _, m := range read {
		if m.Version != "" {
			for _, tree := range trees {
				m.Why = strings.ReplaceAll(m.Why, tree+string(filepath.Separator), since+":")
			}
			fmt.Fprintf(stderr, "at %s: %s\n", since, m)
		}
	}
}

// goSides reads the Go packages that one side of a comparison imports.
type goSides func(prog *ast.Program, old bool) (types.GoPackages, error)

// goSides reads, for the file at rel that is now at path, the Go of the revision
// from its tree and the Go there is now from where the file is. The packages are
// read and compiled as check reads them; nothing of them is run.
func (g *goSince) goSides(rel, path string) goSides {
	return func(prog *ast.Program, old bool) (types.GoPackages, error) {
		at := path
		c := compiler.New(nil)
		if old {
			tree, err := g.lendGoMod(rel, path, guardGoSpecs(prog))
			if err != nil {
				return nil, err
			}
			at = filepath.Join(tree, filepath.FromSlash(rel))
			c.ReadAsRevision()
		}
		gp, release, err := c.GoPackages(prog, at)
		if err != nil {
			if old {
				err = g.inRevision(err)
			}
			return nil, err
		}
		g.held = append(g.held, release)
		g.say(gp, old)
		return gp, nil
	}
}

// letGo releases the Go packages goSides read.
func (g *goSince) letGo() {
	for _, release := range g.held {
		release()
	}
	g.held = nil
}

// newGoSince lists the files changed at top since rev: in the work tree, the
// index or a commit, and those git does not track yet.
func newGoSince(top, since string) (*goSince, error) {
	changed, err := gitOutput(top, "diff", "-z", "--name-only", "--no-renames", since)
	if err != nil {
		return nil, fmt.Errorf("git cannot compare with %s: %v", since, err)
	}
	fresh, err := gitOutput(top, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return nil, fmt.Errorf("git cannot list files: %v", err)
	}
	g := &goSince{top: top, since: since, release: func() {}}
	seen := map[string]bool{}
	for _, name := range gitPaths(changed + fresh) {
		if !seen[name] {
			seen[name] = true
			g.changed = append(g.changed, name)
		}
	}
	slices.Sort(g.changed)
	return g, nil
}

// gitPaths splits what git printed with -z: the paths as they are, which
// without -z it quotes when they are not plain ASCII.
func gitPaths(out string) []string {
	var paths []string
	for _, name := range strings.Split(out, "\x00") {
		if name != "" {
			paths = append(paths, name)
		}
	}
	return paths
}

// goChanged lists the files of Go changed under the module of the program at
// path (the nearest directory above it with a go.mod): .go files, go.mod and
// go.sum. A program outside a module, or in one whose Go did not change, has
// none. A program whose go.mod is gone since has the module it was in at the
// revision: the nearest directory above it whose go.mod changed.
func (g *goSince) goChanged(path string) []string {
	top := g.top
	if resolved, err := filepath.EvalSymlinks(top); err == nil {
		top = resolved
	}
	at := path
	if abs, err := filepath.Abs(path); err == nil {
		at = abs
	}
	if resolved, err := filepath.EvalSymlinks(filepath.Dir(at)); err == nil {
		at = filepath.Join(resolved, filepath.Base(at))
	}
	mod := moduleRoot(at)
	if mod == "" {
		mod = g.goneModule(top, at)
	}
	if mod == "" {
		return nil
	}
	rel, err := filepath.Rel(top, mod)
	if err != nil || !filepath.IsLocal(rel) && rel != "." {
		return nil
	}
	prefix := filepath.ToSlash(rel) + "/"
	if rel == "." {
		prefix = ""
	}
	var out []string
	for _, name := range g.changed {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		base := filepath.Base(name)
		if strings.HasSuffix(name, ".go") || base == "go.mod" || base == "go.sum" {
			out = append(out, name)
		}
	}
	return out
}

// goneModule is the nearest directory above the program at path, under top,
// whose go.mod changed since the revision, or "".
func (g *goSince) goneModule(top, path string) string {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		rel, err := filepath.Rel(top, dir)
		if err != nil || !filepath.IsLocal(rel) && rel != "." {
			return ""
		}
		mod := "go.mod"
		if rel != "." {
			mod = filepath.ToSlash(rel) + "/go.mod"
		}
		if slices.Contains(g.changed, mod) {
			return dir
		}
		if rel == "." {
			return ""
		}
	}
}

// moduleRoot is the nearest directory above path, its own included, that has
// a go.mod, or "".
func moduleRoot(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	for dir := filepath.Dir(abs); ; {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return ""
		}
		dir = up
	}
}

// oldTree writes the revision's tree into a directory of its own, once, and
// answers it. It is checked out through an index of its own, not archived:
// git archive leaves out what an export-ignore attribute names, and the
// revision's Go is read whole.
func (g *goSince) oldTree() (string, error) {
	if g.tree != "" {
		return g.tree, nil
	}
	tree, err := g.checkout()
	if err != nil {
		return "", err
	}
	g.tree = tree
	return tree, nil
}

// checkout writes the revision's tree into a directory of its own, which
// release takes away.
func (g *goSince) checkout() (string, error) {
	dir, err := os.MkdirTemp("", "whisker-guard-*")
	if err != nil {
		return "", err
	}
	index := filepath.Join(dir, "index")
	tree := filepath.Join(dir, "tree")
	git := func(args ...string) error {
		cmd := exec.Command("git", args...)
		cmd.Dir = g.top
		cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+index)
		var errb bytes.Buffer
		cmd.Stderr = &errb
		if runErr := cmd.Run(); runErr != nil {
			if msg := strings.TrimSpace(errb.String()); msg != "" {
				return errors.New(msg)
			}
			return runErr
		}
		return nil
	}
	err = git("read-tree", g.since)
	if err == nil {
		err = git("checkout-index", "--all", "--prefix="+filepath.ToSlash(tree)+"/")
	}
	if err == nil {
		err = g.keepOutsideReplaces(tree)
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	before := g.release
	g.release = func() { os.RemoveAll(dir); before() }
	g.written = append(g.written, tree)
	return tree, nil
}

// copyOf reports whether root, the directory of the module, has the package
// pkg: a directory with Go in it, which no go.mod below root makes a part of
// another module.
func copyOf(root, module, pkg string) bool {
	rel, ok := strings.CutPrefix(pkg, module+"/")
	if !ok || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return false
	}
	dir := filepath.Join(root, filepath.FromSlash(rel))
	entries, err := os.ReadDir(dir)
	if err != nil || !slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return !e.IsDir() && strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go")
	}) {
		return false
	}
	for ; dir != filepath.Clean(root); dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return false
		}
	}
	return true
}

// lendGoMod answers the revision's tree to read the file at rel from. It is
// another than oldTree where a go.mod is what says that a copy of a library is
// that library: the revision had none above the file, and the module of the one
// there is now, above path, holds a package the program imports. The copy is
// then read as it was written, not as the published library. It is lent no
// more than that takes: the module line, and the replaces by a directory,
// which nothing else finds. What is required is left out, so that every other
// module is read as the revision had it read, and a version that has changed
// since is seen. The tree lent to stays, for what is read from it later, and
// no other file sees the go.mod.
func (g *goSince) lendGoMod(rel, path string, imports []string) (string, error) {
	tree, err := g.oldTree()
	if err != nil {
		return "", fmt.Errorf("cannot read the tree at %s: %v", g.since, err)
	}
	for dir := filepath.Dir(filepath.Join(tree, filepath.FromSlash(rel))); ; dir = filepath.Dir(dir) {
		if _, serr := os.Stat(filepath.Join(dir, "go.mod")); serr == nil {
			return tree, nil
		}
		if dir == tree || dir == filepath.Dir(dir) {
			break
		}
	}
	mod := moduleRoot(path)
	if mod == "" {
		return tree, nil
	}
	top := g.top
	if resolved, rerr := filepath.EvalSymlinks(top); rerr == nil {
		top = resolved
	}
	if resolved, rerr := filepath.EvalSymlinks(mod); rerr == nil {
		mod = resolved
	}
	at, err := filepath.Rel(top, mod)
	if err != nil || at != "." && !filepath.IsLocal(at) {
		return tree, nil // above the repository, so no part of what changed
	}
	out, err := exec.Command("go", "mod", "edit", "-json", filepath.Join(mod, "go.mod")).Output()
	if err != nil {
		return tree, nil // one that cannot be read names no module
	}
	var now struct {
		Module  struct{ Path string }
		Go      string
		Require []struct{ Path, Version string }
		Replace []struct {
			Old, New struct{ Path, Version string }
		}
	}
	under := func(pkg, module string) bool { return pkg == module || strings.HasPrefix(pkg, module+"/") }
	// elsewhere answers the module below the go.mod's own, one it requires and
	// has no directory for, that holds the package of spec, or "". A package the
	// revision has a copy of is read from that.
	elsewhere := func(spec string) (module string) {
		pkg, _, pinned := strings.Cut(spec, "@")
		if !pinned && copyOf(filepath.Join(tree, at), now.Module.Path, pkg) {
			return ""
		}
		// The longest path is the module the package is of, also where it has a
		// directory: a shorter one that is published does not stand in for it.
		local := false
		take := func(path string, hasDir bool) {
			if len(path) >= len(module) && under(path, now.Module.Path) && path != now.Module.Path && under(pkg, path) {
				module, local = path, hasDir
			}
		}
		for _, r := range now.Require {
			take(r.Path, false)
		}
		for _, r := range now.Replace {
			if r.New.Version == "" {
				take(r.Old.Path, true)
			}
		}
		if local {
			return ""
		}
		return module
	}
	own := func(spec string) bool {
		pkg, _, _ := strings.Cut(spec, "@")
		return under(pkg, now.Module.Path) && elsewhere(spec) == ""
	}
	if json.Unmarshal(out, &now) != nil || now.Module.Path == "" || !slices.ContainsFunc(imports, own) {
		return tree, nil
	}
	// Where a go.mod is lent, such a module is said to be one still, and not at
	// the version required now: a package that names one with an @ has it
	// fetched, which finds the module that has it, and any other is of the
	// module at the latest, one for all its packages.
	var pins, latest []string
	for _, spec := range imports {
		module := elsewhere(spec)
		switch {
		case module == "":
		case strings.Contains(spec, "@"):
			pins = append(pins, spec)
		default:
			latest = append(latest, module)
		}
	}
	slices.Sort(pins)
	pins = slices.Compact(pins)
	slices.Sort(latest)
	latest = slices.Compact(latest)
	key := strings.Join(slices.Concat([]string{at}, pins, []string{""}, latest), "\n")
	if lent, ok := g.lent[key]; ok {
		return lent, nil
	}
	lent, err := g.checkout()
	if err != nil {
		return "", fmt.Errorf("cannot read the tree at %s: %v", g.since, err)
	}
	if err := writeNewIn(lent, filepath.Join(at, "go.mod"), "module "+now.Module.Path+"\n"); err != nil {
		return "", fmt.Errorf("cannot write the go.mod of %s at %s: %v", now.Module.Path, g.since, err)
	}
	to := filepath.Join(lent, at, "go.mod")
	// What the go command fetches it writes to go.sum, through a symbolic link
	// too, which may lead out of the tree.
	if info, err := os.Lstat(filepath.Join(lent, at, "go.sum")); err == nil && !info.Mode().IsRegular() {
		return "", fmt.Errorf("cannot write the go.sum of %s at %s: go.sum is a symbolic link in the revision", now.Module.Path, g.since)
	}
	var edits []string
	if now.Go != "" {
		edits = append(edits, "-go="+now.Go)
	}
	for _, r := range now.Replace {
		if r.New.Version != "" {
			continue
		}
		from := r.Old.Path
		if r.Old.Version != "" {
			from += "@" + r.Old.Version
		}
		edits = append(edits, "-replace="+from+"="+r.New.Path)
	}
	edit := func(edits []string) error {
		if len(edits) == 0 {
			return nil
		}
		if out, err := exec.Command("go", append(append([]string{"mod", "edit"}, edits...), to)...).CombinedOutput(); err != nil {
			return fmt.Errorf("cannot write the go.mod of %s at %s: %v: %s", now.Module.Path, g.since, err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if err := edit(edits); err != nil {
		return "", err
	}
	// Before the go command reads the go.mod: it finds no directory of a
	// replace that is not there.
	if err := g.keepOutsideReplaces(lent); err != nil {
		return "", err
	}
	// ask runs the go command in the directory of the go.mod lent.
	ask := func(what string, args ...string) (string, error) {
		cmd := exec.Command("go", args...)
		cmd.Dir = filepath.Dir(to)
		cmd.Env = append(os.Environ(), "GOWORK=off")
		var said bytes.Buffer
		cmd.Stderr = &said
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("cannot tell which version of %s was read at %s: %v: %s", what, g.since, err, strings.TrimSpace(said.String()))
		}
		return strings.TrimSpace(string(out)), nil
	}
	required := map[string]bool{}
	if len(pins) > 0 {
		if _, err := ask(strings.Join(pins, " "), append([]string{"get"}, pins...)...); err != nil {
			return "", err
		}
		text, err := ask(strings.Join(pins, " "), "mod", "edit", "-json")
		if err != nil {
			return "", err
		}
		var got struct{ Require []struct{ Path string } }
		if err := json.Unmarshal([]byte(text), &got); err != nil {
			return "", fmt.Errorf("cannot read the go.mod of %s at %s: %v", now.Module.Path, g.since, err)
		}
		for _, r := range got.Require {
			required[r.Path] = true
		}
	}
	var requires []string
	for _, module := range latest {
		if required[module] {
			continue // the version a package names is that of the others
		}
		found, err := ask(module+"@latest", "list", "-m", "-f", "{{.Path}}@{{.Version}}", module+"@latest")
		if err != nil {
			return "", err
		}
		requires = append(requires, "-require="+found)
	}
	if err := edit(requires); err != nil {
		return "", err
	}
	if g.lent == nil {
		g.lent = map[string]string{}
	}
	g.lent[key] = lent
	return lent, nil
}

// writeNewIn writes the file name in tree, which is not there yet. Nothing is
// written through a symbolic link: what a revision holds as one may lead out of
// the tree.
func writeNewIn(tree, name, text string) error {
	at := tree
	parts := strings.Split(filepath.Clean(name), string(filepath.Separator))
	for _, part := range parts[:len(parts)-1] {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			err = os.Mkdir(at, 0o755)
		} else if err == nil && !info.IsDir() {
			err = fmt.Errorf("%s is a symbolic link or a file in the revision, not a directory", part)
		}
		if err != nil {
			return err
		}
	}
	// O_EXCL does not follow a link that is there, dangling or not.
	f, err := os.OpenFile(filepath.Join(at, parts[len(parts)-1]), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s is a symbolic link in the revision", filepath.ToSlash(name))
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

// inRevision is err with the directory the revision's tree was written to said
// as the revision: it is gone when the command ends, and nothing is to be done
// there.
func (g *goSince) inRevision(err error) error {
	said := err.Error()
	for _, tree := range g.trees() {
		said = strings.ReplaceAll(said, tree+string(filepath.Separator), g.since+":")
		said = strings.ReplaceAll(said, tree, g.since+":.")
	}
	return errors.New(said)
}

// trees are the directories the revision was written to, each as it was made
// and as go list names it, with no link in its path, which comes first.
func (g *goSince) trees() []string {
	var out []string
	for _, tree := range g.written {
		if resolved, err := filepath.EvalSymlinks(tree); err == nil && resolved != tree {
			out = append(out, resolved)
		}
		out = append(out, tree)
	}
	return out
}

// keepOutsideReplaces points each replace of a go.mod in tree by a relative
// path that leaves the repository at where that path is from the repository
// itself: the tree is written elsewhere, and what is outside it is not.
func (g *goSince) keepOutsideReplaces(tree string) error {
	return filepath.WalkDir(tree, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// A go.mod that is a link is not edited: what it names may be
		// outside the tree. Every other go.mod is, wherever it is: a
		// program's module may be in a directory the go command's patterns
		// skip, such as _app.
		if d.IsDir() || d.Name() != "go.mod" || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		out, err := exec.Command("go", "mod", "edit", "-json", p).Output()
		if err != nil {
			// One the go command cannot read, such as a test's fixture,
			// builds nothing either.
			return nil
		}
		var mod struct {
			Replace []struct {
				Old, New struct{ Path, Version string }
			}
		}
		if json.Unmarshal(out, &mod) != nil {
			return nil
		}
		rel, err := filepath.Rel(tree, filepath.Dir(p))
		if err != nil {
			return err
		}
		for _, r := range mod.Replace {
			to := filepath.FromSlash(r.New.Path)
			local := strings.HasPrefix(r.New.Path, "./") || strings.HasPrefix(r.New.Path, "../")
			if r.New.Version != "" || !local {
				continue
			}
			inTree := filepath.Join(rel, to)
			if filepath.IsLocal(inTree) {
				continue
			}
			from := r.Old.Path
			if r.Old.Version != "" {
				from += "@" + r.Old.Version
			}
			abs := filepath.Join(g.top, inTree)
			if out, err := exec.Command("go", "mod", "edit", "-replace", from+"="+abs, p).CombinedOutput(); err != nil {
				return fmt.Errorf("cannot point %s at %s: %v: %s", from, abs, err, strings.TrimSpace(string(out)))
			}
		}
		return nil
	})
}

// goRead is a Go function or method a program's proofs read: the package's
// import path, and the name as Go spells it (Type.Method for a method).
type goRead struct{ path, name string }

// goReads lists the Go functions and methods of its module that prog reads
// as pure, checked against gp: in the file of that name, or in all of it for "".
func goReads(prog *ast.Program, gp types.GoPackages, file string) []goRead {
	info, _ := checker.New(checker.WithGoPackages(gp)).Check(prog)
	seen := map[goRead]bool{}
	var out []goRead
	for _, ms := range []map[*ast.MemberExpr]types.GoMember{info.GoReadFuncs, info.GoReadMethods} {
		for at, m := range ms {
			if file != "" && at.Pos().File != file {
				continue
			}
			r := goRead{m.Path, m.Name}
			if !seen[r] {
				seen[r] = true
				out = append(out, r)
			}
		}
	}
	slices.SortFunc(out, func(a, b goRead) int {
		if c := strings.Compare(a.path, b.path); c != 0 {
			return c
		}
		return strings.Compare(a.name, b.name)
	})
	return out
}

// goFile is a file whose Go is compared: as shown, relative to the repository's
// top, and where it is now; its program as it was at the revision, and that of
// the file it tests, nil for one that is no test file. reads is set when what
// its proofs read is compared too, and not only what its promises use.
type goFile struct {
	name, rel, path string
	prog, tested    *ast.Program
	// all is the whole program that prog is a file of, when it imports others.
	all   *ast.Program
	reads bool
}

// guardGo compares the Go that the program of f, as it was at the revision,
// read with the Go as it is now. It answers the lines to report, each a
// loosening, or an error when either cannot be read: that is no comparison, and
// fails.
func (g *goSince) guardGo(f goFile) ([]string, error) {
	// The checker rewrites what it reads.
	own := copyProgram(f.prog)
	all, opts := own, []checker.Option(nil)
	switch {
	case f.all != nil:
		all = copyProgram(f.all)
		own = ofFile(all, f.rel)
		if isTestFile(f.rel) {
			opts = append(opts, checker.WithTestFile())
		}
	case f.tested != nil:
		all, opts = joinTest(copyProgram(f.tested), own), append(opts, checker.WithTestFile())
	}
	if len(guardGoImports(all)) == 0 {
		return nil, nil
	}
	tree, err := g.lendGoMod(f.rel, f.path, guardGoSpecs(all))
	if err != nil {
		return nil, err
	}
	before := compiler.New(nil)
	before.ReadAsRevision()
	oldGP, releaseOld, err := before.GoPackages(all, filepath.Join(tree, filepath.FromSlash(f.rel)))
	if err != nil {
		return nil, fmt.Errorf("cannot read the Go of %s at %s: %v", f.name, g.since, g.inRevision(err))
	}
	defer releaseOld()
	g.say(oldGP, true)
	var reads []goRead
	if f.reads {
		if f.all != nil {
			reads = goReads(copyProgram(f.all), oldGP, f.rel)
		} else {
			reads = goReads(copyProgram(f.prog), oldGP, "")
		}
	}
	named := goNames(own, all)
	typed := goTypeNames(own, all)
	if len(reads) == 0 && len(named) == 0 && len(typed) == 0 {
		return nil, nil
	}
	imports := map[string]string{}
	for _, s := range all.Stmts {
		if imp, ok := s.(*ast.FetchStmt); ok && imp.Go {
			imports[imp.Name()] = imp.Path
		}
	}
	info, _ := checker.New(append(opts, checker.WithGoPackages(oldGP))...).Check(all)
	// A member that is no Go's, a field of Whisker's, asks nothing of the Go
	// there is now, which may all be gone.
	isGo := func(m *ast.MemberExpr) bool {
		_, isFunc := info.GoReadFuncs[m]
		_, isMethod := info.GoReadMethods[m]
		pkg, ok := m.Object.(*ast.Ident)
		_, isRun := info.GoRun[m]
		return isFunc || isMethod || isRun || ok && imports[pkg.Name] != ""
	}
	maps.DeleteFunc(named, func(m *ast.MemberExpr, _ []string) bool { return !isGo(m) })
	// A type named in no signature is written as a member, as in a conversion:
	// calc.Size(x).
	for m, by := range named {
		pkg, ok := m.Object.(*ast.Ident)
		if !ok || imports[pkg.Name] == "" {
			continue
		}
		if member, merr := oldGP.Member(imports[pkg.Name], m.Member); merr == nil && member.Kind == types.GoTypeMember {
			t := goTypeName{pkg.Name, m.Member}
			u := typed[t]
			for _, what := range by {
				if !slices.Contains(u.by, what) {
					u.by = append(u.by, what)
				}
			}
			typed[t] = u
		}
	}
	maps.DeleteFunc(typed, func(t goTypeName, _ goTypeUse) bool { return imports[t.pkg] == "" })
	if len(reads) == 0 && len(named) == 0 && len(typed) == 0 {
		return nil, nil
	}
	newGP, releaseNew, err := compiler.New(nil).GoPackages(all, f.path)
	if err != nil {
		return nil, fmt.Errorf("cannot read the Go of %s: %v", f.name, err)
	}
	defer releaseNew()
	g.say(newGP, false)
	oldSrc, ok1 := oldGP.(verify.GoSource)
	newSrc, ok2 := newGP.(verify.GoSource)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("cannot read the Go of %s: the packages are not read", f.name)
	}
	var lines []string
	for _, r := range reads {
		was, rej := oldSrc.ReadGo(r.path, r.name)
		if rej != nil {
			continue
		}
		now, rej := newSrc.ReadGo(r.path, r.name)
		if rej != nil {
			lines = append(lines, fmt.Sprintf("%s: Go %s, which the proofs read, was pure at %s and is not now: %s", f.name, was.Qualified, g.since, rej.Error()))
			continue
		}
		before := goPackagesOf(was)
		for _, p := range goPackagesOf(now) {
			if !slices.Contains(before, p) {
				lines = append(lines, fmt.Sprintf("%s: Go %s, which the proofs read, depends on the Go package %q now, and did not at %s (as a Go import added)", f.name, now.Qualified, p, g.since))
			}
		}
	}

	users := map[string][]string{}
	for m, by := range named {
		changed := ""
		read, isRead := info.GoReadFuncs[m]
		if !isRead {
			read, isRead = info.GoReadMethods[m]
		}
		if isRead {
			was, rej := oldSrc.ReadGo(read.Path, read.Name)
			if rej != nil {
				continue
			}
			now, rej := newSrc.ReadGo(read.Path, read.Name)
			if rej != nil {
				changed = was.Qualified
			} else {
				changed = changedGo(was, now)
			}
		} else if run, ok := info.GoRun[m]; ok {
			changed = changedGoRun(oldGP, newGP, run)
		} else if pkg, ok := m.Object.(*ast.Ident); ok && imports[pkg.Name] != "" {
			changed = changedGoValue(oldGP, newGP, imports[pkg.Name], m.Member)
		}
		if changed == "" {
			continue
		}
		for _, what := range by {
			if !slices.Contains(users[changed], what) {
				users[changed] = append(users[changed], what)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(users)) {
		by := slices.Sorted(slices.Values(users[name]))
		lines = append(lines, fmt.Sprintf("%s: Go %s changed since %s, which is used by %s", f.name, name, g.since, shortList(by)))
	}
	// A contract whose clauses read the same is about other values once a type
	// it names is another: an alias of another type, or a type defined anew.
	byName := func(a, b goTypeName) int {
		return strings.Compare(a.pkg+"."+a.name, b.pkg+"."+b.name)
	}
	for _, t := range slices.SortedFunc(maps.Keys(typed), byName) {
		if diff := compiler.GoTypeDiff(oldGP, newGP, imports[t.pkg], t.name, typed[t].input); diff != "" {
			by := slices.Sorted(slices.Values(typed[t].by))
			lines = append(lines, fmt.Sprintf("%s: Go type %s.%s changed since %s (%s), which is used by %s", f.name, t.pkg, t.name, g.since, diff, shortList(by)))
		}
	}
	return lines, nil
}

// changedGoRun names the Go function member, which is run and not read, when the
// source a call of it runs is not now what it was, and answers "" otherwise.
func changedGoRun(oldGP, newGP types.GoPackages, member types.GoMember) string {
	type sources interface {
		GoRunSource(path, name string) string
	}
	was, ok1 := oldGP.(sources)
	now, ok2 := newGP.(sources)
	if ok1 && ok2 && was.GoRunSource(member.Path, member.Name) == now.GoRunSource(member.Path, member.Name) {
		return ""
	}
	return member.Path[strings.LastIndex(member.Path, "/")+1:] + "." + member.Name
}

// changedGoValue names the constant or the sentinel error that the program
// calls written, of the Go package path, when it is not now what it was, and
// answers "" for anything else.
func changedGoValue(oldGP, newGP types.GoPackages, path, written string) string {
	was, err := oldGP.Member(path, written)
	if err != nil || was.Kind != types.GoConstMember && !was.Sentinel {
		return ""
	}
	now, err := newGP.Member(path, written)
	if err == nil && was.Kind == now.Kind && was.Value == now.Value && was.Type.String() == now.Type.String() &&
		was.Sentinel == now.Sentinel && was.Message == now.Message &&
		was.SentinelPkg == now.SentinelPkg && was.SentinelName == now.SentinelName {
		return ""
	}
	return path[strings.LastIndex(path, "/")+1:] + "." + was.Name
}

// goPackagesOf lists the import paths of the packages of f and every
// function it reaches, and of those they use, sorted.
func goPackagesOf(f *goreader.Func) []string {
	var out []string
	for _, h := range append([]*goreader.Func{f}, f.Reached()...) {
		for _, p := range append([]string{h.Pkg}, h.Imports...) {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	slices.Sort(out)
	return out
}

// shortList is names joined with commas, the first few of them.
func shortList(names []string) string {
	const most = 3
	if len(names) <= most {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:most], ", ") + fmt.Sprintf(" and %d more", len(names)-most)
}
