package goreader

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
)

// A buffer is a local variable that is a strings.Builder or a bytes.Buffer, or
// a pointer to one the function made for it alone. Nothing but the variable
// reaches it, so it is read as a String variable that holds the bytes written
// to it and not read away: a write is v = v + what is written, Reset is
// v = "", Len is len(v), String is v, and a.WriteTo(b) is b = b + a, a = "".
//
// What makes that exact is that the buffer is made empty, or from a string
// that Go copies, and that every mention of the variable is the receiver of
// one of these methods, or the buffer another one writes to: it is not copied
// (Go panics on a write to a copy of a Builder, and a copy of a Buffer may
// share its bytes), passed, captured, stored, or had its address taken. None
// of the methods that read it away, shorten it or give its bytes is read
// (Read, Next, Truncate, Bytes, AvailableBuffer and the like), so what it
// holds is all that was written since the last Reset.
//
// fmt.Fprintf(&v, ...) writes too: it is v = v + what Sprintf gives of the
// format and its operands.
//
// A buffer may be made with bytes.NewBuffer of a []byte of length 0, made
// there or a variable of its own used nowhere else: what room it has tells
// nothing that is read.

// bufferType is what a buffer variable is.
type bufferType struct {
	// bytes is set for a bytes.Buffer, clear for a strings.Builder.
	bytes, pointer bool
}

// bufferTypeOf answers what ty is, when it is a buffer or a pointer to one.
func bufferTypeOf(ty types.Type) (bufferType, bool) {
	var b bufferType
	if p, ok := types.Unalias(ty).(*types.Pointer); ok {
		b.pointer, ty = true, p.Elem()
	}
	n, ok := types.Unalias(ty).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return b, false
	}
	switch n.Obj().Pkg().Path() + "." + n.Obj().Name() {
	case "strings.Builder":
		return b, true
	case "bytes.Buffer":
		b.bytes = true
		return b, true
	}
	return b, false
}

// bufferMethods are the methods of a buffer that are read; WriteTo only of a
// bytes.Buffer.
var bufferMethods = []string{"WriteString", "WriteByte", "WriteRune", "Write", "Reset", "Len", "String", "Grow", "WriteTo"}

const bufferIs = "a strings.Builder or a bytes.Buffer is read only as a variable of the function, made empty (var b strings.Builder, &strings.Builder{}, new(bytes.Buffer), bytes.NewBuffer(nil)) or with bytes.NewBufferString, and only written to with WriteString, WriteByte, WriteRune, Write and fmt.Fprintf, asked its Len and String, Reset, given to Grow, or, of bytes.Buffers, moved with a.WriteTo(b): it is not copied, passed on, captured, stored, or had its address taken"

// findBuffers finds the buffer variables the function declares in its body,
// and refuses a use of one that is not one of those read.
func (t *fn) findBuffers(decl *ast.FuncDecl) {
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		if loop, ok := n.(*ast.ForStmt); ok {
			t.refuseLoopBuffer(loop.Init)
		}
		if id, ok := n.(*ast.Ident); ok {
			if v, ok := t.p.info.Defs[id].(*types.Var); ok && !v.IsField() {
				if b, ok := bufferTypeOf(v.Type()); ok {
					t.addBuffer(v, b)
				}
			}
		}
		return true
	})
	if t.buffers == nil {
		return
	}
	t.newForm()
	var stack []ast.Node
	// made are the []byte variables given to bytes.NewBuffer.
	var made []*types.Var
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
		if v, isDef := t.p.info.Defs[id].(*types.Var); isDef {
			if b, declared := t.buffers[v]; declared {
				if from := t.bufferDef(id, stack[len(stack)-2], b); from != nil {
					made = append(made, from)
				}
			}
			return true
		}
		v, ok := t.p.info.Uses[id].(*types.Var)
		if !ok {
			return true
		}
		if b, isBuffer := t.buffers[v]; isBuffer {
			t.bufferUse(id, v, b, stack)
		}
		return true
	})
	for _, v := range made {
		t.bufferBytes(decl, v)
		t.bufMakes[v] = true
	}
	t.freshGrow(decl)
}

