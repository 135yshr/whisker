package leanexport

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/token"
)

// english says the theorem of fn's i-th ensures clause in plain English, in
// the words of dialect.Whisker.Reading, for the comment above it: when the
// clause has a requirement ID, "requirement ID:", the ID and a colon, so that
// no ID makes the comment a marker of a proof file (-- whisker: end), then
//
//	For every s such that allUsable(s), and len(s) is less than 12 or greater than 64: password2(s) returns without stopping, and its result is true.
//
// It is read off the same clauses as the statement, so the two cannot say
// different things. Each operator and a match have one fixed form; a call, a
// field, an index, a literal, a lambda and anything else is written as the
// program wrote it, never guessed at. It is one line, so that it is a Lean
// comment that ends where the line does.
func english(fn *ast.FuncStmt, i int) string {
	w := &dialect.Whisker.Reading
	var b strings.Builder
	if id := fn.EnsuresID(i); id != "" {
		b.WriteString("requirement ID: " + ast.RequirementIDText(id) + ": ")
	}
	names := make([]string, len(fn.Params))
	for k, p := range fn.Params {
		names[k] = p.Name
	}
	reqs := make([]string, len(fn.Requires))
	for k, r := range fn.Requires {
		reqs[k] = say(w, r, false)
	}
	switch {
	case len(names) > 0:
		b.WriteString(w.ForEvery + " " + series(w, names))
		if len(reqs) > 0 {
			b.WriteString(" " + w.SuchThat + " " + strings.Join(reqs, ", "+w.And+" "))
		}
		b.WriteString(": ")
	case len(reqs) > 0:
		b.WriteString(w.When + " " + strings.Join(reqs, ", "+w.And+" ") + ": ")
	}
	fmt.Fprintf(&b, "%s(%s) %s, %s %s.", fn.Name, strings.Join(names, ", "), w.Returns, w.And, say(w, fn.Ensures[i], true))
	return b.String()
}

// series joins names as a list is said: "a", "a and b", "a, b and c".
func series(w *dialect.Reading, names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " " + w.And + " " + names[len(names)-1]
}

// say writes e where a Bool is wanted: a whole clause, an operand of &&, ||
// or !, a guard, or an arm of a match that stands in one of those. A match
// is put in parentheses unless it is the whole of an ensures clause (whole),
// whose sentence it ends.
func say(w *dialect.Reading, e ast.Expr, whole bool) string {
	if subj, pred, ok := predicate(w, e); ok {
		return subj + " " + w.Is + " " + pred
	}
	switch e := e.(type) {
	case *ast.BinaryExpr:
		if e.Op == token.AND || e.Op == token.OR {
			return chain(w, e)
		}
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			inner := say(w, e.Right, false)
			if !simple(e.Right) {
				inner = "(" + inner + ")"
			}
			return w.Not + " " + inner
		}
	case *ast.MatchExpr:
		if e.Try == nil {
			s := arms(w, e, true)
			if whole {
				return s
			}
			return "(" + s + ")"
		}
	}
	return value(w, e)
}

// simple reports whether e is said as one piece that a word before it cannot
// be read as taking only part of: a name, a call, a literal.
func simple(e ast.Expr) bool {
	switch e.(type) {
	case *ast.BinaryExpr, *ast.UnaryExpr, *ast.MatchExpr:
		return false
	}
	return true
}

// predicate splits e, where a Bool is wanted, into a value and what is said
// of it, when it is a comparison or a value that is itself the Bool: "len(s)"
// and "less than 12", "its result" and "true", and for !flag, "flag" and
// "false". ok is false for anything else.
func predicate(w *dialect.Reading, e ast.Expr) (subj, pred string, ok bool) {
	switch e := e.(type) {
	case *ast.BinaryExpr:
		if word, cmp := w.Compare[e.Op]; cmp {
			return value(w, e.Left), word + " " + value(w, e.Right), true
		}
	case *ast.UnaryExpr:
		if e.Op == token.NOT && isBoolValue(e.Right) {
			return value(w, e.Right), w.False, true
		}
	default:
		if isBoolValue(e) {
			return value(w, e), w.True, true
		}
	}
	return "", "", false
}

