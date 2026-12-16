package goreader

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"strconv"
)

// A sentinel error is the one package variable that is read: it is
// declared at the top level of a package of the module as
//
//	var ErrX = errors.New("a constant message")
//
// and nothing in the module assigns it, takes its address, or ranges into it.
// So it is the same error from the start of a run to its end, and a Go error
// that is read is nil or one of them. An exported one could be assigned from
// another package of the module, so every package of the module is looked in
// (see Config.Packages); an unexported one only from its own.

// Sentinel answers the package variable name of the package importPath as a
// sentinel error, or why it is not one. A sentinel with a Twin is answered
// too: a consumer that tells errors apart by their message refuses it.
func (r *Reader) Sentinel(importPath, name string) (*Sentinel, *Rejection) {
	r.mu.Lock()
	defer r.mu.Unlock()
	qualified := path.Base(importPath) + "." + name
	if !r.InModule(importPath) {
		return nil, &Rejection{Reason: fmt.Sprintf("%s is outside the module, and only the module is read", importPath), Via: []string{qualified}}
	}
	p := r.pkg(importPath)
	if p.err != nil {
		return nil, &Rejection{At: p.at, Reason: "the package cannot be read: " + p.err.Error(), Via: []string{qualified}}
	}
	v, ok := p.types.Scope().Lookup(name).(*types.Var)
	if !ok {
		return nil, &Rejection{At: Pos{File: importPath}, Reason: "there is no package variable " + name, Via: []string{qualified}}
	}
	res := r.sentinel(p, v)
	if res.s == nil {
		return nil, &Rejection{At: res.at, Reason: res.why, Via: []string{qualified}}
	}
	return res.s, nil
}

// Type reads the type name of the package importPath, a type of the module, as
// a value of it is read: a struct of fields that are read, say.
func (r *Reader) Type(importPath, name string) (Type, *Rejection) {
	r.mu.Lock()
	defer r.mu.Unlock()
	qualified := path.Base(importPath) + "." + name
	if !r.InModule(importPath) {
		return Type{}, &Rejection{Reason: fmt.Sprintf("%s is outside the module, and only the module is read", importPath), Via: []string{qualified}}
	}
	p := r.pkg(importPath)
	if p.err != nil {
		return Type{}, &Rejection{At: p.at, Reason: "the package cannot be read: " + p.err.Error(), Via: []string{qualified}}
	}
	tn, ok := p.types.Scope().Lookup(name).(*types.TypeName)
	if !ok {
		return Type{}, &Rejection{At: Pos{File: importPath}, Reason: "there is no type " + name, Via: []string{qualified}}
	}
	ty, why := convertType(tn.Type(), r.word)
	if why != "" {
		return Type{}, &Rejection{At: r.display(tn.Pos()), Reason: why, Via: []string{qualified}}
	}
	return ty, nil
}

// sentinel reads v, a package variable of p, as a sentinel error, once.
func (r *Reader) sentinel(p *pkgData, v *types.Var) sentinelResult {
	if res, ok := r.sentinels[v]; ok {
		return res
	}
	res := r.readSentinel(p, v)
	if res.s != nil {
		r.ids++
		res.s.ID = r.ids
	}
	r.sentinels[v] = res
	if res.s != nil {
		// The twin is found once the sentinel is known, so that two that
		// share a message name each other.
		res.s.Twin = r.twin(p, v, res.s)
	}
	return res
}

func (r *Reader) readSentinel(p *pkgData, v *types.Var) sentinelResult {
	at := r.display(v.Pos())
	refuse := func(why string) sentinelResult {
		return sentinelResult{why: "a package variable is not read, but for a sentinel error (var ErrX = errors.New(\"...\")): " + why, at: at}
	}
	msg, ok := sentinelMessage(p, v)
	if !ok {
		return refuse(v.Name() + " is not declared so")
	}
	if where, found := writes(p.info, p.files, v); found {
		return refuse(fmt.Sprintf("%s is assigned at %s", v.Name(), r.display(where)))
	}
	if v.Exported() {
		where, err := r.writesElsewhere(p, v)
		if err != nil {
			return refuse(err.Error())
		}
		if where != "" {
			return refuse(fmt.Sprintf("%s is assigned at %s", v.Name(), where))
		}
	}
	return sentinelResult{s: &Sentinel{
		Pkg: p.types.Path(), Name: v.Name(), Qualified: p.types.Name() + "." + v.Name(),
		Message: msg, At: at,
	}}
}

