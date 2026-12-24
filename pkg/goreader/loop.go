package goreader

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"math/big"
	"slices"
)

// searchLoop says what a loop that is read is.
const searchLoop = "a loop is read only as for i := a; i < b; i++ { ... }, for i := range n, for i, x := range xs, for cond { ... } or for { ... }, whose body may return or assign variables declared outside it"

// forStmt reads `for i := a; i < b; i++ { ... }`: i is declared by the loop
// and assigned by nothing but its post statement, b does not read i, and the
// body is read as a search or a fold (see For). A loop with only a condition,
// or with none, is a While (see whileStmt).
func (t *fn) forStmt(s *ast.ForStmt) Stmt {
	if s.Init == nil && s.Post == nil {
		return t.whileStmt(s)
	}
	init, ok := s.Init.(*ast.AssignStmt)
	if !ok || init.Tok != token.DEFINE || len(init.Lhs) != 1 || len(init.Rhs) != 1 {
		t.reject(s.Pos(), "this loop is not read: %s", searchLoop)
	}
	id, _ := init.Lhs[0].(*ast.Ident)
	obj, _ := t.p.info.Defs[id].(*types.Var)
	if obj == nil {
		t.reject(s.Pos(), "this loop is not read: %s", searchLoop)
	}
	if s.Cond == nil {
		t.reject(s.Pos(), "a loop without a condition is not read: %s", searchLoop)
	}
	cond, ok := ast.Unparen(s.Cond).(*ast.BinaryExpr)
	if !ok || cond.Op != token.LSS || !t.isVar(cond.X, obj) || t.reads(cond.Y, obj) {
		t.reject(s.Cond.Pos(), "a loop whose condition is not %s < a bound that does not change is not read: %s", id.Name, searchLoop)
	}
	if !t.increments(s.Post, obj) {
		t.reject(s.Pos(), "a loop whose post statement is not %s++ is not read: %s", id.Name, searchLoop)
	}
	vt := t.convert(id.Pos(), obj.Type())
	if vt.Kind != Int && vt.Kind != UInt {
		t.reject(id.Pos(), "a loop over anything but an integer is not read")
	}
	// The bounds are read before the loop's variable is named.
	from := t.expr(init.Rhs[0])
	t.noCalls = true
	to := t.expr(cond.Y)
	t.noCalls = false
	loop, assigned := t.loopBody(s.Pos(), t.name(obj), vt, from, to, s.Body, nil)
	// Go reads the bound again before each iteration, where it is read once:
	// a body that assigns what it reads would change it.
	for _, v := range assigned {
		if t.reads(cond.Y, v) {
			t.reject(s.Cond.Pos(), "a loop whose bound reads %s, which its body assigns, is not read: %s", v.Name(), searchLoop)
		}
	}
	return loop
}

// whileStmt reads `for cond { ... }`, outside any loop: cond is read in the
// loop, as its body is, since Go works it out before each iteration. `for {
// ... }` is read as `for true { ... }`, which only a return, a panic or a
// break ends.
func (t *fn) whileStmt(s *ast.ForStmt) *While {
	if t.loop != nil {
		if s.Cond == nil {
			t.reject(s.Pos(), "a loop without a condition inside a loop is not read: %s", searchLoop)
		}
		t.reject(s.Pos(), "a loop with only a condition inside a loop is not read: %s", searchLoop)
	}
	visible := t.visible(s.Pos())
	var cond Expr
	stmts, accs, strs, _ := t.inLoop(s.Pos(), s.Body, func() []Stmt {
		if s.Cond == nil {
			cond = &Lit{Bool: true, T: Type{Kind: Bool, Go: "bool"}, At: t.pos(s.Pos())}
		} else {
			cond = t.expr(s.Cond)
		}
		return t.block(s.Body.List)
	})
	return &While{Cond: cond, NoCond: s.Cond == nil, Body: stmts, Accs: accs, Strings: strs, At: t.pos(s.Pos()), Visible: visible}
}

