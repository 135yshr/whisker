package linter

import (
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/token"
)

// UnusedVarRule detects variables that are declared but never referenced.
type UnusedVarRule struct{}

func (r *UnusedVarRule) Name() string { return "unused-var" }

type varEntry struct {
	pos  token.Position
	name string
	used bool
}

type unusedScope struct {
	vars map[string]*varEntry
}

func (r *UnusedVarRule) Check(prog *ast.Program, report func(Diagnostic)) {
	v := &unusedChecker{rule: r.Name(), report: report}
	v.pushScope()
	// First pass: register top-level function names so calls count as references
	for _, stmt := range prog.Stmts {
		if fn, ok := stmt.(*ast.FuncStmt); ok {
			v.define(fn.Name, fn.Token.Pos)
			v.markUsed(fn.Name) // function definitions are always "used"
			if nt, ok := fn.ReturnType.(*ast.NamedType); ok && nt.Name == "Test" && nt.Pkg == "" && len(nt.Args) == 0 {
				if v.testMakers == nil {
					v.testMakers = make(map[string]bool)
				}
				v.testMakers[fn.Name] = true
			}
		}
	}
	for _, stmt := range prog.Stmts {
		v.checkStmt(stmt)
	}
	// A file of declarations alone is for other files to import, and they use
	// what this one does not. A file with a `_ := ...`, or a binding that has a
	// side effect, is run for what that does, and a test file is never imported.
	effects := map[string]int{}
	for _, s := range prog.Stmts {
		switch s := s.(type) {
		case *ast.FuncStmt:
			effects[s.Name] = pure
			if s.Effect {
				effects[s.Name] = len(s.Params)
			}
		case *ast.VarStmt:
			effects[s.Name] = later(s.Value, effects)
		}
	}
	if slices.ContainsFunc(prog.Stmts, func(s ast.Stmt) bool {
		v, ok := s.(*ast.VarStmt)
		return !ast.Declares(s) || ok && (v.Name == "_" || acts(v.Value, effects)) || strings.HasSuffix(s.Pos().File, "_test"+dialect.Whisker.Ext)
	}) {
		v.reportUnused()
	}
	v.popScope()
}

// pure is, for acts, a function that has no side effect.
const pure = -1

// acts reports whether e, evaluated, calls a function with side effects: one of
// effects, which says of what the file declares how many arguments make it act,
// or a builtin. One given fewer acts where it is handed on to a call, which may
// call it, and is a value anywhere else.
func acts(e ast.Expr, effects map[string]int) bool {
	// What a lambda does, it does when it is called.
	inLambda, inCall := map[ast.Node]bool{}, map[ast.Node]bool{}
	within := func(n ast.Node, in map[ast.Node]bool) {
		for part := range ast.Preorder(n) {
			if part != n {
				in[part] = true
			}
		}
	}
	part := map[ast.Node]bool{} // the call that another gives more arguments
	for n := range ast.Preorder(e) {
		switch n := n.(type) {
		case *ast.LambdaExpr:
			within(n, inLambda)
		case *ast.CallExpr:
			within(n, inCall)
			if id, _ := called(n); id != nil {
				part[n.Fn] = true
			}
		case *ast.PipeExpr:
			within(n, inCall)
			if id, _ := called(n); id != nil {
				part[n.Right] = true
			}
		}
	}
	for n := range ast.Preorder(e) {
		e, ok := n.(ast.Expr)
		if !ok || inLambda[n] || part[n] {
			continue
		}
		id, given := called(e)
		if id == nil {
			continue
		}
		if takes, own := effects[id.Name]; own {
			if takes != pure && (len(given) >= takes || inCall[n]) {
				return true
			}
		} else if b, known := builtins.Lookup(id.Name); known && b.Purity == builtins.Impure {
			return true
		}
	}
	return false
}

// called is the name of the function that e, a call or a pipe, calls and the
// arguments it gives it, those of a call that e gives more arguments included,
// and nil for any other expression.
func called(e ast.Expr) (*ast.Ident, []ast.Expr) {
	var fn ast.Expr
	var given []ast.Expr
	switch e := e.(type) {
	case *ast.CallExpr:
		fn, given = e.Fn, e.Args
	case *ast.PipeExpr:
		fn, given = e.Right, []ast.Expr{e.Left}
	default:
		return nil, nil
	}
	if id, ok := fn.(*ast.Ident); ok {
		return id, given
	}
	id, before := called(fn)
	return id, slices.Concat(before, given)
}

// later is how many arguments e still takes to act, when it is a function of
// effects given fewer than it takes, and pure for any other value.
func later(e ast.Expr, effects map[string]int) int {
	id, given := called(e)
	if id == nil || slices.ContainsFunc(given, func(a ast.Expr) bool { return acts(a, effects) }) {
		return pure
	}
	if takes, own := effects[id.Name]; own && takes > len(given) {
		return takes - len(given)
	}
	return pure
}