// isBoolValue reports whether e, where a Bool is wanted, is a value that is
// the Bool, which is said to be true: a name, the result, a field or an
// element. A call is said as it is (allUsable(s)), as a literal is.
func isBoolValue(e ast.Expr) bool {
	switch e.(type) {
	case *ast.Ident, *ast.ResultExpr, *ast.MemberExpr, *ast.IndexExpr:
		return true
	}
	return false
}

// chain writes a run of && or of ||, however it is grouped, as its operands
// joined by the word. An operand that is the other of the two is put in
// parentheses, as English gives neither the tighter hold. Of two operands
// in a row that say something of one value, the second leaves out the value:
// "len(s) is less than 12 or greater than 64".
func chain(w *dialect.Reading, e *ast.BinaryExpr) string {
	word := w.And
	if e.Op == token.OR {
		word = w.Or
	}
	var ops []ast.Expr
	var flatten func(x ast.Expr)
	flatten = func(x ast.Expr) {
		if b, ok := x.(*ast.BinaryExpr); ok && b.Op == e.Op {
			flatten(b.Left)
			flatten(b.Right)
			return
		}
		ops = append(ops, x)
	}
	flatten(e)
	parts := make([]string, len(ops))
	prev := ""
	for k, op := range ops {
		if subj, pred, ok := predicate(w, op); ok {
			if k > 0 && subj == prev {
				parts[k] = pred
			} else {
				parts[k] = subj + " " + w.Is + " " + pred
			}
			prev = subj
			continue
		}
		prev = ""
		parts[k] = operand(w, op)
	}
	return strings.Join(parts, " "+word+" ")
}

// operand writes one operand of && or ||, or a guard: in parentheses when it
// is a && or a || itself, which would otherwise run into the words around
// it.
func operand(w *dialect.Reading, e ast.Expr) string {
	if b, ok := e.(*ast.BinaryExpr); ok && (b.Op == token.AND || b.Op == token.OR) {
		return "(" + say(w, e, false) + ")"
	}
	return say(w, e, false)
}

// arms writes a match: each arm "when S is P, A", with " and G" after the
// pattern of an arm with a guard, "when G, A" for an arm of _ with one and
// "otherwise, A" for an arm of _ with none, separated by semicolons. Each arm
// says its body where a Bool is wanted when the match stands where one is
// (inBool), and as a value otherwise.
func arms(w *dialect.Reading, m *ast.MatchExpr, inBool bool) string {
	subj := value(w, m.Subject)
	parts := make([]string, len(m.Arms))
	for k, arm := range m.Arms {
		var body string
		if inBool {
			body = say(w, arm.Body, false)
		} else {
			body = value(w, arm.Body)
		}
		if _, wild := arm.Pattern.(*ast.WildcardPattern); wild {
			if arm.Guard == nil {
				parts[k] = w.Otherwise + ", " + body
			} else {
				parts[k] = w.Case + " " + say(w, arm.Guard, false) + ", " + body
			}
			continue
		}
		head := w.Case + " " + subj + " " + w.Is + " " + patternSource(arm.Pattern)
		if arm.Guard != nil {
			head += " " + w.And + " " + operand(w, arm.Guard)
		}
		parts[k] = head + ", " + body
	}
	return strings.Join(parts, "; ")
}

