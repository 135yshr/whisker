package codegen

import (
	"fmt"
	"math"
	"strconv"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/token"
)

// comparisons are the operators a bound or an order is written with.
var comparisons = map[token.TokenType]string{
	token.GT: ">", token.GTE: ">=", token.LT: "<", token.LTE: "<=", token.EQ: "==",
}

// flipped is the comparison with its two sides swapped: 0 < x is x > 0.
var flipped = map[string]string{">": "<", ">=": "<=", "<": ">", "<=": ">=", "==": "=="}

// requiresHints are what the requires clauses of cp's function say of its
// inputs, in shapes simple enough to read, as the Go expressions of the
// rttesting.Hint each is: a bound on one parameter by a constant, `n >= 0`,
// `0.5 < x`, `len(xs) > 5`, and an order between two parameters of the same
// type, `lo <= hi`. A clause is read through its && into its parts; any other
// shape is left to the trial, which drops the inputs the clause refuses.
func requiresHints(cp contractProp) []string {
	idx := map[string]int{}
	for i, p := range cp.params {
		idx[p] = i
	}
	var hints []string
	var visit func(e ast.Expr)
	visit = func(e ast.Expr) {
		b, ok := e.(*ast.BinaryExpr)
		if !ok {
			return
		}
		if b.Op == token.AND {
			visit(b.Left)
			visit(b.Right)
			return
		}
		op, ok := comparisons[b.Op]
		if !ok {
			return
		}
		if h := hintOf(b.Left, op, b.Right, idx, cp.typeNames); h != "" {
			hints = append(hints, h)
		} else if h := hintOf(b.Right, flipped[op], b.Left, idx, cp.typeNames); h != "" {
			hints = append(hints, h)
		}
	}
	for _, r := range cp.fn.Requires {
		visit(r)
	}
	return hints
}

// hintOf is the hint of `left op right` with a parameter, or the length of
// one, on the left, or "" when that is not its shape.
func hintOf(left ast.Expr, op string, right ast.Expr, idx map[string]int, typeNames []string) string {
	switch l := left.(type) {
	case *ast.Ident:
		i, ok := idx[l.Name]
		if !ok {
			return ""
		}
		tn := typeNames[i]
		if r, ok := right.(*ast.Ident); ok {
			j, isParam := idx[r.Name]
			if isParam {
				return orderHint(i, op, j, typeNames)
			}
			return ""
		}
		v, ok := constantOf(right)
		if !ok {
			return ""
		}
		if lit := v.goValue(tn); lit != "" {
			return fmt.Sprintf("rt_testing.Bound(%d, %q, %s)", i, op, lit)
		}
	case *ast.CallExpr:
		fn, ok := l.Fn.(*ast.Ident)
		if !ok || fn.Name != "len" || len(l.Args) != 1 {
			return ""
		}
		p, ok := l.Args[0].(*ast.Ident)
		if !ok {
			return ""
		}
		i, ok := idx[p.Name]
		if !ok || !isListTypeName(typeNames[i]) {
			return ""
		}
		if v, ok := constantOf(right); ok && v.kind == constInt {
			return fmt.Sprintf("rt_testing.LenBound(%d, %q, %d)", i, op, v.i)
		}
	}
	return ""
}

// orderHint is the hint of `params[i] op params[j]`, two parameters of one type
// whose values are ordered, with the lesser on the left: a > b is b < a.
func orderHint(i int, op string, j int, typeNames []string) string {
	if i == j || typeNames[i] != typeNames[j] {
		return ""
	}
	switch typeNames[i] {
	case "int", "uint", "float", "rune":
	default:
		return ""
	}
	switch op {
	case "<", "<=":
		return fmt.Sprintf("rt_testing.Order(%d, %q, %d)", i, op, j)
	case ">", ">=":
		return fmt.Sprintf("rt_testing.Order(%d, %q, %d)", j, flipped[op], i)
	}
	return ""
}

// isListTypeName reports whether a generator's name is that of a list.
func isListTypeName(tn string) bool {
	return tn == "list" || len(tn) > 5 && tn[:5] == "list["
}

type constKind int

const (
	constInt constKind = iota + 1
	constUInt
	constFloat
	constRune
)

// constant is the value of an expression of literals.
type constant struct {
	kind constKind
	i    int64
	u    uint64
	f    float64
	r    rune
}

// constantOf is the value of e when it is a literal, a negated one, or a sum
// or difference of them of one type that does not overflow.
func constantOf(e ast.Expr) (constant, bool) {
	switch e := e.(type) {
	case *ast.IntLit:
		return constant{kind: constInt, i: e.Value}, true
	case *ast.UIntLit:
		return constant{kind: constUInt, u: e.Value}, true
	case *ast.FloatLit:
		return constant{kind: constFloat, f: e.Value}, true
	case *ast.RuneLit:
		return constant{kind: constRune, r: e.Value}, true
	case *ast.UnaryExpr:
		v, ok := constantOf(e.Right)
		if !ok || e.Op != token.MINUS {
			return constant{}, false
		}
		switch {
		case v.kind == constInt && v.i != math.MinInt64:
			v.i = -v.i
			return v, true
		case v.kind == constFloat:
			v.f = -v.f
			return v, true
		}
	case *ast.BinaryExpr:
		if e.Op != token.PLUS && e.Op != token.MINUS {
			return constant{}, false
		}
		a, okA := constantOf(e.Left)
		b, okB := constantOf(e.Right)
		if !okA || !okB || a.kind != b.kind {
			return constant{}, false
		}
		minus := e.Op == token.MINUS
		switch a.kind {
		case constInt:
			if minus {
				if b.i == math.MinInt64 {
					return constant{}, false
				}
				b.i = -b.i
			}
			s := a.i + b.i
			if (b.i > 0 && s < a.i) || (b.i < 0 && s > a.i) {
				return constant{}, false
			}
			return constant{kind: constInt, i: s}, true
		case constUInt:
			if minus && b.u > a.u || !minus && a.u+b.u < a.u {
				return constant{}, false
			}
			if minus {
				return constant{kind: constUInt, u: a.u - b.u}, true
			}
			return constant{kind: constUInt, u: a.u + b.u}, true
		case constFloat:
			if minus {
				return constant{kind: constFloat, f: a.f - b.f}, true
			}
			return constant{kind: constFloat, f: a.f + b.f}, true
		}
	}
	return constant{}, false
}

// goValue is the Go expression of the boxed value of v for a parameter whose
// generator is tn, or "" when v is not of that type.
func (v constant) goValue(tn string) string {
	switch {
	case tn == "int" && v.kind == constInt:
		return fmt.Sprintf("rt.NewInt(%d)", v.i)
	case tn == "uint" && v.kind == constUInt:
		return fmt.Sprintf("rt.NewUInt(%d)", v.u)
	case tn == "float" && v.kind == constFloat && !math.IsInf(v.f, 0) && !math.IsNaN(v.f):
		return "rt.NewFloat(" + strconv.FormatFloat(v.f, 'g', -1, 64) + ")"
	case tn == "rune" && v.kind == constRune:
		return fmt.Sprintf("rt.NewRune(%d)", v.r)
	}
	return ""
}
