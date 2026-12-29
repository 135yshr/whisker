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
const searchLoop = "a loop is read only as for init; cond; post { ... }, for i := range n, or for i, x := range xs"

// forStmt reads `for init; cond; post { ... }`, any part left out. One that is
// `for i := a; i < b; i++ { ... }`, with nothing in the body changing i or what
// b reads, is a For, whose body is read as a search or a fold; to is what a
// break or a continue in the body may name. Any other is a While (see
// whileStmt).
func (t *fn) forStmt(s *ast.ForStmt, to *jumpTarget) []Stmt {
	id, obj, bound := t.counted(s)
	if obj == nil {
		return t.whileStmt(s, to)
	}
	vt := t.convert(id.Pos(), obj.Type())
	// The bounds are read before the loop's variable is named.
	from := t.expr(s.Init.(*ast.AssignStmt).Rhs[0])
	t.noCalls = true
	limit := t.expr(bound)
	t.noCalls = false
	loop, assigned := t.loopBody(s.Pos(), t.name(obj), vt, from, limit, s.Body, nil, nil)
	// Go reads the bound again before each iteration, where it is read once:
	// a body that assigns what it reads would change it. counted has seen that
	// none does.
	for _, v := range assigned {
		if v != nil && t.reads(bound, v) && !t.lengthOnly(bound, v) {
			t.reject(s.Cond.Pos(), "a loop whose bound reads %s, which its body assigns, is not read: %s", v.Name(), searchLoop)
		}
	}
	return []Stmt{loop}
}

// counted answers the index and the bound of a loop that counts: `for i := a;
// i < b; i++ { ... }`, i an integer the loop declares and only its post
// statement changes, and b the same before each iteration. obj is nil for any
// other.
func (t *fn) counted(s *ast.ForStmt) (id *ast.Ident, obj *types.Var, bound ast.Expr) {
	init, ok := s.Init.(*ast.AssignStmt)
	if !ok || init.Tok != token.DEFINE || len(init.Lhs) != 1 || len(init.Rhs) != 1 {
		return nil, nil, nil
	}
	id, _ = init.Lhs[0].(*ast.Ident)
	v, _ := t.p.info.Defs[id].(*types.Var)
	if v == nil || s.Cond == nil {
		return nil, nil, nil
	}
	if b, _ := v.Type().Underlying().(*types.Basic); b == nil || b.Info()&types.IsInteger == 0 {
		return nil, nil, nil
	}
	cond, ok := ast.Unparen(s.Cond).(*ast.BinaryExpr)
	if !ok || cond.Op != token.LSS || !t.isVar(cond.X, v) || t.reads(cond.Y, v) || !t.increments(s.Post, v) {
		return nil, nil, nil
	}
	if t.changes(s.Body, v) != unchanged || !t.steady(cond.Y, s.Body) || t.readsLocalPointer(cond.Y) {
		return nil, nil, nil
	}
	return id, v, cond.Y
}

// whileStmt reads a loop as a While: its init statement before it, cond in
// it, as its body is, since Go works it out before each iteration, and its post
// statement after the body, and before each continue of the loop. A loop
// without a condition is read as `for true { ... }`, which only a return, a
// panic or a break ends.
//
// The variables the init statement declares are, in Go, new at each iteration,
// each a copy of the one before. Nothing that is read keeps one, as no function
// value is read and the address of none is taken, so they are read as variables
// the loop carries.
func (t *fn) whileStmt(s *ast.ForStmt, to *jumpTarget) []Stmt {
	var out []Stmt
	if s.Init != nil {
		out = t.stmt(s.Init)
	}
	visible := t.visible(s.Body.Pos())
	if s.Post != nil {
		to.post = func() []Stmt { return t.stmt(s.Post) }
	}
	var cond Expr
	if s.Init != nil || s.Post != nil || t.loop != nil {
		t.f.Hard = true
	}
	f := &loopFrame{body: s.Body, at: s.Pos(), lowered: true}
	stmts := t.inLoop(f, func() []Stmt {
		if s.Cond == nil {
			cond = &Lit{Bool: true, T: boolType, At: t.pos(s.Pos())}
		} else {
			cond = t.expr(s.Cond)
		}
		body := t.block(s.Body.List)
		if s.Post != nil && runsOn(body) {
			body = append(body, to.post()...)
		}
		return body
	})
	return append(out, &While{Cond: cond, NoCond: s.Cond == nil, Body: stmts, Accs: f.accs, Strings: f.stringsRead, At: t.pos(s.Pos()), Visible: visible})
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
		if _, isBuffer := t.buffers[v]; isBuffer || t.bufMakes[v] || t.through[v] || t.localPtrs[v] != nil || t.funcVars[v] != nil {
			// No invariant names a buffer: the checker has it as Go's type,
			// and it is read as the string of what is written to it.
			continue
		}
		known := t.names[v]
		// What a pointer to v has written is under the pointer's name, and
		// v's own holds what it did when its address was taken.
		if s, ok := t.stoodIn[v]; ok && s.from <= pos {
			known = t.names[s.p]
		}
		out = append(out, Visible{Go: name, Name: known, Var: v})
	}
	return out
}

