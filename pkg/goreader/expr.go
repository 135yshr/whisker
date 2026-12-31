package goreader

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math/big"
	"slices"
	"strings"
)

var binaryOps = map[token.Token]string{
	token.ADD: "+", token.SUB: "-", token.MUL: "*", token.QUO: "/", token.REM: "%",
	token.AND: "&", token.OR: "|", token.XOR: "^", token.AND_NOT: "&^",
	token.SHL: "<<", token.SHR: ">>",
	token.EQL: "==", token.NEQ: "!=", token.LSS: "<", token.LEQ: "<=", token.GTR: ">", token.GEQ: ">=",
	token.LAND: "&&", token.LOR: "||",
}

// expr reads an expression. What go/types folded to a constant is its value.
func (t *fn) expr(e ast.Expr) Expr {
	e = ast.Unparen(e)
	// A rune literal is a constant, of the type go/types gives it: rune where
	// it stands alone, an int in n == 'a'.
	if tv, ok := t.p.info.Types[e]; ok && tv.Value != nil {
		return t.lit(e, tv)
	}
	switch e := e.(type) {
	case *ast.Ident:
		return t.ident(e)
	case *ast.UnaryExpr:
		switch e.Op {
		case token.SUB, token.XOR, token.NOT:
			x := t.expr(e.X)
			return &Unary{Op: e.Op.String(), X: x, T: t.typeOf(e), At: t.pos(e.OpPos)}
		case token.AND:
			if lit, ok := ast.Unparen(e.X).(*ast.CompositeLit); ok {
				ty := t.typeOf(e)
				return &Ref{X: t.composite(lit, *ty.Elem), T: ty, At: t.pos(e.OpPos)}
			}
			t.reject(e.Pos(), "taking the address of anything but a struct written out is not read: the pointer would share the variable")
		case token.ARROW:
			t.reject(e.Pos(), "channels are not read")
		}
		t.reject(e.Pos(), "the operator %s is not read", e.Op)
	case *ast.BinaryExpr:
		op, ok := binaryOps[e.Op]
		if !ok {
			t.reject(e.OpPos, "the operator %s is not read", e.Op)
		}
		return t.binary(e, op)
	case *ast.CallExpr:
		return t.callExpr(e)
	case *ast.FuncLit:
		t.reject(e.Pos(), "a function value (a closure) is not read")
	case *ast.CompositeLit:
		return t.composite(e, t.typeOf(e))
	case *ast.IndexExpr:
		return t.index(e)
	case *ast.IndexListExpr:
		t.reject(e.Pos(), "indexing is not read")
	case *ast.SliceExpr:
		return t.slice(e)
	case *ast.StarExpr:
		if t.isRoot(e.X) {
			return t.expr(e.X)
		}
		return &Deref{X: t.expr(e.X), T: t.typeOf(e), At: t.pos(e.Pos())}
	case *ast.TypeAssertExpr:
		t.reject(e.Pos(), "a type assertion is not read")
	case *ast.SelectorExpr:
		return t.selector(e)
	case *ast.BasicLit:
		// A literal that is not a constant is a string or a float, which its
		// type says.
		t.typeOf(e)
	}
	t.reject(e.Pos(), "this expression is not read")
	return nil
}

// operand reads the right operand of op. A shift count that is an untyped
// constant is a uint, as Go converts it: go/types leaves it untyped, and as an
// int a count such as 1 << 63 would not fit.
func (t *fn) operand(op token.Token, e ast.Expr) Expr {
	switch op {
	case token.SHL, token.SHR, token.SHL_ASSIGN, token.SHR_ASSIGN:
		e = ast.Unparen(e)
		if tv, ok := t.p.info.Types[e]; ok && tv.Value != nil {
			if b, isBasic := tv.Type.(*types.Basic); isBasic && b.Info()&types.IsUntyped != 0 {
				return t.lit(e, types.TypeAndValue{Type: types.Typ[types.Uint], Value: tv.Value})
			}
		}
	}
	return t.expr(e)
}

// lit reads a constant, whose value go/types has computed.
func (t *fn) lit(e ast.Expr, tv types.TypeAndValue) Expr {
	ty := t.convert(e.Pos(), tv.Type)
	at := t.pos(e.Pos())
	switch ty.Kind {
	case Bool:
		return &Lit{Bool: constant.BoolVal(tv.Value), T: ty, At: at}
	case String:
		return &Lit{Str: constant.StringVal(tv.Value), T: ty, At: at}
	default:
		v := constant.ToInt(tv.Value)
		if v.Kind() != constant.Int {
			t.reject(e.Pos(), "this constant is not an integer, which is all that is read")
		}
		n := new(big.Int)
		if i, ok := constant.Int64Val(v); ok {
			n.SetInt64(i)
		} else if u, ok := constant.Uint64Val(v); ok {
			n.SetUint64(u)
		} else {
			t.reject(e.Pos(), "this constant does not fit in 64 bits")
		}
		return &Lit{Int: n, T: ty, At: at}
	}
}