// freshGrow finds the calls of b.Grow that are reached with b as it was made:
// with no capacity, having held and grown nothing. The reader can tell where
// the call stands among the statements b is declared among, b is made empty
// and with no room of its own, and nothing between the two names it.
func (t *fn) freshGrow(decl *ast.FuncDecl) {
	t.freshGrows = map[*ast.CallExpr]bool{}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		var list []ast.Stmt
		switch n := n.(type) {
		case *ast.BlockStmt:
			list = n.List
		case *ast.CaseClause:
			list = n.Body
		}
		fresh := map[*types.Var]bool{}
		for _, s := range list {
			if e, ok := s.(*ast.ExprStmt); ok {
				if call, ok := ast.Unparen(e.X).(*ast.CallExpr); ok {
					if v, method, ok := t.bufferCall(call); ok && method == "Grow" && fresh[v] {
						t.freshGrows[call] = true
					}
				}
			}
			ast.Inspect(s, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					if v, ok := t.p.info.Uses[id].(*types.Var); ok {
						delete(fresh, v)
					}
				}
				return true
			})
			if v := t.madeFresh(s); v != nil {
				fresh[v] = true
			}
		}
		return true
	})
}

// madeFresh is the buffer s declares with no capacity: var b T, b := T{},
// &T{}, new(T) or bytes.NewBuffer(nil), and nil for any other statement.
func (t *fn) madeFresh(s ast.Stmt) *types.Var {
	var id *ast.Ident
	var from ast.Expr
	switch s := s.(type) {
	case *ast.AssignStmt:
		if s.Tok != token.DEFINE || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
			return nil
		}
		id, _ = s.Lhs[0].(*ast.Ident)
		from = s.Rhs[0]
	case *ast.DeclStmt:
		d, ok := s.Decl.(*ast.GenDecl)
		if !ok || len(d.Specs) != 1 {
			return nil
		}
		vs, ok := d.Specs[0].(*ast.ValueSpec)
		if !ok || len(vs.Names) != 1 || len(vs.Values) > 1 {
			return nil
		}
		id = vs.Names[0]
		if len(vs.Values) == 1 {
			from = vs.Values[0]
		}
	}
	if id == nil {
		return nil
	}
	v, _ := t.p.info.Defs[id].(*types.Var)
	b, isBuffer := t.buffers[v]
	if !isBuffer || from == nil && b.pointer {
		return nil
	}
	if from == nil {
		return v
	}
	if call, ok := ast.Unparen(from).(*ast.CallExpr); ok {
		switch t.stdName(call.Fun) {
		case "bytes.NewBufferString":
			return nil
		case "bytes.NewBuffer":
			if !isNil(t.p.info, call.Args[0]) {
				return nil
			}
		}
	}
	return v
}

// refuseLoopBuffer refuses a buffer that is a value declared by the init
// statement of a loop: Go gives each iteration a variable of its own, a copy of
// the one before, and a Builder panics on a write to a copy of one written to.
func (t *fn) refuseLoopBuffer(init ast.Stmt) {
	s, ok := init.(*ast.AssignStmt)
	if !ok || s.Tok != token.DEFINE {
		return
	}
	for _, l := range s.Lhs {
		id, ok := l.(*ast.Ident)
		if !ok {
			continue
		}
		if v, ok := t.p.info.Defs[id].(*types.Var); ok {
			if b, isBuffer := bufferTypeOf(v.Type()); isBuffer && !b.pointer {
				t.reject(id.Pos(), "%s is a buffer declared by a loop, which copies it for each iteration: %s", id.Name, bufferIs)
			}
		}
	}
}

