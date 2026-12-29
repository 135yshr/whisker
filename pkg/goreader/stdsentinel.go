package goreader

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"strconv"
)

// A sentinel error of the standard library, as io.EOF or path.ErrBadPattern,
// is a package variable of the type error that its package declares as
//
//	var ErrY = errors.New("a constant message")
//
// which is looked for in the source of the toolchain that builds the module,
// and that neither its package nor the module assigns or takes the address
// of. The module may name it, or a variable of its own declared
// var ErrX = pkg.ErrY: every name of one is the same sentinel, with one ID, as
// they are the same error in Go. What else is outside the module is trusted
// not to assign it.

// aliasedError is the package variable of the standard library that v, a
// package variable of p, is declared to be, or nil.
func (r *Reader) aliasedError(p *pkgData, v *types.Var) *types.Var {
	if !isErrorType(v.Type()) {
		return nil
	}
	e := valueOf(p, v)
	if e == nil {
		return nil
	}
	sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	of, ok := p.info.Uses[sel.Sel].(*types.Var)
	if !ok || !isPackageVar(of) || r.InModule(of.Pkg().Path()) || !isErrorType(of.Type()) {
		return nil
	}
	return of
}

func isErrorType(t types.Type) bool {
	return types.Identical(t, types.Universe.Lookup("error").Type())
}

// stdSentinel reads v, a package variable of the type error of a package
// outside the module, as a sentinel error, once.
func (r *Reader) stdSentinel(v *types.Var) sentinelResult {
	key := v.Pkg().Path() + "." + v.Name()
	if res, ok := r.stdSentinels[key]; ok {
		return res
	}
	res := r.readStdSentinel(v)
	if res.s != nil {
		r.ids++
		res.s.ID = r.ids
	}
	r.stdSentinels[key] = res
	return res
}

func (r *Reader) readStdSentinel(v *types.Var) sentinelResult {
	path, name := v.Pkg().Path(), v.Name()
	q := v.Pkg().Name() + "." + name
	refuse := func(format string, args ...any) sentinelResult {
		return sentinelResult{why: "a package variable is not read, but for a sentinel error (var ErrX = errors.New(\"...\")): " + fmt.Sprintf(format, args...), at: Pos{File: path}}
	}
	if r.cfg.Std == nil {
		return refuse("the source of the standard library, where %s is declared, is not at hand", q)
	}
	found, err := r.cfg.Std(path)
	if err != nil {
		return refuse("%s is not read: %v", q, err)
	}
	var files []*ast.File
	for _, n := range found.Names {
		file := filepath.Join(found.Dir, n)
		r.shown[file] = path + "/" + n
		f, perr := parser.ParseFile(r.fs, file, nil, 0)
		if perr != nil {
			return refuse("%s cannot be parsed: %v", path, perr)
		}
		files = append(files, f)
	}
	msg, ok := declaredNew(files, name)
	if !ok {
		return refuse("%s is not declared as errors.New(\"...\") in the standard library", q)
	}
	// Its own package's, by the name: a local variable of the same name
	// refuses it too.
	is := func(e ast.Expr) bool {
		id, ok := ast.Unparen(e).(*ast.Ident)
		return ok && id.Name == name
	}
	if at, found := findWrite(files, is); found {
		return refuse("%s is assigned at %s", q, r.display(at))
	}
	// And the module's, every package of it.
	where, err := r.foundElsewhere(path, v.Pkg().Name(), name, "", findWrite)
	if err != nil {
		return refuse("%v", err)
	}
	if where != "" {
		return refuse("%s is assigned at %s", q, where)
	}
	return sentinelResult{s: &Sentinel{Pkg: path, Name: name, Qualified: q, Message: msg, At: Pos{File: path}}}
}

// declaredNew finds, in the files of a package, the variable name declared at
// the top level as errors.New of a string written out, and answers the
// string.
func declaredNew(files []*ast.File, name string) (string, bool) {
	for _, f := range files {
		locals, _ := importedAs(f, "errors", "errors")
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if n.Name != name || len(vs.Values) != len(vs.Names) {
						continue
					}
					call, ok := ast.Unparen(vs.Values[i]).(*ast.CallExpr)
					if !ok || len(call.Args) != 1 {
						return "", false
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "New" {
						return "", false
					}
					if id, isID := sel.X.(*ast.Ident); !isID || !locals["errors"] || id.Name != "errors" {
						return "", false
					}
					lit, ok := call.Args[0].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						return "", false
					}
					msg, err := strconv.Unquote(lit.Value)
					return msg, err == nil
				}
			}
		}
	}
	return "", false
}