func (t *fn) ident(e *ast.Ident) Expr {
	switch obj := t.p.info.Uses[e].(type) {
	case *types.Var:
		if _, ok := t.ifaces[obj]; ok {
			t.reject(e.Pos(), onlyCalled)
		}
		if t.ctx != nil && obj == t.ctx {
			t.reject(e.Pos(), "a context is read only where it is handed on as the first argument of a call")
		}
		if t.writes && obj == t.recv {
			// What the receiver points at (see recvUses).
			return &Var{Name: t.recvName, T: t.f.Recv.Type, At: t.pos(e.Pos())}
		}
		if !t.local(obj) {
			return t.packageVar(e.Pos(), obj)
		}
		ty := t.convert(e.Pos(), obj.Type())
		if t.through[obj] {
			// What the pointer points at (see pointer.go).
			ty = *ty.Elem
		}
		return &Var{Name: t.name(obj), T: ty, At: t.pos(e.Pos())}
	case *types.Nil:
		t.reject(e.Pos(), "nil is not read, but as an error or a slice")
	case *types.Func:
		t.reject(e.Pos(), "a function value is not read")
	}
	t.reject(e.Pos(), "this name is not read")
	return nil
}

// selector reads a selection that is not a constant, which was folded: a
// sentinel error of another package, or a field. A package variable or
// function, or a method, as a value is refused.
func (t *fn) selector(e *ast.SelectorExpr) Expr {
	if id, ok := e.X.(*ast.Ident); ok {
		if _, isPkg := t.p.info.Uses[id].(*types.PkgName); isPkg {
			switch obj := t.p.info.Uses[e.Sel].(type) {
			case *types.Var:
				if obj.Pkg() != nil && obj.Pkg().Path() == "time" {
					return t.timeVar(e.Pos(), obj)
				}
				return t.packageVar(e.Pos(), obj)
			case *types.Func:
				t.reject(e.Pos(), "a function value is not read")
			}
			t.reject(e.Pos(), "this name is not read")
		}
	}
	sel, ok := t.p.info.Selections[e]
	if !ok || sel.Kind() != types.FieldVal {
		t.reject(e.Pos(), "a method as a value is not read")
	}
	if _, isModeled := t.r.modeledType(sel.Type()); isModeled {
		t.reject(e.Pos(), onlyCalled)
	}
	return t.field(e, sel)
}

// field reads the field that e, whose selection is sel, selects.
func (t *fn) field(e *ast.SelectorExpr, sel *types.Selection) Expr {
	x := t.expr(e.X)
	at := t.pos(e.Sel.Pos())
	// A field of an embedded struct is reached through it, and a field of
	// what a pointer points at through the pointer.
	for _, i := range sel.Index() {
		st := x.Type()
		if st.Kind == PointerKind {
			x = &Deref{X: x, T: *st.Elem, At: at}
			st = *st.Elem
		}
		if st.Kind != Struct || i >= len(st.Fields) {
			t.reject(e.Pos(), "this field is not read")
		}
		x = &Select{X: x, Field: i, T: st.Fields[i].Type, At: at}
	}
	return x
}

// packageVar reads a package variable: an error only as a sentinel error (see
// Sentinel), and any other as a table (see Table).
func (t *fn) packageVar(pos token.Pos, v *types.Var) Expr {
	if v.Pkg() == nil || !t.r.InModule(v.Pkg().Path()) {
		if v.Pkg() == nil || !isPackageVar(v) || !isErrorType(v.Type()) {
			t.reject(pos, "a package variable is not read")
		}
		return t.sentinelRef(pos, t.r.stdSentinel(v))
	}
	p := t.p
	if v.Pkg() != t.p.types {
		p = t.r.pkg(v.Pkg().Path())
		if p.err != nil {
			t.reject(pos, "a package variable is not read")
		}
	}
	if !types.Identical(v.Type(), types.Universe.Lookup("error").Type()) {
		return t.tableRef(pos, p, v)
	}
	return t.sentinelRef(pos, t.r.sentinel(p, v))
}

// sentinelRef reads a package variable that is the sentinel error res.
func (t *fn) sentinelRef(pos token.Pos, res sentinelResult) Expr {
	if res.s == nil {
		t.reject(pos, "%s", res.why)
	}
	if !t.r.InModule(res.s.Pkg) {
		t.newForm()
	}
	s := res.s
	if !t.sentinels[s] {
		t.sentinels[s] = true
		t.f.Sentinels = append(t.f.Sentinels, s)
	}
	return &Lit{Int: big.NewInt(int64(s.ID)), Sentinel: s, T: Type{Kind: Error, Go: "error"}, At: t.pos(pos)}
}

