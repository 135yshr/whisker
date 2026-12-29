package goreader

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"math/big"
	"slices"
)

// A local variable of a function type that is only ever set to functions
// named there, of the module or of the standard library where they are read,
// and only called, is read as the number of the function it holds, and a call
// of it as a choice among the calls of them all. It is never nil: each
// declaration of it gives it a function.
//
// The call is the whole value of an assignment, of a var declaration or of a
// return, or the element of xs = append(xs, f(a)), so that the choice is made
// where nothing else is evaluated around it.

// funcVar is such a variable, and the functions it is set to.
type funcVar struct {
	funcs []*types.Func
}

const funcVarIs = "a local variable of a function type is read only where it is only ever set to a function named there, and only called, as the whole value of an assignment, a var declaration or a return, or as xs = append(xs, f(a))"

// namedFunc is the function e names, if it names one.
func (t *fn) namedFunc(e ast.Expr) *types.Func {
	var obj types.Object
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		obj = t.p.info.Uses[x]
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			if _, isPkg := t.p.info.Uses[id].(*types.PkgName); isPkg {
				obj = t.p.info.Uses[x.Sel]
			}
		}
	}
	f, _ := obj.(*types.Func)
	return f
}

// findFuncVars finds the variables that are read so, and refuses one that is
// set to a named function and is used otherwise.
func (t *fn) findFuncVars(decl *ast.FuncDecl) {
	info := t.p.info
	variable := func(e ast.Expr) *types.Var {
		id, ok := e.(*ast.Ident)
		if !ok {
			return nil
		}
		v, _ := info.ObjectOf(id).(*types.Var)
		return v
	}
	var found []*types.Var
	note := func(v *types.Var, value ast.Expr) {
		if v == nil || !t.local(v) || t.namedFunc(value) == nil || slices.Contains(found, v) {
			return
		}
		if _, ok := v.Type().Underlying().(*types.Signature); ok {
			found = append(found, v)
		}
	}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i, l := range n.Lhs {
					note(variable(l), n.Rhs[i])
				}
			}
		case *ast.ValueSpec:
			if len(n.Names) == len(n.Values) {
				for i, id := range n.Names {
					note(variable(id), n.Values[i])
				}
			}
		}
		return true
	})
	if len(found) == 0 {
		return
	}
	// A parameter or a result holds what the caller gives it, or nil.
	sig := info.Defs[decl.Name].(*types.Func).Signature()
	outside := slices.Concat(slices.Collect(sig.Params().Variables()), slices.Collect(sig.Results().Variables()))
	if r := sig.Recv(); r != nil {
		outside = append(outside, r)
	}
	t.funcVars = map[*types.Var]*funcVar{}
	for _, v := range found {
		if slices.Contains(outside, v) {
			t.reject(v.Pos(), "%s is a parameter or a result: %s", v.Name(), funcVarIs)
		}
		t.funcVars[v] = &funcVar{}
	}
	var stack []ast.Node
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		v, _ := info.ObjectOf(id).(*types.Var)
		fv := t.funcVars[v]
		if fv == nil {
			return true
		}
		given := func(value ast.Expr) {
			f := t.namedFunc(value)
			if f == nil {
				t.reject(value.Pos(), "%s is given what is not a function named there: %s", v.Name(), funcVarIs)
			}
			t.choosable(value, f)
			if !slices.Contains(fv.funcs, f) {
				fv.funcs = append(fv.funcs, f)
			}
		}
		up := around(stack)
		if len(up) > 0 {
			switch s := up[0].(type) {
			case *ast.ValueSpec:
				if slices.Contains(s.Names, id) {
					if len(s.Names) != 1 || len(s.Values) != 1 {
						t.reject(id.Pos(), "%s is declared with no function, or with other variables: %s", v.Name(), funcVarIs)
					}
					given(s.Values[0])
					return true
				}
			case *ast.AssignStmt:
				if slices.Contains(s.Lhs, ast.Expr(id)) {
					if len(s.Lhs) != 1 || len(s.Rhs) != 1 || s.Tok != token.ASSIGN && s.Tok != token.DEFINE {
						t.reject(id.Pos(), "%s is assigned with other variables: %s", v.Name(), funcVarIs)
					}
					given(s.Rhs[0])
					return true
				}
			case *ast.CallExpr:
				if ast.Unparen(s.Fun) == id && !s.Ellipsis.IsValid() {
					return true
				}
			}
		}
		t.reject(id.Pos(), "%s holds a function, and here it is used otherwise: %s", v.Name(), funcVarIs)
		return true
	})
	t.f.Hard = true
}