// rangeStmt reads `for i := range n` with n an integer, which is
// `for i := 0; i < n; i++`; `for i, x := range xs` with xs a slice, which is
// xs held once, then `for i := 0; i < len(xs); i++ { x := xs[i]; ... }`; and
// `for _, r := range s` with s a string, which is the same over []rune(s): Go
// decodes s as []rune does, and one that names its index is rangeString. A
// range over anything else is not read.
func (t *fn) rangeStmt(s *ast.RangeStmt) []Stmt {
	xt := t.p.info.TypeOf(s.X)
	if b, ok := xt.Underlying().(*types.Basic); ok && b.Info()&types.IsString != 0 {
		x := t.expr(s.X)
		if !blank(s.Key) {
			return t.rangeString(s, x)
		}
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
	var before, head []Stmt
	if t.readsLocalPointer(s.X) {
		// Held, as what the pointer points at may be assigned in the body.
		t.temps++
		held := fmt.Sprintf("range#%d.to", t.temps)
		at := t.pos(s.Pos())
		before = []Stmt{&Assign{Targets: []string{held}, Values: []Expr{to}, At: at}}
		to = &Var{Name: held, T: vt, At: at}
	}
	own := map[*types.Var]bool{}
	if !blank(s.Key) {
		id := s.Key.(*ast.Ident)
		vt = t.convert(id.Pos(), t.p.info.TypeOf(id))
		t.temps++
		name, head = t.rangeKey(s, id, fmt.Sprintf("range#%d.i", t.temps), vt, own)
	}
	loop, _ := t.loopBody(s.Pos(), name, vt, zeroLit(vt, t.pos(s.Pos())), to, s.Body, head, own)
	return append(before, loop)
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
	var head []Stmt
	own := map[*types.Var]bool{}
	if !blank(s.Key) {
		index, head = t.rangeKey(s, s.Key.(*ast.Ident), index, intT, own)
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
		loop, _ := t.loopBody(s.Pos(), index, intT, zeroLit(intT, at), to, s.Body, head, own)
		return []Stmt{loop}
	}
	if !blank(s.Value) {
		id := s.Value.(*ast.Ident)
		obj, _ := t.p.info.Defs[id].(*types.Var)
		if obj == nil {
			t.reject(s.Pos(), "this loop is not read: %s", searchLoop)
		}
		et := t.convert(id.Pos(), obj.Type())
		if t.changes(s.Body, obj) != unchanged {
			t.f.Hard = true
		}
		own[obj] = true
		head = append(head, &Assign{
			Targets: []string{t.name(obj)},
			Values:  []Expr{&Index{X: xv, I: &Var{Name: index, T: intT, At: at}, T: et, At: at}},
			At:      at,
		})
	}
	to := &Len{X: xv, T: intT, At: at}
	// range reads xs once, as it is read here (it is held), so a body that
	// assigns it does not change the loop.
	loop, _ := t.loopBody(s.Pos(), index, intT, zeroLit(intT, at), to, s.Body, head, own)
	return []Stmt{hold, loop}
}

// rangeString reads `for i, r := range s` over a string s: a loop over
// []rune(s), with s held once, and the byte offset of the next rune, which the
// loop carries and i is at the start of an iteration. A rune takes in s what
// its encoding takes, but for U+FFFD, which is also what a byte that starts no
// encoding is read as, and that takes one byte: which of the two it was, the
// bytes of s at the offset say.
func (t *fn) rangeString(s *ast.RangeStmt, x Expr) []Stmt {
	if s.Tok != token.DEFINE {
		t.reject(s.Pos(), "a range that assigns variables declared outside it is not read: %s", searchLoop)
	}
	at := t.pos(s.Pos())
	t.temps++
	// range is a keyword, so no variable has a name that starts so.
	held := fmt.Sprintf("range#%d", t.temps)
	str, off, index := held+".s", held+".off", held+".i"
	intT := t.convert(s.Pos(), types.Typ[types.Int])
	runeT := t.convert(s.Pos(), types.Universe.Lookup("rune").Type())
	rs := Type{Kind: SliceKind, Go: "[]rune", Elem: &runeT}
	sv := &Var{Name: str, T: x.Type(), At: at}
	rv := &Var{Name: held, T: rs, At: at}
	offv := &Var{Name: off, T: intT, At: at}
	binary := func(op string, x, y Expr, ty Type) Expr { return &Binary{Op: op, X: x, Y: y, T: ty, At: at} }
	before := []Stmt{
		&Assign{Targets: []string{str}, Values: []Expr{x}, At: at},
		&Assign{Targets: []string{held}, Values: []Expr{&Runes{X: sv, T: rs, At: at}}, At: at},
		&Assign{Targets: []string{off}, Values: []Expr{zeroLit(intT, at)}, At: at},
	}
	own := map[*types.Var]bool{}
	key, _ := t.p.info.Defs[s.Key.(*ast.Ident)].(*types.Var)
	if key == nil {
		t.reject(s.Pos(), "this loop is not read: %s", searchLoop)
	}
	own[key] = true
	head := []Stmt{&Assign{Targets: []string{t.name(key)}, Values: []Expr{offv}, At: at}}
	r := &Index{X: rv, I: &Var{Name: index, T: intT, At: at}, T: runeT, At: at}
	if !blank(s.Value) {
		obj, _ := t.p.info.Defs[s.Value.(*ast.Ident)].(*types.Var)
		if obj == nil {
			t.reject(s.Pos(), "this loop is not read: %s", searchLoop)
		}
		own[obj] = true
		head = append(head, &Assign{Targets: []string{t.name(obj)}, Values: []Expr{r}, At: at})
	}
	// The offset moves on before the body, which may leave the iteration.
	head = append(head, &Assign{Targets: []string{off}, Values: []Expr{binary("+", offv, &RuneWidth{X: sv, At: offv, T: intT, Loc: at}, intT)}, At: at})
	t.newForm()
	loop, _ := t.loopBody(s.Pos(), index, intT, zeroLit(intT, at), &Len{X: rv, T: intT, At: at}, s.Body, head, own)
	loop.Accs = append([]string{off}, loop.Accs...)
	return append(before, loop)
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

// rangeKey names the index of a loop over s, whose key is id: id's own name,
// or, where the body changes the key, which changes nothing of the iterations
// to come, hidden, with the assignment to id that starts each iteration, id then
// being in own.
func (t *fn) rangeKey(s *ast.RangeStmt, id *ast.Ident, hidden string, vt Type, own map[*types.Var]bool) (index string, head []Stmt) {
	obj, _ := t.p.info.Defs[id].(*types.Var)
	if obj == nil {
		t.reject(s.Pos(), "this loop is not read: %s", searchLoop)
	}
	if t.changes(s.Body, obj) == unchanged {
		return t.name(obj), nil
	}
	t.f.Hard = true
	own[obj] = true
	at := t.pos(s.Pos())
	return hidden, []Stmt{&Assign{Targets: []string{t.name(obj)}, Values: []Expr{&Var{Name: hidden, T: vt, At: at}}, At: at}}
}

// loopFrame is a loop being read.
type loopFrame struct {
	// body is its body, and at where it starts.
	body *ast.BlockStmt
	at   token.Pos
	// accs are the variables declared outside it that it assigns, by name and
	// as objects, nil for a flag of a jump (see leave).
	accs    []string
	accVars []*types.Var
	// stringsRead is set where it reads an element of a slice that is a string
	// or holds one (see For.Strings).
	stringsRead bool
	// lowered is set for a While, whose init statement comes before it: what
	// that declares is carried, as any variable declared outside it is.
	lowered bool
	// own are the variables the loop declares that each iteration assigns
	// first, which none is given from the one before.
	own map[*types.Var]bool
	// leaves are the jumps that go through it.
	leaves []leave
	// outer is the loop it is inside of, nil for none.
	outer *loopFrame
}

// loopBody reads the body of a loop, a search or a fold (see For); head comes
// before it in each iteration, and assigns own. It answers the loop and the
// variables declared outside it that the body assigns. In a loop, those declared
// outside that one too are what it assigns as well.
func (t *fn) loopBody(pos token.Pos, name string, vt Type, from, to Expr, body *ast.BlockStmt, head []Stmt, own map[*types.Var]bool) (*For, []*types.Var) {
	f := &loopFrame{body: body, at: pos, own: own}
	stmts := t.inLoop(f, func() []Stmt { return t.appendBlock(head, body.List) })
	return &For{Var: name, VarType: vt, From: from, To: to, Body: stmts, Accs: f.accs, Strings: f.stringsRead, At: t.pos(pos)}, f.accVars
}

// inLoop reads, with read, the loop f, and answers what read gives. The jumps
// that go through it are left in t.leaves, for loopStmt.
func (t *fn) inLoop(f *loopFrame, read func() []Stmt) []Stmt {
	f.outer = t.loop
	f.stringsRead = t.rangeStrings
	t.rangeStrings = false
	t.jumps[len(t.jumps)-1].in = f
	t.loop = f
	stmts := read()
	t.loop = f.outer
	if t.loop != nil {
		t.loop.stringsRead = t.loop.stringsRead || f.stringsRead
		for i, v := range f.accVars {
			if v != nil {
				t.carry(v, f.accs[i])
			}
		}
	}
	t.leaves = f.leaves
	t.f.Loops = true
	return stmts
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
