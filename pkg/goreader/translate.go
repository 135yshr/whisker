package goreader

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math/big"
	"path"
)

// stop is what a translation panics with to end at the first thing it cannot
// read; readFunc turns it back into a Rejection.
type stop struct{ rej *Rejection }

// fn is a function being read.
type fn struct {
	r    *Reader
	p    *pkgData
	f    *Func
	decl *ast.FuncDecl
	// names gives each local variable a name that is unique in the function.
	names map[*types.Var]string
	taken map[string]int
	// named are the result variables of a function that names them.
	named   []*Var
	temps   int
	callees map[*Func]bool
}

func (t *fn) reject(pos token.Pos, format string, args ...any) {
	panic(stop{&Rejection{At: t.r.display(pos), Reason: fmt.Sprintf(format, args...), Via: []string{t.f.Qualified}}})
}

// readFunc reads the function name of the package importPath.
func (r *Reader) readFunc(importPath, name, key string) (res result) {
	p := r.pkg(importPath)
	qualified := path.Base(importPath) + "." + name
	// go/types folds constants with the sizes of some target: with none known,
	// a constant such as ^uint(0)>>63 would be another target's.
	if r.sizes == nil {
		return result{rej: &Rejection{At: Pos{File: importPath}, Reason: "the target architecture is not known", Via: []string{qualified}}}
	}
	if p.err != nil {
		return result{rej: &Rejection{At: p.at, Reason: "the package cannot be read: " + p.err.Error(), Via: []string{qualified}}}
	}
	if p.dot != nil {
		return result{rej: &Rejection{At: *p.dot, Reason: "a dot import is not read", Via: []string{qualified}}}
	}
	decl := p.decls[name]
	if decl == nil {
		return result{rej: &Rejection{At: Pos{File: importPath}, Reason: "there is no function " + name, Via: []string{qualified}}}
	}
	f := &Func{Pkg: importPath, Name: name, Qualified: p.types.Name() + "." + name, At: r.display(decl.Pos())}
	t := &fn{r: r, p: p, f: f, decl: decl, names: make(map[*types.Var]string), taken: make(map[string]int), callees: make(map[*Func]bool)}
	r.active[key] = true
	defer func() {
		delete(r.active, key)
		if v := recover(); v != nil {
			s, ok := v.(stop)
			if !ok {
				panic(v)
			}
			res = result{rej: s.rej}
		}
	}()
	t.noCgo()
	t.signature()
	// A named result starts at zero.
	for _, v := range t.named {
		f.Body = append(f.Body, &Assign{Targets: []string{v.Name}, Values: []Expr{zero(v.T, f.At)}, At: f.At})
	}
	f.Body = append(f.Body, t.block(decl.Body.List)...)
	return result{f: f}
}

// noCgo refuses a function that names anything of C, in its signature or its
// body: go/types was told to take C as known, so nothing else would stop it.
func (t *fn) noCgo() {
	ast.Inspect(t.decl, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if pn, isPkg := t.p.info.Uses[id].(*types.PkgName); isPkg && pn.Imported().Path() == "C" {
				t.reject(id.Pos(), "cgo is not read")
			}
		}
		return true
	})
}

// signature reads what the function takes and gives.
func (t *fn) signature() {
	d := t.decl
	if d.Type.TypeParams != nil {
		t.reject(d.Name.Pos(), "a generic function is not read")
	}
	if d.Body == nil {
		t.reject(d.Name.Pos(), "a function without a body is not read")
	}
	obj := t.p.info.Defs[d.Name].(*types.Func)
	sig := obj.Type().(*types.Signature)
	if sig.Variadic() {
		t.reject(d.Name.Pos(), "a variadic function is not read")
	}
	if sig.Results().Len() == 0 {
		t.reject(d.Name.Pos(), "a function that returns nothing is not read")
	}
	for v := range sig.Params().Variables() {
		ty, why := convertType(v.Type(), t.r.word)
		if why != "" {
			t.reject(v.Pos(), "%s", why)
		}
		name := v.Name()
		if name == "" || name == "_" {
			t.f.Params = append(t.f.Params, Param{Name: "_", Type: ty})
			continue
		}
		t.f.Params = append(t.f.Params, Param{Name: t.name(v), Type: ty})
	}
	for v := range sig.Results().Variables() {
		ty, why := convertType(v.Type(), t.r.word)
		if why == "error values are not read" {
			t.reject(v.Pos(), "a function returning error is not read")
		}
		if why != "" {
			t.reject(v.Pos(), "%s", why)
		}
		res := Param{Type: ty}
		if v.Name() == "_" {
			t.reject(v.Pos(), "a result named _ is not read")
		}
		if v.Name() != "" {
			res.Name = t.name(v)
			t.named = append(t.named, &Var{Name: res.Name, T: ty, At: t.f.At})
		}
		t.f.Results = append(t.f.Results, res)
	}
}

