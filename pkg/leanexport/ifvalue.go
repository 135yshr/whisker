package leanexport

import (
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/token"
)

// An `if` whose value is used (bound to a name, the body of a match arm, an
// operand, an argument) is Lean's `if c then a else b`, a term. What can stop
// in a branch stops only where the branch is taken: each branch then is a term
// of an Except, and what the if gives is bound with ←, as of a match. The arm
// of a match that is a block is written as a branch is.

// ifBranch is one branch of an if that gives a value, or an arm of a match
// that is a block: the bindings of its block, in order, and the value it ends
// in, each with what it does first.
type ifBranch struct {
	lets      []branchLet
	pre       []step
	term, typ string
	value     ast.Expr
}

// branchLet is a binding of a branch: `let binder := val` after pre. A value
// discarded has no binder, and is read for what in it can stop.
type branchLet struct {
	pre         []step
	binder, val string
}

// ifValue writes an if that gives a value.
func (t *fnTranslator) ifValue(e *ast.IfStmt, parent int) (term, typ string, bad *unsupported) {
	if len(e.ElseBody) == 0 {
		return "", "", unsup("an if without else, used as a value, is not written")
	}
	cond, ct, err := t.expr(e.Condition, 0)
	if err != nil {
		return "", "", err
	}
	if cerr := t.boolCond(e.Condition, ct); cerr != nil {
		return "", "", cerr
	}
	then, err := t.ifBranch(e.Body, "an if with a branch")
	if err != nil {
		return "", "", err
	}
	other, err := t.ifBranch(e.ElseBody, "an if with a branch")
	if err != nil {
		return "", "", err
	}
	if berr := t.branchesAgree(e, then, other); berr != nil {
		return "", "", berr
	}
	typ = t.typeOf(e)
	if typ == "" {
		if typ = then.typ; typ == "" {
			typ = other.typ
		}
	}
	if then.stops() || other.stops() {
		m := t.st.branch(cond, then.except(t.st), other.except(t.st))
		return t.bindValue(m, typ, e), typ, nil
	}
	a, b := then.written(t.st), other.written(t.st)
	out := "if " + cond + " then " + a + " else " + b
	if strings.Contains(out, "\n") {
		// In a `do`, an `else` left of its `if` closes the `if` before it, so
		// the lines after the first are moved in.
		out = "(if " + cond + " then\n" + indent(indent(a)) + "\n  else\n" + indent(indent(b)) + ")"
	} else if parent > 0 {
		out = "(" + out + ")"
	}
	// Numerals alone say no type, and would be Nat's to Lean. Where the if
	// stands by itself, what it stands in says the type, as of a numeral.
	if then.typ == "" && other.typ == "" {
		if parent == 0 {
			return out, "", nil
		}
		if typ != "" {
			out = "(" + out + " : " + typ + ")"
		}
	}
	return out, typ, nil
}

// blockValue writes a block that is the arm of a match, which is a value.
func (t *fnTranslator) blockValue(e *ast.BlockExpr, parent int) (term, typ string, bad *unsupported) {
	if ast.ContainsReturn(e.Stmts) {
		// No program writes a return: only a `?` makes one, of a match whose
		// arm holds what follows the `?`.
		return "", "", unsup("it uses ?, which is not written yet")
	}
	b, bad := t.ifBranch(e.Stmts, "a match with an arm")
	if bad != nil {
		return "", "", bad
	}
	if b.stops() {
		return t.bindValue(b.except(t.st), b.typ, e), b.typ, nil
	}
	term = b.written(t.st)
	if len(b.lets) > 0 || parent > 0 && topLevelSpace(term) {
		term = "(" + term + ")"
	}
	return term, b.typ, nil
}

// valueOf answers the expression a block gives, and any other itself.
func valueOf(x ast.Expr) ast.Expr {
	if b, ok := x.(*ast.BlockExpr); ok && len(b.Stmts) > 0 {
		if last, ok := b.Stmts[len(b.Stmts)-1].(*ast.ExprStmt); ok {
			return valueOf(last.Expr)
		}
	}
	return x
}

