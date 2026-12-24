package goreader

import (
	"go/ast"
	"go/types"
	"slices"
)

// Model tells the reader that the interface key names (its import path, a dot
// and its name) has a model: a function that takes it is read, its calls of the
// interface's methods as IfaceCall. An interface with no model is refused as it
// always was. It has to be said before a function that takes it is read.
func (r *Reader) Model(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.modeled[key] {
		return
	}
	if r.modeled == nil {
		r.modeled = map[string]bool{}
	}
	r.modeled[key] = true
	// What was read without it may be read now.
	r.funcs = make(map[string]result)
}

// modeledType is the type read for t when it is an interface with a model.
func (r *Reader) modeledType(t types.Type) (Type, bool) {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || !types.IsInterface(named) || named.Obj().Pkg() == nil {
		return Type{}, false
	}
	key := named.Obj().Pkg().Path() + "." + named.Obj().Name()
	if !r.modeled[key] {
		return Type{}, false
	}
	return Type{Kind: InterfaceKind, Key: key, Go: named.Obj().Pkg().Name() + "." + named.Obj().Name()}, true
}

// ifaceRef is e when it names a parameter that is a modeled interface.
func (t *fn) ifaceRef(e ast.Expr) (*Var, bool) {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return nil, false
	}
	v, ok := t.p.info.Uses[id].(*types.Var)
	if !ok {
		return nil, false
	}
	ty, ok := t.ifaces[v]
	if !ok {
		return nil, false
	}
	return &Var{Name: t.name(v), T: ty, At: t.pos(e.Pos())}, true
}

// ifaceCall reads the call e of the method m of the modeled interface recv.
func (t *fn) ifaceCall(e *ast.CallExpr, recv *Var, m *types.Func) *IfaceCall {
	if t.loop != nil {
		t.reject(e.Pos(), "a call through an interface in a loop is not read")
	}
	sig := m.Type().(*types.Signature)
	if sig.Variadic() {
		t.reject(e.Pos(), "a call of a variadic method of an interface is not read")
	}
	params := slices.Collect(sig.Params().Variables())
	if len(e.Args) != len(params) {
		t.reject(e.Pos(), "passing the results of a call as arguments is not read")
	}
	args := e.Args
	if len(params) > 0 && isContextType(params[0].Type()) {
		// A model is not given the context: it is passed over only where
		// writing it runs nothing that could matter.
		t.contextArg(args[0])
		params, args = params[1:], args[1:]
	}
	call := &IfaceCall{Recv: recv, Method: m.Name(), At: t.pos(e.Pos())}
	for i, a := range args {
		ty := t.convert(a.Pos(), params[i].Type())
		if ty.Kind == Error {
			t.reject(a.Pos(), "an error handed to a method of an interface is not read")
		}
		if holdsBytes(ty) {
			t.reject(a.Pos(), "a slice of bytes handed to a method of an interface is not read")
		}
		call.Args = append(call.Args, t.valueFor(a, ty))
	}
	for i := range sig.Results().Len() {
		ty := t.convert(e.Pos(), sig.Results().At(i).Type())
		if ty.Kind == Error && i != sig.Results().Len()-1 {
			t.reject(e.Pos(), "an error is read only as the last result")
		}
		if holdsBytes(ty) {
			t.reject(e.Pos(), "a slice of bytes a method of an interface returns is not read")
		}
		call.Results = append(call.Results, ty)
	}
	return call
}

// isContextType reports whether t is context.Context.
func isContextType(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "context" && n.Obj().Name() == "Context"
}

// contextArg refuses the context e handed to a call where it is not one that
// is only handed on.
func (t *fn) contextArg(e ast.Expr) {
	if !t.plainContext(e) && (t.ctx == nil || t.usedVar(e) != t.ctx) {
		t.reject(e.Pos(), "a context handed to a call is read only as the context the function is given, context.Background() or context.TODO()")
	}
}

// plainContext reports whether e is context.Background() or context.TODO().
func (t *fn) plainContext(e ast.Expr) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	f, ok := t.p.info.Uses[sel.Sel].(*types.Func)
	return ok && f.Pkg() != nil && f.Pkg().Path() == "context" && (f.Name() == "Background" || f.Name() == "TODO")
}

// TakesModel reports whether a parameter of f is an interface that has a
// model: f is then what it does only with the model's functions.
func (f *Func) TakesModel() bool {
	return slices.ContainsFunc(f.Params, func(p Param) bool { return p.Type.Kind == InterfaceKind })
}