type unusedChecker struct {
	rule   string
	report func(Diagnostic)
	scopes []unusedScope
	// tests are the top-level bindings that hold a test, which the test
	// runner reads.
	tests map[string]bool
	// testMakers are the top-level functions that give back a Test: declared
	// to, or a lambda whose last expression makes one.
	testMakers map[string]bool
}

func (c *unusedChecker) pushScope() {
	c.scopes = append(c.scopes, unusedScope{vars: make(map[string]*varEntry)})
}

func (c *unusedChecker) popScope() {
	c.scopes = c.scopes[:len(c.scopes)-1]
}

func (c *unusedChecker) define(name string, pos token.Position) {
	scope := c.scopes[len(c.scopes)-1]
	if prev, ok := scope.vars[name]; ok && !prev.used && prev.name != "_" {
		c.report(Diagnostic{
			Pos:      prev.pos,
			Severity: Warning,
			Rule:     c.rule,
			Message:  "variable \"" + prev.name + "\" is declared but never used",
		})
	}
	scope.vars[name] = &varEntry{pos: pos, name: name}
}

func (c *unusedChecker) markUsed(name string) {
	for _, scope := range slices.Backward(c.scopes) {
		if v, ok := scope.vars[name]; ok {
			v.used = true
			return
		}
	}
}

func (c *unusedChecker) reportUnused() {
	scope := c.scopes[len(c.scopes)-1]
	for _, v := range scope.vars {
		if !v.used && v.name != "_" {
			c.report(Diagnostic{
				Pos:      v.pos,
				Severity: Warning,
				Rule:     c.rule,
				Message:  "variable \"" + v.name + "\" is declared but never used",
			})
		}
	}
}

func (c *unusedChecker) checkStmt(stmt ast.Stmt) {
	switch s := stmt.(type) {
	case *ast.VarStmt:
		c.checkExpr(s.Value)
		c.define(s.Name, s.Token.Pos)
		if len(c.scopes) == 1 && c.makesTests(s.Value) {
			// A function bound at the top level that gives back a test makes
			// what it is called for a test too.
			if c.testMakers == nil {
				c.testMakers = make(map[string]bool)
			}
			c.testMakers[s.Name] = true
		}
		if len(c.scopes) == 1 && c.holdsTest(s.Value) {
			// A test bound at the top level is used by the test runner.
			c.markUsed(s.Name)
			if c.tests == nil {
				c.tests = make(map[string]bool)
			}
			c.tests[s.Name] = true
		}
	case *ast.DestructStmt:
		c.checkExpr(s.Value)
		for _, b := range ast.PatternBindings(s.Pattern) {
			c.define(b.Name, b.Token.Pos)
		}
	case *ast.StructStmt:
		// What a type's clauses name is used by them. The fields are its
		// parameters, not names to report.
		c.pushScope()
		for _, f := range s.Fields {
			c.define(f.Name, s.Token.Pos)
			c.markUsed(f.Name)
		}
		for _, e := range s.Requires {
			c.checkExpr(e)
		}
		c.popScope()
	case *ast.FuncStmt:
		c.pushScope()
		// Parameters are not checked for unused (caller provides them)
		for _, p := range s.Params {
			c.define(p.Name, s.Token.Pos)
			c.markUsed(p.Name)
		}
		for _, clause := range clauses(s) {
			c.checkExpr(clause)
		}
		for _, stmt := range s.Body {
			c.checkStmt(stmt)
		}
		c.reportUnused()
		c.popScope()
	case *ast.IfStmt:
		c.checkExpr(s.Condition)
		c.pushScope()
		for _, stmt := range s.Body {
			c.checkStmt(stmt)
		}
		c.reportUnused()
		c.popScope()
		if len(s.ElseBody) > 0 {
			c.pushScope()
			for _, stmt := range s.ElseBody {
				c.checkStmt(stmt)
			}
			c.reportUnused()
			c.popScope()
		}
	case *ast.ReturnStmt:
		if s.Value != nil {
			c.checkExpr(s.Value)
		}
	case *ast.ExprStmt:
		c.checkExpr(s.Expr)
	case *ast.FetchStmt:
		// no-op
	}
}

