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
// the left side, in the order written, then of the value; then what is left
// of the value, and last what is left of the left side.
func (t *goTranslator) writeOrder(left, value func() *unsupported) *unsupported {
	var err *unsupported
	moved, rest := t.st.apart(func() { err = left() })
	if err != nil {
		return err
	}
	valueMoved, valueRest := t.st.apart(func() { err = value() })
	if err != nil {
		return err
	}
	t.st.moved = append(append(t.st.moved, moved...), valueMoved...)
	t.st.pre = append(append(t.st.pre, valueRest...), rest...)
	return nil
}
