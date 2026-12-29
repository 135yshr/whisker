package verify

import "github.com/135yshr/whisker/pkg/goreader"

// The order Go evaluates an expression in.
//
// The language says only that the function calls of an expression, and its
// && and ||, happen in the order they are written; the other operands may
// come in any order. gc (cmd/compile/internal/walk, order.go) walks an
// expression from left to right, depth first, and moves each call into a
// temporary where it meets it, with what it needs first. What is left, the
// divisions, shifts, indexes and dereferences, is evaluated afterwards, from
// left to right. So in
//
//	1/n + B(n)
//
// B(n) runs before 1/n, and a panic in B is the first, though it is written
// last. The model follows gc, since a proof is of the program that gc makes;
// DiffGo compares the two on the Go of the user's own toolchain.
//
// The nodes gc moves out are the calls, len, make, append, a slice
// expression, []rune(s), a map literal (built entry by entry), and && and ||
// (each is a statement of its own, whose right side is reached only where the
// left does not decide). goGroup translates them first, in that order, and
// keeps each value for the node, so that translating the expression finds it
// where the node is, instead of translating it again. The obligations are
// made in the order the nodes are translated, so the first counterexample
// named is the panic Go raises first.
//
// The values of a return or of an assignment are one group, as are the
// operands of any expression, a call's arguments and the elements of a
// literal: the calls of the second value run before what is left of the
// first.

// goOrdKey is a node of one expansion of a Go function: a function that calls
// itself is expanded once for each call, over the same nodes.
type goOrdKey struct {
	fr *goFrame
	e  goreader.Expr
}

// goOrdered reports whether gc moves e into a temporary where it meets it.
func goOrdered(e goreader.Expr) bool {
	switch e := e.(type) {
	case *goreader.Call, *goreader.IfaceCall, *goreader.Std, *goreader.Len, *goreader.Make, *goreader.Append, *goreader.Slice, *goreader.Runes:
		return true
	case *goreader.Binary:
		return e.Op == "&&" || e.Op == "||"
	case *goreader.Composite:
		return e.T.Kind == goreader.MapKind
	}
	return false
}

// goAtomic reports whether the nodes under e are not met by the walk of an
// expression around it: the right side of && and || is reached only where the
// left does not decide, and the entries of a map literal are put one at a
// time. Each is translated, where it is, as a group of its own.
func goAtomic(e goreader.Expr) bool {
	switch e := e.(type) {
	case *goreader.Binary:
		return e.Op == "&&" || e.Op == "||"
	case *goreader.Composite:
		return e.T.Kind == goreader.MapKind
	}
	return false
}

// goKids are the operands of e, in the order they are written.
func goKids(e goreader.Expr) []goreader.Expr {
	switch e := e.(type) {
	case *goreader.Unary:
		return []goreader.Expr{e.X}
	case *goreader.Binary:
		return []goreader.Expr{e.X, e.Y}
	case *goreader.Convert:
		return []goreader.Expr{e.X}
	case *goreader.Runes:
		return []goreader.Expr{e.X}
	case *goreader.RunesString:
		return []goreader.Expr{e.X}
	case *goreader.RuneWidth:
		return []goreader.Expr{e.X, e.At}
	case *goreader.ByteString:
		return []goreader.Expr{e.X}
	case *goreader.Call:
		return e.Args
	case *goreader.IfaceCall:
		return append([]goreader.Expr{e.Recv}, e.Args...)
	case *goreader.Std:
		return e.Args
	case *goreader.Len:
		return []goreader.Expr{e.X}
	case *goreader.Index:
		return []goreader.Expr{e.X, e.I}
	case *goreader.Slice:
		return []goreader.Expr{e.X, e.Lo, e.Hi}
	case *goreader.Composite:
		return writtenOrder(e)
	case *goreader.Append:
		return append([]goreader.Expr{e.X}, e.Elems...)
	case *goreader.Make:
		// Cap is nil where there is none.
		return []goreader.Expr{e.N, e.Cap}
	case *goreader.Update:
		return []goreader.Expr{e.X, e.I, e.V}
	case *goreader.Ref:
		return []goreader.Expr{e.X}
	case *goreader.Deref:
		return []goreader.Expr{e.X}
	case *goreader.Lookup:
		return []goreader.Expr{e.X, e.K}
	case *goreader.Delete:
		return []goreader.Expr{e.X, e.K}
	case *goreader.IsNil:
		return []goreader.Expr{e.X}
	case *goreader.Select:
		return []goreader.Expr{e.X}
	}
	return nil
}