// local reports whether v is declared inside the function being read, as
// a parameter, a result or a local variable. A package variable is not, however
// it was reached: a dot import makes it look like one of this package's.
func (t *fn) local(v *types.Var) bool {
	return v.Pkg() == t.p.types && !v.IsField() && t.decl.Pos() <= v.Pos() && v.Pos() < t.decl.End()
}

// name is the name a local variable is known by in the representation.
func (t *fn) name(v *types.Var) string {
	if n, ok := t.names[v]; ok {
		return n
	}
	base := v.Name()
	t.taken[base]++
	n := base
	if c := t.taken[base]; c > 1 {
		n = fmt.Sprintf("%s#%d", base, c)
	}
	t.names[v] = n
	return n
}

func (t *fn) pos(p token.Pos) Pos { return t.r.display(p) }

// typeOf is the type that is read for what go/types says e has. The position
// is worked out only for a refusal: on the left spine of a long expression it
// is not cheap.
func (t *fn) typeOf(e ast.Expr) Type {
	tv, ok := t.p.info.Types[e]
	if !ok {
		t.reject(e.Pos(), "this expression is not read")
	}
	rt, why := convertType(tv.Type, t.r.word)
	if why != "" {
		t.reject(e.Pos(), "%s", why)
	}
	return rt
}

func (t *fn) convert(pos token.Pos, ty types.Type) Type {
	rt, why := convertType(ty, t.r.word)
	if why != "" {
		t.reject(pos, "%s", why)
	}
	return rt
}

// block reads statements, flattened: a variable has a name no other has, so a
// block needs no scope of its own.
func (t *fn) block(list []ast.Stmt) []Stmt {
	return t.appendBlock(nil, list)
}

// appendBlock appends the statements of list to out. A block inside is
// appended to the same out, so nested blocks are not copied at every level.
func (t *fn) appendBlock(out []Stmt, list []ast.Stmt) []Stmt {
	for _, s := range list {
		if b, ok := s.(*ast.BlockStmt); ok {
			out = t.appendBlock(out, b.List)
			continue
		}
		out = append(out, t.stmt(s)...)
	}
	return out
}

func (t *fn) stmt(s ast.Stmt) []Stmt {
	switch s := s.(type) {
	case *ast.EmptyStmt:
		return nil
	case *ast.BlockStmt:
		return t.block(s.List)
	case *ast.ReturnStmt:
		return []Stmt{t.ret(s)}
	case *ast.AssignStmt:
		return t.assign(s)
	case *ast.IncDecStmt:
		op := "+"
		if s.Tok == token.DEC {
			op = "-"
		}
		x := t.expr(s.X)
		one := &Lit{Int: big.NewInt(1), T: x.Type(), At: t.pos(s.Pos())}
		return []Stmt{&Assign{Targets: []string{t.target(s.X)}, Values: []Expr{&Binary{Op: op, X: x, Y: one, T: x.Type(), At: t.pos(s.Pos())}}, At: t.pos(s.Pos())}}
	case *ast.DeclStmt:
		return t.decl1(s)
	case *ast.IfStmt:
		return t.ifStmt(s)
	case *ast.SwitchStmt:
		return t.switchStmt(s)
	case *ast.ExprStmt:
		return []Stmt{t.exprStmt(s)}
	case *ast.ForStmt, *ast.RangeStmt:
		t.reject(s.Pos(), "a for loop is not read")
	case *ast.GoStmt:
		t.reject(s.Pos(), "a go statement is not read")
	case *ast.DeferStmt:
		t.reject(s.Pos(), "defer is not read")
	case *ast.SelectStmt:
		t.reject(s.Pos(), "select is not read")
	case *ast.SendStmt:
		t.reject(s.Pos(), "channels are not read")
	case *ast.TypeSwitchStmt:
		t.reject(s.Pos(), "a type switch is not read")
	case *ast.LabeledStmt:
		t.reject(s.Pos(), "a label is not read")
	case *ast.BranchStmt:
		t.reject(s.Pos(), "%s is not read", s.Tok)
	}
	t.reject(s.Pos(), "this statement is not read")
	return nil
}