// bufferDef refuses the declaration id of a buffer, in parent, that makes it
// other than as one that nothing else holds, and answers the []byte variable
// it is made of, if it is made of one.
func (t *fn) bufferDef(id *ast.Ident, parent ast.Node, b bufferType) *types.Var {
	var from ast.Expr
	switch p := parent.(type) {
	case *ast.AssignStmt:
		if p.Tok == token.DEFINE && len(p.Lhs) == 1 && len(p.Rhs) == 1 {
			from = p.Rhs[0]
		}
	case *ast.ValueSpec:
		if len(p.Values) == 0 && !b.pointer {
			return nil
		}
		if len(p.Names) == 1 && len(p.Values) == 1 {
			from = p.Values[0]
		}
	}
	if from != nil {
		if made, ok := t.bufferInit(from, b); ok {
			return made
		}
	}
	t.reject(id.Pos(), "%s is made here other than as a buffer of its own: %s", id.Name, bufferIs)
	return nil
}

// emptyOf reports whether e is T{} of the type of a buffer as b.
func (t *fn) emptyOf(e ast.Expr, b bufferType) bool {
	lit, ok := ast.Unparen(e).(*ast.CompositeLit)
	if !ok || len(lit.Elts) != 0 {
		return false
	}
	got, ok := bufferTypeOf(t.p.info.TypeOf(lit))
	return ok && got.bytes == b.bytes && !got.pointer
}

// bufferInit reports whether e makes a buffer as b that nothing else holds,
// and answers the []byte variable it is made of, if it is made of one.
func (t *fn) bufferInit(e ast.Expr, b bufferType) (*types.Var, bool) {
	e = ast.Unparen(e)
	if !b.pointer {
		return nil, t.emptyOf(e, b)
	}
	switch x := e.(type) {
	case *ast.UnaryExpr:
		return nil, x.Op == token.AND && t.emptyOf(x.X, b)
	case *ast.CallExpr:
		if t.isBuiltin(x, "new") && len(x.Args) == 1 {
			return nil, t.p.info.Types[x.Args[0]].IsType()
		}
		if !b.bytes || len(x.Args) != 1 {
			return nil, false
		}
		switch t.stdName(x.Fun) {
		case "bytes.NewBufferString":
			return nil, true
		case "bytes.NewBuffer":
			if isNil(t.p.info, x.Args[0]) || t.emptyBytes(x.Args[0]) {
				return nil, true
			}
			if v := t.usedVar(x.Args[0]); v != nil && t.local(v) {
				return v, true
			}
		}
	}
	return nil, false
}

// stdName is the package's path, a dot and the name of the function fun names
// by its package, "" for anything else.
func (t *fn) stdName(fun ast.Expr) string {
	sel, ok := ast.Unparen(fun).(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	f, ok := t.p.info.Uses[sel.Sel].(*types.Func)
	if !ok || f.Pkg() == nil || f.Signature().Recv() != nil {
		return ""
	}
	return f.Pkg().Path() + "." + f.Name()
}

// emptyBytes reports whether e is make([]byte, 0) or make([]byte, 0, n).
func (t *fn) emptyBytes(e ast.Expr) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || !t.isBuiltin(call, "make") || len(call.Args) < 2 {
		return false
	}
	ty := t.p.info.TypeOf(call)
	s, ok := ty.Underlying().(*types.Slice)
	if !ok {
		return false
	}
	if el, ok := s.Elem().Underlying().(*types.Basic); !ok || el.Kind() != types.Uint8 {
		return false
	}
	n := t.p.info.Types[call.Args[1]].Value
	return n != nil && constant.Sign(n) == 0
}

