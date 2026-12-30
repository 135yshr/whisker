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
	t := typeOf(it.p, lit)
	if t == nil {
		return
	}
	st, ok := deref(t).Underlying().(*types.Struct)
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
	to, from := tv.Type, typeOf(it.p, call.Args[0])
	if from == nil || types.Identical(to, from) {
		return
	}
	st, ok := deref(to).Underlying().(*types.Struct)
	if !ok {
		return
	}
	for v := range st.Fields() {
		if w.takes(v) {
			w.put(it, call.Pos(), v, v.Type())
		}
	}
}
