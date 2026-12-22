package checker

import (
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/types"
)

// The runtime takes only an Int as a list's index and as a bound of slice: it
// stops on anything else, whatever its value. So what is known here not to be an
// Int is refused. A type that is not known, a type parameter included, is left
// to the runtime.

// checkListIndex refuses xs[i] where i is known not to be an Int. A Dict is
// keyed rather than indexed and is left alone. Of a container whose type is not
// known, only a number or a new type that no container takes is refused.
func (c *Checker) checkListIndex(e *ast.IndexExpr, container types.Type) {
	index := c.typeOf(e.Index)
	switch types.Peel(container).(type) {
	case types.ListType:
		switch types.Unwrap(index).(type) {
		case types.FloatType, types.StringType, types.BoolType:
			c.notAnInt(e.Index, "a list index is", index)
			return
		}
	case types.AnyType, nil:
	default:
		return
	}
	switch types.Unwrap(index).(type) {
	case types.UIntType, types.RuneType, types.NewType:
		c.notAnInt(e.Index, "a list index is", index)
	}
}

// checkSliceBounds refuses a start or an end of slice(s, start, end) that is
// known not to be an Int.
func (c *Checker) checkSliceBounds(args []ast.Expr) {
	if len(args) != 3 {
		return
	}
	for _, a := range args[1:] {
		t := c.typeOf(a)
		switch types.Unwrap(t).(type) {
		case types.UIntType, types.RuneType, types.NewType, types.FloatType, types.StringType, types.BoolType:
			c.notAnInt(a, "slice takes", t)
		}
	}
}

// notAnInt says that e, of the type got, stands where an Int is wanted, and how
// to get one from it where there is a way.
func (c *Checker) notAnInt(e ast.Expr, what string, got types.Type) {
	written := ast.ExprStringSpelled(e)
	how := ""
	switch t := types.Unwrap(got).(type) {
	case types.UIntType:
		how = ": toInt(" + written + ") gives it as an Option[Int]"
	case types.RuneType:
		how = ": runeToInt(" + written + ") gives it"
	case types.NewType:
		switch types.Unwrap(t.Underlying).(type) {
		case types.IntType:
			how = ": write " + written + ".value"
		case types.UIntType:
			how = ": toInt(" + written + ".value) gives it as an Option[Int]"
		}
	}
	name := c.typeName(got)
	article := "a "
	if _, ok := types.Unwrap(got).(types.NewType); ok {
		article = ""
	}
	c.addError(e.Pos(), "%s an Int, but this is %s%s%s", what, article, name, how)
}