func (t *fn) ret(s *ast.ReturnStmt) Stmt {
	at := t.pos(s.Pos())
	if len(s.Results) == 0 {
		// A bare return gives the named results.
		vals := make([]Expr, len(t.named))
		for i, v := range t.named {
			c := *v
			c.At = at
			vals[i] = &c
		}
		return &Return{Values: vals, At: at}
	}
	vals := make([]Expr, len(s.Results))
	for i, e := range s.Results {
		vals[i] = t.expr(e)
	}
	return &Return{Values: vals, At: at}
}

// target is the name an assignment writes: a variable, or _.
func (t *fn) target(e ast.Expr) string {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		t.reject(e.Pos(), "an assignment to anything but a variable is not read")
	}
	if id.Name == "_" {
		return "_"
	}
	obj, ok := t.p.info.ObjectOf(id).(*types.Var)
	if !ok {
		t.reject(e.Pos(), "an assignment to anything but a variable is not read")
	}
	if !t.local(obj) {
		t.reject(e.Pos(), "a package variable is not read")
	}
	// The type has to be one that is read, so that a later use is.
	t.convert(e.Pos(), obj.Type())
	return t.name(obj)
}

var assignOps = map[token.Token]string{
	token.ADD_ASSIGN: "+", token.SUB_ASSIGN: "-", token.MUL_ASSIGN: "*", token.QUO_ASSIGN: "/",
	token.REM_ASSIGN: "%", token.AND_ASSIGN: "&", token.OR_ASSIGN: "|", token.XOR_ASSIGN: "^",
	token.SHL_ASSIGN: "<<", token.SHR_ASSIGN: ">>", token.AND_NOT_ASSIGN: "&^",
}

func (t *fn) assign(s *ast.AssignStmt) []Stmt {
	at := t.pos(s.Pos())
	if op, ok := assignOps[s.Tok]; ok {
		x := t.expr(s.Lhs[0])
		y := t.operand(s.Tok, s.Rhs[0])
		return []Stmt{&Assign{Targets: []string{t.target(s.Lhs[0])}, Values: []Expr{&Binary{Op: op, X: x, Y: y, T: x.Type(), At: at}}, At: at}}
	}
	// The values are read before the targets are named: in x := x + 1 inside
	// a new scope, the x on the right is the outer one.
	vals := make([]Expr, len(s.Rhs))
	for i, e := range s.Rhs {
		vals[i] = t.expr(e)
	}
	targets := make([]string, len(s.Lhs))
	for i, e := range s.Lhs {
		targets[i] = t.target(e)
	}
	return []Stmt{&Assign{Targets: targets, Values: vals, At: at}}
}

// decl1 reads a declaration inside a function.
func (t *fn) decl1(s *ast.DeclStmt) []Stmt {
	gd, ok := s.Decl.(*ast.GenDecl)
	if !ok {
		t.reject(s.Pos(), "this declaration is not read")
	}
	switch gd.Tok {
	case token.CONST:
		// A constant is its value wherever it is used.
		return nil
	case token.VAR:
		var out []Stmt
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			at := t.pos(vs.Pos())
			if len(vs.Values) == 0 {
				targets := t.targets(vs.Names)
				vals := make([]Expr, len(vs.Names))
				for i, n := range vs.Names {
					ty := t.convert(n.Pos(), t.p.info.ObjectOf(n).Type())
					vals[i] = zero(ty, at)
				}
				out = append(out, &Assign{Targets: targets, Values: vals, At: at})
				continue
			}
			// The values are read before the names are taken.
			vals := make([]Expr, len(vs.Values))
			for i, e := range vs.Values {
				vals[i] = t.expr(e)
			}
			out = append(out, &Assign{Targets: t.targets(vs.Names), Values: vals, At: at})
		}
		return out
	}
	t.reject(s.Pos(), "a type declaration inside a function is not read")
	return nil
}

