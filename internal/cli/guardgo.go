package cli

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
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
	"github.com/135yshr/whisker/pkg/whisker"
)

// What a proof reads of Go is part of what it proves: a theorem about a pure
// Go function holds of that function as it was read. So guard also reads the
// Go of the revision, where a program's own Go changed since, and reports what
// a person reviews as they review a contract loosened:
//
//   - a Go function the proofs read as pure at the revision that is not pure
//     now, with why;
//   - a Go package that such a function, or one it calls, depends on now and
//     did not then, which is as an `import go` added.
//
// Whatever else changed in the Go is left to verify, which proves the theorems
// again against the Go as it is.

// goSince is what changed in the repository at top since a revision, and the
// revision's tree, read once, when it is needed.
type goSince struct {
	top, since string
	changed    []string // paths relative to top, slash separated
	tree       string   // the revision's tree, extracted; "" until read
	release    func()
}

// newGoSince lists the files changed at top since rev: in the work tree, the
// index or a commit, and those git does not track yet.
func newGoSince(top, since string) (*goSince, error) {
	changed, err := gitOutput(top, "diff", "--name-only", "--no-renames", since)
	if err != nil {
		return nil, fmt.Errorf("git cannot compare with %s: %v", since, err)
	}
	fresh, err := gitOutput(top, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil, fmt.Errorf("git cannot list files: %v", err)
	}
	g := &goSince{top: top, since: since, release: func() {}}
	seen := map[string]bool{}
	for _, name := range strings.Split(changed+fresh, "\n") {
		name = strings.TrimSpace(name)
		if name != "" && !seen[name] {
			seen[name] = true
			g.changed = append(g.changed, name)
		}
	}
	slices.Sort(g.changed)
	return g, nil
}

// goChanged lists the files of Go changed under the module of the program at
// path (the nearest directory above it with a go.mod): .go files, go.mod and
// go.sum. A program outside a module, or in one whose Go did not change, has
// none.
func (g *goSince) goChanged(path string) []string {
	mod := moduleRoot(path)
	if mod == "" {
		return nil
	}
	rel, err := filepath.Rel(g.top, mod)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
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

// oldTree extracts the revision's tree into a directory of its own, once, and
// answers it.
func (g *goSince) oldTree() (string, error) {
	if g.tree != "" {
		return g.tree, nil
	}
	dir, err := os.MkdirTemp("", "whisker-guard-*")
	if err != nil {
		return "", err
	}
	cmd := exec.Command("git", "archive", "--format=tar", g.since)
	cmd.Dir = g.top
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		os.RemoveAll(dir)
		if msg := strings.TrimSpace(errb.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}
	if err := untar(&out, dir); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	g.tree = dir
	g.release = func() { os.RemoveAll(dir) }
	return dir, nil
}

// untar writes the files and links of the tar stream r under dir. A name that
// would leave dir is an error.
func untar(r io.Reader, dir string) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.FromSlash(h.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("the archive has a path outside it: %s", h.Name)
		}
		target := filepath.Join(dir, name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := os.Symlink(h.Linkname, target); err != nil {
				return err
			}
		}
	}
}

// goRead is a Go function or method a program's proofs read: the package's
// import path, and the name as Go spells it (Type.Method for a method).
type goRead struct{ path, name string }

// goReads lists the Go functions and methods of its module that prog reads
// as pure, checked against gp.
func goReads(prog *ast.Program, gp types.GoPackages) []goRead {
	info, _ := checker.New(checker.WithGoPackages(gp)).Check(prog)
	seen := map[goRead]bool{}
	var out []goRead
	for _, ms := range []map[*ast.MemberExpr]types.GoMember{info.GoReadFuncs, info.GoReadMethods} {
		for _, m := range ms {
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

// guardGo compares the Go that the program at rel (relative to the
// repository's top), as it was at the revision, read with oldProg, with the
// Go as it is now, at path. It answers the lines to report, each a loosening,
// or an error when either cannot be read: that is no comparison, and fails.
func (g *goSince) guardGo(name, rel, path string, oldProg *ast.Program) ([]string, error) {
	if len(guardGoImports(oldProg)) == 0 {
		return nil, nil
	}
	tree, err := g.oldTree()
	if err != nil {
		return nil, fmt.Errorf("cannot read the tree at %s: %v", g.since, err)
	}
	oldGP, releaseOld, err := compiler.New(nil).GoPackages(oldProg, filepath.Join(tree, filepath.FromSlash(rel)))
	if err != nil {
		return nil, fmt.Errorf("cannot read the Go of %s at %s: %v", name, g.since, err)
	}
	defer releaseOld()
	reads := goReads(oldProg, oldGP)
	if len(reads) == 0 {
		return nil, nil
	}
	newGP, releaseNew, err := compiler.New(nil).GoPackages(oldProg, path)
	if err != nil {
		return nil, fmt.Errorf("cannot read the Go of %s: %v", name, err)
	}
	defer releaseNew()
	oldSrc, ok1 := oldGP.(verify.GoSource)
	newSrc, ok2 := newGP.(verify.GoSource)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("cannot read the Go of %s: the packages are not read", name)
	}
	var lines []string
	for _, r := range reads {
		was, rej := oldSrc.ReadGo(r.path, r.name)
		if rej != nil {
			continue
		}
		now, rej := newSrc.ReadGo(r.path, r.name)
		if rej != nil {
			lines = append(lines, fmt.Sprintf("%s: Go %s, which the proofs read, was pure at %s and is not now: %s", name, was.Qualified, g.since, rej.Error()))
			continue
		}
		before := goPackagesOf(was)
		for _, p := range goPackagesOf(now) {
			if !slices.Contains(before, p) {
				lines = append(lines, fmt.Sprintf("%s: Go %s, which the proofs read, depends on the Go package %q now, and did not at %s (as a Go import added)", name, now.Qualified, p, g.since))
			}
		}
	}
	return lines, nil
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

// importsGo reports whether the program at path parses and imports Go.
func importsGo(path string) bool {
	src, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	prog, errs := whisker.Parse(string(src), path)
	return len(errs) == 0 && len(guardGoImports(prog)) > 0
}

// shortList is names joined with commas, the first few of them.
func shortList(names []string) string {
	const most = 3
	if len(names) <= most {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:most], ", ") + fmt.Sprintf(" and %d more", len(names)-most)
}