// value writes e where a value is wanted: an operand of a comparison or of
// arithmetic, the subject of a match, an arm of a match that gives a value.
// What has no form of its own is written as the program wrote it.
func value(w *dialect.Reading, e ast.Expr) string {
	switch e := e.(type) {
	case *ast.ResultExpr:
		return w.Result
	case *ast.BinaryExpr:
		if form, ok := w.Arith[e.Op]; ok {
			return fmt.Sprintf(form, arithOperand(w, e, e.Left, true), arithOperand(w, e, e.Right, false))
		}
		if _, ok := w.Compare[e.Op]; ok || e.Op == token.AND || e.Op == token.OR {
			return "(" + say(w, e, false) + ")"
		}
	case *ast.UnaryExpr:
		switch {
		case e.Op == token.NOT:
			return "(" + say(w, e, false) + ")"
		case numberLiteral(e.Right):
			return "-" + source(e.Right, 0)
		default:
			inner := value(w, e.Right)
			if _, ok := e.Right.(*ast.UnaryExpr); ok {
				inner = "(" + inner + ")"
			} else if b, ok := e.Right.(*ast.BinaryExpr); ok && w.Arith[b.Op] != "" {
				inner = "(" + inner + ")"
			}
			return w.Minus + " " + inner
		}
	case *ast.MatchExpr:
		if e.Try == nil {
			return "(" + arms(w, e, false) + ")"
		}
	}
	return source(e, 0)
}

// arithOperand writes an operand of an operator of arithmetic. One that is
// arithmetic itself, or a - before a value, is put in parentheses, as no
// precedence is heard in words; only the left operand of one that binds as
// tightly is not, as the words are read from the left: "a plus b minus 1",
// "a times b divided by 2". A remainder, whose words come before its
// operands, is always put in parentheses, and so is each of its operands.
func arithOperand(w *dialect.Reading, parent *ast.BinaryExpr, e ast.Expr, left bool) string {
	s := value(w, e)
	switch e := e.(type) {
	case *ast.BinaryExpr:
		free := left && srcPrec(e.Op) == srcPrec(parent.Op) && e.Op != token.PERCENT && parent.Op != token.PERCENT
		if w.Arith[e.Op] != "" && !free {
			return "(" + s + ")"
		}
	case *ast.UnaryExpr:
		if e.Op == token.MINUS && !numberLiteral(e.Right) {
			return "(" + s + ")"
		}
	}
	return s
}

func numberLiteral(e ast.Expr) bool {
	switch e.(type) {
	case *ast.IntLit, *ast.UIntLit, *ast.FloatLit:
		return true
	}
	return false
}

// srcPrec is the precedence of a binary operator, loosest first, as the
// parser reads it.
func srcPrec(t token.TokenType) int {
	switch t {
	case token.OR:
		return 1
	case token.AND:
		return 2
	case token.EQ, token.NEQ:
		return 3
	case token.LT, token.GT, token.LTE, token.GTE:
		return 4
	case token.PLUS, token.MINUS:
		return 5
	case token.STAR, token.SLASH, token.PERCENT:
		return 6
	}
	return 0
}

const srcUnary, srcPostfix = 7, 8

var srcOps = map[token.TokenType]string{
	token.PLUS: "+", token.MINUS: "-", token.STAR: "*", token.SLASH: "/", token.PERCENT: "%",
	token.EQ: "==", token.NEQ: "!=", token.LT: "<", token.GT: ">", token.LTE: "<=", token.GTE: ">=",
	token.AND: "&&", token.OR: "||",
}