func (t *fn) targets(names []*ast.Ident) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = t.target(n)
	}
	return out
}

func zero(ty Type, at Pos) *Lit {
	if ty.Kind == Bool {
		return &Lit{T: ty, At: at}
	}
	return &Lit{Int: new(big.Int), T: ty, At: at}
}

func (t *fn) ifStmt(s *ast.IfStmt) []Stmt {
	var out []Stmt
	if s.Init != nil {
		out = append(out, t.stmt(s.Init)...)
	}
	st := &If{Cond: t.expr(s.Cond), Then: t.block(s.Body.List), At: t.pos(s.Pos())}
	if s.Else != nil {
		st.Else = t.stmt(s.Else)
	}
	return append(out, st)
}

// switchStmt reads a value switch or a tagless one as an if chain. The cases
// are tried in order, the default last wherever it was written.
func (t *fn) switchStmt(s *ast.SwitchStmt) []Stmt {
	var out []Stmt
	if s.Init != nil {
		out = append(out, t.stmt(s.Init)...)
	}
	var tag Expr
	if s.Tag != nil {
		te := t.expr(s.Tag)
		// The tag is evaluated once, whatever it is.
		t.temps++
		// switch is a keyword, so no variable has a name that starts so.
		name := fmt.Sprintf("switch#%d", t.temps)
		out = append(out, &Assign{Targets: []string{name}, Values: []Expr{te}, At: t.pos(s.Pos())})
		tag = &Var{Name: name, T: te.Type(), At: t.pos(s.Pos())}
	}
	type clause struct {
		cond Expr
		body []Stmt
		at   Pos
	}
	var clauses []clause
	var deflt []Stmt
	for _, c := range s.Body.List {
		cc := c.(*ast.CaseClause)
		body := t.block(cc.Body)
		if cc.List == nil {
			deflt = body
			continue
		}
		var cond Expr
		for _, e := range cc.List {
			v := t.expr(e)
			one := v
			if tag != nil {
				one = &Binary{Op: "==", X: tag, Y: v, T: Type{Kind: Bool, Go: "bool"}, At: t.pos(e.Pos())}
			}
			if cond == nil {
				cond = one
			} else {
				cond = &Binary{Op: "||", X: cond, Y: one, T: Type{Kind: Bool, Go: "bool"}, At: t.pos(e.Pos())}
			}
		}
		clauses = append(clauses, clause{cond, body, t.pos(cc.Pos())})
	}
	chain := deflt
	for i := len(clauses) - 1; i >= 0; i-- {
		chain = []Stmt{&If{Cond: clauses[i].cond, Then: clauses[i].body, Else: chain, At: clauses[i].at}}
	}
	return append(out, chain...)
}

// exprStmt reads the one expression that stands as a statement: panic with a
// constant.
func (t *fn) exprStmt(s *ast.ExprStmt) Stmt {
	call, ok := ast.Unparen(s.X).(*ast.CallExpr)
	if ok {
		if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
			if b, ok := t.p.info.Uses[id].(*types.Builtin); ok && b.Name() == "panic" {
				tv := t.p.info.Types[call.Args[0]]
				if tv.Value == nil {
					t.reject(call.Pos(), "panic with a value that is not a constant is not read")
				}
				// Printing a panic calls Error or String of a named type,
				// which is code of the user's that is not read.
				if _, basic := types.Unalias(tv.Type).(*types.Basic); !basic {
					t.reject(call.Pos(), "panic with a value of a named type is not read")
				}
				msg := tv.Value.ExactString()
				if tv.Value.Kind() == constant.String {
					msg = constant.StringVal(tv.Value)
				}
				return &Panic{Message: msg, At: t.pos(s.Pos())}
			}
		}
	}
	t.reject(s.Pos(), "a statement that is only an expression is not read")
	return nil
}