// bufferBytes refuses the []byte variable v that a buffer is made of but where
// it is declared as make([]byte, 0, n) and used there alone.
func (t *fn) bufferBytes(decl *ast.FuncDecl, v *types.Var) {
	uses, declared := 0, false
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok == token.DEFINE && len(n.Lhs) == 1 && len(n.Rhs) == 1 {
				if id, ok := n.Lhs[0].(*ast.Ident); ok && t.p.info.Defs[id] == v {
					declared = t.emptyBytes(n.Rhs[0])
				}
			}
		case *ast.ValueSpec:
			if len(n.Names) == 1 && len(n.Values) == 1 && t.p.info.Defs[n.Names[0]] == v {
				declared = t.emptyBytes(n.Values[0])
			}
		case *ast.Ident:
			if t.p.info.Uses[n] == v {
				uses++
			}
		}
		return true
	})
	if !declared || uses != 1 {
		t.reject(v.Pos(), "%s is given to bytes.NewBuffer, which is read only where it is declared as make([]byte, 0, n) and used nowhere else: the buffer writes into it", v.Name())
	}
}

// around are the nodes around the top of stack, the nearest first, and no
// more than two, parentheses left out.
func around(stack []ast.Node) (parents []ast.Node) {
	for _, n := range slices.Backward(stack[:len(stack)-1]) {
		if _, ok := n.(*ast.ParenExpr); !ok {
			parents = append(parents, n)
			if len(parents) == 2 {
				break
			}
		}
	}
	return parents
}

// bufferUse refuses a use of the buffer v, at the top of stack, that is not
// one of those read.
func (t *fn) bufferUse(id *ast.Ident, v *types.Var, b bufferType, stack []ast.Node) {
	up := around(stack)
	if len(up) >= 2 {
		if sel, ok := up[0].(*ast.SelectorExpr); ok && ast.Unparen(sel.X) == id {
			if call, ok := up[1].(*ast.CallExpr); ok && ast.Unparen(call.Fun) == sel {
				name := sel.Sel.Name
				if !slices.Contains(bufferMethods, name) || name == "WriteTo" && !b.bytes {
					t.reject(sel.Sel.Pos(), "a call of %s on a buffer is not read: %s", name, bufferIs)
				}
				return
			}
		}
		// The buffer b of a.WriteTo(b), written &b where b is not a pointer.
		var arg ast.Expr = id
		at := up[0]
		if !b.pointer {
			at = nil
			if u, ok := up[0].(*ast.UnaryExpr); ok && u.Op == token.AND {
				arg, at = u, up[1]
			}
		}
		// A buffer handed to a parameter that writes it (see pointer.go).
		if c, ok := at.(*ast.CallExpr); ok && t.handsBuffer(c, arg) {
			return
		}
		// The buffer that fmt.Fprintf writes to.
		if c, ok := at.(*ast.CallExpr); ok && t.stdName(c.Fun) == "fmt.Fprintf" && len(c.Args) >= 2 && ast.Unparen(c.Args[0]) == arg {
			return
		}
		if c, ok := at.(*ast.CallExpr); ok && b.bytes && len(c.Args) == 1 && ast.Unparen(c.Args[0]) == arg {
			if from, method, ok := t.bufferCall(c); ok && method == "WriteTo" && from != v {
				return
			}
		}
	}
	t.reject(id.Pos(), "%s is a buffer, and here it is used otherwise: %s", id.Name, bufferIs)
}

// handsBuffer reports whether call hands arg to a parameter that is a pointer
// to a buffer.
func (t *fn) handsBuffer(call *ast.CallExpr, arg ast.Expr) bool {
	fo, recv := staticCallee(t.p.info, call)
	if fo == nil {
		return false
	}
	w := t.r.written(fo)
	off := 0
	if recv != nil {
		off = 1
	}
	for i, a := range call.Args {
		if ast.Unparen(a) == arg {
			return i+off < len(w) && w[i+off]
		}
	}
	return false
}

