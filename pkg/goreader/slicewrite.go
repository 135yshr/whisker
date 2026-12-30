package goreader

import (
	"go/ast"
	"go/token"
	"go/types"
)

// writtenMap says what a map that is written to may be.
const writtenMap = "a map that is written to (m[k] = v) or deleted from is read only when it is made in the function, from a map literal, with make or as nil, and shares itself with nothing: it may only be indexed, given to len, compared with nil, given to a call whose result holds no slice or map, deleted from, assigned a map literal, make or nil, or returned"

// writtenSlice says what a slice that is written to may be.
const writtenSlice = "a slice that is written to (xs[i] = v) or appended to is read only when it is made in the function, from a slice literal, as nil, with make or as []rune(s), or is a parameter that is only appended to, and shares its elements with nothing: it may only be indexed, given to len, given to json.Marshal or a call whose result holds no slice, ranged over by a loop that does not write it, appended to as xs = append(xs, ...), cut as xs = xs[i:], assigned a slice literal, nil, make or []rune(s), or returned"

// checkWrites finds the slices the function writes to or appends to, and
// refuses a use of one that would share its elements with another value.
//
// The model of a slice is the list of its elements, a value: a write makes a
// new list, which only the slice written to holds. In Go, two slices may share
// an array, and a write through one is seen through the other; append writes
// past the end of a slice when the array has room, where another slice of the
// same array may see it. So a slice written to is one the function made itself,
// from a literal or nil, and that nothing else holds: it is never copied to
// another variable, a field, an element, or an argument of a call that could
// hand it back, and append is only xs = append(xs, ...), whose old value no
// one else holds either. It may be cut as xs = xs[i:], whose old value is gone
// too; not as xs = xs[:j], which may reach past its length into the room append
// left.
//
// A slice from outside, a parameter, may be appended to in the same way, but no
// element of it written, which its caller would see. What append writes past
// its end is seen by no one: Whisker hands Go a slice that shares its array
// with nothing past its end, and Go is read calling the function only with a
// slice that shares nothing (see Param.Appended and ownSlice).
func (t *fn) checkWrites(decl *ast.FuncDecl) {
	params := map[*types.Var]bool{}
	results := map[*types.Var]bool{}
	for _, fl := range []*ast.FieldList{decl.Recv, decl.Type.Params, decl.Type.Results} {
		if fl == nil {
			continue
		}
		for _, f := range fl.List {
			for _, n := range f.Names {
				if v, ok := t.p.info.Defs[n].(*types.Var); ok {
					params[v] = true
					results[v] = fl == decl.Type.Results
				}
			}
		}
	}
	// writes are where each slice is written to or appended to; appends are
	// the calls of append that are xs = append(xs, ...), and cuts the slices
	// that are xs = xs[i:].
	writes := map[*types.Var][]ast.Node{}
	appends := map[ast.Expr]bool{}
	cuts := map[ast.Expr]bool{}
	written := func(v *types.Var, at ast.Node) {
		if params[v] {
			t.reject(at.Pos(), "%s is a parameter or a result, so it is only read: %s", v.Name(), whyWritten(v.Type()))
		}
		writes[v] = append(writes[v], at)
	}
	// A slice made with a capacity counts as written to, whether or not it
	// is: it has room past its length, which a slice of it (xs[:j]) or an
	// append through another name would reach.
	withRoom := func(to ast.Expr, from ast.Expr, at ast.Node) {
		call, ok := ast.Unparen(from).(*ast.CallExpr)
		if !ok || !t.isBuiltin(call, "make") || len(call.Args) != 3 {
			return
		}
		id, ok := ast.Unparen(to).(*ast.Ident)
		if !ok {
			return
		}
		if v, ok := t.p.info.ObjectOf(id).(*types.Var); ok && !params[v] && t.local(v) && !t.bufMakes[v] {
			writes[v] = append(writes[v], at)
		}
	}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ValueSpec:
			if len(n.Names) == len(n.Values) {
				for i, id := range n.Names {
					withRoom(id, n.Values[i], n)
				}
			}
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i, l := range n.Lhs {
					withRoom(l, n.Rhs[i], n)
				}
			}
			for _, l := range n.Lhs {
				if ix, ok := ast.Unparen(l).(*ast.IndexExpr); ok && !t.isArray(ix.X) {
					written(t.elementOf(ix), n)
				}
			}
			for i, r := range n.Rhs {
				if cut, ok := ast.Unparen(r).(*ast.SliceExpr); ok && len(n.Lhs) == len(n.Rhs) && n.Tok == token.ASSIGN && cut.High == nil {
					if v := t.usedVar(cut.X); v != nil && v == t.usedVar(n.Lhs[i]) {
						cuts[cut] = true
					}
				}
				call, ok := ast.Unparen(r).(*ast.CallExpr)
				if !ok || !t.isBuiltin(call, "append") {
					continue
				}
				var v *types.Var
				if len(n.Lhs) == len(n.Rhs) && n.Tok == token.ASSIGN && len(call.Args) > 1 && !call.Ellipsis.IsValid() {
					if v = t.usedVar(n.Lhs[i]); v != t.usedVar(call.Args[0]) {
						v = nil
					}
				}
				if v == nil {
					t.reject(call.Pos(), "append is read only as xs = append(xs, a, ...), its result assigned to the slice it appends to: %s", writtenSlice)
				}
				appends[call] = true
				if results[v] || !params[v] {
					written(v, n)
					continue
				}
				writes[v] = append(writes[v], n)
				t.appended(v)
			}
		case *ast.IncDecStmt:
			if ix, ok := ast.Unparen(n.X).(*ast.IndexExpr); ok && !t.isArray(ix.X) {
				written(t.elementOf(ix), n)
			}
		case *ast.ExprStmt:
			if call, ok := ast.Unparen(n.X).(*ast.CallExpr); ok && t.isBuiltin(call, "delete") {
				v := t.usedVar(call.Args[0])
				if v == nil || !t.local(v) {
					t.reject(call.Pos(), "delete is read only of a map variable of the function: %s", writtenMap)
				}
				written(v, n)
			}
		case *ast.CallExpr:
			if t.isBuiltin(n, "clear") {
				t.reject(n.Pos(), "clear is not read")
			}
			if t.isBuiltin(n, "append") && !appends[n] {
				t.reject(n.Pos(), "append is read only as xs = append(xs, a, ...), its result assigned to the slice it appends to: %s", writtenSlice)
			}
		}
		return true
	})
	if len(writes) == 0 {
		return
	}
	fresh := func(e ast.Expr) bool {
		e = ast.Unparen(e)
		return appends[e] || cuts[e] || t.fresh(e)
	}
	// Every use of a slice written to is one of the forms that share nothing.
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
		v, _ := t.p.info.Uses[id].(*types.Var)
		if v == nil {
			v, _ = t.p.info.Defs[id].(*types.Var)
		}
		if v == nil || writes[v] == nil {
			return true
		}
		parent := stack[len(stack)-2]
		switch p := parent.(type) {
		case *ast.CallExpr:
			// Not an element of the append, which the slice would then hold.
			if appends[p] && p.Args[0] == id {
				return true
			}
		case *ast.SliceExpr:
			if cuts[p] {
				return true
			}
		}
		if !t.unshared(id, parent, writes[v], fresh) {
			if _, isMap := v.Type().Underlying().(*types.Map); isMap {
				t.reject(id.Pos(), "%s is written to, and here it could be shared: %s", id.Name, writtenMap)
			}
			t.reject(id.Pos(), "%s is written to, and here it could share its elements: %s", id.Name, writtenSlice)
		}
		return true
	})
	t.own = make(map[*types.Var]bool, len(writes))
	for v := range writes {
		t.own[v] = true
	}
}

