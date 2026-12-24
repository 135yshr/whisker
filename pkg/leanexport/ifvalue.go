package leanexport

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
)

// An `if` with an `else`, or a block, that stands where a value is wanted (a
// binding, an operand, an argument, an arm of a match) is a term of Lean.
// Where nothing in it can stop it is that term itself, `if c then a else b`,
// with a `let` for each binding of a block. Where something can, each branch
// is a term of an Except, a `do` of its own when it does anything before its
// value, and the whole is bound with ← ahead of the term that uses it: so what
// stops in a branch stops only where that branch is taken.

// ifValue writes an `if` used as a value.
func (t *fnTranslator) ifValue(e *ast.IfStmt, parent int) (term, typ string, err *unsupported) {
	if len(e.ElseBody) == 0 {
		return "", "", unsup("an if without else has no value")
	}
	// What the condition does before it is done ahead of the whole `if`.
	cond, ct, err := t.expr(e.Condition, 0)
	if err == nil {
		err = t.boolCond(e.Condition, ct)
	}
	if err != nil {
		return "", "", err
	}
	branches := []ast.Expr{
		&ast.BlockExpr{Token: e.Token, Stmts: e.Body},
		&ast.BlockExpr{Token: e.Token, Stmts: e.ElseBody},
	}
	var arms armBodies
	for _, b := range branches {
		bt, err := arms.add(t, b)
		if err != nil {
			return "", "", err
		}
		if typ == "" {
			typ = bt
		}
	}
	if err := t.valuesAgree("branches", e, branches, &arms); err != nil {
		return "", "", err
	}
	// Literals alone say no type of their own, and would be Nat's to Lean
	// where nothing around them says another.
	untyped := typ == ""
	if untyped {
		typ = t.typeOf(e)
	}
	bodies := arms.written(t)
	if arms.stops() {
		return t.st.bind(t.st.branch(cond, bodies[0], bodies[1]), typ), typ, nil
	}
	out := fmt.Sprintf("if %s then %s else %s", cond, bodies[0], bodies[1])
	switch {
	case untyped && typ != "":
		out = "(" + out + " : " + typ + ")"
	case parent > 0:
		out = "(" + out + ")"
	}
	return out, typ, nil
}

// blockValue writes a block used as a value, which is its last expression.
// What it binds is in scope in it alone: its bindings are inside the
// parentheses of its term, or in a `do` of its own.
func (t *fnTranslator) blockValue(stmts []ast.Stmt, parent int) (term, typ string, err *unsupported) {
	if len(stmts) == 1 {
		if s, ok := stmts[0].(*ast.ExprStmt); ok {
			return t.expr(s.Expr, parent)
		}
	}
	pre := t.st.aside(func() { term, typ, err = t.blockSteps(stmts) })
	if err != nil {
		return "", "", err
	}
	if slices.ContainsFunc(pre, func(s step) bool { return s.let == "" }) {
		return t.st.bind(t.st.monadic(pre, term), typ), typ, nil
	}
	if len(pre) == 0 {
		if parent > 0 {
			term = atom(term)
		}
		return term, typ, nil
	}
	var b strings.Builder
	for _, s := range pre {
		b.WriteString(s.let + "; ")
	}
	return "(" + b.String() + term + ")", typ, nil
}

// errTry is the reason of a block with a return in it: only a `?` makes one,
// whose match has what follows the `?` as the body of its Ok arm.
var errTry = unsup("it uses ?, which is not written yet")

// blockSteps writes the statements of a block that is a value: what each does
// and binds as steps, and the last as the value.
func (t *fnTranslator) blockSteps(stmts []ast.Stmt) (term, typ string, err *unsupported) {
	// What the block binds is out of scope after it.
	outer := t.vars
	t.vars = maps.Clone(outer)
	defer func() { t.vars = outer }()
	for i, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.ExprStmt:
			term, typ, err = t.expr(s.Expr, 0)
			if err != nil {
				return "", "", err
			}
			if i == len(stmts)-1 {
				return term, typ, nil
			}
			// The value of any other is thrown away; what in it can stop
			// is not.
		case *ast.VarStmt:
			v, vt, err := t.binding(s)
			if err != nil {
				return "", "", err
			}
			if s.Name == "_" {
				continue
			}
			t.st.let(letDecl(s.Name, vt, v))
			t.vars[s.Name] = vt
		case *ast.DestructStmt:
			v, _, err := t.expr(s.Value, 0)
			if err != nil {
				return "", "", err
			}
			pat, binds, err := t.leanPattern(s.Pattern, t.e.info.ExprTypes[s.Value], false)
			if err != nil {
				return "", "", err
			}
			t.st.let(fmt.Sprintf("let %s := %s", pat, v))
			t.bind(binds)
		case *ast.IfStmt:
			if !ast.ContainsReturn([]ast.Stmt{s}) {
				return "", "", unsup("a block that gives a value has an if in it whose value is not used, which is not written yet")
			}
			return "", "", errTry
		case *ast.ReturnStmt:
			return "", "", errTry
		default:
			return "", "", unsup("a block that gives a value has a statement (%T) in it that is not supported", stmt)
		}
	}
	return "", "", unsup("a block that gives a value does not end in one")
}

// valueOf answers the expression a block that is a value gives, and any other
// expression itself.
func valueOf(x ast.Expr) ast.Expr {
	b, ok := x.(*ast.BlockExpr)
	if !ok || len(b.Stmts) == 0 {
		return x
	}
	if s, ok := b.Stmts[len(b.Stmts)-1].(*ast.ExprStmt); ok {
		return valueOf(s.Expr)
	}
	return x
}

// letDecl writes the binding of v, of the Lean type typ, "" when unknown, to
// the name n of the program.
func letDecl(n, typ, v string) string {
	if typ != "" {
		return fmt.Sprintf("let %s : %s := %s", name(n), typ, v)
	}
	return fmt.Sprintf("let %s := %s", name(n), v)
}

// binding writes the value a binding gives its name, and answers the Lean type
// of the binding, "" when unknown.
//
// The checker's type is the binding's, not whatever Lean would infer for the
// expression: `1 - 2` is a Nat to Lean unless it is told. A type written on
// the binding comes first, as it says what the value may not
// (`o Option[Int] := None`).
func (t *fnTranslator) binding(s *ast.VarStmt) (v, typ string, err *unsupported) {
	v, typ, err = t.expr(s.Value, 0)
	if err != nil || s.Name == "_" {
		return v, typ, err
	}
	ty, written := t.e.info.BindingTypes[s]
	if !written {
		ty = t.e.info.ExprTypes[s.Value]
	}
	if ty == nil {
		return v, typ, nil
	}
	if lt, why := t.e.leanType(ty); why == "" {
		return v, lt, t.sink(s.Value, typ, lt)
	}
	if typ == "" && !written && unknownArgs(ty) {
		// Lean cannot work out what nothing in the program says.
		return "", "", unsup("the type of the binding %s is not known in full, as %s does not say it: write the type on the binding", s.Name, quoted(s.Value))
	}
	return v, typ, nil
}

// quoted writes an expression as a reason names it: as ast.ExprString does,
// or, where that leaves a part out as `…`, as the program writes it.
func quoted(e ast.Expr) string {
	if s := ast.ExprString(e); !strings.Contains(s, "…") {
		return s
	}
	return source(e, 0)
}
