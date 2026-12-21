package compiler

import (
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/codegen"
)

// CompileToGoPackage writes a .wsk file as a Go package named opts.Name, for
// a Go module to import: its pure top-level functions exported, converting
// between Go's values and Whisker's at their boundary (see
// codegen.GeneratePackage). It is checked as a build checks it, so a file
// that does not check is refused here too.
//
// opts.Requirement, when left empty, is the runtime module at the version of
// this compiler, which is what the package has to be built with.
func (c *Compiler) CompileToGoPackage(source, filename string, opts codegen.PackageOptions) (*codegen.Package, error) {
	prog, err := c.parse(source, filename)
	if err != nil {
		return nil, err
	}
	if opts.Requirement == "" {
		if v, ok := runtimeRequirement(); ok {
			opts.Requirement = whiskerModulePath + " " + v
		}
	}
	var pkg *codegen.Package
	code, err := c.compileProgWith(prog, filename, nil, func(g *codegen.Generator, p *ast.Program) (string, error) {
		var gerr error
		pkg, gerr = g.GeneratePackage(p, opts)
		if gerr != nil {
			return "", gerr
		}
		return pkg.Source, nil
	})
	if err != nil {
		return nil, err
	}
	pkg.Source = code
	return pkg, nil
}