// choosable refuses the function f, named at e, that a variable may not hold.
func (t *fn) choosable(e ast.Expr, f *types.Func) {
	sig := f.Signature()
	path := ""
	if f.Pkg() != nil {
		path = f.Pkg().Path()
	}
	read := t.r.InModule(path) || IsStd(path, f.Name()) || path == "strconv" && slices.Contains(textFuncs[path], f.Name())
	switch {
	case !read:
		t.reject(e.Pos(), "a variable that holds %s.%s is not read: it may hold only a function of the module, or one of strings, unicode, unicode/utf8 or strconv that is read", f.Pkg().Name(), f.Name())
	case sig.Recv() != nil || sig.TypeParams().Len() > 0 || sig.Variadic():
		t.reject(e.Pos(), "a variable that holds a method, a generic function or a variadic one is not read")
	case sig.Params().Len() > 0 && isContextType(sig.Params().At(0).Type()):
		t.reject(e.Pos(), "a variable that holds a function that takes a context is not read")
	case sig.Results().Len() != 1:
		t.reject(e.Pos(), "a variable that holds a function that gives anything but one result is not read")
	}
}

// funcGiven reads id = f of a variable that holds a function.
func (t *fn) funcGiven(id *ast.Ident, value ast.Expr, at Pos) ([]Stmt, bool) {
	v, _ := t.p.info.ObjectOf(id).(*types.Var)
	fv := t.funcVars[v]
	if fv == nil || value == nil {
		return nil, false
	}
	name := t.assigned(id.Pos(), id.Name, v, t.name(v))
	which := &Lit{Int: big.NewInt(int64(slices.Index(fv.funcs, t.namedFunc(value)) + 1)), T: t.whichType(), At: at}
	return []Stmt{&Assign{Targets: []string{name}, Values: []Expr{which}, At: at}}, true
}

// funcCall is e where it calls a variable that holds a function.
func (t *fn) funcCall(e ast.Expr) (*ast.CallExpr, *types.Var) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return nil, nil
	}
	v := t.usedVar(call.Fun)
	if v == nil || t.funcVars[v] == nil {
		return nil, nil
	}
	return call, v
}

// chooseIn reads, before the statement whose whole value is e, the call of a
// variable that holds a function that e is, or that it appends: the call is
// then read where it stands as what the choice gave (see callExpr).
func (t *fn) chooseIn(e ast.Expr) []Stmt {
	if len(t.funcVars) == 0 {
		return nil
	}
	call, v := t.funcCall(e)
	if call == nil {
		a, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok || !t.isBuiltin(a, "append") || len(a.Args) != 2 || a.Ellipsis.IsValid() || t.usedVar(a.Args[0]) == nil {
			return nil
		}
		if call, v = t.funcCall(a.Args[1]); call == nil {
			return nil
		}
	}
	at := t.pos(call.Pos())
	which := &Var{Name: t.name(v), T: t.whichType(), At: at}
	t.temps++
	// choose is followed by #, which no Go name has.
	name := fmt.Sprintf("choose#%d", t.temps)
	var chain []Stmt
	var ty Type
	funcs := t.funcVars[v].funcs
	for i, f := range slices.Backward(funcs) {
		x := t.call(call, f, nil)
		if c, ok := x.(*Call); ok && c.Func.CallsModel {
			t.reject(call.Pos(), "a call of a variable that may hold %s, which calls an interface, is not read", c.Func.Qualified)
		}
		ty = x.Type()
		assign := []Stmt{&Assign{Targets: []string{name}, Values: []Expr{x}, At: at}}
		if chain == nil {
			chain = assign
			continue
		}
		cond := &Binary{Op: "==", X: which, Y: &Lit{Int: big.NewInt(int64(i + 1)), T: which.T, At: at}, T: boolType, At: at}
		chain = []Stmt{&If{Cond: cond, Then: assign, Else: chain, At: at}}
	}
	if t.chosen == nil {
		t.chosen = map[*ast.CallExpr]Expr{}
	}
	t.chosen[call] = &Var{Name: name, T: ty, At: at}
	return chain
}