// source writes e as Whisker source, on one line: what the English says as
// the program wrote it. A literal keeps the way it was written (0x7e), the
// returned value is `result`, and parentheses stand where precedence needs
// them.
func source(e ast.Expr, parent int) string {
	switch e := e.(type) {
	case *ast.IntLit:
		if v, err := strconv.ParseInt(e.Token.Literal, 0, 64); err == nil && v == e.Value {
			return e.Token.Literal
		}
	case *ast.UIntLit:
		if v, err := strconv.ParseUint(strings.TrimSuffix(e.Token.Literal, "u"), 0, 64); err == nil && v == e.Value {
			return e.Token.Literal
		}
	case *ast.FloatLit:
		if v, err := strconv.ParseFloat(e.Token.Literal, 64); err == nil && v == e.Value {
			return e.Token.Literal
		}
	case *ast.UnitLit:
		if e.Token.Literal == "nil" {
			return "nil"
		}
		return "()"
	case *ast.ResultExpr:
		return "result"
	case *ast.UnaryExpr:
		op := "-"
		if e.Op == token.NOT {
			op = "!"
		}
		s := op + source(e.Right, srcUnary)
		if parent > srcUnary {
			return "(" + s + ")"
		}
		return s
	case *ast.BinaryExpr:
		p := srcPrec(e.Op)
		op := srcOps[e.Op]
		if op == "" {
			op = e.Token.Literal
		}
		s := source(e.Left, p) + " " + op + " " + source(e.Right, p+1)
		if parent > p {
			return "(" + s + ")"
		}
		return s
	case *ast.CallExpr:
		return source(e.Fn, srcPostfix) + "(" + sources(e.Args) + ")"
	case *ast.MemberExpr:
		return source(e.Object, srcPostfix) + "." + e.Member
	case *ast.IndexExpr:
		return source(e.Left, srcPostfix) + "[" + source(e.Index, 0) + "]"
	case *ast.ListLit:
		return "[" + sources(e.Items) + "]"
	case *ast.TupleLit:
		return "(" + sources(e.Elems) + ")"
	case *ast.PipeExpr:
		s := source(e.Left, 1) + " |> " + source(e.Right, 1)
		if parent > 0 {
			return "(" + s + ")"
		}
		return s
	case *ast.TryExpr:
		if e.Map != nil {
			return source(e.X, srcPostfix) + " ? " + source(e.Map, srcPostfix)
		}
		return source(e.X, srcPostfix) + "?"
	case *ast.LambdaExpr:
		params := make([]string, len(e.Params))
		for k, p := range e.Params {
			params[k] = p.Name
			if p.TypeAnn != nil {
				params[k] += " " + typeSource(p.TypeAnn)
			}
		}
		s := "fn(" + strings.Join(params, ", ") + ") { "
		if e.Body != nil {
			s += source(e.Body, 0)
		} else {
			s += stmtsSource(e.Block)
		}
		s += " }"
		if e.Effect {
			s = "effect " + s
		}
		return s
	case *ast.MatchExpr:
		if e.Try != nil {
			if e.Try.Map != nil {
				return source(e.Subject, srcPostfix) + " ? " + source(e.Try.Map, srcPostfix)
			}
			return source(e.Subject, srcPostfix) + "?"
		}
		arms := make([]string, len(e.Arms))
		for k, a := range e.Arms {
			arms[k] = patternSource(a.Pattern)
			if a.Guard != nil {
				arms[k] += " if " + source(a.Guard, 0)
			}
			arms[k] += " => " + source(a.Body, 0)
		}
		return "match " + source(e.Subject, 0) + " { " + strings.Join(arms, ", ") + " }"
	case *ast.BlockExpr:
		return "{ " + stmtsSource(e.Stmts) + " }"
	case *ast.MapLit:
		pairs := make([]string, len(e.Keys))
		for k := range e.Keys {
			pairs[k] = source(e.Keys[k], 0) + ": " + source(e.Vals[k], 0)
		}
		return "{" + strings.Join(pairs, ", ") + "}"
	case *ast.UpdateExpr:
		fields := make([]string, len(e.Fields))
		for k, f := range e.Fields {
			fields[k] = f.Name + ": " + source(f.Value, 0)
		}
		return "{ " + source(e.Base, 0) + " | " + strings.Join(fields, ", ") + " }"
	case *ast.IfStmt:
		s := "if " + source(e.Condition, 0) + " { " + stmtsSource(e.Body) + " }"
		if len(e.ElseBody) > 0 {
			s += " else { " + stmtsSource(e.ElseBody) + " }"
		}
		return s
	}
	// The literals written in one way only, and the names, are written as
	// the shared quotation of a clause writes them.
	return ast.ExprStringSpelled(e)
}