// bufferCall answers the buffer and the method of call, when it is a call of a
// method on a buffer variable, or of fmt.Fprintf into one, whose method is
// Fprintf.
func (t *fn) bufferCall(call *ast.CallExpr) (v *types.Var, method string, ok bool) {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || t.buffers == nil {
		return nil, "", false
	}
	if t.stdName(call.Fun) == "fmt.Fprintf" {
		if len(call.Args) < 2 {
			return nil, "", false
		}
		v = t.writtenTo(call.Args[0])
		if _, isBuffer := t.buffers[v]; !isBuffer {
			return nil, "", false
		}
		return v, "Fprintf", true
	}
	v = t.usedVar(sel.X)
	if _, isBuffer := t.buffers[v]; !isBuffer {
		return nil, "", false
	}
	return v, sel.Sel.Name, true
}

// writesBuffer reports whether call writes to, or empties, the buffer v.
func (t *fn) writesBuffer(call *ast.CallExpr, v *types.Var) bool {
	from, method, ok := t.bufferCall(call)
	if !ok || method == "Len" || method == "String" || method == "Grow" {
		return false
	}
	return from == v || method == "WriteTo" && len(call.Args) == 1 && t.writtenTo(call.Args[0]) == v
}

// writtenTo is the buffer e names, in a.WriteTo(e).
func (t *fn) writtenTo(e ast.Expr) *types.Var {
	if u, ok := ast.Unparen(e).(*ast.UnaryExpr); ok && u.Op == token.AND {
		e = u.X
	}
	return t.usedVar(e)
}

var stringType = Type{Kind: String, Go: "string"}

// bufferRead is what the buffer v holds, as a value.
func (t *fn) bufferRead(v *types.Var, at Pos) Expr {
	return &Var{Name: t.name(v), T: stringType, At: at}
}

// bufferExpr reads b.Len() and b.String() of a buffer b, and refuses any
// other method of one where a value is read.
func (t *fn) bufferExpr(call *ast.CallExpr) (Expr, bool) {
	v, method, ok := t.bufferCall(call)
	if !ok {
		return nil, false
	}
	at := t.pos(call.Pos())
	switch method {
	case "Len":
		return &Len{X: t.bufferRead(v, at), T: t.typeOf(call), At: at}, true
	case "String":
		return t.bufferRead(v, at), true
	}
	t.reject(call.Pos(), "a call of %s on a buffer is read only as a statement or as the value of an assignment", method)
	return nil, true
}

// setBuffer assigns the buffer v the string x, at pos.
func (t *fn) setBuffer(pos token.Pos, v *types.Var, x Expr) Stmt {
	name := t.assigned(pos, v.Name(), v, t.name(v))
	return &Assign{Targets: []string{name}, Values: []Expr{x}, At: t.pos(pos)}
}

// written is what the call writes to a buffer: the string its argument comes
// to.
func (t *fn) written(call *ast.CallExpr, method string) Expr {
	at := t.pos(call.Pos())
	arg := call.Args[0]
	switch method {
	case "WriteByte":
		return &ByteString{X: t.expr(arg), T: stringType, At: at}
	case "WriteRune":
		// string(r), as utf8.AppendRune writes it: a rune that is no code
		// point is U+FFFD's.
		x := t.expr(arg)
		el := x.Type()
		runes := &Composite{Fields: []Expr{x}, T: Type{Kind: SliceKind, Go: "[]rune", Elem: &el}, At: at}
		return &RunesString{X: runes, T: stringType, At: at}
	case "Write":
		if isNil(t.p.info, arg) {
			return &Lit{T: stringType, At: at}
		}
	}
	return t.expr(arg)
}

