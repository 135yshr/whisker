package goeffect

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// prepare notes what each local variable of the item is given.
func (it *item) prepare() {
	it.given, it.unknown = map[*types.Var][]ast.Expr{}, map[*types.Var]bool{}
	it.judging, it.called, it.lent = map[*types.Var]bool{}, map[*ast.Ident]bool{}, map[ast.Expr]bool{}
	it.calls = map[*ast.Ident]*ast.CallExpr{}
	info := it.p.info
	local := func(e ast.Expr) *types.Var {
		id, ok := ast.Unparen(e).(*ast.Ident)
		if !ok {
			return nil
		}
		v, _ := info.ObjectOf(id).(*types.Var)
		if v == nil || isPackageVar(v) {
			return nil
		}
		return v
	}
	give := func(l, r ast.Expr) {
		if v := local(l); v != nil {
			it.given[v] = append(it.given[v], r)
		}
	}
	lose := func(e ast.Expr) {
		if v := local(e); v != nil {
			it.unknown[v] = true
		}
	}
	params := func(fl *ast.FieldList, given bool) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			for _, name := range f.Names {
				if given {
					lose(name)
				} else {
					give(name, nil)
				}
			}
		}
	}
	ast.Inspect(it.node, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			params(n.Recv, true)
			params(n.Type.Params, true)
			params(n.Type.Results, false)
		case *ast.FuncLit:
			params(n.Type.Params, true)
			params(n.Type.Results, false)
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				if len(n.Lhs) == len(n.Rhs) {
					give(l, n.Rhs[i])
				} else {
					lose(l)
				}
			}
		case *ast.ValueSpec:
			for i, name := range n.Names {
				switch len(n.Values) {
				case 0:
					give(name, nil)
				case len(n.Names):
					give(name, n.Values[i])
				default:
					lose(name)
				}
			}
		case *ast.RangeStmt:
			if n.Key != nil {
				lose(n.Key)
			}
			if n.Value != nil {
				lose(n.Value)
			}
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				lose(n.X)
			}
		case *ast.SelectorExpr:
			// A method with a pointer receiver may give a slice or a map it
			// is called on another value.
			if s := info.Selections[n]; s != nil && s.Kind() == types.MethodVal && takesPointer(s) && !isPointer(s.Recv()) {
				lose(n.X)
			}
		}
		return true
	})
}

// fresh reports whether what the reference e leads to was made by the item, so
// that nothing else knew of it before.
func (it *item) fresh(e ast.Expr) bool {
	info := it.p.info
	switch x := ast.Unparen(e).(type) {
	case nil:
		return true
	case *ast.Ident:
		if _, isNil := info.Uses[x].(*types.Nil); isNil {
			return true
		}
		v, _ := info.ObjectOf(x).(*types.Var)
		values, known := it.given[v]
		if v == nil || !known || it.unknown[v] {
			return false
		}
		if it.judging[v] {
			return true
		}
		it.judging[v] = true
		defer func() { it.judging[v] = false }()
		for _, r := range values {
			if r != nil && !it.fresh(r) {
				return false
			}
		}
		return true
	case *ast.CompositeLit:
		return true
	case *ast.UnaryExpr:
		if x.Op != token.AND {
			return false
		}
		if _, isLit := ast.Unparen(x.X).(*ast.CompositeLit); isLit {
			return true
		}
		return it.ownStorage(x.X)
	case *ast.SliceExpr:
		if _, isArray := typeOf(it.p, x.X).Underlying().(*types.Array); isArray {
			return it.ownStorage(x.X)
		}
		return it.fresh(x.X)
	case *ast.CallExpr:
		if info.Types[x.Fun].IsType() {
			if _, isBasic := typeOf(it.p, x.Args[0]).Underlying().(*types.Basic); isBasic {
				return true
			}
			return it.fresh(x.Args[0])
		}
		switch it.p.builtin(x) {
		case "make", "new":
			return true
		case "append":
			return it.fresh(x.Args[0])
		}
		return it.freshCall(x)
	}
	return false
}

// ownStorage reports whether e is a local variable or a part of one that is
// not reached through a reference.
func (it *item) ownStorage(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		v, _ := it.p.info.ObjectOf(x).(*types.Var)
		return v != nil && !isPackageVar(v)
	case *ast.SelectorExpr:
		s := it.p.info.Selections[x]
		return s != nil && s.Kind() == types.FieldVal && !s.Indirect() && it.ownStorage(x.X)
	case *ast.IndexExpr:
		_, isArray := typeOf(it.p, x.X).Underlying().(*types.Array)
		return isArray && it.ownStorage(x.X)
	}
	return false
}

// freshCall is fresh of a call of a function of the standard library.
func (it *item) freshCall(x *ast.CallExpr) bool {
	fun := ast.Unparen(x.Fun)
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	fn, ok := it.p.info.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Pkg() == nil {
		return false
	}
	if fn.Type().(*types.Signature).Recv() != nil {
		if !isBig(fn) || !slices.Contains(bigGives, fn.Name()) {
			return false
		}
		// It gives what it is called on.
		if !isPointer(typeOf(it.p, sel.X)) {
			return it.ownStorage(sel.X)
		}
		return it.fresh(sel.X)
	}
	path, name := fn.Pkg().Path(), fn.Name()
	switch path {
	case "strings":
		return true
	case "math/big":
		return name == "NewInt"
	case "slices", "maps", "bytes":
		switch name {
		case "Clone", "Collect", "Sorted", "SortedFunc", "SortedStableFunc", "Concat", "Repeat", "Join":
			return true
		case "Insert", "Delete", "DeleteFunc", "Compact", "CompactFunc", "Grow", "Clip", "Replace", "AppendSeq", "NewBuffer", "NewReader":
			return path != "maps" && it.fresh(x.Args[0])
		case "NewBufferString":
			return true
		}
	case "strconv", "unicode/utf8", "unicode/utf16", "fmt":
		if strings.HasPrefix(name, "Append") {
			return it.fresh(x.Args[0])
		}
		return path == "unicode/utf16"
	}
	return false
}
