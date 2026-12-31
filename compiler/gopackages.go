package compiler

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/types"
)

// GoPackages reads the Go packages prog imports with `import go`, for a
// checker that does not build: `whisker check` and `whisker verify`. srcPath
// is the .wsk file prog came from, which says where its own Go module is.
//
// It makes the same build directory a build does, with the same go.mod, pins
// and go mod tidy, so a package is found where a build would find it, and it
// reads and compiles every imported package before it answers, so a package
// that does not compile is an error as it is for a build. The returned function removes that directory and is to be called when the
// checker is done with the packages; it is never nil.
//
// A program with no `import go` gets nil packages and no Go command is run.
// When the packages cannot be read the error says why, with what the go
// command wrote: nothing is answered in their place.
func (c *Compiler) GoPackages(prog *ast.Program, srcPath string) (types.GoPackages, func(), error) {
	env, release, err := c.readGoPackages(prog, srcPath)
	return env.pkgs, release, err
}

// readGoPackages is GoPackages with the names the generator reads too, for
// what checks a program as GoPackages' callers do and then writes its Go.
func (c *Compiler) readGoPackages(prog *ast.Program, srcPath string) (goEnv, func(), error) {
	env, _, cleanup, err := c.readGoSite(prog, srcPath)
	return env, cleanup, err
}

// readGoSite is readGoPackages with the directory they were read in, which
// lasts until cleanup, for what builds a program of its own there. It is nil
// for a program that imports no Go.
func (c *Compiler) readGoSite(prog *ast.Program, srcPath string) (goEnv, *buildSite, func(), error) {
	none := func() {}
	if len(goImportPaths(prog)) == 0 {
		return goEnv{}, nil, none, nil
	}
	if err := c.recordGoPins(prog); err != nil {
		return goEnv{}, nil, none, err
	}
	site, err := newBuildSite("whisker-check-*", srcPath)
	if err != nil {
		return goEnv{}, nil, none, err
	}
	cleanup := func() { os.RemoveAll(site.dir) }

	var wrote bytes.Buffer
	c.goStderr = &wrote
	env, err := c.goEnv(prog, site)
	c.goStderr = nil
	if err != nil {
		cleanup()
		if detail := strings.TrimSpace(wrote.String()); detail != "" {
			err = fmt.Errorf("%w\n%s", err, detail)
		}
		return goEnv{}, nil, none, err
	}
	// Every imported package is read and compiled now, as a build compiles
	// it: one that does not compile fails the check even when the program
	// uses none of its members, or only names one of its types.
	if pkgs, ok := env.pkgs.(*goPackages); ok {
		if err := pkgs.readAll(goImportPaths(prog)); err != nil {
			cleanup()
			return goEnv{}, nil, none, err
		}
		pkgs.buildDir, pkgs.goCmd = site.dir, c.goCommand
	}
	return env, site, cleanup, nil
}