func sources(es []ast.Expr) string {
	out := make([]string, len(es))
	for k, e := range es {
		out[k] = source(e, 0)
	}
	return strings.Join(out, ", ")
}

// stmtsSource writes the statements of a block on one line, separated by
// semicolons.
func stmtsSource(stmts []ast.Stmt) string {
	out := make([]string, 0, len(stmts))
	for _, s := range stmts {
		switch s := s.(type) {
		case *ast.VarStmt:
			head := s.Name
			if s.TypeAnn != nil {
				head += " " + typeSource(s.TypeAnn)
			}
			out = append(out, head+" := "+source(s.Value, 0))
		case *ast.DestructStmt:
			out = append(out, patternSource(s.Pattern)+" := "+source(s.Value, 0))
		case *ast.ExprStmt:
			out = append(out, source(s.Expr, 0))
		case *ast.ReturnStmt:
			if s.Value != nil {
				out = append(out, source(s.Value, 0))
			}
		case *ast.IfStmt:
			out = append(out, source(s, 0))
		default:
			out = append(out, "…")
		}
	}
	return strings.Join(out, "; ")
}

// patternSource writes a pattern as the program wrote it.
func patternSource(p ast.Pattern) string {
	switch p := p.(type) {
	case *ast.LiteralPattern:
		return source(p.Value, 0)
	case *ast.RangePattern:
		return source(p.Low, srcPostfix) + ".." + source(p.High, srcPostfix)
	case *ast.WildcardPattern:
		return "_"
	case *ast.BindPattern:
		return p.Name
	case *ast.ConstructorPattern:
		n := dialect.SharedWord(p.Name)
		if len(p.Args) == 0 {
			return n
		}
		args := make([]string, len(p.Args))
		for k, a := range p.Args {
			args[k] = patternSource(a)
		}
		return n + "(" + strings.Join(args, ", ") + ")"
	case *ast.ListPattern:
		elems := make([]string, 0, len(p.Elems)+1)
		for _, a := range p.Elems {
			elems = append(elems, patternSource(a))
		}
		if p.Rest != nil {
			elems = append(elems, ".."+patternSource(p.Rest))
		}
		return "[" + strings.Join(elems, ", ") + "]"
	case *ast.TuplePattern:
		elems := make([]string, len(p.Elems))
		for k, a := range p.Elems {
			elems[k] = patternSource(a)
		}
		return "(" + strings.Join(elems, ", ") + ")"
	}
	return "_"
}

// typeSource writes a type as the program wrote it: Int, where the tree says
// int.
func typeSource(t ast.TypeExpr) string {
	args := func(ts []ast.TypeExpr) string {
		if len(ts) == 0 {
			return ""
		}
		out := make([]string, len(ts))
		for k, a := range ts {
			out[k] = typeSource(a)
		}
		return "[" + strings.Join(out, ", ") + "]"
	}
	switch t := t.(type) {
	case *ast.BasicType:
		return t.Token.Literal + args(t.Args)
	case *ast.NamedType:
		n := dialect.SharedWord(t.Name)
		if t.Pkg != "" {
			n = t.Pkg + "." + n
		}
		return n + args(t.Args)
	case *ast.FuncTypeExpr:
		params := make([]string, len(t.Params))
		for k, p := range t.Params {
			params[k] = typeSource(p)
		}
		s := "fn(" + strings.Join(params, ", ") + ")"
		if t.Effect {
			s = "effect " + s
		}
		if t.Return != nil {
			s += " " + typeSource(t.Return)
		}
		return s
	case *ast.TupleTypeExpr:
		elems := make([]string, len(t.Elems))
		for k, e := range t.Elems {
			elems[k] = typeSource(e)
		}
		return "(" + strings.Join(elems, ", ") + ")"
	}
	return "_"
}
