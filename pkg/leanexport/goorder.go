package leanexport

import (
	"slices"

	"github.com/135yshr/whisker/pkg/goreader"
)

// The order gc evaluates an expression in, which the steps of a Go function
// follow, as the model of verify does (see goorder.go in pkg/verify): gc
// walks an expression from left to right, depth first, and moves each call,
// len, make, append, slice expression, []rune(s), map written out, && and ||
// into a temporary where it meets it, with what it needs first. What is
// left, the divisions, shifts, indexes and dereferences, is evaluated
// afterwards, from left to right. So in 1/n + B(n), B(n) runs first and a
// panic in B is the one the program stops on. The values of a return or of an
// assignment are one group, as are the operands of any expression.
//
// The steps gathered are in two parts for it: those of what gc moves out
// (steps.moved) and the rest (steps.pre), which take puts together.

// goHoisted reports whether gc evaluates x where it meets it, ahead of what
// is left of the expression around it: a call, len, make, append, a slice
// expression, []rune(s), a map written out, and && and ||.
func goHoisted(x goreader.Expr) bool {
	switch x := x.(type) {
	case *goreader.Call, *goreader.Std, *goreader.Len, *goreader.Make, *goreader.Append, *goreader.Slice, *goreader.Runes:
		return true
	case *goreader.Binary:
		return x.Op == "&&" || x.Op == "||"
	case *goreader.Composite:
		return x.T.Kind == goreader.MapKind
	}
	return false
}

// whole runs f, which writes what is evaluated as one before what is left of
// the expression around it, and answers its steps: those gc moves out within
// it first, and then the rest.
func (t *goTranslator) whole(f func()) []step {
	moved, rest := t.st.apart(f)
	all := slices.Concat(moved, rest)
	t.st.moved = append(t.st.moved, all...)
	return all
}

// writeOrder writes the left side of a write by left and its value by value,
// and puts their steps in the order gc evaluates them: what it moves out of
// the left side, in the order written, then of the value; then what it
// computes of index, the index of a slice or an array (nil for a map, whose
// key is computed after the value); then what is left of the value, and last
// what is left of the left side.
func (t *goTranslator) writeOrder(index goreader.Expr, left, value func() *unsupported) *unsupported {
	outer, outerSteps := t.early, t.earlySteps
	t.early, t.earlySteps = map[goreader.Expr]bool{}, nil
	defer func() { t.early, t.earlySteps = outer, outerSteps }()
	if index != nil {
		goBeforeValue(index, t.early)
	}
	var err *unsupported
	moved, rest := t.st.apart(func() { err = left() })
	if err != nil {
		return err
	}
	early := t.earlySteps
	valueMoved, valueRest := t.st.apart(func() { err = value() })
	if err != nil {
		return err
	}
	t.st.moved = append(append(t.st.moved, moved...), valueMoved...)
	t.st.pre = slices.Concat(t.st.pre, early, valueRest, rest)
	return nil
}

// goBeforeValue marks what gc computes of the index of a write to an element
// of a slice or an array before it evaluates the value (see goBeforeValue in
// pkg/verify). Read from the outside in, a variable, a constant, an index of
// a slice, an array or a string, a field and a dereference are left in place,
// and what is under them is read by the same rule. Anything else, a sum, a
// negation, a conversion, a division, a shift, a comparison or a read of a
// map, is computed whole, with all it reads. So ys[zs[j]] = 10/d stops at the
// division, and ys[zs[j]+0] = 10/d at the index of zs.
func goBeforeValue(i goreader.Expr, into map[goreader.Expr]bool) {
	switch e := i.(type) {
	case *goreader.Lit, *goreader.Var:
		return
	case *goreader.Index:
		if e.X.Type().Kind != goreader.MapKind {
			goBeforeValue(e.X, into)
			goBeforeValue(e.I, into)
			return
		}
	case *goreader.Select:
		goBeforeValue(e.X, into)
		return
	case *goreader.Deref:
		goBeforeValue(e.X, into)
		return
	}
	// What gc moves out is evaluated before either.
	if !goHoisted(i) {
		into[i] = true
	}
}

// goHasCall reports whether an expression holds a call that is not a
// constant, which keeps gc from dropping an array that only its length is
// read of: of len(a) and of a range with no value it then evaluates all of a.
func goHasCall(x goreader.Expr) bool {
	switch x.(type) {
	case *goreader.Call, *goreader.Std, *goreader.Len, *goreader.Make, *goreader.Append, *goreader.Delete:
		return true
	}
	return slices.ContainsFunc(goOperands(x), goHasCall)
}

// goOperands are the expressions x is made of.
func goOperands(x goreader.Expr) []goreader.Expr {
	switch x := x.(type) {
	case *goreader.Unary:
		return []goreader.Expr{x.X}
	case *goreader.Binary:
		return []goreader.Expr{x.X, x.Y}
	case *goreader.Convert:
		return []goreader.Expr{x.X}
	case *goreader.Runes:
		return []goreader.Expr{x.X}
	case *goreader.RunesString:
		return []goreader.Expr{x.X}
	case *goreader.RuneWidth:
		return []goreader.Expr{x.X, x.At}
	case *goreader.ByteString:
		return []goreader.Expr{x.X}
	case *goreader.Index:
		return []goreader.Expr{x.X, x.I}
	case *goreader.Lookup:
		return []goreader.Expr{x.X, x.K}
	case *goreader.Slice:
		var out []goreader.Expr
		for _, o := range []goreader.Expr{x.X, x.Lo, x.Hi} {
			if o != nil {
				out = append(out, o)
			}
		}
		return out
	case *goreader.Composite:
		return slices.Concat(x.Keys, x.Fields)
	case *goreader.Select:
		return []goreader.Expr{x.X}
	case *goreader.Deref:
		return []goreader.Expr{x.X}
	case *goreader.Ref:
		return []goreader.Expr{x.X}
	case *goreader.IsNil:
		return []goreader.Expr{x.X}
	}
	return nil
}