// binary reads x op y. nil is read where the other operand is an error, and a
// pointer is compared only with nil. Strings are compared as Go compares
// them, byte by byte; structs and arrays are not compared.
func (t *fn) binary(e *ast.BinaryExpr, op string) Expr {
	if p, ok := t.nilPointerTest(e); ok {
		at := t.pos(e.OpPos)
		var out Expr = &IsNil{X: p, T: t.typeOf(e), At: at}
		if e.Op == token.NEQ {
			out = &Unary{Op: "!", X: out, T: out.Type(), At: at}
		}
		return out
	}
	var x, y Expr
	switch {
	case isNil(t.p.info, e.X):
		y = t.expr(e.Y)
		x = t.valueFor(e.X, y.Type())
	case isNil(t.p.info, e.Y):
		x = t.expr(e.X)
		y = t.valueFor(e.Y, x.Type())
	default:
		x, y = t.expr(e.X), t.operand(e.Op, e.Y)
	}
	if x.Type().Kind == Error && (op == "==" || op == "!=") && !isNil(t.p.info, e.X) && !isNil(t.p.info, e.Y) && !isSentinel(x) && !isSentinel(y) {
		// An error a function of the standard library makes is the same
		// only as itself, which the model, holding its message, does not
		// tell.
		t.reject(e.OpPos, "comparing two errors is read only where one is nil or a sentinel error of the module")
	}
	switch x.Type().Kind {
	case SliceKind:
		// nil is read as the empty slice, which a slice written out empty
		// is too, but only nil is == nil in Go.
		t.reject(e.OpPos, "comparing a slice with nil is not read")
	case Struct:
		t.reject(e.OpPos, "comparing structs, or pointers to them, is not read")
	case ArrayKind:
		t.reject(e.OpPos, "comparing arrays is not read")
	case PointerKind:
		// Go compares two pointers by their addresses, which a pointer
		// read as what it points at does not have.
		t.reject(e.OpPos, "comparing pointers is read only with nil")
	case TimeKind:
		// == compares the location's address too: Equal is what compares
		// two instants.
		t.reject(e.OpPos, "comparing two time.Time with == or != is not read: Go compares their locations by address; Equal compares the instants")
	case LocationKind:
		t.reject(e.OpPos, "comparing two *time.Location is not read: Go compares them by address")
	}
	return &Binary{Op: op, X: x, Y: y, T: t.typeOf(e), At: t.pos(e.OpPos)}
}

// nilPointerTest reads p == nil, p != nil and nil == p of a pointer or a map
// p: p.
func (t *fn) nilPointerTest(e *ast.BinaryExpr) (Expr, bool) {
	if e.Op != token.EQL && e.Op != token.NEQ {
		return nil, false
	}
	other := e.X
	switch {
	case isNil(t.p.info, e.Y):
	case isNil(t.p.info, e.X):
		other = e.Y
	default:
		return nil, false
	}
	if k, _ := timeType(t.p.info.TypeOf(other)); k == LocationKind {
		t.reject(e.OpPos, "comparing a *time.Location with nil is not read")
	}
	if x, ok := t.ifaceRef(other); ok {
		return x, true
	}
	switch t.p.info.TypeOf(other).Underlying().(type) {
	case *types.Pointer, *types.Map:
	default:
		return nil, false
	}
	return t.expr(other), true
}

// isSentinel answers whether x is one of the module's sentinel errors.
func isSentinel(x Expr) bool {
	l, ok := x.(*Lit)
	return ok && l.Sentinel != nil
}

// composite reads a struct written out, as ty: each field has what is written
// for it or its zero value.
func (t *fn) composite(e *ast.CompositeLit, ty Type) Expr {
	if ty.Kind == SliceKind || ty.Kind == ArrayKind {
		return t.sliceLit(e, ty)
	}
	if ty.Kind == MapKind {
		return t.mapLit(e, ty)
	}
	if ty.Kind == TimeKind && len(e.Elts) == 0 {
		return timeZero(ty, t.pos(e.Pos()))
	}
	if ty.Kind != Struct {
		t.reject(e.Pos(), "a composite literal of anything but a struct is not read")
	}
	under := pointee(t.p.info.TypeOf(e)).Underlying()
	st, ok := under.(*types.Struct)
	if !ok {
		t.reject(e.Pos(), "a composite literal of anything but a struct is not read")
	}
	at := t.pos(e.Pos())
	fields := make([]Expr, len(ty.Fields))
	var order []int
	for i, el := range e.Elts {
		idx := i
		val := el
		if kv, isKV := el.(*ast.KeyValueExpr); isKV {
			key, _ := kv.Key.(*ast.Ident)
			idx = -1
			for j := range st.NumFields() {
				if key != nil && st.Field(j).Name() == key.Name {
					idx = j
				}
			}
			val = kv.Value
		}
		if idx < 0 || idx >= len(fields) {
			t.reject(el.Pos(), "this field is not read")
		}
		fields[idx] = t.valueFor(val, ty.Fields[idx].Type)
		order = append(order, idx)
	}
	for i, f := range ty.Fields {
		if fields[i] == nil {
			fields[i] = zeroOf(f.Type, at)
			order = append(order, i)
		}
	}
	return &Composite{Fields: fields, Order: order, T: ty, At: at}
}

