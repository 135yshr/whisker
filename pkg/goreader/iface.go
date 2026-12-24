package goreader

import (
	"go/ast"
	"go/token"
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

// ifaceRef is e when it names a parameter, or a field of a struct, that is a
// modeled interface.
func (t *fn) ifaceRef(e ast.Expr) (Expr, bool) {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		v, ok := t.p.info.Uses[e].(*types.Var)
		if !ok {
			return nil, false
		}
		ty, ok := t.ifaces[v]
		if !ok {
			return nil, false
		}
		return &Var{Name: t.name(v), T: ty, At: t.pos(e.Pos())}, true
	case *ast.SelectorExpr:
		sel, ok := t.p.info.Selections[e]
		if !ok || sel.Kind() != types.FieldVal {
			return nil, false
		}
		if _, ok := t.r.modeledType(sel.Type()); !ok {
			return nil, false
		}
		return t.field(e, sel), true
	}
	return nil, false
}

// onlyCalled is why an interface that has a model is not read as a value.
const onlyCalled = "an interface that has a model is only called, compared with nil, put in a field of a struct, or handed to a function that takes it"

// takes counts a parameter, or the receiver, that is or holds a modeled
// interface: a function with two is refused, since one state is followed.
func (t *fn) takes(pos token.Pos, ty Type) {
	if !HoldsModel(ty) {
		return
	}
	if t.held {
		t.reject(pos, "a function that takes two interfaces that have a model is not read, one that a struct holds counted: whether they are one store is not known")
	}
	t.held = true
}

// ifaceCall reads the call e of the method m of the modeled interface recv.
func (t *fn) ifaceCall(e *ast.CallExpr, recv Expr, m *types.Func) *IfaceCall {
	t.f.CallsModel = true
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

// TakesModel reports whether a parameter or a result of f is an interface that
// has a model, or a struct that holds one: f is then what it does only with the
// model's functions, and what it gives is no value that is written out.
func (f *Func) TakesModel() bool {
	holds := func(p Param) bool { return HoldsModel(p.Type) }
	return slices.ContainsFunc(f.Params, holds) || slices.ContainsFunc(f.Results, holds)
}
