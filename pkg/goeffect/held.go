package goeffect

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
)

// A value put in an interface field of a struct of the standard library is
// called by the standard library, whose source is not read: by the Error of a
// url.Error, the Read of an io.LimitedReader, or what fmt writes of either. It
// is handed over where it is put, as a value given to a function of the
// standard library is.

// takes reports whether the field v is one the standard library declares, in
// which it may call what is put.
func (w *walk) takes(v *types.Var) bool {
	return v.IsField() && v.Exported() && v.Pkg() != nil && w.isStd(v.Pkg()) && holds(v.Type(), types.IsInterface)
}

// put notes that a value of type t is put in the field v, at pos.
func (w *walk) put(it *item, pos token.Pos, v *types.Var, t types.Type) {
	if t == nil {
		return
	}
	if b, ok := t.(*types.Basic); ok && b.Kind() == types.UntypedNil {
		return
	}
	w.handed(it.p.at(pos), fmt.Sprintf("%s.%s", v.Pkg().Name(), v.Name()), t, nil)
}

// stdField is the field of the standard library that e is, or is part of, and
// nil when it is none.
func (w *walk) stdField(it *item, e ast.Expr) *types.Var {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.SelectorExpr:
			if s := it.p.info.Selections[x]; s != nil && s.Kind() == types.FieldVal {
				if v, ok := s.Obj().(*types.Var); ok && w.takes(v) {
					return v
				}
			}
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		default:
			return nil
		}
	}
}

// literalHands hands over what a composite literal puts in the fields of a
// struct of the standard library.
func (w *walk) literalHands(it *item, lit *ast.CompositeLit) {
	st, ok := deref(typeOf(it.p, lit)).Underlying().(*types.Struct)
	if !ok {
		return
	}
	for i, elt := range lit.Elts {
		var v *types.Var
		if kv, keyed := elt.(*ast.KeyValueExpr); keyed {
			key, isName := kv.Key.(*ast.Ident)
			if !isName {
				continue
			}
			v, _ = it.p.info.Uses[key].(*types.Var)
			elt = kv.Value
		} else if i < st.NumFields() {
			v = st.Field(i)
		}
		if v != nil && w.takes(v) {
			w.put(it, elt.Pos(), v, typeOf(it.p, elt))
		}
	}
}

// assignHands hands over what an assignment puts in a field of a struct of the
// standard library.
func (w *walk) assignHands(it *item, n *ast.AssignStmt) {
	if n.Tok != token.DEFINE || len(n.Lhs) > 1 { // x, l := may give l, which was there
		w.givesEach(it, func(i int) types.Type {
			if i >= len(n.Lhs) {
				return nil
			}
			return it.p.info.TypeOf(n.Lhs[i])
		}, n.Rhs)
	}
	for i, lhs := range n.Lhs {
		v := w.stdField(it, lhs)
		if v == nil {
			continue
		}
		var t types.Type
		if len(n.Rhs) == len(n.Lhs) {
			t = typeOf(it.p, n.Rhs[i])
		} else if tuple, ok := typeOf(it.p, n.Rhs[0]).(*types.Tuple); ok && i < tuple.Len() {
			t = tuple.At(i).Type()
		}
		w.put(it, lhs.Pos(), v, t)
	}
}

// rangeHands hands over what a range puts in a field of a struct of the
// standard library.
func (w *walk) rangeHands(it *item, n *ast.RangeStmt) {
	for _, lhs := range []ast.Expr{n.Key, n.Value} {
		if lhs == nil {
			continue
		}
		if v := w.stdField(it, lhs); v != nil {
			w.put(it, lhs.Pos(), v, v.Type())
		}
	}
	w.rangeValues(it, n)
}

// rangeValues is gives of the keys and the values of a range.
func (w *walk) rangeValues(it *item, n *ast.RangeStmt) {
	key, value := rangeGives(typeOf(it.p, n.X))
	if n.Key != nil {
		w.gives(it.p, n.Key.Pos(), it.p.info.TypeOf(n.Key), key)
	}
	if n.Value != nil {
		w.gives(it.p, n.Value.Pos(), it.p.info.TypeOf(n.Value), value)
	}
}

// rangeGives are the types a range over a value of type t gives, nil where it
// gives none.
func rangeGives(t types.Type) (key, value types.Type) {
	switch u := t.Underlying().(type) {
	case *types.Slice:
		return nil, u.Elem()
	case *types.Array:
		return nil, u.Elem()
	case *types.Pointer:
		return rangeGives(u.Elem())
	case *types.Map:
		return u.Key(), u.Elem()
	case *types.Signature:
		if yield, ok := u.Params().At(0).Type().Underlying().(*types.Signature); ok {
			if yield.Params().Len() > 0 {
				key = yield.Params().At(0).Type()
			}
			if yield.Params().Len() > 1 {
				value = yield.Params().At(1).Type()
			}
		}
	}
	return key, value
}

// addressHands hands over what may be put in a field of a struct of the
// standard library through its address.
func (w *walk) addressHands(it *item, n *ast.UnaryExpr) {
	if x, ok := ast.Unparen(n.X).(*ast.SelectorExpr); ok {
		if v := w.stdField(it, x); v != nil {
			w.put(it, n.Pos(), v, v.Type())
		}
	}
}

// converts hands over what a conversion makes fields of a struct of the
// standard library of: a struct of a module with the same fields.
func (w *walk) converts(it *item, call *ast.CallExpr) {
	tv, ok := it.p.info.Types[call.Fun]
	if !ok || !tv.IsType() || len(call.Args) != 1 {
		return
	}
	w.gives(it.p, call.Pos(), tv.Type, typeOf(it.p, call.Args[0]))
}