// sliceLit reads a slice written out, []T{a, b, c}, or an array, [n]T{a, b}:
// its elements in order, and the zero value for each that is not written. An
// element may be written with its index, [...]T{2: a, 0: b}, where each is a
// constant: Go evaluates those that are not in the order they are written, not
// in that of their indexes.
func (t *fn) sliceLit(e *ast.CompositeLit, ty Type) Expr {
	at := t.pos(e.Pos())
	if slices.ContainsFunc(e.Elts, func(el ast.Expr) bool { _, isKV := el.(*ast.KeyValueExpr); return isKV }) {
		return t.keyedLit(e, ty)
	}
	t.countCells(e)
	elems := make([]Expr, len(e.Elts))
	for i, el := range e.Elts {
		elems[i] = t.element(el, *ty.Elem)
	}
	for len(elems) < ty.Len {
		elems = append(elems, zeroOf(*ty.Elem, at))
	}
	return &Composite{Fields: elems, T: ty, At: at}
}

// maxWritten is the most values a slice or an array written out stands for.
const maxWritten = 1 << 16

// countCells refuses a slice or an array written out that stands for more
// values than are read, before any is built: those not written are zero
// values, which a few written can make more of than memory holds.
func (t *fn) countCells(e *ast.CompositeLit) {
	if writtenCells(t.p.info, e, t.p.info.TypeOf(e), maxWritten) > maxWritten {
		t.reject(e.Pos(), "a slice or an array written out that stands for more than %d values, those not written among them, is not read", maxWritten)
	}
}

// keyedLit is sliceLit where an element is written with its index, each a
// constant.
func (t *fn) keyedLit(e *ast.CompositeLit, ty Type) Expr {
	at := t.pos(e.Pos())
	if bad := notConstant(t.p.info, e); bad != nil {
		t.reject(bad.Pos(), "an element of a slice or an array written with its index is read only where every element is a constant")
	}
	t.countCells(e)
	var elems []Expr
	next := int64(0)
	for _, el := range e.Elts {
		val := el
		if kv, isKV := el.(*ast.KeyValueExpr); isKV {
			i, ok := constant.Int64Val(constant.ToInt(t.p.info.Types[kv.Key].Value))
			if !ok || i < 0 || i >= maxCells {
				t.reject(kv.Key.Pos(), "a slice or an array written out to more than %d elements is not read", maxCells)
			}
			next, val = i, kv.Value
		}
		for int64(len(elems)) <= next {
			elems = append(elems, nil)
		}
		elems[next] = t.element(val, *ty.Elem)
		next++
	}
	for len(elems) < ty.Len {
		elems = append(elems, nil)
	}
	for i, el := range elems {
		if el == nil {
			elems[i] = zeroOf(*ty.Elem, at)
		}
	}
	return &Composite{Fields: elems, T: ty, At: at}
}

// mapLit reads a map written out, map[string]T{k: v, ...}: its keys and
// values, in order.
func (t *fn) mapLit(e *ast.CompositeLit, ty Type) Expr {
	at := t.pos(e.Pos())
	keyType := Type{Kind: String, Go: "string"}
	out := &Composite{T: ty, At: at, Keys: []Expr{}, Fields: []Expr{}}
	dynamic := false
	for _, el := range e.Elts {
		kv := el.(*ast.KeyValueExpr)
		// The compiler puts the entries that are constants in the map before
		// the others, so a key that is not a constant and is the same as a
		// constant one after it keeps its own value: the order the literal
		// is read in is then not Go's.
		if tv, ok := t.p.info.Types[kv.Key]; ok && tv.Value != nil {
			if dynamic {
				t.reject(kv.Key.Pos(), "a map literal with a constant key after one that is not a constant is not read: Go puts the constant entries in first")
			}
		} else {
			dynamic = true
		}
		out.Keys = append(out.Keys, t.valueFor(kv.Key, keyType))
		out.Fields = append(out.Fields, t.element(kv.Value, *ty.Elem))
	}
	return out
}

// element reads an element of a slice, an array or a map written out, put where
// a value of the type want goes. A literal whose type is left out is of that
// type, and of a pointer it is &T{...}, a pointer of its own.
func (t *fn) element(e ast.Expr, want Type) Expr {
	lit, ok := e.(*ast.CompositeLit)
	switch {
	case !ok:
		return t.valueFor(e, want)
	case lit.Type == nil && want.Kind == PointerKind && want.Elem.Kind == Struct:
		return &Ref{X: t.composite(lit, *want.Elem), T: want, At: t.pos(lit.Pos())}
	}
	return t.composite(lit, want)
}

// isMap reports whether go/types says e is a map.
func (t *fn) isMap(e ast.Expr) bool {
	tv, ok := t.p.info.Types[e]
	if !ok || tv.Type == nil {
		return false
	}
	_, ok = tv.Type.Underlying().(*types.Map)
	return ok
}