// withType is term, which e is written as where nothing tells Lean its type (the
// subject of a match, what is taken apart), with its type said where Lean
// would find another: see holdsOrder and numerals. In a contract, whose text a
// proof file records, one numeral is left to what it meets.
func (t *fnTranslator) withType(e ast.Expr, term string) string {
	n := numerals(e)
	if !holdsOrder(e) && (n == 0 || n == 1 && t.st.oneLine) {
		return term
	}
	if ty := t.typeOf(e); ty != "" {
		return "(" + term + " : " + ty + ")"
	}
	return term
}

// holdsOrder reports whether e is written as a proposition of Lean's, or as a
// tuple with one: `<` and the like are propositions, which become Bools only
// where Lean knows that one is due.
func holdsOrder(e ast.Expr) bool {
	switch e := valueOf(e).(type) {
	case *ast.BinaryExpr:
		return slices.Contains([]token.TokenType{token.LT, token.GT, token.LTE, token.GTE}, e.Op)
	case *ast.TupleLit:
		return slices.ContainsFunc(e.Elems, holdsOrder)
	case *ast.IfStmt:
		return holdsOrder(&ast.BlockExpr{Stmts: e.Body}) || holdsOrder(&ast.BlockExpr{Stmts: e.ElseBody})
	case *ast.MatchExpr:
		return slices.ContainsFunc(e.Arms, func(a ast.MatchArm) bool { return holdsOrder(a.Body) })
	}
	return false
}

// numerals counts the elements of the tuple e gives first, at any depth, that are written
// as numerals alone, which Lean takes for Nats.
func numerals(e ast.Expr) int {
	tuple, ok := firstValue(e).(*ast.TupleLit)
	if !ok {
		return 0
	}
	n := 0
	for _, el := range tuple.Elems {
		n += numerals(el)
		if _, ok := firstValue(el).(*ast.IntLit); ok {
			n++
		}
	}
	return n
}

// firstValue is the first of the values e can give, as they are written: that
// of an if's first branch, and of a match's first arm. It is where Lean looks
// first for the type of the whole.
func firstValue(e ast.Expr) ast.Expr {
	switch v := valueOf(e).(type) {
	case *ast.IfStmt:
		return firstValue(&ast.BlockExpr{Stmts: v.Body})
	case *ast.MatchExpr:
		if len(v.Arms) > 0 {
			return firstValue(v.Arms[0].Body)
		}
		return v
	default:
		return v
	}
}

// bindValue adds a binding of m, a term of an Except that gives what e does,
// and answers its name. On the one line of a contract the binding is a
// function given what m does, whose type Lean finds on its own: m's is said
// where the first value it can give would mislead Lean. That is a proposition,
// or a numeral with an index after it, which has Lean settle on a Nat.
func (t *fnTranslator) bindValue(m, typ string, e ast.Expr) string {
	n := t.st.bind(m, typ)
	if t.bound == nil {
		t.bound, t.misleads = map[ast.Expr]bool{}, map[ast.Expr]bool{}
	}
	t.bound[valueOf(e)] = true
	if typ != "" && t.misled(m, e) {
		t.st.pre[len(t.st.pre)-1].of = t.e.defect
		t.misleads[e] = true
	}
	return n
}

// misled reports whether Lean would find another type than its own for m, a
// term of an Except that gives what e does.
func (t *fnTranslator) misled(m string, e ast.Expr) bool {
	first := firstValue(e)
	return holdsOrder(first) || t.misleads[first] || strings.Contains(m, "]? with") && t.numeralFirst(e, true)
}

// numeralFirst reports whether the first value of e is a numeral, or a tuple
// with one. Of a match that cannot stop, unless it is outer, Lean finds the
// type by looking at every arm.
func (t *fnTranslator) numeralFirst(e ast.Expr, outer bool) bool {
	switch v := valueOf(e).(type) {
	case *ast.IntLit:
		return true
	case *ast.TupleLit:
		return numerals(v) > 0
	case *ast.IfStmt:
		return t.numeralFirst(&ast.BlockExpr{Stmts: v.Body}, false)
	case *ast.MatchExpr:
		return (outer || t.bound[v]) && len(v.Arms) > 0 && t.numeralFirst(v.Arms[0].Body, false)
	}
	return false
}

