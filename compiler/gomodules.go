package compiler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/types"
)

// GoModule is a module that a program's Go imports were read from. The standard
// library is none.
type GoModule struct {
	// Path is the module's path, as github.com/x/y.
	Path string
	// Version is the version read, "" where a directory was read.
	Version string
	// ReplacedBy is what a replace directive read in its place: a directory,
	// or a module and its version. It is "" where nothing replaced it.
	ReplacedBy string
	// Why says what chose it.
	Why string
}

// String is what check and verify say of a module they read.
func (m GoModule) String() string {
	name := m.Path
	if m.Version != "" {
		name += " " + m.Version
	}
	return fmt.Sprintf("Go module %s: %s", name, m.Why)
}

// GoModulesRead answers the modules that the Go packages gp were read from, in
// the order of their paths, or nil where gp was not read in a build.
func GoModulesRead(gp types.GoPackages) []GoModule {
	if pkgs, ok := gp.(*goPackages); ok {
		return pkgs.modules
	}
	return nil
}

// listedModule is a module as go list answers it.
type listedModule struct {
	Path, Version, Dir string
	Replace            *struct{ Path, Version, Dir string }
}

// listedPackage is a package of an import, or one it depends on, as go list
// answers it.
type listedPackage struct {
	ImportPath, Name string
	Module           *listedModule
}

// listDeps asks go list, in the build directory dir, which package and module
// each of the import paths is, and each package they depend on.
func (c *Compiler) listDeps(dir string, paths []string) ([]listedPackage, error) {
	out, err := c.goList(dir, c.buildSiteEnv())(append([]string{"-deps"}, paths...)...)
	if err != nil {
		return nil, fmt.Errorf("error: go list failed: %w", err)
	}
	var listed []listedPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p listedPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return listed, nil
		} else if err != nil {
			return nil, fmt.Errorf("error: go list failed: %w", err)
		}
		listed = append(listed, p)
	}
}

// GoDeps answers, for each package outside the standard library that the Go
// imports of gp's program are built from, what it is read from: its module, the
// version, and what replaces it. Two programs with the same answer for a
// package are built with the same code of it. It is nil where gp was not read
// in a build.
func GoDeps(gp types.GoPackages) map[string]string {
	if pkgs, ok := gp.(*goPackages); ok {
		return pkgs.deps
	}
	return nil
}

// depsOf is what GoDeps answers for the listed packages.
func depsOf(listed []listedPackage) map[string]string {
	deps := map[string]string{}
	for _, p := range listed {
		m := p.Module
		if m == nil || m.Path == whiskerModulePath {
			continue
		}
		from := m.Path
		if m.Version != "" {
			from += " " + m.Version
		}
		if r := m.Replace; r != nil {
			from = m.Path + " => "
			if r.Version != "" {
				from += r.Path + " " + r.Version
			} else {
				from += r.Dir
			}
		}
		deps[p.ImportPath] = from
	}
	return deps
}

// pinnedModules answers, for each module that an import with an @ is read
// from, what the @ names, by the module go list answers for the package and not
// by how its path starts: a module may lie below another's.
func (c *Compiler) pinnedModules(listed []listedPackage) map[string]string {
	pinned := map[string]string{}
	for _, p := range listed {
		if v := c.goPins[p.ImportPath]; v != "" && p.Module != nil {
			pinned[p.Module.Path] = v
		}
	}
	return pinned
}

// checkPins refuses a build that reads another version of a module than an
// import names with @, because something else of it requires that one: what was
// asked for is not what would be checked or run.
func (c *Compiler) checkPins(dir string, listed []listedPackage) error {
	for _, p := range listed {
		m, named := p.Module, c.goPins[p.ImportPath]
		if m == nil || named == "" || m.Version == named {
			continue
		}
		// What is named may be a branch, a commit or latest, which says a
		// version only when asked.
		cmd := c.goCommand(dir, "list", "-m", "-f", "{{.Version}}", m.Path+"@"+named)
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("error: Cannot read which version %s@%s is: %w", m.Path, named, err)
		}
		if strings.TrimSpace(out.String()) == m.Version {
			continue
		}
		by := ""
		if requirers := c.requirersOf(dir, m.Path+"@"+m.Version); requirers != "" {
			by = ", which " + requirers + " requires"
		}
		return fmt.Errorf("error: an import names %s@%s, but the build reads %s %s%s\n"+
			"error: a build holds one version of a module: name that one, or use versions of what requires it that do not", p.ImportPath, named, m.Path, m.Version, by)
	}
	return nil
}

// requirersOf answers the modules that require module@version in the build of
// dir, as far as go mod graph says, or "".
func (c *Compiler) requirersOf(dir, required string) string {
	cmd := c.goCommand(dir, "mod", "graph")
	var out bytes.Buffer
	cmd.Stdout = &out
	if cmd.Run() != nil {
		return ""
	}
	var by []string
	for line := range strings.Lines(out.String()) {
		// The build module has no version, and requires all it reads.
		if from, to, ok := strings.Cut(strings.TrimSpace(line), " "); ok && to == required && strings.Contains(from, "@") {
			by = append(by, from)
		}
	}
	slices.Sort(by)
	return strings.Join(by[:min(len(by), 3)], " and ")
}