// bufferEffect reads the call, a method of the buffer v that returns results,
// with what it changes first: results are those of its values that targets
// are to take, none where they are dropped.
func (t *fn) bufferEffect(call *ast.CallExpr, v *types.Var, method string, taken []bool) (out []Stmt, results []Expr) {
	at := t.pos(call.Pos())
	// The error every write of a buffer gives is nil.
	none := func() Expr { return zeroLit(Type{Kind: Error, Go: "error"}, at) }
	takes := func(i int) bool { return i < len(taken) && taken[i] }
	// held keeps the string x in a variable of its own, so that it is read
	// once, and before what is written changes.
	held := func(x Expr) *Var {
		t.temps++
		// write is followed by #, which no Go name has.
		name := fmt.Sprintf("write#%d", t.temps)
		out = append(out, &Assign{Targets: []string{name}, Values: []Expr{x}, At: at})
		return &Var{Name: name, T: x.Type(), At: at}
	}
	add := func(to *types.Var, x Expr) {
		sum := &Binary{Op: "+", X: t.bufferRead(to, at), Y: x, T: stringType, At: at}
		out = append(out, t.setBuffer(call.Pos(), to, sum))
	}
	// length is len(x) as the i-th result of the call.
	length := func(i int, x Expr) Expr {
		rs := t.p.info.TypeOf(call).(*types.Tuple)
		return &Len{X: x, T: t.convert(call.Pos(), rs.At(i).Type()), At: at}
	}
	switch method {
	case "Reset":
		return []Stmt{t.setBuffer(call.Pos(), v, &Lit{T: stringType, At: at})}, nil
	case "Grow":
		// Go panics on a negative count, and on one it cannot allocate,
		// which is the limit of make([]byte, 0, n).
		byteT := Type{Kind: Int, Bits: 8, Go: "byte"}
		n := Expr(held(t.expr(call.Args[0])))
		room := &Make{
			N: zeroLit(n.Type(), at), Cap: n, Zero: zeroOf(byteT, at), Grow: true,
			T: Type{Kind: SliceKind, Go: "[]byte", Elem: &byteT}, Max: t.r.maxMake(types.Typ[types.Uint8]), Most: t.r.mostMake(types.Typ[types.Uint8]), At: at,
		}
		room.Most = t.r.mostGrown()
		room.Max = min(room.Max, room.Most)
		if !t.freshGrows[call] {
			room.Held = t.bufferRead(v, at)
		}
		pkg := "strings.Builder"
		if t.buffers[v].bytes {
			pkg = "bytes.Buffer"
		}
		negative := &Binary{Op: "<", X: n, Y: zeroLit(n.Type(), at), T: boolType, At: at}
		return append(out,
			&If{Cond: negative, Then: []Stmt{&Panic{Message: pkg + ".Grow: negative count", At: at}}, At: at},
			&Assign{Targets: []string{"_"}, Values: []Expr{room}, At: at},
		), nil
	case "WriteByte":
		add(v, t.written(call, method))
		return out, []Expr{none()}
	case "WriteString", "WriteRune", "Write":
		x := t.written(call, method)
		if takes(0) {
			x = held(x)
		}
		add(v, x)
		results = []Expr{nil, none()}
		if takes(0) {
			results[0] = length(0, x)
		}
		return out, results
	case "Fprintf":
		// What is written is what Sprintf gives, all at once.
		x := t.sprintf(call, "fmt.Fprintf", 1)
		if takes(0) {
			x = held(x)
		}
		add(v, x)
		results = []Expr{nil, none()}
		if takes(0) {
			results[0] = length(0, x)
		}
		return out, results
	case "WriteTo":
		to := t.writtenTo(call.Args[0])
		moved := held(t.bufferRead(v, at))
		add(to, moved)
		out = append(out, t.setBuffer(call.Pos(), v, &Lit{T: stringType, At: at}))
		results = []Expr{nil, none()}
		if takes(0) {
			results[0] = length(0, moved)
		}
		return out, results
	}
	t.reject(call.Pos(), "the results of %s on a buffer are not read", method)
	return nil, nil
}

// bufferStmt reads a statement that is a call of a method of a buffer.
func (t *fn) bufferStmt(e ast.Expr) ([]Stmt, bool) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	v, method, ok := t.bufferCall(call)
	if !ok {
		return nil, false
	}
	if method == "Len" || method == "String" {
		t.reject(call.Pos(), "a statement that is only an expression is not read")
	}
	out, _ := t.bufferEffect(call, v, method, nil)
	return out, true
}