// sentinelMessage finds the declaration of v and answers its message when it
// is errors.New of a constant string.
func sentinelMessage(p *pkgData, v *types.Var) (string, bool) {
	for _, f := range p.files {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if p.info.Defs[n] != v {
						continue
					}
					if len(vs.Values) != len(vs.Names) || !types.Identical(v.Type(), types.Universe.Lookup("error").Type()) {
						return "", false
					}
					return errorsNew(p.info, vs.Values[i])
				}
			}
		}
	}
	return "", false
}

// errorsNew reads errors.New("message") with a constant message.
func errorsNew(info *types.Info, e ast.Expr) (string, bool) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return "", false
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	fn, ok := info.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Pkg().Path() != "errors" || fn.Name() != "New" {
		return "", false
	}
	tv := info.Types[call.Args[0]]
	if tv.Value == nil || tv.Value.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(tv.Value), true
}

// writes finds, in files checked with info, where v is assigned, has its
// address taken, or is ranged into.
func writes(info *types.Info, files []*ast.File, v *types.Var) (token.Pos, bool) {
	is := func(e ast.Expr) bool {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			return info.Uses[x] == v
		case *ast.SelectorExpr:
			return info.Uses[x.Sel] == v
		}
		return false
	}
	return findWrite(files, is)
}

// findWrite walks files for an assignment, an increment, an address taken or
// a range into what is says is the variable.
func findWrite(files []*ast.File, is func(ast.Expr) bool) (token.Pos, bool) {
	var at token.Pos
	found := false
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			if found {
				return false
			}
			var targets []ast.Expr
			switch s := n.(type) {
			case *ast.AssignStmt:
				targets = s.Lhs
			case *ast.IncDecStmt:
				targets = []ast.Expr{s.X}
			case *ast.RangeStmt:
				targets = []ast.Expr{s.Key, s.Value}
			case *ast.UnaryExpr:
				if s.Op == token.AND {
					targets = []ast.Expr{s.X}
				}
			}
			for _, t := range targets {
				if t != nil && is(t) {
					at, found = t.Pos(), true
					return false
				}
			}
			return true
		})
		if found {
			return at, true
		}
	}
	return token.NoPos, false
}

// writesElsewhere looks in every other package of the module for a write to
// v, an exported variable of p, and answers where, as a file from the root of
// the module and a line. A package is only parsed: a file that imports p names
// v as p's name, or the name it gives the import, a dot and v's name; a dot
// import makes v's own name enough.
func (r *Reader) writesElsewhere(p *pkgData, v *types.Var) (string, error) {
	return r.foundElsewhere(p, v, findWrite)
}