// visible are the variables of the function read so far that are in scope at
// pos, by their Go names in order, the innermost of each name.
func (t *fn) visible(pos token.Pos) []Visible {
	inner := map[string]*types.Var{}
	for v := range t.names {
		if _, isIface := t.ifaces[v]; isIface {
			// No invariant names an interface.
			continue
		}
		scope := v.Parent()
		if v.Pos() >= pos || scope == nil || !scope.Contains(pos) {
			continue
		}
		if w, ok := inner[v.Name()]; !ok || v.Pos() > w.Pos() {
			inner[v.Name()] = v
		}
	}
	out := make([]Visible, 0, len(inner))
	for _, name := range slices.Sorted(maps.Keys(inner)) {
		v := inner[name]
		out = append(out, Visible{Go: name, Name: t.names[v], Var: v})
	}
	return out
}

// rangeStmt reads `for i := range n` with n an integer, which is
// `for i := 0; i < n; i++`; `for i, x := range xs` with xs a slice, which is
// xs held once, then `for i := 0; i < len(xs); i++ { x := xs[i]; ... }`; and
// `for _, r := range s` with s a string, which is the same over []rune(s): Go
// decodes s as []rune does. The byte offset such a range gives is not read. A
// range over anything else is not read.
func (t *fn) rangeStmt(s *ast.RangeStmt) []Stmt {
	xt := t.p.info.TypeOf(s.X)
	if b, ok := xt.Underlying().(*types.Basic); ok && b.Info()&types.IsString != 0 {
		if !blank(s.Key) {
			t.reject(s.Pos(), "the byte offset a range over a string gives is not read: write for _, r := range s for its runes, or for i := 0; i < len(s); i++ for its bytes")
		}
		x := t.expr(s.X)
		rs := t.convert(s.Pos(), types.NewSlice(types.Universe.Lookup("rune").Type()))
		return t.rangeSlice(s, &Runes{X: x, T: rs, At: t.pos(s.Pos())})
	}
	if _, ok := xt.Underlying().(*types.Array); ok {
		if elemHoldsString(xt) {
			t.rangeStrings = true
		}
		// Go ranges over a copy of the array, as over the value read here.
		return t.rangeSlice(s, t.expr(s.X))
	}
	if _, ok := xt.Underlying().(*types.Slice); ok {
		if elemHoldsString(xt) {
			t.rangeStrings = true
		}
		return t.rangeSlice(s, t.expr(s.X))
	}
	if _, ok := xt.Underlying().(*types.Map); ok {
		t.reject(s.Pos(), "a range over a map is not read: Go visits its keys in an order of its own")
	}
	if b, ok := xt.Underlying().(*types.Basic); !ok || b.Info()&types.IsInteger == 0 {
		t.refusedStd(s.X)
		t.reject(s.Pos(), "a range over anything but an integer or a slice is not read: %s", searchLoop)
	}
	if s.Value != nil || (s.Key != nil && s.Tok != token.DEFINE) {
		t.reject(s.Pos(), "this loop is not read: %s", searchLoop)
	}
	to := t.expr(s.X)
	vt := to.Type()
	name := "_"
	if id, ok := s.Key.(*ast.Ident); ok && id.Name != "_" {
		obj, _ := t.p.info.Defs[id].(*types.Var)
		if obj == nil {
			t.reject(s.Pos(), "this loop is not read: %s", searchLoop)
		}
		vt = t.convert(id.Pos(), obj.Type())
		name = t.name(obj)
	}
	at := t.pos(s.Pos())
	loop, _ := t.loopBody(s.Pos(), name, vt, &Lit{Int: new(big.Int), T: vt, At: at}, to, s.Body, nil)
	return []Stmt{loop}
}

