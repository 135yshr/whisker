package verify

import (
	"fmt"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/types"
)

// A Rune is a code point, and in the solver a 32-bit vector read as unsigned,
// so that an ordering is the unsigned one and an Int never mixes with it. The
// vector has values a Rune never has (above 0x10FFFF, and the surrogates), so
// each constant of the sort is held to the code points when it is declared
// (see holdsRune): a parameter, and an element or a result the solver is free
// to pick. What a program makes with a Rune is made of runes that are valid,
// since intToRune answers None for anything else.
//
// A Rune inside a list, a struct, a type of its own or a function type is not
// read yet: those values are built from parts the solver picks, a part at a
// time, and each would need the same hold.

// nestedRuneReason is why a type that holds a Rune inside another is refused.
const nestedRuneReason = "a Rune inside a list, a struct, a type of its own or a function type is not read yet (a Rune as a parameter, or in a tuple, is)"

// maxRuneDepth bounds the walk of a recursive type.
const maxRuneDepth = 12

// hasNestedRune reports whether t holds a Rune anywhere but as itself or as an
// element of a tuple.
func hasNestedRune(t types.Type) bool {
	switch u := types.Unwrap(t).(type) {
	case types.TupleType:
		for _, e := range u.Elems {
			if hasNestedRune(e) {
				return true
			}
		}
		return false
	case types.RuneType:
		return false
	}
	return mentionsRune(t, 0)
}

// mentionsRune reports whether a Rune is anywhere in t.
func mentionsRune(t types.Type, depth int) bool {
	if depth > maxRuneDepth {
		return false
	}
	switch u := types.Unwrap(t).(type) {
	case types.RuneType:
		return true
	case types.ListType:
		return mentionsRune(u.Elem, depth+1)
	case types.MapType:
		return mentionsRune(u.Val, depth+1)
	case types.TupleType:
		for _, e := range u.Elems {
			if mentionsRune(e, depth+1) {
				return true
			}
		}
	case types.FuncType:
		for _, p := range u.Params {
			if mentionsRune(p, depth+1) {
				return true
			}
		}
		return u.Return != nil && mentionsRune(u.Return, depth+1)
	case types.StructType:
		for _, a := range u.Args {
			if mentionsRune(a, depth+1) {
				return true
			}
		}
		for _, f := range u.Fields {
			if mentionsRune(f.Type, depth+1) {
				return true
			}
		}
	case types.SumType:
		for _, a := range u.Args {
			if mentionsRune(a, depth+1) {
				return true
			}
		}
		for _, v := range u.Variants {
			for _, f := range v.Fields {
				if mentionsRune(f.Type, depth+1) {
					return true
				}
			}
		}
	}
	return false
}

// runeValid is the term that is true when r, a bit vector of runeSort, is a
// code point: at most 0x10FFFF, and not in 0xD800 to 0xDFFF.
func runeValid(r string) string {
	return fmt.Sprintf("(and (bvule %s %s) (not (and (bvuge %s %s) (bvule %s %s))))",
		r, bvLit(0x10FFFF, runeSort), r, bvLit(0xD800, runeSort), r, bvLit(0xDFFF, runeSort))
}

// holdsRune states that a constant of the sort is a code point, when the sort
// is a Rune's.
func (t *translator) holdsRune(name string, s sort) {
	if s.isRune {
		t.assumptions = append(t.assumptions, runeValid(name))
	}
}

// runeToInt translates runeToInt(c): the code point as an Int, the bits of the
// Rune with 32 zeros before them.
func (t *translator) runeToInt(e *ast.CallExpr, shown ast.Expr, env scope) (val, error) {
	if len(e.Args) != 1 {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	c, err := t.expr(e.Args[0], env, nil)
	if err != nil {
		return val{}, err
	}
	if !c.sort.isRune {
		return val{}, unsup("runeToInt of something that is not a Rune (%s) is not supported", ast.ExprString(shown))
	}
	return val{term: fmt.Sprintf("((_ zero_extend 32) %s)", c.term), sort: sort{bits: 64, signed: true}}, nil
}

// intToRune translates intToRune(n): Some of the Rune with that code point, or
// None when n is no code point: negative, above 0x10FFFF, or a surrogate.
func (t *translator) intToRune(e *ast.CallExpr, shown ast.Expr, env scope) (val, error) {
	if len(e.Args) != 1 {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	n, err := t.expr(e.Args[0], env, nil)
	if err != nil {
		return val{}, err
	}
	if !n.sort.isInt() || !n.sort.signed || n.sort.bits != 64 {
		return val{}, unsup("intToRune of something that is not an Int (%s) is not supported", ast.ExprString(shown))
	}
	res := optionSort(runeSort)
	t.need(res)
	some, none := dictParts(sort{dict: &res})
	i64 := sort{bits: 64, signed: true}
	valid := fmt.Sprintf("(and (bvsge %s %s) (bvsle %s %s) (not (and (bvsge %s %s) (bvsle %s %s))))",
		n.term, bvLit(0, i64), n.term, bvLit(0x10FFFF, i64), n.term, bvLit(0xD800, i64), n.term, bvLit(0xDFFF, i64))
	term := fmt.Sprintf("(ite %s %s %s)", valid, some.build([]string{fmt.Sprintf("((_ extract 31 0) %s)", n.term)}), none.build(nil))
	return val{term: term, sort: res}, nil
}