// bufferAssign reads an assignment that makes a buffer, or the []byte one is
// made of, or takes the results of a write to one.
func (t *fn) bufferAssign(lhs, rhs []ast.Expr, at Pos) ([]Stmt, bool) {
	if t.buffers == nil {
		return nil, false
	}
	if len(lhs) == 1 && len(rhs) == 1 {
		if id, ok := lhs[0].(*ast.Ident); ok {
			if v, ok := t.p.info.Defs[id].(*types.Var); ok {
				if _, isBuffer := t.buffers[v]; isBuffer {
					return t.makeBuffer(v, rhs[0]), true
				}
				if t.bufMakes[v] {
					return t.makeRoom(rhs[0]), true
				}
			}
		}
	}
	if len(rhs) != 1 {
		return nil, false
	}
	call, ok := ast.Unparen(rhs[0]).(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	v, method, ok := t.bufferCall(call)
	if !ok || method == "Len" || method == "String" {
		return nil, false
	}
	taken := make([]bool, len(lhs))
	for i, l := range lhs {
		taken[i] = !blank(l)
	}
	out, results := t.bufferEffect(call, v, method, taken)
	if len(results) != len(lhs) {
		t.reject(call.Pos(), "the results of %s on a buffer are not read", method)
	}
	for i, l := range lhs {
		if taken[i] {
			out = append(out, &Assign{Targets: []string{t.target(l)}, Values: []Expr{results[i]}, At: at})
		}
	}
	return out, true
}

// bufferSpec is bufferAssign of a var declaration.
func (t *fn) bufferSpec(vs *ast.ValueSpec, at Pos) ([]Stmt, bool) {
	if t.buffers == nil {
		return nil, false
	}
	if len(vs.Values) == 0 {
		var out []Stmt
		for i, n := range vs.Names {
			v, _ := t.p.info.Defs[n].(*types.Var)
			if _, isBuffer := t.buffers[v]; !isBuffer {
				if i > 0 {
					t.reject(n.Pos(), "this declaration is not read")
				}
				return nil, false
			}
			out = append(out, t.setBuffer(n.Pos(), v, &Lit{T: stringType, At: at}))
		}
		return out, true
	}
	lhs := make([]ast.Expr, len(vs.Names))
	for i, n := range vs.Names {
		lhs[i] = n
	}
	return t.bufferAssign(lhs, vs.Values, at)
}

// makeBuffer reads the declaration of the buffer v as e, which bufferInit has
// seen.
func (t *fn) makeBuffer(v *types.Var, e ast.Expr) []Stmt {
	var out []Stmt
	var from Expr = &Lit{T: stringType, At: t.pos(e.Pos())}
	if call, ok := ast.Unparen(e).(*ast.CallExpr); ok {
		switch t.stdName(call.Fun) {
		case "bytes.NewBufferString":
			from = t.expr(call.Args[0])
		case "bytes.NewBuffer":
			if t.emptyBytes(call.Args[0]) {
				out = t.makeRoom(call.Args[0])
			}
		}
	}
	return append(out, t.setBuffer(e.Pos(), v, from))
}

// makeRoom reads make([]byte, 0, n), what a buffer is made of: nothing that is
// read tells what room it has, so it is only what Go panics on.
func (t *fn) makeRoom(e ast.Expr) []Stmt {
	call := ast.Unparen(e).(*ast.CallExpr)
	at := t.pos(call.Pos())
	byteT := Type{Kind: Int, Bits: 8, Go: "byte"}
	m := &Make{
		N: t.expr(call.Args[1]), Zero: zeroOf(byteT, at),
		T: Type{Kind: SliceKind, Go: "[]byte", Elem: &byteT}, Max: t.r.maxMake(types.Typ[types.Uint8]), Most: t.r.mostMake(types.Typ[types.Uint8]), At: at,
	}
	if len(call.Args) == 3 {
		m.Cap = t.expr(call.Args[2])
	}
	return []Stmt{&Assign{Targets: []string{"_"}, Values: []Expr{m}, At: at}}
}