// isSlice reports whether go/types says e is a slice.
func (t *fn) isSlice(e ast.Expr) bool {
	tv, ok := t.p.info.Types[e]
	if !ok || tv.Type == nil {
		return false
	}
	_, ok = tv.Type.Underlying().(*types.Slice)
	return ok
}

// isArray reports whether go/types says e is an array.
func (t *fn) isArray(e ast.Expr) bool {
	tv, ok := t.p.info.Types[e]
	if !ok || tv.Type == nil {
		return false
	}
	_, ok = tv.Type.Underlying().(*types.Array)
	return ok
}

// index reads s[i] of a string, the byte at i, or xs[i] of a slice, the
// element at i.
func (t *fn) index(e *ast.IndexExpr) Expr {
	if tv, ok := t.p.info.Types[e.X]; !ok || tv.Type == nil {
		t.reject(e.Pos(), "indexing is not read")
	} else if b, isBasic := tv.Type.Underlying().(*types.Basic); (!isBasic || b.Info()&types.IsString == 0) && !t.isSlice(e.X) && !t.isArray(e.X) && !t.isMap(e.X) {
		t.reject(e.Pos(), "indexing anything but a string, a slice, an array or a map is not read")
	}
	if t.loop != nil && elemHoldsString(t.p.info.TypeOf(e.X)) {
		t.loop.stringsRead = true
	}
	x := t.expr(e.X)
	i := t.expr(e.Index)
	return &Index{X: x, I: i, T: t.typeOf(e), At: t.pos(e.Lbrack)}
}

// slice reads s[lo:hi] of a string, or xs[lo:hi] of a slice. A slice of a
// slice shares its elements, so checkWrites refuses one of a slice written to,
// but for xs = xs[i:].
func (t *fn) slice(e *ast.SliceExpr) Expr {
	if tv, ok := t.p.info.Types[e.X]; !ok || tv.Type == nil {
		t.reject(e.Pos(), "slices are not read")
	} else if t.isSlice(e.X) {
		// A slice, which is read.
	} else if t.isArray(e.X) {
		t.reject(e.Pos(), "slicing an array is not read: the slice would share it")
	} else if b, isBasic := tv.Type.Underlying().(*types.Basic); !isBasic || b.Info()&types.IsString == 0 {
		t.reject(e.Pos(), "slicing anything but a string is not read")
	}
	if e.Slice3 {
		t.reject(e.Pos(), "a slice with a capacity is not read")
	}
	if t.loop != nil && elemHoldsString(t.p.info.TypeOf(e.X)) {
		t.loop.stringsRead = true
	}
	x := t.expr(e.X)
	out := &Slice{X: x, T: t.typeOf(e), At: t.pos(e.Lbrack)}
	if e.Low != nil {
		out.Lo = t.expr(e.Low)
	}
	if e.High != nil {
		out.Hi = t.expr(e.High)
	}
	return out
}

