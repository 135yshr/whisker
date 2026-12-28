package checker

import (
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// The functions given to parMap and par2 .. par8 are checked as verify -strict
// checks them, with or without -strict: what cannot be shown to have no side
// effects counts as having them (see effects.go). Without -strict the checker
// lets a pure function call a value of unknown type or a method of a Go value,
// and the type of the function says nothing of it; a function that reaches
// par2 through a name, a parameter, a binding or a field would then be taken
// as pure. So a program that calls one of them is checked once more, strictly,
// and only what that check says of the calls of parMap and par2 .. par8 is
// kept.
//
// Two things a strict check would refuse, and this one has to see through:
//
//   - a named function declared pure whose body calls what cannot be shown
//     pure. Strictly it is an error in the function; here the function is
//     taken as having effects, so that what calls it, or hands it to par2,
//     has them too;
//   - a function that cannot be shown pure put where a function type is
//     written without the effect marker: a parameter, a binding, a field, a
//     result. Strictly it is an error where it is put; here the written type
//     is taken as having effects, so that what is read back from it has them
//     too.
//
// Each is found as the check goes, and may be used above where it is found, so
// the check is run again until it finds nothing new.

// parPass is what the strict check of the calls of parMap and par2 .. par8
// has found so far.
type parPass struct {
	// doubted are the named functions declared pure that call what cannot be
	// shown to have no side effects.
	doubted map[*ast.FuncStmt]bool
	// tainted are the function types written without the effect marker that
	// were given a function that cannot be shown to have none.
	tainted map[*ast.FuncTypeExpr]bool
	// errs are the errors about the calls of parMap and par2 .. par8.
	errs []*TypeError
}

// found is how many things the pass has found.
func (p *parPass) found() int { return len(p.doubted) + len(p.tainted) }

// checkParStrictly checks prog again, strictly, as many times as it takes, and
// adds what the last check said of the calls of parMap and par2 .. par8.
func (c *Checker) checkParStrictly(prog *ast.Program) {
	pass := &parPass{doubted: map[*ast.FuncStmt]bool{}, tainted: map[*ast.FuncTypeExpr]bool{}}
	for {
		before := pass.found()
		pass.errs = nil
		s := newChecker()
		s.strict = true
		s.testFile = c.testFile
		s.goPackages, s.info.GoPackages = c.goPackages, c.goPackages
		s.goMemberErrors = c.goMemberErrors
		s.par = pass
		s.check(prog)
		if pass.found() == before {
			break
		}
	}
	for _, e := range pass.errs {
		c.addError(e.Pos, "%s", e.Message)
	}
}

// parError reports a call of parMap or par2 .. par8 that takes a function not
// shown to be pure. In the strict check it is kept for the program's own check.
func (c *Checker) parError(pos token.Position, format string, args ...any) {
	before := len(c.errors)
	c.addError(pos, format, args...)
	if c.par != nil && len(c.errors) > before {
		c.par.errs = append(c.par.errs, c.errors[len(c.errors)-1])
	}
}

// doubt notes, in the strict check of the calls of parMap and par2 .. par8, a
// named function declared pure that does something with effects.
func (c *Checker) doubt(f *fnContext) {
	if c.par != nil && f.decl != nil {
		c.par.doubted[f.decl] = true
	}
}

// doubted reports whether the strict check takes fn, declared pure, as having
// effects.
func (c *Checker) doubted(fn *ast.FuncStmt) bool {
	return c.par != nil && c.par.doubted[fn]
}

// taint notes, in the strict check of the calls of parMap and par2 .. par8, a
// function type written without the effect marker that was given a function
// that cannot be shown to have none.
func (c *Checker) taint(want types.Type) {
	if c.par == nil {
		return
	}
	if ft, ok := types.Unwrap(want).(types.FuncType); ok && !ft.Effect {
		if written, isWritten := ft.Written.(*ast.FuncTypeExpr); isWritten && written != nil {
			c.par.tainted[written] = true
		}
	}
}

// tainted reports whether the strict check takes the function type written as
// t as having effects.
func (c *Checker) tainted(t *ast.FuncTypeExpr) bool {
	return c.par != nil && c.par.tainted[t]
}

// taintAll is taint for every function type written without the effect marker
// that want holds: the function it is, the one it returns, the elements of a
// list or a tuple, the values of a dict, the arguments of a generic type and
// the fields of a struct. A value of no known type put there could hold a
// function that has effects in any of them.
func (c *Checker) taintAll(want types.Type) {
	if c.par == nil {
		return
	}
	c.taintIn(want, map[string]bool{})
}

func (c *Checker) taintIn(t types.Type, seen map[string]bool) {
	switch x := types.Unwrap(t).(type) {
	case types.FuncType:
		c.taint(x)
		c.taintIn(x.Return, seen)
	case types.ListType:
		c.taintIn(x.Elem, seen)
	case types.MapType:
		c.taintIn(x.Val, seen)
	case types.TupleType:
		for _, e := range x.Elems {
			c.taintIn(e, seen)
		}
	case types.StructType:
		if !c.enterType(x.Name, x.Args, seen) {
			return
		}
		if st, ok := c.info.StructTypes[x.Name]; ok {
			for _, f := range st.Fields {
				c.taintIn(f.Type, seen)
			}
		}
	case types.SumType:
		if !c.enterType(x.Name, x.Args, seen) {
			return
		}
		if st, ok := c.info.SumTypes[x.Name]; ok {
			for _, v := range st.Variants {
				for _, f := range v.Fields {
					c.taintIn(f.Type, seen)
				}
			}
		}
	}
}

// enterType is taintIn for the arguments of a struct or a sum, and reports
// whether its fields are still to be gone into. Each is gone into once: a type
// that holds itself, even with ever larger arguments, is not gone into again,
// and its fields are those of its declaration, whatever its arguments.
func (c *Checker) enterType(name string, args []types.Type, seen map[string]bool) bool {
	for _, a := range args {
		c.taintIn(a, seen)
	}
	if seen[name] {
		return false
	}
	seen[name] = true
	return true
}

// effectsFit reports whether a value of type src, which Equals already lets
// stand where dst is wanted, fits it as far as effects go: every function in
// src that has effects is in a place dst says has them. Equals does not look
// at effects at any depth, so this goes into what a function returns, the
// elements of a list or a tuple, the values of a dict and the arguments of a
// generic type or a decoder. A parameter is looked at the other way round: what
// dst says a function is given has to fit what src takes, so a function that
// takes a pure function does not fit where it may be given one with effects.
// Each written function type that does not fit is tainted (see taint).
func (c *Checker) effectsFit(dst, src types.Type) bool {
	if dst == nil || src == nil {
		return true
	}
	fits := true
	switch d := types.Unwrap(dst).(type) {
	case types.FuncType:
		s, ok := types.Unwrap(src).(types.FuncType)
		if !ok {
			return true
		}
		if !types.EffectFits(d, s) {
			c.taint(d)
			fits = false
		}
		if !c.effectsFit(d.Return, s.Return) {
			fits = false
		}
		for i := range min(len(d.Params), len(s.Params)) {
			if !c.effectsFit(s.Params[i], d.Params[i]) {
				fits = false
			}
		}
	case types.ListType:
		if s, ok := types.Unwrap(src).(types.ListType); ok {
			fits = c.effectsFit(d.Elem, s.Elem)
		}
	case types.MapType:
		if s, ok := types.Unwrap(src).(types.MapType); ok {
			fits = c.effectsFit(d.Val, s.Val)
		}
	case types.DecoderType:
		if s, ok := types.Unwrap(src).(types.DecoderType); ok {
			fits = c.effectsFit(d.Elem, s.Elem)
		}
	case types.TupleType:
		if s, ok := types.Unwrap(src).(types.TupleType); ok && len(s.Elems) == len(d.Elems) {
			for i := range d.Elems {
				if !c.effectsFit(d.Elems[i], s.Elems[i]) {
					fits = false
				}
			}
		}
	case types.StructType:
		if s, ok := types.Unwrap(src).(types.StructType); ok {
			fits = c.argsFit(d.Args, s.Args)
		}
	case types.SumType:
		if s, ok := types.Unwrap(src).(types.SumType); ok {
			fits = c.argsFit(d.Args, s.Args)
		}
	}
	return fits
}

// argsFit is effectsFit for the arguments of a generic type.
func (c *Checker) argsFit(dst, src []types.Type) bool {
	if len(dst) != len(src) {
		return true
	}
	fits := true
	for i := range dst {
		if !c.effectsFit(dst[i], src[i]) {
			fits = false
		}
	}
	return fits
}

// joinEffects is the type of a value that is either of a or of b, two types
// Equals takes as the same: every function in it has effects where it has
// them in either, in what a function returns, the elements of a list or a
// tuple, the values of a dict and the arguments of a generic type as well. A
// parameter of a function type is the other way round: the function may be
// given one with effects only where both take one.
func joinEffects(a, b types.Type) types.Type {
	if j, changed := combineEffects(a, b, false); changed {
		return j
	}
	return a
}

// combineEffects is joinEffects, or with meet its dual, where a function has
// effects only where it has them in both; and whether the answer differs from
// a in its effects. What a function returns is combined the same way, and its
// parameters the other way.
func combineEffects(a, b types.Type, meet bool) (types.Type, bool) {
	if a == nil || b == nil {
		return a, false
	}
	// What either may be and the other says nothing of.
	if u, ok := types.Unwrap(b).(types.AnyType); ok && u.Effect && !meet {
		return markEffect(a, true), true
	}
	switch x := types.Unwrap(a).(type) {
	case types.FuncType:
		y, ok := types.Unwrap(b).(types.FuncType)
		if !ok {
			return a, false
		}
		changed := false
		effect := x.Effect || y.Effect
		if meet {
			effect = x.Effect && y.Effect
		}
		if effect != x.Effect {
			x.Effect, changed = effect, true
		}
		if r, ch := combineEffects(x.Return, y.Return, meet); ch {
			x.Return, changed = r, true
		}
		if len(x.Params) == len(y.Params) {
			if params, ch := combineAll(x.Params, y.Params, !meet); ch {
				x.Params, changed = params, true
			}
		}
		return x, changed
	case types.ListType:
		if y, ok := types.Unwrap(b).(types.ListType); ok {
			if e, ch := combineEffects(x.Elem, y.Elem, meet); ch {
				return types.ListType{Elem: e}, true
			}
		}
	case types.MapType:
		if y, ok := types.Unwrap(b).(types.MapType); ok {
			if v, ch := combineEffects(x.Val, y.Val, meet); ch {
				return types.MapType{Val: v}, true
			}
		}
	case types.DecoderType:
		if y, ok := types.Unwrap(b).(types.DecoderType); ok {
			if e, ch := combineEffects(x.Elem, y.Elem, meet); ch {
				return types.DecoderType{Elem: e}, true
			}
		}
	case types.TupleType:
		if y, ok := types.Unwrap(b).(types.TupleType); ok && len(x.Elems) == len(y.Elems) {
			if elems, ch := combineAll(x.Elems, y.Elems, meet); ch {
				return types.TupleType{Elems: elems}, true
			}
		}
	case types.StructType:
		if y, ok := types.Unwrap(b).(types.StructType); ok && len(x.Args) == len(y.Args) {
			if args, ch := combineAll(x.Args, y.Args, meet); ch {
				x.Args = args
				return x, true
			}
		}
	case types.SumType:
		if y, ok := types.Unwrap(b).(types.SumType); ok && len(x.Args) == len(y.Args) {
			if args, ch := combineAll(x.Args, y.Args, meet); ch {
				x.Args = args
				return x, true
			}
		}
	}
	return a, false
}

// combineAll is combineEffects for two lists of types of the same length. It
// answers a new list, never one shared with a or b.
func combineAll(a, b []types.Type, meet bool) ([]types.Type, bool) {
	out := make([]types.Type, len(a))
	changed := false
	for i := range a {
		var ch bool
		out[i], ch = combineEffects(a[i], b[i], meet)
		changed = changed || ch
	}
	return out, changed
}