// rangeSlice reads `for i, x := range xs` over a slice, xs as read. xs is evaluated once,
// before the loop, into a variable of its own; the loop runs i from 0 up to
// its length, and x is its element at i.
func (t *fn) rangeSlice(s *ast.RangeStmt, xs Expr) []Stmt {
	if s.Tok != token.DEFINE && (!blank(s.Key) || !blank(s.Value)) {
		t.reject(s.Pos(), "a range that assigns variables declared outside it is not read: %s", searchLoop)
	}
	at := t.pos(s.Pos())
	t.temps++
	// range is a keyword, so no variable has a name that starts so.
	held := fmt.Sprintf("range#%d", t.temps)
	hold := &Assign{Targets: []string{held}, Values: []Expr{xs}, At: at}
	xv := &Var{Name: held, T: xs.Type(), At: at}
	intT := t.convert(s.Pos(), types.Typ[types.Int])
	index := held + ".i"
	if !blank(s.Key) {
		index = t.loopVar(s, s.Key.(*ast.Ident))
	}
	if blank(s.Value) && xs.Type().Kind == ArrayKind {
		// Of an array, with no element read, the loop runs up to its length.
		// Where no second variable is written, Go evaluates the array only as
		// len(a) does (For statements, in the language): not at all where it
		// holds no call, so that an index out of range in it stops nothing,
		// and all of it, the index too, where it holds one. A second variable
		// that is _ is written, and all of the array is evaluated.
		var to Expr = &Lit{Int: big.NewInt(int64(xs.Type().Len)), T: intT, At: at}
		if s.Value != nil || t.hasCall(s.X) {
			to = &Len{X: xs, T: intT, At: at}
		}
		loop, _ := t.loopBody(s.Pos(), index, intT, &Lit{Int: new(big.Int), T: intT, At: at}, to, s.Body, nil)
		return []Stmt{loop}
	}
	var head []Stmt
	if !blank(s.Value) {
		id := s.Value.(*ast.Ident)
		obj, _ := t.p.info.Defs[id].(*types.Var)
		if obj == nil {
			t.reject(s.Pos(), "this loop is not read: %s", searchLoop)
		}
		et := t.convert(id.Pos(), obj.Type())
		head = []Stmt{&Assign{
			Targets: []string{t.name(obj)},
			Values:  []Expr{&Index{X: xv, I: &Var{Name: index, T: intT, At: at}, T: et, At: at}},
			At:      at,
		}}
	}
	to := &Len{X: xv, T: intT, At: at}
	// range reads xs once, as it is read here (it is held), so a body that
	// assigns it does not change the loop.
	loop, _ := t.loopBody(s.Pos(), index, intT, &Lit{Int: new(big.Int), T: intT, At: at}, to, s.Body, head)
	return []Stmt{hold, loop}
}

// hasCall reports whether e holds a call that is not a constant, or a receive:
// what makes len of an array that e is no constant. A conversion is not a
// call, and nothing under a constant is evaluated.
func (t *fn) hasCall(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		x, ok := n.(ast.Expr)
		if !ok {
			return !found
		}
		if t.p.info.Types[x].Value != nil {
			return false
		}
		switch x := x.(type) {
		case *ast.CallExpr:
			found = found || !t.p.info.Types[x.Fun].IsType()
		case *ast.UnaryExpr:
			found = found || x.Op == token.ARROW
		case *ast.FuncLit:
			return false
		}
		return !found
	})
	return found
}

// blank reports whether e is left out or is _.
func blank(e ast.Expr) bool {
	if e == nil {
		return true
	}
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "_"
}

// loopVar names the variable a range declares.
func (t *fn) loopVar(s *ast.RangeStmt, id *ast.Ident) string {
	obj, _ := t.p.info.Defs[id].(*types.Var)
	if obj == nil {
		t.reject(s.Pos(), "this loop is not read: %s", searchLoop)
	}
	return t.name(obj)
}

// loopFrame is a loop being read that the one being read is inside of: what
// fn's loop, loopAt, accs, accVars and stringsRead hold of it.
type loopFrame struct {
	body        *ast.BlockStmt
	at          token.Pos
	accs        []string
	accVars     []*types.Var
	stringsRead bool
	switches    int
}