// callExpr reads a conversion or a call of a function of the module.
func (t *fn) callExpr(e *ast.CallExpr) Expr {
	at := t.pos(e.Pos())
	fun := ast.Unparen(e.Fun)
	if x, ok := t.chosen[e]; ok {
		return x
	}
	if _, v := t.funcCall(e); v != nil {
		t.reject(e.Pos(), "%s holds a function, and here the call is part of something: %s", v.Name(), funcVarIs)
	}
	if x, ok := t.bufferExpr(e); ok {
		return x
	}
	if tv, ok := t.p.info.Types[fun]; ok && tv.IsType() {
		return t.conversion(e, t.expr(e.Args[0]))
	}
	var obj types.Object
	switch f := fun.(type) {
	case *ast.Ident:
		obj = t.p.info.Uses[f]
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			if _, isPkg := t.p.info.Uses[id].(*types.PkgName); isPkg {
				obj = t.p.info.Uses[f.Sel]
				break
			}
		}
		if sel, ok := t.p.info.Selections[f]; ok && sel.Kind() == types.MethodVal {
			if _, isIface := sel.Recv().Underlying().(*types.Interface); isIface {
				if v, ok := t.ifaceRef(f.X); ok {
					if t.noCalls {
						t.reject(e.Pos(), "a call through an interface in the bound of a loop is not read")
					}
					return t.ifaceCall(e, v, sel.Obj().(*types.Func))
				}
				t.reject(e.Pos(), "a call through an interface is not read")
			}
			if len(sel.Index()) > 1 {
				t.reject(e.Pos(), "a method of an embedded field is not read")
			}
			return t.call(e, sel.Obj().(*types.Func), f.X)
		}
		t.reject(e.Pos(), "a function value is not read")
	default:
		t.reject(e.Pos(), "a function value is not read")
	}
	switch obj := obj.(type) {
	case *types.Builtin:
		if obj.Name() == "recover" {
			t.reject(e.Pos(), "recover is not read")
		}
		if obj.Name() == "len" && len(e.Args) == 1 {
			if b, ok := t.p.info.TypeOf(e.Args[0]).Underlying().(*types.Basic); ok && b.Info()&types.IsString != 0 || t.isSlice(e.Args[0]) || t.isArray(e.Args[0]) || t.isMap(e.Args[0]) {
				return &Len{X: t.expr(e.Args[0]), T: t.typeOf(e), At: at}
			}
			t.reject(e.Pos(), "len of anything but a string, a slice, an array or a map is not read")
		}
		if obj.Name() == "new" && len(e.Args) == 1 {
			ty := t.typeOf(e)
			if t.p.info.Types[e.Args[0]].IsValue() {
				// new(v), of Go 1.26 on, points at a new variable that
				// holds v.
				return &Ref{X: t.expr(e.Args[0]), T: ty, At: at}
			}
			return &Ref{X: zeroOf(*ty.Elem, at), T: ty, At: at}
		}
		if obj.Name() == "make" {
			ty := t.typeOf(e)
			if ty.Kind == MapKind {
				// A size Go panics on when it is negative is a constant
				// here, which go/types has seen is not.
				if len(e.Args) == 2 && t.p.info.Types[e.Args[1]].Value == nil {
					t.reject(e.Pos(), "make of a map is read only as make(map[string]T) or with a constant size")
				}
				return &Composite{T: ty, At: at, Keys: []Expr{}, Fields: []Expr{}}
			}
			if ty.Kind != SliceKind || len(e.Args) != 2 && len(e.Args) != 3 {
				t.reject(e.Pos(), "make is read only as make([]T, n) or make([]T, n, c), of a slice, or as make(map[string]T)")
			}
			elem := t.p.info.TypeOf(e).Underlying().(*types.Slice).Elem()
			m := &Make{N: t.expr(e.Args[1]), Zero: zeroOf(*ty.Elem, at), T: ty, Max: t.r.maxMake(elem), Most: t.r.mostMake(elem), At: at}
			if len(e.Args) == 3 {
				m.Cap = t.expr(e.Args[2])
				t.newForm()
			}
			return m
		}
		if obj.Name() == "append" {
			// checkWrites has seen that it is xs = append(xs, a, ...).
			ty := t.typeOf(e)
			if ty.Bytes {
				t.reject(e.Pos(), "append to a slice of bytes is not read")
			}
			x := t.expr(e.Args[0])
			elems := make([]Expr, len(e.Args)-1)
			for i, a := range e.Args[1:] {
				elems[i] = t.valueFor(a, *ty.Elem)
			}
			return &Append{X: x, Elems: elems, T: ty, At: at}
		}
		t.reject(e.Pos(), "the builtin %s is not read", obj.Name())
	case *types.Func:
		return t.call(e, obj, nil)
	}
	t.reject(e.Pos(), "a function value is not read")
	return nil
}

// conversion reads the conversion e of x, what its operand is read as.
func (t *fn) conversion(e *ast.CallExpr, x Expr) Expr {
	at := t.pos(e.Pos())
	to := t.convert(e.Pos(), t.p.info.Types[ast.Unparen(e.Fun)].Type)
	if (to.Kind == String) != (x.Type().Kind == String) {
		switch {
		case to.Kind == SliceKind && isRune(*to.Elem):
			return &Runes{X: x, T: to, At: at}
		case x.Type().Kind == SliceKind && isRune(*x.Type().Elem):
			return &RunesString{X: x, T: to, At: at}
		}
		t.reject(e.Pos(), "a conversion to or from a string is not read, but for []rune(s) and string(rs)")
	}
	if to.Kind == Struct || to.Kind == Error || to.Kind == PointerKind {
		t.reject(e.Pos(), "a conversion of a struct, a pointer or an error is not read")
	}
	if to.Kind == ArrayKind && t.isSlice(e.Args[0]) {
		// Go panics on a slice shorter than the array, and keeps its
		// first elements of a longer one: the model has neither.
		t.reject(e.Pos(), "a conversion of a slice to an array is not read")
	}
	return &Convert{X: x, T: to, At: at}
}