// foundElsewhere looks in every other package of the module for what find
// finds of v, an exported variable of p, as writesElsewhere does.
func (r *Reader) foundElsewhere(p *pkgData, v *types.Var, find func([]*ast.File, func(ast.Expr) bool) (token.Pos, bool)) (string, error) {
	if r.listed == nil {
		r.listed = &listedPackages{}
		if r.cfg.Packages == nil {
			r.listed.err = fmt.Errorf("the packages of the module are not known, so whether one assigns %s is not known", v.Name())
		} else {
			r.listed.paths, r.listed.err = r.cfg.Packages()
		}
	}
	if r.listed.err != nil {
		return "", r.listed.err
	}
	for _, other := range r.listed.paths {
		if other == p.types.Path() {
			continue
		}
		files, info, err := r.parseOnly(other)
		if err != nil {
			return "", fmt.Errorf("the package %s, which could assign %s, cannot be read: %w", other, v.Name(), err)
		}
		// imported reports whether id names the import, or a name of the package
		// a dot import makes visible, and not a local name that hides it.
		imported := func(id *ast.Ident) bool {
			if info == nil {
				// Parsed with its names resolved: one declared in the file
				// has an object, and an import has none.
				return id.Obj == nil
			}
			switch o := info.Uses[id].(type) {
			case *types.PkgName:
				return o.Imported().Path() == p.types.Path()
			case *types.Var:
				return o.Pkg() != nil && o.Pkg().Path() == p.types.Path() && o.Name() == v.Name()
			}
			return false
		}
		for _, f := range files {
			locals, dot := importedAs(f, p.types.Path(), p.types.Name())
			if len(locals) == 0 && !dot {
				continue
			}
			is := func(e ast.Expr) bool {
				switch x := ast.Unparen(e).(type) {
				case *ast.Ident:
					return dot && x.Name == v.Name() && imported(x)
				case *ast.SelectorExpr:
					id, ok := x.X.(*ast.Ident)
					return ok && locals[id.Name] && x.Sel.Name == v.Name() && imported(id)
				}
				return false
			}
			if at, found := find([]*ast.File{f}, is); found {
				pos := r.fs.PositionFor(at, false)
				return Pos{File: r.shown[pos.Filename], Line: pos.Line}.String(), nil
			}
		}
	}
	return "", nil
}

// importedAs is every name a file gives an import of importPath, none when
// it does not import it; dot reports a dot import of it. A file may import a
// package more than once, under several names and with a dot too.
func importedAs(f *ast.File, importPath, name string) (locals map[string]bool, dot bool) {
	locals = map[string]bool{}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil || p != importPath {
			continue
		}
		switch {
		case imp.Name == nil:
			locals[name] = true
		case imp.Name.Name == ".":
			dot = true
		case imp.Name.Name != "_":
			locals[imp.Name.Name] = true
		}
	}
	return locals, dot
}

// parseOnly parses the files of a package of the module, once, without
// checking them, and with the names each file declares resolved. A package
// that is already checked gives its files and what checking found, info.
func (r *Reader) parseOnly(importPath string) (_ []*ast.File, info *types.Info, _ error) {
	if fs, ok := r.parsed[importPath]; ok {
		return fs, nil, nil
	}
	if p, ok := r.pkgs[importPath]; ok && p.err == nil && p.files != nil && p.info != nil {
		return p.files, p.info, nil
	}
	if r.cfg.Locate == nil {
		return nil, nil, fmt.Errorf("the files of %s are not known", importPath)
	}
	files, err := r.cfg.Locate(importPath)
	if err != nil {
		return nil, nil, err
	}
	rel := filepath.ToSlash(importPath)
	if m := r.cfg.Module; len(rel) > len(m) {
		rel = rel[len(m)+1:]
	} else {
		rel = ""
	}
	var out []*ast.File
	for _, name := range files.Names {
		file := filepath.Join(files.Dir, name)
		r.shown[file] = filepath.ToSlash(filepath.Join(rel, name))
		f, err := parser.ParseFile(r.fs, file, nil, 0)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, f)
	}
	r.parsed[importPath] = out
	return out, nil, nil
}

// twin finds another package variable of p declared with errors.New of the
// same message as s.
func (r *Reader) twin(p *pkgData, v *types.Var, s *Sentinel) *Sentinel {
	scope := p.types.Scope()
	for _, name := range scope.Names() {
		w, ok := scope.Lookup(name).(*types.Var)
		if !ok || w == v {
			continue
		}
		msg, ok := sentinelMessage(p, w)
		if !ok || msg != s.Message {
			continue
		}
		if res := r.sentinel(p, w); res.s != nil {
			return res.s
		}
		return &Sentinel{Pkg: s.Pkg, Name: w.Name(), Qualified: p.types.Name() + "." + w.Name(), Message: msg, At: r.display(w.Pos())}
	}
	return nil
}