// loopBody reads the body of a loop, a search or a fold (see For); head comes
// before it in each iteration. It answers the loop and the variables declared
// outside it that the body assigns. In a loop, those declared outside that one
// too are what it assigns as well.
func (t *fn) loopBody(pos token.Pos, name string, vt Type, from, to Expr, body *ast.BlockStmt, head []Stmt) (*For, []*types.Var) {
	stmts, accs, strs, vars := t.inLoop(pos, body, func() []Stmt { return t.appendBlock(head, body.List) })
	return &For{Var: name, VarType: vt, From: from, To: to, Body: stmts, Accs: accs, Strings: strs, At: t.pos(pos)}, vars
}

// inLoop reads, with read, the loop at pos whose body is body, and answers
// what read gives, the variables declared outside the loop that it assigns, by
// name and as objects, and whether it reads an element of a slice that is or
// holds a string.
func (t *fn) inLoop(pos token.Pos, body *ast.BlockStmt, read func() []Stmt) (stmts []Stmt, accNames []string, strs bool, accVars []*types.Var) {
	if t.loop != nil {
		t.outer = append(t.outer, loopFrame{t.loop, t.loopAt, t.accs, t.accVars, t.stringsRead, t.switches})
	}
	outside := t.switches
	t.loop, t.loopAt, t.accs, t.accVars, t.stringsRead, t.switches = body, pos, nil, nil, t.rangeStrings, 0
	t.rangeStrings = false
	stmts = read()
	accNames, accVars, strs = t.accs, t.accVars, t.stringsRead
	t.loop, t.accs, t.accVars, t.stringsRead, t.switches = nil, nil, nil, false, outside
	if n := len(t.outer); n > 0 {
		l := t.outer[n-1]
		t.outer = t.outer[:n-1]
		t.loop, t.loopAt, t.accs, t.accVars, t.stringsRead, t.switches = l.body, l.at, l.accs, l.accVars, l.stringsRead || strs, l.switches
		for i, v := range accVars {
			t.carry(v, accNames[i])
		}
	}
	t.f.Loops = true
	return stmts, accNames, strs, accVars
}

// isVar reports whether e is the variable v.
func (t *fn) isVar(e ast.Expr, v *types.Var) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	return ok && t.p.info.Uses[id] == v
}

// reads reports whether e reads the variable v.
func (t *fn) reads(e ast.Expr, v *types.Var) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && t.p.info.Uses[id] == v {
			found = true
		}
		return !found
	})
	return found
}

// increments reports whether s is v++ or v += 1.
func (t *fn) increments(s ast.Stmt, v *types.Var) bool {
	switch s := s.(type) {
	case *ast.IncDecStmt:
		return s.Tok == token.INC && t.isVar(s.X, v)
	case *ast.AssignStmt:
		if s.Tok != token.ADD_ASSIGN || len(s.Lhs) != 1 || len(s.Rhs) != 1 || !t.isVar(s.Lhs[0], v) {
			return false
		}
		tv := t.p.info.Types[s.Rhs[0]]
		if tv.Value == nil {
			return false
		}
		one, exact := constant.Int64Val(constant.ToInt(tv.Value))
		return exact && one == 1
	}
	return false
}

// branch reads break and continue, without a label, in the body of a loop and
// not in a switch inside it: a break there leaves the switch.
func (t *fn) branch(s *ast.BranchStmt) Stmt {
	at := t.pos(s.Pos())
	if s.Tok != token.BREAK && s.Tok != token.CONTINUE {
		t.reject(s.Pos(), "%s is not read", s.Tok)
	}
	if s.Label != nil {
		t.reject(s.Pos(), "%s with a label is not read", s.Tok)
	}
	if s.Tok == token.BREAK && t.switches > 0 {
		t.reject(s.Pos(), "break in a switch is not read")
	}
	if t.loop == nil {
		t.reject(s.Pos(), "%s is not read", s.Tok)
	}
	if s.Tok == token.BREAK {
		return &Break{At: at}
	}
	return &Continue{At: at}
}
