package checker

import (
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/types"
)

// This file holds what goes into a list or a dict to its element type. A dict
// literal has no value type of its own, since a dict often holds a mixture, so
// it fits any Dict[V]: where one is wanted, each value written in it is held to
// V here. And append and put take a value that has to be of the element type of
// their list or dict. A value of no known type is left to the running program.

// checkDictValues holds the values of the dict literals in e to the types that
// want, the type e is put into, gives them. It follows what is written: the
// literal itself, and one inside a list, a tuple, a dict or a constructor
// (called or piped into), or given by a branch of an if or an arm of a match.
func (c *Checker) checkDictValues(e ast.Expr, want types.Type) {
	if e == nil || want == nil {
		return
	}
	want = types.Peel(want)
	switch e := e.(type) {
	case *ast.MapLit:
		m, ok := want.(types.MapType)
		if !ok {
			return
		}
		for i, v := range e.Vals {
			if got := c.typeOf(v); bothKnown(m.Val, got) && !c.assignable(unaliased(m.Val), unaliased(got)) {
				c.addError(v.Pos(), "Dict key %s: expected %s but got %s%s",
					ast.ExprString(e.Keys[i]), m.Val, got, c.fitNote(m.Val, got))
				continue
			}
			c.checkDictValues(v, m.Val)
		}
	case *ast.ListLit:
		if l, ok := want.(types.ListType); ok {
			for _, item := range e.Items {
				c.checkDictValues(item, l.Elem)
			}
		}
	case *ast.TupleLit:
		if t, ok := want.(types.TupleType); ok && len(t.Elems) == len(e.Elems) {
			for i, el := range e.Elems {
				c.checkDictValues(el, t.Elems[i])
			}
		}
	case *ast.CallExpr:
		c.checkBuiltDictValues(e.Fn, c.callArgs(e), want)
	case *ast.PipeExpr:
		// A call on the right has the value on the left among its arguments;
		// a bare name there is called with that value alone.
		switch right := e.Right.(type) {
		case *ast.CallExpr:
			c.checkDictValues(right, want)
		case *ast.Ident:
			c.checkBuiltDictValues(right, []ast.Expr{e.Left}, want)
		}
	case *ast.IfStmt:
		c.checkBranchDictValues(e.Body, want)
		c.checkBranchDictValues(e.ElseBody, want)
	case *ast.MatchExpr:
		for _, arm := range e.Arms {
			c.checkDictValues(arm.Body, want)
		}
	case *ast.BlockExpr:
		c.checkBranchDictValues(e.Stmts, want)
	}
}

// checkBranchDictValues is checkDictValues for the value of a block: its last
// expression.
func (c *Checker) checkBranchDictValues(stmts []ast.Stmt, want types.Type) {
	if len(stmts) == 0 {
		return
	}
	if es, ok := stmts[len(stmts)-1].(*ast.ExprStmt); ok {
		c.checkDictValues(es.Expr, want)
	}
}

// checkBuiltDictValues is checkDictValues for the arguments of a constructor:
// in Ok({...}) where a Result[Dict[Int], String] is wanted, the type arguments
// wanted say what the field of Ok is.
// Whether fn is the constructor or a binding that took its name is what was
// recorded when the call was inferred: the scope of a branch that bound it is
// gone by now.
func (c *Checker) checkBuiltDictValues(fn ast.Expr, args []ast.Expr, want types.Type) {
	id, ok := fn.(*ast.Ident)
	if !ok || c.info.TakenByBinding[id] {
		return
	}
	kt, ok := c.info.StructTypes[id.Name]
	if !ok || len(kt.Fields) != len(args) {
		return
	}
	switch w := want.(type) {
	case types.SumType:
		if c.info.VariantSum[id.Name] != w.Name {
			return
		}
	case types.StructType:
		if w.Name != kt.Name {
			return
		}
	default:
		return
	}
	for i, f := range c.variantFields(kt, want) {
		c.checkDictValues(args[i], f.Type)
	}
}

// unaliased is t with the aliases taken off it, and off the elements of a list
// and the values of a dict in it. An alias is the type it names, but the Equals
// of a struct or a newtype does not see through one it is given.
func unaliased(t types.Type) types.Type {
	switch u := types.Unwrap(t).(type) {
	case types.ListType:
		return types.ListType{Elem: unaliased(u.Elem)}
	case types.MapType:
		return types.MapType{Val: unaliased(u.Val)}
	default:
		return u
	}
}

// bothKnown reports whether the type wanted and the type given are both known,
// so that one can be held to the other.
func bothKnown(want, got types.Type) bool {
	return want != nil && got != nil && !types.IsAny(types.Unwrap(want)) && !types.IsAny(types.Unwrap(got))
}

// checkElemArg holds the value append and put add to the element type of the
// list, or the value type of the dict, they are given. No other builtin takes
// a value of the element type of an argument. Effects are not looked at: the
// result has the effects of what was added (see keptEffects).
func (c *Checker) checkElemArg(name string, args []ast.Expr) {
	var at int
	var want types.Type
	switch {
	case name == "append" && len(args) == 2:
		l, ok := types.Peel(c.typeOf(args[0])).(types.ListType)
		if !ok {
			return
		}
		at, want = 1, l.Elem
	case name == "put" && len(args) == 3:
		m, ok := types.Peel(c.typeOf(args[0])).(types.MapType)
		if !ok {
			return
		}
		at, want = 2, m.Val
	default:
		return
	}
	// Not assignable, which would refuse effects too.
	if got := c.typeOf(args[at]); bothKnown(want, got) && (types.MakesGoError(want, got) || !unaliased(want).Equals(unaliased(got))) {
		c.addError(args[at].Pos(), "Argument %d: expected %s but got %s%s", at+1, want, got, c.fitNote(want, got))
		return
	}
	c.checkDictValues(args[at], want)
}