// appended notes that the function appends to its parameter v.
func (t *fn) appended(v *types.Var) {
	sig := t.p.info.Defs[t.decl.Name].(*types.Func).Signature()
	i := 0
	if sig.Recv() != nil {
		i++
	}
	for p := range sig.Params().Variables() {
		if p == t.ctx {
			continue
		}
		if p == v {
			t.f.Params[i].Appended = true
		}
		i++
	}
}

// ownSlice reports whether the argument at i of args is a slice that shares its
// elements with nothing: one made there, or a variable that is written to,
// every use of which checkWrites has seen shares nothing, and that is not
// handed over twice.
func (t *fn) ownSlice(args []ast.Expr, i int) bool {
	if t.fresh(args[i]) {
		return true
	}
	v := t.usedVar(args[i])
	if !t.own[v] {
		return false
	}
	for j, a := range args {
		if j != i && t.usedVar(a) == v {
			return false
		}
	}
	return true
}

// unshared reports whether the use id of a slice written to at writes, in
// parent, shares none of its elements. fresh reports whether what is assigned
// to it shares its elements with nothing.
func (t *fn) unshared(id *ast.Ident, parent ast.Node, writes []ast.Node, fresh func(ast.Expr) bool) bool {
	switch p := parent.(type) {
	case *ast.IndexExpr:
		return p.X == id
	case *ast.CallExpr:
		if t.isBuiltin(p, "len") {
			return true
		}
		if t.isBuiltin(p, "delete") {
			return p.Args[0] == id
		}
		// A call that is not a conversion, whose result holds no slice,
		// cannot hand the slice back: a parameter is only read.
		// string(rs) copies the runes out.
		if tv, ok := t.p.info.Types[ast.Unparen(p.Fun)]; ok && tv.IsType() {
			b, ok := tv.Type.Underlying().(*types.Basic)
			return ok && b.Info()&types.IsString != 0
		}
		if t.isMarshal(p) {
			// The bytes it gives are made there.
			return true
		}
		tv, ok := t.p.info.Types[p]
		if !ok || p.Fun == id || t.mayKeep(p) {
			return false
		}
		return !goHoldsSlice(tv.Type, map[types.Type]bool{})
	case *ast.ReturnStmt:
		return true
	case *ast.BinaryExpr:
		// m == nil of a map.
		return (p.Op == token.EQL || p.Op == token.NEQ) && (isNil(t.p.info, p.X) || isNil(t.p.info, p.Y))
	case *ast.AssignStmt:
		for i, l := range p.Lhs {
			if l == id {
				return len(p.Lhs) == len(p.Rhs) && fresh(p.Rhs[i])
			}
		}
		return false
	case *ast.ValueSpec:
		if len(p.Values) == 0 {
			return true
		}
		for i, n := range p.Names {
			if n == id {
				return len(p.Names) == len(p.Values) && fresh(p.Values[i])
			}
		}
		return false
	case *ast.RangeStmt:
		// range holds the slice it started with, and reads each element as
		// it reaches it: a write in the body would be seen.
		if p.X != id {
			return false
		}
		for _, w := range writes {
			if p.Body.Pos() <= w.Pos() && w.Pos() < p.Body.End() {
				return false
			}
		}
		return true
	}
	return false
}

