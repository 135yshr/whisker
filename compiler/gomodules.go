package compiler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