func (c *unusedChecker) checkExpr(expr ast.Expr) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.Ident:
		c.markUsed(e.Name)
	case *ast.UnaryExpr:
		c.checkExpr(e.Right)
	case *ast.BinaryExpr:
		c.checkExpr(e.Left)
		c.checkExpr(e.Right)
	case *ast.CallExpr:
		c.checkExpr(e.Fn)
		for _, arg := range e.Args {
			c.checkExpr(arg)
		}
		if makesTest(e) {
			// {name} in a test's name reads the binding.
			if lit, ok := e.Args[0].(*ast.StringLit); ok {
				parts, _, _ := checker.ParseTestName(lit.Value)
				for _, part := range parts {
					if part.Name != "" {
						c.markUsed(part.Name)
					}
				}
			}
		}
	case *ast.LambdaExpr:
		c.pushScope()
		for _, p := range e.Params {
			c.define(p.Name, e.Token.Pos)
			c.markUsed(p.Name)
		}
		if e.Body != nil {
			c.checkExpr(e.Body)
		}
		for _, stmt := range e.Block {
			c.checkStmt(stmt)
		}
		c.reportUnused()
		c.popScope()
	case *ast.ListLit:
		for _, item := range e.Items {
			c.checkExpr(item)
		}
	case *ast.TupleLit:
		for _, item := range e.Elems {
			c.checkExpr(item)
		}
	case *ast.IndexExpr:
		c.checkExpr(e.Left)
		c.checkExpr(e.Index)
	case *ast.PipeExpr:
		c.checkExpr(e.Left)
		c.checkExpr(e.Right)
	case *ast.TryExpr:
		c.checkExpr(e.X)
		if e.Map != nil {
			c.checkExpr(e.Map)
		}
	case *ast.MatchExpr:
		c.checkExpr(e.Subject)
		if e.Try != nil {
			break
		}
		for _, arm := range e.Arms {
			// An arm's bindings are its own: a guard or body naming one does
			// not use a variable of that name outside. They are not reported
			// themselves, as a parameter is not.
			c.pushScope()
			c.checkPattern(arm.Pattern)
			if arm.Guard != nil {
				c.checkExpr(arm.Guard)
			}
			c.checkExpr(arm.Body)
			c.popScope()
		}
	case *ast.IfStmt:
		// An if written as a value is the same if.
		c.checkStmt(e)
	case *ast.BlockExpr:
		c.pushScope()
		for _, stmt := range e.Stmts {
			c.checkStmt(stmt)
		}
		c.reportUnused()
		c.popScope()
	case *ast.MemberExpr:
		c.checkExpr(e.Object)
	case *ast.UpdateExpr:
		c.checkExpr(e.Base)
		for _, f := range e.Fields {
			c.checkExpr(f.Value)
		}
	case *ast.MapLit:
		for _, k := range e.Keys {
			c.checkExpr(k)
		}
		for _, v := range e.Vals {
			c.checkExpr(v)
		}
	}
}

// checkPattern visits a pattern in the order it is written: the expressions
// it compares against use whatever they name at that point, and each binding
// takes its name from there on, so P(same(x), x) uses an outer x before
// binding its own.
func (c *unusedChecker) checkPattern(p ast.Pattern) {
	switch q := p.(type) {
	case *ast.BindPattern:
		c.define(q.Name, q.Token.Pos)
		c.markUsed(q.Name)
	case *ast.LiteralPattern:
		c.checkExpr(q.Value)
	case *ast.RangePattern:
		c.checkExpr(q.Low)
		c.checkExpr(q.High)
	case *ast.ConstructorPattern:
		for _, a := range q.Args {
			c.checkPattern(a)
		}
	case *ast.ListPattern:
		for _, a := range q.Elems {
			c.checkPattern(a)
		}
		if q.Rest != nil {
			c.checkPattern(q.Rest)
		}
	case *ast.TuplePattern:
		for _, a := range q.Elems {
			c.checkPattern(a)
		}
	}
}

// makesTest reports whether e is a call of test or describe with its two
// arguments.
func makesTest(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) != 2 {
		return false
	}
	id, ok := call.Fn.(*ast.Ident)
	return ok && (id.Name == "test" || id.Name == "describe")
}

// holdsTest reports whether a top-level binding's value is a test: a call of
// test or describe, another top-level binding that holds one, or a call of a
// top-level function declared to return a Test.
func (c *unusedChecker) holdsTest(e ast.Expr) bool {
	if id, ok := e.(*ast.Ident); ok {
		return c.tests[id.Name]
	}
	if call, ok := e.(*ast.CallExpr); ok {
		if id, ok := call.Fn.(*ast.Ident); ok && c.testMakers[id.Name] {
			return true
		}
	}
	return makesTest(e)
}

// makesTests reports whether e is a lambda whose last expression holds a test.
func (c *unusedChecker) makesTests(e ast.Expr) bool {
	lam, ok := e.(*ast.LambdaExpr)
	if !ok {
		return false
	}
	if lam.Body != nil {
		return c.holdsTest(lam.Body)
	}
	if len(lam.Block) == 0 {
		return false
	}
	last, ok := lam.Block[len(lam.Block)-1].(*ast.ExprStmt)
	return ok && c.holdsTest(last.Expr)
}
