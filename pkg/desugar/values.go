package desugar

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/token"
)

// Values adds, for each sum whose variants stand for values,
//
//	type Level struct { Debug, Info = 5, Warn }
//
// the two functions that go between a variant and its value:
//
//	fn levelCode(l Level) Int                // Debug is 0, Info 5, Warn 6
//	fn levelFrom(n Int) Option[Level]        // Some(Info) for 5, None for 9
//
// The first is total, as a match over every variant; the second is partial,
// and says so with an Option, as a match over the values. They are written
// into the program once (ValuesDone), after the statements it has, so that the
// checker, the code generator and the interpreter know them as they know any
// function. The parser has numbered the variants that were written without a
// value and refused two that stand for the same one, so the two functions are
// each other's inverse.
func Values(prog *ast.Program) {
	if prog == nil {
		return
	}
	var added []ast.Stmt
	for _, stmt := range prog.Stmts {
		k, ok := stmt.(*ast.StructStmt)
		if !ok || k.Prelude || k.ValuesDone || !k.HasValues() || len(k.TypeParams) > 0 {
			continue
		}
		k.ValuesDone = true
		code, from := codeFunc(k), fromFunc(k)
		added = append(added, code, from)
		if prog.Imported[k] {
			prog.Imported[code], prog.Imported[from] = true, true
		}
	}
	prog.Stmts = append(prog.Stmts, added...)
}

// ValueFuncs are the names of the two functions Values makes for the type
// called typeName: the one that gives the value of a variant, and the one that
// gives the variant of a value.
func ValueFuncs(typeName string) (code, from string) {
	return codeName(typeName), fromName(typeName)
}

func codeName(typeName string) string { return lowerFirst(typeName) + "Code" }
func fromName(typeName string) string { return lowerFirst(typeName) + "From" }

// lowerFirst is name with its first letter in lower case: the Level of the
// type is the level of its functions.
//
// That of a type of an imported file is qualified as the type is.
func lowerFirst(name string) string {
	own := dialect.Unqualified(name)
	r, n := utf8.DecodeRuneInString(own)
	return strings.TrimSuffix(name, own) + string(unicode.ToLower(r)) + own[n:]
}

func tok(typ token.TokenType, lit string, pos token.Position) token.Token {
	return token.Token{Type: typ, Literal: lit, Pos: pos}
}

// valueType is the type of the values the variants stand for.
func valueType(k *ast.StructStmt, pos token.Position) ast.TypeExpr {
	name := "int"
	if _, ok := k.Variants[0].Value.(*ast.StringLit); ok {
		name = "string"
	}
	return &ast.BasicType{Token: tok(token.IDENT, name, pos), Name: name}
}

// literal is a copy of the value a variant stands for, for the function that
// is made from it to hold on its own.
func literal(e ast.Expr) ast.Expr {
	switch v := e.(type) {
	case *ast.IntLit:
		return &ast.IntLit{Token: v.Token, Value: v.Value}
	case *ast.StringLit:
		return &ast.StringLit{Token: v.Token, Value: v.Value}
	}
	return e
}

func returning(m *ast.MatchExpr) []ast.Stmt {
	return []ast.Stmt{&ast.ReturnStmt{Token: m.Token, Synthetic: true, Value: ast.TailMatch(m)}}
}

// codeFunc is `fn levelCode(l Level) Int { match l { Debug => 0, … } }`.
func codeFunc(k *ast.StructStmt) *ast.FuncStmt {
	pos := k.Pos()
	subject := "value"
	m := &ast.MatchExpr{Token: tok(token.IDENT, "match", pos), Subject: &ast.Ident{Token: tok(token.IDENT, subject, pos), Name: subject}}
	for _, v := range k.Variants {
		m.Arms = append(m.Arms, ast.MatchArm{
			Pattern: &ast.ConstructorPattern{Token: v.Token, Name: v.Name},
			Body:    literal(v.Value),
		})
	}
	return &ast.FuncStmt{
		Token:      tok(token.FUNC, "fn", pos),
		Name:       codeName(k.Name),
		Params:     []ast.Param{{Name: subject, TypeAnn: &ast.NamedType{Token: tok(token.IDENT, k.Name, pos), Name: k.Name}, Pos: pos}},
		ReturnType: valueType(k, pos),
		Body:       returning(m),
	}
}

// fromFunc is `fn levelFrom(code Int) Option[Level] { match code { 0 => Some(Debug), …, _ => None } }`.
func fromFunc(k *ast.StructStmt) *ast.FuncStmt {
	pos := k.Pos()
	subject := "value"
	m := &ast.MatchExpr{Token: tok(token.IDENT, "match", pos), Subject: &ast.Ident{Token: tok(token.IDENT, subject, pos), Name: subject}}
	for _, v := range k.Variants {
		some := &ast.CallExpr{
			Token: tok(token.LPAREN, "(", pos),
			Fn:    &ast.Ident{Token: tok(token.IDENT, prelude.Some, pos), Name: prelude.Some},
			Args:  []ast.Expr{&ast.Ident{Token: v.Token, Name: v.Name}},
		}
		m.Arms = append(m.Arms, ast.MatchArm{
			Pattern: &ast.LiteralPattern{Token: v.Token, Value: literal(v.Value)},
			Body:    some,
		})
	}
	m.Arms = append(m.Arms, ast.MatchArm{
		Pattern: &ast.WildcardPattern{Token: tok(token.IDENT, "_", pos)},
		Body:    &ast.Ident{Token: tok(token.IDENT, prelude.None, pos), Name: prelude.None},
	})
	return &ast.FuncStmt{
		Token:  tok(token.FUNC, "fn", pos),
		Name:   fromName(k.Name),
		Params: []ast.Param{{Name: subject, TypeAnn: valueType(k, pos), Pos: pos}},
		ReturnType: &ast.NamedType{
			Token: tok(token.IDENT, prelude.Option, pos), Name: prelude.Option,
			Args: []ast.TypeExpr{&ast.NamedType{Token: tok(token.IDENT, k.Name, pos), Name: k.Name}},
		},
		Body: returning(m),
	}
}