// goGroup translates the nodes of roots that gc moves out first, in the order
// it does, and then runs eval, which translates the roots and finds those
// values. The values are kept for eval only.
func (t *translator) goGroup(fr *goFrame, env map[string]val, roots []goreader.Expr, eval func() error) error {
	if t.goHoisted == nil {
		t.goHoisted = map[goOrdKey]val{}
	}
	var added []goOrdKey
	defer func() {
		for _, k := range added {
			delete(t.goHoisted, k)
		}
	}()
	var visit func(e goreader.Expr) error
	visit = func(e goreader.Expr) error {
		if e == nil {
			return nil
		}
		key := goOrdKey{fr, e}
		if _, done := t.goHoisted[key]; done {
			return nil
		}
		if !goAtomic(e) {
			for _, k := range goKids(e) {
				if err := visit(k); err != nil {
					return err
				}
			}
		}
		if goOrdered(e) {
			v, err := t.goNode(fr, e, env)
			if err != nil {
				return err
			}
			t.goHoisted[key] = v
			added = append(added, key)
		}
		return nil
	}
	for _, r := range roots {
		if err := visit(r); err != nil {
			return err
		}
	}
	return eval()
}

// goExpr translates a Go expression, in the order Go evaluates it.
func (t *translator) goExpr(fr *goFrame, e goreader.Expr, env map[string]val) (val, error) {
	key := goOrdKey{fr, e}
	if v, ok := t.goHoisted[key]; ok {
		return v, nil
	}
	switch e.(type) {
	case *goreader.Lit, *goreader.Var, *goreader.Nil:
		return t.goNode(fr, e, env)
	}
	var out val
	err := t.goGroup(fr, env, []goreader.Expr{e}, func() error {
		if v, ok := t.goHoisted[key]; ok {
			out = v
			return nil
		}
		var err error
		out, err = t.goNode(fr, e, env)
		return err
	})
	return out, err
}

// goBeforeValue translates what gc computes of the index i of a write to an
// element of a slice or an array before it evaluates the value, and keeps it
// for the index. This is the whole order of a write ys[i] = v (cmd/compile,
// walk/assign.go and safeExpr):
//
//  1. The calls of both sides, those of i first, with len, make, append,
//     slice expressions, []rune(s), map literals, && and || (see goOrdered).
//  2. What gc computes of i (early): of i read from the outside in, a
//     variable, a constant, an index of a slice, an array or a string, a
//     field and a dereference are left in place, and what is under them is
//     read by the same rule (a call or a len there was done in 1). Anything
//     else, a sum, a negation, a conversion, a division, a shift, a
//     comparison or a read of a map, is computed whole into a temporary,
//     with whatever it reads.
//  3. The value v.
//  4. What was left of i (late), and last the check that i is in range.
//
// So ys[zs[j]] = 10/d stops at the division, and ys[zs[j]+0] = 10/d and
// ys[int(zs[j])] = 10/d at the index of zs; ys[1/d] = ys[k] stops at the
// division, and ys[zs[j]] = ys[k] at the index of ys. Arrays are as slices.
//
// A map m[key] = v is different: v is evaluated before all that is left of
// key once its calls are made, computed or not, so m[zs[j]+0] = 10/d stops at
// the division; the check of m against nil is last.
//
// ys[i] += v is ys[i] = ys[i] + v, so the index is checked before what v
// divides by: the reader takes only a variable or a constant there.
//
// Of an array, not a slice, len(a) and a range with no second variable (for
// i := range a, not for i, _ := range a, which evaluates all of a) are a
// constant and evaluate nothing where a holds no call that is not a constant
// (a builtin such as len of a slice or min counts, a conversion does not):
// len(g[j]) of a [2][3]int does not stop on j. Where a holds one, all of a is
// evaluated, the indexes and divisions in it too, and len(g[f()]) stops on
// what f gives if it is out of range. goreader reads the first as a constant.
//
// added gathers what is kept, for the caller to drop.
func (t *translator) goBeforeValue(fr *goFrame, env map[string]val, i goreader.Expr, added *[]goOrdKey) error {
	switch e := i.(type) {
	case *goreader.Lit, *goreader.Var:
		return nil
	case *goreader.Index:
		if e.X.Type().Kind != goreader.MapKind {
			if err := t.goBeforeValue(fr, env, e.X, added); err != nil {
				return err
			}
			return t.goBeforeValue(fr, env, e.I, added)
		}
	case *goreader.Select:
		return t.goBeforeValue(fr, env, e.X, added)
	case *goreader.Deref:
		return t.goBeforeValue(fr, env, e.X, added)
	}
	key := goOrdKey{fr, i}
	if _, done := t.goHoisted[key]; done {
		return nil
	}
	v, err := t.goExpr(fr, i, env)
	if err != nil {
		return err
	}
	t.goHoisted[key] = v
	*added = append(*added, key)
	return nil
}

// writtenOrder is the fields of a literal in the order Go evaluates them.
func writtenOrder(e *goreader.Composite) []goreader.Expr {
	if e.Order == nil {
		return e.Fields
	}
	out := make([]goreader.Expr, len(e.Order))
	for i, idx := range e.Order {
		out[i] = e.Fields[idx]
	}
	return out
}