// mayKeep reports whether call could keep a slice or a map it is given in
// what a parameter written through points at.
func (t *fn) mayKeep(call *ast.CallExpr) bool {
	fo, _ := staticCallee(t.p.info, call)
	if fo == nil {
		return false
	}
	w := t.r.written(fo)
	if w == nil {
		return false
	}
	sig := fo.Type().(*types.Signature)
	var params []*types.Var
	if r := sig.Recv(); r != nil {
		params = append(params, r)
	}
	for v := range sig.Params().Variables() {
		params = append(params, v)
	}
	for i, v := range params {
		if i >= len(w) || !w[i] {
			continue
		}
		p, ok := v.Type().Underlying().(*types.Pointer)
		if _, isBuffer := bufferTypeOf(v.Type()); !ok || !isBuffer && goHoldsSlice(p.Elem(), map[types.Type]bool{}) {
			return true
		}
	}
	return false
}

// isMarshal reports whether call calls json.Marshal or json.MarshalIndent.
func (t *fn) isMarshal(call *ast.CallExpr) bool {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	f, ok := t.p.info.Uses[sel.Sel].(*types.Func)
	return ok && f.Pkg() != nil && f.Pkg().Path() == "encoding/json" && f.Signature().Recv() == nil &&
		(f.Name() == "Marshal" || f.Name() == "MarshalIndent")
}

// goHoldsSlice reports whether a value of ty may hold a slice.
func goHoldsSlice(ty types.Type, seen map[types.Type]bool) bool {
	if ty == nil {
		return true
	}
	if seen[ty] {
		return false
	}
	seen[ty] = true
	switch u := ty.Underlying().(type) {
	case *types.Basic:
		return false
	case *types.Struct:
		for f := range u.Fields() {
			if goHoldsSlice(f.Type(), seen) {
				return true
			}
		}
		return false
	case *types.Pointer:
		return goHoldsSlice(u.Elem(), seen)
	case *types.Array:
		return goHoldsSlice(u.Elem(), seen)
	case *types.Tuple:
		for v := range u.Variables() {
			if goHoldsSlice(v.Type(), seen) {
				return true
			}
		}
		return false
	case *types.Interface:
		// error, which holds no value a function reads.
		return !types.Identical(ty, types.Universe.Lookup("error").Type())
	}
	return true
}

// fresh reports whether e is a slice that shares its elements with nothing:
// a slice literal, nil, make([]T, n) or []rune(s) of a string.
func (t *fn) fresh(e ast.Expr) bool {
	switch e := ast.Unparen(e).(type) {
	case *ast.CompositeLit:
		return true
	case *ast.CallExpr:
		if tv, ok := t.p.info.Types[ast.Unparen(e.Fun)]; ok && tv.IsType() && len(e.Args) == 1 {
			// []rune(s) of a string s is runes of their own.
			b, ok := t.p.info.TypeOf(e.Args[0]).Underlying().(*types.Basic)
			return ok && b.Info()&types.IsString != 0
		}
		return t.isBuiltin(e, "make")
	}
	return isNil(t.p.info, e)
}

// elementOf is the slice or map variable an element of which ix writes.
func (t *fn) elementOf(ix *ast.IndexExpr) *types.Var {
	if !t.isSlice(ix.X) && !t.isMap(ix.X) {
		t.reject(ix.Pos(), "an assignment to an element of anything but a slice or a map is not read")
	}
	v := t.usedVar(ix.X)
	if v == nil || !t.local(v) {
		t.reject(ix.Pos(), "an assignment to an element of anything but a slice or a map variable of the function is not read")
	}
	return v
}

// whyWritten is what a slice or a map of the type ty that is written to may
// be.
func whyWritten(ty types.Type) string {
	if _, ok := ty.Underlying().(*types.Map); ok {
		return writtenMap
	}
	return writtenSlice
}

// usedVar is the variable e names, if it is an identifier that names one.
func (t *fn) usedVar(e ast.Expr) *types.Var {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return nil
	}
	v, _ := t.p.info.Uses[id].(*types.Var)
	return v
}

// isBuiltin reports whether call calls the builtin name.
func (t *fn) isBuiltin(call *ast.CallExpr, name string) bool {
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	b, ok := t.p.info.Uses[id].(*types.Builtin)
	return ok && b.Name() == name
}