// modulesRead says which modules the listed imports were read from and why, and
// which of the modules they depend on were read at another version than the
// go.mod requires. own is the module of the .wsk file when the program imports
// it, um its go.mod when its versions are used, and file its go.mod whether or
// not they are; each may be nil.
func (c *Compiler) modulesRead(listed []listedPackage, paths []string, own, um, file *userModule) []GoModule {
	var out []GoModule
	seen := map[string]bool{}
	pinned := c.pinnedModules(listed)
	requires := func(path string) string {
		if file == nil {
			return ""
		}
		return file.requireVersions[path]
	}
	// The imports first: a module they are read from is said even where its
	// version is as go.mod has it.
	for _, direct := range []bool{true, false} {
		for _, p := range listed {
			m := p.Module
			if m == nil || seen[m.Path] || m.Path == whiskerModulePath || direct != slices.Contains(paths, p.ImportPath) {
				continue
			}
			read := GoModule{Path: m.Path, Version: m.Version}
			if r := m.Replace; r != nil {
				read.Version = ""
				if r.Version != "" {
					read.Version = m.Version
					read.ReplacedBy = r.Path + " " + r.Version
				} else {
					read.ReplacedBy = r.Dir
				}
			}
			other := requires(m.Path) != "" && m.Replace == nil && requires(m.Path) != m.Version
			if !direct && !other {
				continue
			}
			seen[m.Path] = true
			switch {
			case own != nil && m.Path == own.path:
				read.Version, read.Why = "", "this program's own module, read from "+own.dir
			case read.ReplacedBy != "" && um != nil:
				read.Why = fmt.Sprintf("replaced by %s, as %s says", read.ReplacedBy, um.goMod())
			case pinned[m.Path] != "":
				read.Why = "the version that @" + pinned[m.Path] + " names"
			case um != nil && requires(m.Path) == m.Version:
				read.Why = "the version that " + um.goMod() + " requires"
			case other:
				read.Why = fmt.Sprintf("%s requires %s, and the other requirements and @ versions make it this one", file.goMod(), requires(m.Path))
			default:
				read.Why = "chosen by Go, as no @version is given"
			}
			out = append(out, read)
		}
	}
	slices.SortFunc(out, func(a, b GoModule) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// refuseCopyBeside refuses an import that would be read from a published
// module when the Go files around the .wsk at srcPath look like that very
// package, and no go.mod says whether they are: a copy of a library with no
// go.mod, say. Read without a word, the answer would be about other code than
// the files beside the program. An import of a module whose version an @ names
// is what the program asked for.
func (c *Compiler) refuseCopyBeside(srcPath string, listed []listedPackage, paths []string) error {
	abs, err := filepath.Abs(srcPath)
	if err != nil || c.asIs || hasGoModAbove(filepath.Dir(abs)) {
		return nil
	}
	pinned := c.pinnedModules(listed)
	for _, p := range listed {
		m := p.Module
		if !slices.Contains(paths, p.ImportPath) || m == nil || m.Path == whiskerModulePath || pinned[m.Path] != "" || p.Name == "main" {
			continue
		}
		rel := filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, m.Path), "/"))
		dir := packageBeside(filepath.Dir(abs), rel, p.Name)
		if dir == "" {
			continue
		}
		// The module's root, where the files lie as the import path says,
		// and otherwise the files' own directory, as a module of that path.
		root, module := dir, p.ImportPath
		switch {
		case rel == "":
		case strings.HasSuffix(dir, string(filepath.Separator)+rel):
			root, module = strings.TrimSuffix(dir, string(filepath.Separator)+rel), m.Path
		}
		return fmt.Errorf("error: the Go package %q would be read from the published module %s %s, and not from %s, which holds a package %s too: no go.mod above %s says which is meant\n"+
			"error: to read the files there, run `go mod init %s` in %s; to read the published package, name its version: %q",
			p.ImportPath, m.Path, m.Version, dir, p.Name, filepath.Base(srcPath), module, root, p.ImportPath+"@"+m.Version)
	}
	return nil
}

// hasGoModAbove reports whether dir or a directory above it holds a go.mod.
func hasGoModAbove(dir string) bool {
	for {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !info.IsDir() {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// packageBeside answers the first directory, from dir upward, that holds the Go
// package name: the directory itself, or rel below it, where a copy of a module
// has the package. It is "" when none does.
func packageBeside(dir, rel, name string) string {
	for {
		if rel != "" && holdsPackage(filepath.Join(dir, rel), name) {
			return filepath.Join(dir, rel)
		}
		if holdsPackage(dir, name) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// holdsPackage reports whether a Go file of dir, a test aside, is of the
// package name.
func holdsPackage(dir, name string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		file := e.Name()
		if e.IsDir() || isHidden(file) || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			continue
		}
		// One a build leaves out, as a generator marked //go:build ignore,
		// is no part of the package.
		if match, err := build.Default.MatchFile(dir, file); err != nil || !match {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, file), nil, parser.PackageClauseOnly)
		if err == nil && f.Name.Name == name {
			return true
		}
	}
	return false
}