// call reads a call of the function fo, which has to be in the module and read
// completely itself; or, with recv, of the method fo on recv.
func (t *fn) call(e *ast.CallExpr, fo *types.Func, recv ast.Expr) Expr {
	at := t.pos(e.Pos())
	sig := fo.Type().(*types.Signature)
	name := fo.Name()
	if r := sig.Recv(); r != nil {
		rt := r.Type()
		if p, ok := rt.(*types.Pointer); ok {
			rt = p.Elem()
		}
		named, ok := types.Unalias(rt).(*types.Named)
		if !ok || recv == nil {
			t.reject(e.Pos(), "a method as a value is not read")
		}
		name = named.Obj().Name() + "." + name
	}
	if fo.Pkg() != nil && fo.Pkg().Path() == "regexp" {
		return t.regexpCall(e, fo, recv)
	}
	if fo.Pkg() != nil && fo.Pkg().Path() == "encoding/json" {
		return t.jsonCall(e, fo, recv)
	}
	if fo.Pkg() != nil && fo.Pkg().Path() == "time" {
		return t.timeCall(e, fo, recv)
	}
	if fo.Pkg() != nil && stdPackage(fo.Pkg().Path()) && recv == nil {
		return t.stdCall(e, fo)
	}
	if fo.Pkg() != nil && recv == nil && slices.Contains(textFuncs[fo.Pkg().Path()], fo.Name()) {
		return t.textCall(e, fo)
	}
	if fo.Pkg() == nil || !t.r.InModule(fo.Pkg().Path()) {
		where := fo.Name()
		if fo.Pkg() != nil {
			where = fo.Pkg().Name() + "." + fo.Name()
		}
		if fo.Pkg() != nil && stdPackage(fo.Pkg().Path()) && sig.Recv() != nil {
			// A method of a type of a modeled package: Replacer.Replace,
			// SpecialCase.ToUpper.
			q := fo.Pkg().Name() + "." + name
			if why, ok := stdRefused[fo.Pkg().Name()+"."+strings.Split(name, ".")[0]]; ok {
				t.reject(e.Pos(), "a call of %s is not read: %s", q, why)
			}
			t.reject(e.Pos(), "a call of %s is not read: of %s, only the functions verify models are", q, fo.Pkg().Path())
		}
		t.reject(e.Pos(), "a call of %s, which is outside the module, is not read", where)
	}
	if len(e.Args) == 1 && sig.Params().Len() > 1 {
		t.reject(e.Pos(), "passing the results of a call as arguments is not read")
	}
	// written says which parameters the callee writes through, the receiver
	// first: what they are given is read as what it points at.
	written := t.r.written(fo)
	if written != nil && e != t.lowering {
		t.reject(e.Pos(), "a call of %s, %s", fo.Pkg().Name()+"."+name, statementOnly)
	}
	off := 0
	if recv != nil {
		off = 1
	}
	// outs are the variables the call writes, and others what is handed to
	// the other parameters, with the types they are of. shared are those
	// given a pointer of the function's own, or the address of a variable,
	// that they only read.
	var outs []*types.Var
	var others []ast.Expr
	var otherTypes []Type
	var shared, addressed ast.Expr
	var args []Expr
	if recv != nil && written != nil && written[0] {
		x, v := t.handedOut(recv, true)
		args, outs = append(args, x), append(outs, v)
	} else if recv != nil {
		// Go takes the address of the receiver for a method of a pointer
		// receiver, and reads what a pointer points at for one of a value
		// receiver.
		x := t.expr(recv)
		_, wantPtr := sig.Recv().Type().(*types.Pointer)
		switch isPtr := x.Type().Kind == PointerKind; {
		case wantPtr && !isPtr:
			// The pointer Go passes is the variable's address, read as a
			// pointer to a copy of it: the same while the method cannot give
			// the pointer back, so that what is written to the variable later
			// is seen through it.
			for v := range sig.Results().Variables() {
				if holdsPointer(t.convert(recv.Pos(), v.Type())) {
					t.reject(e.Pos(), "a call of %s, whose receiver is a pointer, on a variable or a field is not read when it gives a pointer: the pointer could be the variable's address", fo.Pkg().Name()+"."+name)
				}
			}
			x = &Ref{X: x, T: t.convert(recv.Pos(), sig.Recv().Type()), At: at}
			addressed = recv
			if v := t.usedVar(recv); v != nil && t.through[v] {
				shared = recv
			}
		case !wantPtr && isPtr:
			x = &Deref{X: x, T: *x.Type().Elem, At: at}
		}
		args = append(args, x)
		others, otherTypes = append(others, recv), append(otherTypes, x.Type())
	}
	handed := map[int]string{}
	given, first := e.Args, 0
	if sig.Params().Len() > 0 && isContextType(sig.Params().At(0).Type()) {
		// The callee only hands it on (see Func.Context).
		t.contextArg(given[0])
		given, first = given[1:], 1
	}
	for i, a := range given {
		if p := i + first + off; p < len(written) && written[p] {
			x, v := t.handedOut(a, false)
			args, outs = append(args, x), append(outs, v)
			continue
		}
		if v, ok := t.ifaceRef(a); ok {
			if t.loop != nil {
				t.reject(a.Pos(), "handing an interface on in a loop is not read")
			}
			// The function it is handed to is read by itself, and may call
			// the interface, as often as the bound is read.
			if t.noCalls {
				t.reject(a.Pos(), "handing an interface on in the bound of a loop is not read")
			}
			handed[len(args)] = v.Type().Key
			args = append(args, v)
			continue
		}
		if p := i + first; isNil(t.p.info, a) && p < sig.Params().Len() && (!sig.Variadic() || p != sig.Params().Len()-1) {
			// nil is read as the parameter's type says.
			want, isModeled := t.r.modeledType(sig.Params().At(p).Type())
			if !isModeled {
				want = t.convert(a.Pos(), sig.Params().At(p).Type())
			}
			args = append(args, t.valueFor(a, want))
			continue
		}
		x := t.expr(a)
		if v := t.usedVar(a); v != nil && t.through[v] {
			// A pointer of the function's own, or a parameter written
			// through, handed to a parameter that only reads it.
			want := t.convert(a.Pos(), sig.Params().At(i+first).Type())
			if want.Kind == PointerKind {
				x, shared = &Ref{X: x, T: want, At: x.Pos()}, a
			}
		}
		args = append(args, x)
		others, otherTypes = append(others, a), append(otherTypes, x.Type())
	}
	if written != nil {
		t.checkAliases(e, outs, others, otherTypes)
	}
	key := fo.Pkg().Path() + "\x00" + name
	var callee *Func
	if partial := t.r.active[key]; partial != nil {
		// A call of a function being read is recursion: the functions on the
		// stack from it up call each other in a cycle.
		callee = partial
		t.cycle(slices.Index(t.r.stack, key))
	} else {
		res := t.r.read(fo.Pkg().Path(), name)
		if res.rej != nil {
			rej := *res.rej
			rej.Via = append([]string{t.f.Qualified}, rej.Via...)
			panic(stop{&rej})
		}
		callee = res.f
		if res.low < len(t.r.stack) {
			t.cycle(res.low)
		}
	}
	for i, key := range handed {
		// A call of a function being read is refused at its own end.
		if i < len(callee.Params) && callee.Params[i].Type.Key != key {
			t.reject(e.Pos(), "handing an interface on as another type is not read")
		}
	}
	for i, p := range callee.Params {
		// The model stands for the interface the function was handed, not
		// for an implementation the Go code makes itself.
		if p.Type.Kind == InterfaceKind && i < len(args) && args[i].Type().Kind != InterfaceKind {
			t.reject(e.Pos(), "a value of a type of the module's, handed over as an interface that has a model, is not read")
		}
	}
	if shared != nil {
		// Read as a copy of what it points at: the callee must not keep the
		// pointer, to see what is written through it later.
		if len(callee.InOut) > 0 || callee.CallsModel || slices.ContainsFunc(callee.Results, func(p Param) bool { return holdsPointer(p.Type) }) {
			t.reject(shared.Pos(), "a pointer that is written through is handed to %s only to be read where %s writes through no parameter, calls no interface and gives no pointer: it could keep the pointer", callee.Qualified, callee.Qualified)
		}
	}
	if addressed != nil && len(callee.InOut) > 0 {
		t.reject(addressed.Pos(), "a call of %s, whose receiver is a pointer, on a variable or a field is not read when it writes through a parameter: it could keep the variable's address there", callee.Qualified)
	}
	if written != nil {
		if len(outs) != len(callee.InOut) {
			t.reject(e.Pos(), "a call of %s is not read", callee.Qualified)
		}
		t.outs = outs
	}
	if callee.CallsModel {
		if t.loop != nil {
			t.reject(e.Pos(), "a call, in a loop, of %s, which calls an interface, is not read", callee.Qualified)
		}
		if t.noCalls {
			t.reject(e.Pos(), "a call, in the bound of a loop, of %s, which calls an interface, is not read", callee.Qualified)
		}
		t.f.CallsModel = true
	}
	for i, a := range given {
		if p := i + len(args) - len(given); p < len(callee.Params) && callee.Params[p].Appended && !t.ownSlice(given, i) {
			t.reject(a.Pos(), "%s appends to its parameter %s, and this slice could share its elements: it is read only when it is called with a slice made there, or with a variable that is itself appended to or written to, and handed over once", callee.Qualified, callee.Params[p].Name)
		}
	}
	if t.loop != nil && (callee.Loops || callee.Recursive) {
		t.f.Hard = true
	}
	if callee.Loops {
		t.f.Loops = true
	}
	for _, s := range callee.Sentinels {
		if !t.sentinels[s] {
			t.sentinels[s] = true
			t.f.Sentinels = append(t.f.Sentinels, s)
		}
	}
	if !t.callees[callee] {
		t.callees[callee] = true
		t.f.Calls = append(t.f.Calls, callee)
	}
	results := make([]Type, len(callee.Results))
	for i, r := range callee.Results {
		results[i] = r.Type
	}
	return &Call{Func: callee, Args: args, Results: results, At: at}
}

// cycle notes that the function being read reached the one at place low on
// the stack, which is still being read: they and every one between call each
// other in a cycle, and are recursive.
func (t *fn) cycle(low int) {
	for _, key := range t.r.stack[low:] {
		t.r.active[key].Recursive = true
	}
	t.low = min(t.low, low)
}

// isRune reports whether ty is int32, which rune is another name of.
func isRune(ty Type) bool {
	return ty.Kind == Int && ty.Bits == 32 && ty.Signed
}
