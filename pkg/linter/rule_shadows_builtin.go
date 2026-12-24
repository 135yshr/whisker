package linter

import (
	"fmt"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/token"
)

// ShadowsBuiltinRule reports a name bound over a builtin, or over a struct or
// newtype constructor the program declares.
//
// A binding takes the name for as long as it is in scope, wherever the name is
// written — read, called, or piped into. That is the ordinary rule and it is
// what the spec says, but it means an accident is possible that used not to be:
// `len := len(xs)` leaves the rest of that scope with no `len` to call, and
// a binding holding a function of the same shape changes what a call does with
// no error anywhere. Nothing else can warn about that — the program is
// correct — so it is said here, at the binding, where the reader can see both
// names at once.
type ShadowsBuiltinRule struct{}

func (r *ShadowsBuiltinRule) Name() string { return "shadows-builtin" }

func (r *ShadowsBuiltinRule) Check(prog *ast.Program, report func(Diagnostic)) {
	s := &shadowChecker{rule: r.Name(), report: report, declared: map[string]string{}}
	// A constructor's name is declared by its struct or newtype statement, which
	// may be written after the binding that takes it, so they are collected
	// before anything is reported.
	for _, stmt := range prog.Stmts {
		switch d := stmt.(type) {
		case *ast.StructStmt:
			if d.IsSum() {
				for _, v := range d.Variants {
					s.declared[v.Name] = "variant"
				}
				continue
			}
			s.declared[d.Name] = "struct"
		case *ast.NewTypeStmt:
			s.declared[d.Name] = "new type"
		}
	}
	for _, stmt := range prog.Stmts {
		s.checkStmt(stmt)
	}
}

type shadowChecker struct {
	rule     string
	report   func(Diagnostic)
	declared map[string]string // constructor name → "struct", "new type" or "variant"
}

// isBuiltin reports whether a name is a builtin's.
func (s *shadowChecker) isBuiltin(name string) bool {
	return builtins.Known(name)
}

// note reports a binding of `name` when the name belongs to something the
// program could otherwise have reached.
func (s *shadowChecker) note(name string, pos token.Position, what string) {
	switch {
	case s.isBuiltin(name):
		s.report(Diagnostic{
			Pos:      pos,
			Severity: Warning,
			Rule:     s.rule,
			Message: fmt.Sprintf("%s %q shadows the builtin %s; calls to %s in this scope reach the %s",
				what, name, name, name, what),
		})
	case s.declared[name] != "":
		s.report(Diagnostic{
			Pos:      pos,
			Severity: Warning,
			Rule:     s.rule,
			Message: fmt.Sprintf("%s %q shadows the %s %s; calls to %s in this scope reach the %s",
				what, name, s.declared[name], name, name, what),
		})
	}
}

func (s *shadowChecker) checkParams(params []ast.Param) {
	for _, p := range params {
		s.note(p.Name, p.Pos, "parameter")
	}
}

func (s *shadowChecker) checkStmt(stmt ast.Stmt) {
	switch n := stmt.(type) {
	case *ast.VarStmt:
		s.note(n.Name, n.Token.Pos, "binding")
		s.checkExpr(n.Value)
	case *ast.DestructStmt:
		for _, b := range ast.PatternBindings(n.Pattern) {
			s.note(b.Name, b.Token.Pos, "binding")
		}
		s.checkExpr(n.Value)
	case *ast.StructStmt:
		for _, e := range n.Requires {
			s.checkExpr(e)
		}
	case *ast.FuncStmt:
		s.note(n.Name, n.Token.Pos, "function")
		s.checkParams(n.Params)
		for _, clause := range clauses(n) {
			s.checkExpr(clause)
		}
		s.checkBlock(n.Body)
	case *ast.IfStmt:
		s.checkExpr(n.Condition)
		s.checkBlock(n.Body)
		s.checkBlock(n.ElseBody)
	case *ast.ReturnStmt:
		s.checkExpr(n.Value)
	case *ast.ExprStmt:
		s.checkExpr(n.Expr)
	}
}

func (s *shadowChecker) checkBlock(stmts []ast.Stmt) {
	for _, stmt := range stmts {
		s.checkStmt(stmt)
	}
}

func (s *shadowChecker) checkExpr(expr ast.Expr) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.LambdaExpr:
		s.checkParams(e.Params)
		s.checkExpr(e.Body)
		s.checkBlock(e.Block)
	case *ast.UnaryExpr:
		s.checkExpr(e.Right)
	case *ast.BinaryExpr:
		s.checkExpr(e.Left)
		s.checkExpr(e.Right)
	case *ast.CallExpr:
		s.checkExpr(e.Fn)
		for _, arg := range e.Args {
			s.checkExpr(arg)
		}
	case *ast.ListLit:
		for _, item := range e.Items {
			s.checkExpr(item)
		}
	case *ast.TupleLit:
		for _, item := range e.Elems {
			s.checkExpr(item)
		}
	case *ast.IndexExpr:
		s.checkExpr(e.Left)
		s.checkExpr(e.Index)
	case *ast.PipeExpr:
		s.checkExpr(e.Left)
		s.checkExpr(e.Right)
	case *ast.TryExpr:
		s.checkExpr(e.X)
		if e.Map != nil {
			s.checkExpr(e.Map)
		}
	case *ast.MatchExpr:
		s.checkExpr(e.Subject)
		if e.Try != nil {
			break
		}
		for _, arm := range e.Arms {
			for _, b := range ast.PatternBindings(arm.Pattern) {
				s.note(b.Name, b.Token.Pos, "pattern binding")
			}
			if arm.Guard != nil {
				s.checkExpr(arm.Guard)
			}
			s.checkExpr(arm.Body)
		}
	case *ast.IfStmt:
		s.checkStmt(e)
	case *ast.BlockExpr:
		s.checkBlock(e.Stmts)
	case *ast.MemberExpr:
		s.checkExpr(e.Object)
	case *ast.MapLit:
		for _, v := range e.Vals {
			s.checkExpr(v)
		}
	case *ast.UpdateExpr:
		s.checkExpr(e.Base)
		for _, f := range e.Fields {
			s.checkExpr(f.Value)
		}
	}
}
