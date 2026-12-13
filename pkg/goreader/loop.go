package goreader

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math/big"
)

// searchLoop says what a loop that is read is.
const searchLoop = "a loop is read only as a search, for i := a; i < b; i++ { ... } or for i := range n, whose body assigns nothing declared outside it and may return"

// forStmt reads `for i := a; i < b; i++ { ... }`: i is declared by the loop
// and assigned by nothing but its post statement, b does not read i, and the
// body is read as a search (see For).
func (t *fn) forStmt(s *ast.ForStmt) *For {
	if t.loop != nil {
		t.reject(s.Pos(), "a loop inside a loop is not read")
	}
	if s.Init == nil && s.Post == nil {
		if s.Cond == nil {
			t.reject(s.Pos(), "a loop without a condition is not read: %s", searchLoop)
		}
		t.reject(s.Pos(), "a loop with only a condition is not read: %s", searchLoop)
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
	to := t.expr(cond.Y)
	return t.loopBody(s.Pos(), t.name(obj), vt, from, to, s.Body)
}

// rangeStmt reads `for i := range n` with n an integer, which is
// `for i := 0; i < n; i++`. A range over anything else is not read: over a
// string it yields runes, which are not read.
func (t *fn) rangeStmt(s *ast.RangeStmt) *For {
	if t.loop != nil {
		t.reject(s.Pos(), "a loop inside a loop is not read")
	}
	xt := t.p.info.TypeOf(s.X)
	if b, ok := xt.Underlying().(*types.Basic); ok && b.Info()&types.IsString != 0 {
		t.reject(s.Pos(), "a range over a string is not read: it yields runes; write for i := 0; i < len(s); i++ to read its bytes")
	}
	if b, ok := xt.Underlying().(*types.Basic); !ok || b.Info()&types.IsInteger == 0 {
		t.reject(s.Pos(), "a range over anything but an integer is not read: %s", searchLoop)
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
	return t.loopBody(s.Pos(), name, vt, &Lit{Int: new(big.Int), T: vt, At: at}, to, s.Body)
}

// loopBody reads the body of a loop as a search.
func (t *fn) loopBody(pos token.Pos, name string, vt Type, from, to Expr, body *ast.BlockStmt) *For {
	t.loop = body
	stmts := t.block(body.List)
	t.loop = nil
	t.f.Loops = true
	return &For{Var: name, VarType: vt, From: from, To: to, Body: stmts, At: t.pos(pos)}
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