// gives hands over what a value of type from, given to what is of type to, makes
// fields of a struct of the standard library of. A struct type with no name goes
// where one of the standard library with the same fields is asked for with no
// conversion written, in each place that a value is given to something.
func (w *walk) gives(p *pkg, pos token.Pos, to, from types.Type) {
	if w.given != nil {
		w.given(p, pos, to, from)
		return
	}
	if to == nil || from == nil || types.Identical(to, from) || len(structsOf(from)) == 0 {
		return
	}
	for _, st := range structsOf(to) {
		for v := range st.Fields() {
			if w.takes(v) {
				w.handed(p.at(pos), fmt.Sprintf("%s.%s", v.Pkg().Name(), v.Name()), v.Type(), nil)
			}
		}
	}
}

// structsOf is the struct that t is, or a pointer to, or those that a type
// parameter may stand for.
func structsOf(t types.Type) []*types.Struct {
	if tp, ok := types.Unalias(t).(*types.TypeParam); ok {
		iface, isIface := tp.Constraint().Underlying().(*types.Interface)
		if !isIface {
			return nil
		}
		var out []*types.Struct
		for e := range iface.EmbeddedTypes() {
			if u, isUnion := types.Unalias(e).(*types.Union); isUnion {
				for term := range u.Terms() {
					out = append(out, structsOf(term.Type())...)
				}
			} else if !types.IsInterface(e) {
				out = append(out, structsOf(e)...)
			}
		}
		return out
	}
	if st, ok := deref(t).Underlying().(*types.Struct); ok {
		return []*types.Struct{st}
	}
	return nil
}

// givesAll is gives of each of values to something of type to, or, where a call
// gives them, of each of its results.
func (w *walk) givesAll(it *item, to types.Type, values []ast.Expr) {
	for _, e := range values {
		for _, from := range typesOf(it.p, e) {
			w.gives(it.p, e.Pos(), to, from)
		}
	}
}

// givesEach is gives of values, one for each of the variables to, or of the
// results of the one call values is.
func (w *walk) givesEach(it *item, to func(i int) types.Type, values []ast.Expr) {
	i := 0
	for _, e := range values {
		for _, from := range typesOf(it.p, e) {
			w.gives(it.p, e.Pos(), to(i), from)
			i++
		}
	}
}

// typesOf are the types of the values e gives: more than one for a call.
func typesOf(p *pkg, e ast.Expr) []types.Type {
	t := typeOf(p, e)
	all, ok := t.(*types.Tuple)
	if !ok {
		return []types.Type{t}
	}
	out := make([]types.Type, 0, all.Len())
	for v := range all.Variables() {
		out = append(out, v.Type())
	}
	return out
}

// valueGives is gives of the values of package variables declared with a type,
// which are looked at one by one, without the declaration.
func (w *walk) valueGives(p *pkg, vs *ast.ValueSpec) {
	if vs.Type != nil {
		w.givesAll(&item{p: p}, typeOf(p, vs.Type), vs.Values)
	}
}

// callGives is gives of the arguments of a call, those of a builtin included:
// append puts them in a slice.
func (w *walk) callGives(it *item, call *ast.CallExpr) {
	tv := it.p.info.Types[call.Fun]
	sig, ok := typeOf(it.p, call.Fun).Underlying().(*types.Signature)
	if !ok || tv.IsType() {
		return
	}
	params := sig.Params()
	w.givesEach(it, func(i int) types.Type {
		last := params.Len() - 1
		if !sig.Variadic() || i < last {
			if i > last {
				return nil
			}
			return params.At(i).Type()
		}
		if s, isSlice := params.At(last).Type().Underlying().(*types.Slice); isSlice && !call.Ellipsis.IsValid() {
			return s.Elem()
		}
		return params.At(last).Type()
	}, call.Args)
}

// returnHands is gives of what a function returns, to its results.
func (w *walk) returnHands(it *item, n *ast.ReturnStmt, parents []ast.Node) {
	var sig *types.Signature
	for i := len(parents) - 1; i >= 0 && sig == nil; i-- {
		switch f := parents[i].(type) {
		case *ast.FuncLit:
			sig, _ = typeOf(it.p, f).Underlying().(*types.Signature)
		case *ast.FuncDecl:
			if fn, ok := it.p.info.Defs[f.Name].(*types.Func); ok {
				sig = fn.Signature()
			}
		}
	}
	if sig == nil {
		return
	}
	w.givesEach(it, func(i int) types.Type {
		if i >= sig.Results().Len() {
			return nil
		}
		return sig.Results().At(i).Type()
	}, n.Results)
}

// literalGives is gives of the elements of a composite literal, to its fields,
// or to the elements and the keys of its type.
func (w *walk) literalGives(it *item, lit *ast.CompositeLit) {
	var key, elem types.Type
	var st *types.Struct
	switch u := deref(typeOf(it.p, lit)).Underlying().(type) {
	case *types.Struct:
		st = u
	case *types.Slice:
		elem = u.Elem()
	case *types.Array:
		elem = u.Elem()
	case *types.Map:
		key, elem = u.Key(), u.Elem()
	}
	for i, elt := range lit.Elts {
		to := elem
		if kv, keyed := elt.(*ast.KeyValueExpr); keyed {
			if id, isName := kv.Key.(*ast.Ident); isName && st != nil {
				if v, isVar := it.p.info.Uses[id].(*types.Var); isVar {
					to = v.Type()
				}
			}
			if key != nil {
				w.gives(it.p, kv.Pos(), key, typeOf(it.p, kv.Key))
			}
			elt = kv.Value
		} else if st != nil && i < st.NumFields() {
			to = st.Field(i).Type()
		}
		w.gives(it.p, elt.Pos(), to, typeOf(it.p, elt))
	}
}