// ifBranch writes the statements of a branch: bindings, and then its value.
// what says in a reason what has the branch.
func (t *fnTranslator) ifBranch(stmts []ast.Stmt, what string) (b ifBranch, bad *unsupported) {
	var last *ast.ExprStmt
	if n := len(stmts); n > 0 {
		last, _ = stmts[n-1].(*ast.ExprStmt)
	}
	if last == nil {
		return b, unsup("%s that does not end in a value is not written", what)
	}
	var restores []func()
	defer func() {
		for i := len(restores) - 1; i >= 0; i-- {
			restores[i]()
		}
	}()
	for _, stmt := range stmts[:len(stmts)-1] {
		var l branchLet
		var vt string
		switch s := stmt.(type) {
		case *ast.VarStmt:
			l.pre = t.st.aside(func() { l.val, vt, bad = t.expr(s.Value, 0) })
			if bad != nil {
				return b, bad
			}
			if s.Name != "_" {
				if vt, bad = t.bindingType(s, vt); bad != nil {
					return b, bad
				}
				restores = append(restores, t.bind([]boundVar{{s.Name, vt}}))
				l.binder = varName(s.Name)
				if vt != "" {
					l.binder += " : " + vt
				}
			}
		case *ast.DestructStmt:
			l.pre = t.st.aside(func() { l.val, _, bad = t.expr(s.Value, 0) })
			if bad != nil {
				return b, bad
			}
			l.val = t.withType(s.Value, l.val)
			pat, binds, err := t.leanPattern(s.Pattern, t.e.info.ExprTypes[s.Value], false)
			if err != nil {
				return b, err
			}
			restores = append(restores, t.bind(binds))
			l.binder = pat
		default:
			return b, unsup("%s that has a statement other than a binding before its value is not written yet", what)
		}
		b.lets = append(b.lets, l)
	}
	b.value = last.Expr
	parent := 1
	if _, elseIf := last.Expr.(*ast.IfStmt); elseIf {
		parent = 0
	}
	b.pre = t.st.aside(func() { b.term, b.typ, bad = t.expr(last.Expr, parent) })
	return b, bad
}

// branchesAgree says why the branches of e are not of one type, or nil: only
// in a function that uses a dict.
func (t *fnTranslator) branchesAgree(e *ast.IfStmt, a, b ifBranch) *unsupported {
	if !t.dicts {
		return nil
	}
	l, r := litType(a.value, a.typ), litType(b.value, b.typ)
	if l != "" && r != "" && l != r {
		return unsup("the branches of an if are not of one type")
	}
	of := l
	if of == "" {
		of = r
	}
	unknown := t.untyped(e) || t.untyped(a.value) || t.untyped(b.value)
	if unknown && (l == "" && !t.polymorphic(a.value, of) || r == "" && !t.polymorphic(b.value, of)) {
		return unsup("the branches of an if are not known to be of one type")
	}
	return nil
}

// stops reports whether anything in the branch can stop.
func (b ifBranch) stops() bool {
	for _, l := range b.lets {
		if len(l.pre) > 0 {
			return true
		}
	}
	return len(b.pre) > 0
}

// written is a branch that cannot stop, as a term.
func (b ifBranch) written(s *steps) string {
	var out strings.Builder
	for _, l := range b.lets {
		if l.binder != "" {
			out.WriteString(s.letIn(l.binder, indentAfterFirst(l.val)))
		}
	}
	if out.Len() > 0 && !s.oneLine {
		return out.String() + afterLet(b.term)
	}
	return out.String() + b.term
}

// except is the branch as a term of an Except.
func (b ifBranch) except(s *steps) string {
	if len(b.lets) == 0 {
		return s.monadic(b.pre, b.term)
	}
	if s.oneLine {
		out := s.monadic(b.pre, b.term)
		for i := len(b.lets) - 1; i >= 0; i-- {
			l := b.lets[i]
			if l.binder != "" {
				out = s.letIn(l.binder, l.val) + out
			}
			out = s.wrap(l.pre, out)
		}
		return out
	}
	var out strings.Builder
	for _, l := range b.lets {
		out.WriteString(s.lines(l.pre))
		if l.binder != "" {
			out.WriteString(s.letIn(l.binder, indentAfterFirst(l.val)))
		}
	}
	return "do\n" + indent(out.String()+s.finish(b.pre, b.term))
}

// shown writes an expression as a reason names it: as ast.ExprString does, or,
// where that leaves a part out as `…`, as the program writes it.
func shown(e ast.Expr) string {
	if s := ast.ExprString(e); !strings.Contains(s, "…") {
		return s
	}
	return source(e, 0)
}
