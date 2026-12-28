package compiler

import (
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
)

// CompileToGoPackage writes a .wsk file as a Go package named opts.Name, for
// a Go module to import: its pure top-level functions exported, converting
// between Go's values and Whisker's at their boundary (see
// codegen.GeneratePackage). It is checked as whisker verify -strict checks
// it, with the Go packages read by the same GoPackages, so that both judge
// what is pure alike. In strict mode a function that cannot be shown to have no side effects (it
// calls a method of a Go value, or a value whose type is not known) has to be
// declared effect fn, and is then not exported, and a binding of the top level
// that calls it is refused. Checked as a build checks it, such a function
// would be exported as pure, and run as the package is loaded.
//
// opts.Requirement, when left empty, is the runtime module at the version of
// this compiler, which is what the package has to be built with.
func (c *Compiler) CompileToGoPackage(source, filename string, opts codegen.PackageOptions) (*codegen.Package, error) {
	prog, err := c.program(sourceFile{path: filename, name: filename, text: source})
	if err != nil {
		return nil, err
	}
	if opts.Requirement == "" {
		if v, ok := runtimeRequirement(); ok {
			opts.Requirement = whiskerModulePath + " " + v
		}
	}
	env, release, err := c.readGoPackages(prog, filename)
	if err != nil {
		return nil, err
	}
	defer release()
	typeInfo, err := c.checkWith(prog, env, checker.WithStrict(), checker.WithGoMemberErrors())
	if err != nil {
		return nil, err
	}
	var pkg *codegen.Package
	code, err := c.generate(filename, typeInfo, env, prog, func(g *codegen.Generator, p *ast.Program) (string, error) {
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
