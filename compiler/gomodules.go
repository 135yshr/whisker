package compiler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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

// listedPackage is a package of an import as go list answers it.
type listedPackage struct {
	ImportPath, Name string
	Module           *listedModule
}

// listImports asks go list, in the build directory dir, which package and
// module each of the import paths is.
func (c *Compiler) listImports(dir string, paths []string) ([]listedPackage, error) {
	out, err := c.goList(dir, c.buildSiteEnv())(paths...)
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

// modulesRead says which modules the listed imports were read from and why. own
// is the module of the .wsk file when the program imports it, and um its go.mod
// when its versions are used; either may be nil.
func (c *Compiler) modulesRead(listed []listedPackage, own, um *userModule) []GoModule {
	var out []GoModule
	seen := map[string]bool{}
	for _, p := range listed {
		m := p.Module
		if m == nil || seen[m.Path] || m.Path == whiskerModulePath {
			continue
		}
		seen[m.Path] = true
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
		switch {
		case own != nil && m.Path == own.path:
			read.Version, read.Why = "", "this program's own module, read from "+own.dir
		case read.ReplacedBy != "" && um != nil:
			read.Why = fmt.Sprintf("replaced by %s, as %s says", read.ReplacedBy, um.goMod())
		case c.pinnedIn(m.Path) != "":
			read.Why = "the version that @" + c.pinnedIn(m.Path) + " names"
		case um != nil && um.requireVersions[m.Path] == m.Version:
			read.Why = "the version that " + um.goMod() + " requires"
		case um != nil && um.requireVersions[m.Path] != "":
			read.Why = fmt.Sprintf("%s requires %s, and the other requirements and @ versions make it this one", um.goMod(), um.requireVersions[m.Path])
		default:
			read.Why = "chosen by Go, as no @version is given"
		}
		out = append(out, read)
	}
	slices.SortFunc(out, func(a, b GoModule) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// pinnedIn answers the version the program names with @ for an import of the
// module path, or "".
func (c *Compiler) pinnedIn(module string) string {
	var pinned []string
	for p := range c.goPins {
		if p == module || strings.HasPrefix(p, module+"/") {
			pinned = append(pinned, p)
		}
	}
	if len(pinned) == 0 {
		return ""
	}
	return c.goPins[slices.Min(pinned)]
}

// refuseCopyBeside refuses an import that would be read from a published
// module when the Go files around the .wsk at srcPath look like that very
// package, and no go.mod says whether they are: a copy of a library with no
// go.mod, say. Read without a word, the answer would be about other code than
// the files beside the program. An import of a module whose version an @ names
// is what the program asked for.
func (c *Compiler) refuseCopyBeside(srcPath string, listed []listedPackage) error {
	abs, err := filepath.Abs(srcPath)
	if err != nil || hasGoModAbove(filepath.Dir(abs)) {
		return nil
	}
	for _, p := range listed {
		m := p.Module
		if m == nil || m.Path == whiskerModulePath || c.pinnedIn(m.Path) != "" || p.Name == "main" {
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
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, file), nil, parser.PackageClauseOnly)
		if err == nil && f.Name.Name == name {
			return true
		}
	}
	return false
}
