package checker

import (
	"slices"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/types"
)

// Effects that a type does not show.
//
// A dict written out, a list of mixed things and a builtin named as a value
// have no function type, so the effects of a function put into one are not in
// its type. Instead the unknown type says it may hold one (types.AnyType's
// Effect), and every unknown type made out of such a value says so too: what
// is read out of it, matched out of it or returned from a call given it.
// Calling one is then an effect, strict or not. A type the program writes as
// Dynamic says nothing, as it always has: verify -strict refuses those.

// carriesEffect reports whether a value of type t may be, or may hold, a
// function that has side effects.
func (c *Checker) carriesEffect(t types.Type) bool {
	seen := map[string]bool{}
	if c.carries(t, seen) {
		return true
	}
	// Nothing that was gone into reaches one, so none of it need be again.
	for name := range seen {
		c.declCarries[name] = false
	}
	return false
}

func (c *Checker) carries(t types.Type, seen map[string]bool) bool {
	if t == nil {
		return false
	}
	switch x := types.Unwrap(t).(type) {
	case types.AnyType:
		return x.Effect
	case types.FuncType:
		return x.Effect || c.carries(x.Return, seen)
	case types.ListType:
		return c.carries(x.Elem, seen)
	case types.MapType:
		return c.carries(x.Val, seen)
	case types.DecoderType:
		return c.carries(x.Elem, seen)
	case types.TupleType:
		return c.anyCarries(x.Elems, seen)
	case types.NewType:
		return c.declaredCarries("newtype "+x.Name, seen, func() bool { return c.carries(x.Underlying, seen) })
	case types.StructType:
		return c.anyCarries(x.Args, seen) || c.declaredCarries("struct "+x.Name, seen, func() bool {
			for _, f := range c.info.StructTypes[x.Name].Fields {
				if c.carries(f.Type, seen) {
					return true
				}
			}
			return false
		})
	case types.SumType:
		return c.anyCarries(x.Args, seen) || c.declaredCarries("sum "+x.Name, seen, func() bool {
			for _, v := range c.info.SumTypes[x.Name].Variants {
				for _, f := range v.Fields {
					if c.carries(f.Type, seen) {
						return true
					}
				}
			}
			return false
		})
	}
	return false
}

func (c *Checker) anyCarries(ts []types.Type, seen map[string]bool) bool {
	for _, t := range ts {
		if c.carries(t, seen) {
			return true
		}
	}
	return false
}

// declaredCarries is carries for what a type the program declares is made of,
// which fields looks at. It is asked once for each: a program can have
// hundreds of types that hold one another, and every expression is asked.
func (c *Checker) declaredCarries(name string, seen map[string]bool, fields func() bool) bool {
	if known, ok := c.declCarries[name]; ok {
		return known
	}
	if seen[name] {
		return false
	}
	seen[name] = true
	found := fields()
	if found {
		c.declCarries[name] = true
	}
	return found
}

// markEffect is t with every unknown type in it, and in what a function of it
// returns, saying it may hold a function that has side effects. With funcs,
// its function types have them too: for a value that is either of two, one of
// which has no type that would say which.
func markEffect(t types.Type, funcs bool) types.Type {
	all := func(ts []types.Type) []types.Type {
		if ts == nil {
			return nil
		}
		out := make([]types.Type, len(ts))
		for i, t := range ts {
			out[i] = markEffect(t, funcs)
		}
		return out
	}
	switch x := t.(type) {
	case types.AnyType:
		x.Effect = true
		return x
	case types.AliasType:
		x.Underlying = markEffect(x.Underlying, funcs)
		return x
	case types.FuncType:
		x.Effect = x.Effect || funcs
		x.Return = markEffect(x.Return, funcs)
		return x
	case types.ListType:
		x.Elem = markEffect(x.Elem, funcs)
		return x
	case types.MapType:
		x.Val = markEffect(x.Val, funcs)
		return x
	case types.DecoderType:
		x.Elem = markEffect(x.Elem, funcs)
		return x
	case types.TupleType:
		x.Elems = all(x.Elems)
		return x
	case types.StructType:
		x.Args = all(x.Args)
		return x
	case types.SumType:
		x.Args = all(x.Args)
		return x
	}
	return t
}

// hasEffectUnknown reports whether t has in it an unknown type that may hold a
// function with side effects.
func hasEffectUnknown(t types.Type) bool {
	switch x := types.Unwrap(t).(type) {
	case types.AnyType:
		return x.Effect
	case types.ListType:
		return hasEffectUnknown(x.Elem)
	case types.MapType:
		return hasEffectUnknown(x.Val)
	case types.DecoderType:
		return hasEffectUnknown(x.Elem)
	case types.TupleType:
		return slices.ContainsFunc(x.Elems, hasEffectUnknown)
	case types.StructType:
		return slices.ContainsFunc(x.Args, hasEffectUnknown)
	case types.SumType:
		return slices.ContainsFunc(x.Args, hasEffectUnknown)
	}
	return false
}

// declaredField reports whether e reads a field of a struct whose type
// arguments hold no function with effects: the field has the type it was
// declared, whatever the other fields hold.
func (c *Checker) declaredField(e ast.Expr) bool {
	m, ok := e.(*ast.MemberExpr)
	if !ok {
		return false
	}
	st, ok := types.Unwrap(c.typeOf(m.Object)).(types.StructType)
	return ok && !slices.ContainsFunc(st.Args, c.carriesEffect)
}

// boundOrEffectful reports whether name is bound here, or is a top-level
// binding below that is known to hold a function with effects.
func (c *Checker) boundOrEffectful(name string) bool {
	return c.bound(name) || c.effectGlobals[name]
}

// checkForwardReads checks prog again where a top-level binding that was read
// above where it is bound turned out to hold a function with effects: the
// body that read it did not know. What only that check says is added.
func (c *Checker) checkForwardReads(prog *ast.Program) {
	if len(c.readForward) == 0 {
		return
	}
	held := c.effectfulBindings(prog)
	for name := range c.effectGlobals {
		held[name] = true
	}
	news := false
	for name := range c.readForward {
		news = news || (held[name] && !c.effectGlobals[name])
	}
	if !news {
		return
	}
	s := newChecker()
	s.strict, s.testFile = c.strict, c.testFile
	s.goPackages, s.info.GoPackages = c.goPackages, c.goPackages
	s.goMemberErrors = c.goMemberErrors
	s.effectGlobals = held
	s.check(prog)
	said := map[string]bool{}
	for _, e := range c.errors {
		said[e.Error()] = true
	}
	for _, e := range s.errors {
		if !said[e.Error()] {
			c.errors = append(c.errors, e)
		}
	}
}

// effectfulBindings are the top-level bindings that hold a function with
// effects, and those made of one: a binding that names one above where it is
// bound was checked without knowing, and so was what names that binding. All
// of them are found here, so that one more check is enough however long the
// chain is.
func (c *Checker) effectfulBindings(prog *ast.Program) map[string]bool {
	namedBy := map[string][]string{}
	found := map[string]bool{}
	var next []string
	add := func(name string) {
		if !found[name] {
			found[name] = true
			next = append(next, name)
		}
	}
	for _, stmt := range prog.Stmts {
		var names []string
		var value ast.Expr
		switch s := stmt.(type) {
		case *ast.VarStmt:
			names, value = []string{s.Name}, s.Value
		case *ast.DestructStmt:
			for _, b := range ast.PatternBindings(s.Pattern) {
				names = append(names, b.Name)
			}
			value = s.Value
		default:
			continue
		}
		for _, name := range names {
			t, ok := c.scopes[0][name]
			if !ok {
				continue
			}
			if c.carriesEffect(t) {
				add(name)
			}
			// What another binding holds can only be hidden in a part of
			// this one that has no known type.
			if !hasUnknown(t) {
				continue
			}
			for node := range ast.Preorder(value) {
				if id, ok := node.(*ast.Ident); ok && c.topLevelNames[id.Name] && !c.info.LocalRefs[id] {
					namedBy[id.Name] = append(namedBy[id.Name], name)
				}
			}
		}
	}
	for len(next) > 0 {
		name := next[len(next)-1]
		next = next[:len(next)-1]
		for _, by := range namedBy[name] {
			add(by)
		}
	}
	return found
}

// hasUnknown reports whether t has in it a part of no known type.
func hasUnknown(t types.Type) bool {
	switch x := types.Unwrap(t).(type) {
	case types.AnyType:
		return true
	case types.FuncType:
		return hasUnknown(x.Return) || slices.ContainsFunc(x.Params, hasUnknown)
	case types.ListType:
		return hasUnknown(x.Elem)
	case types.MapType:
		return hasUnknown(x.Val)
	case types.DecoderType:
		return hasUnknown(x.Elem)
	case types.TupleType:
		return slices.ContainsFunc(x.Elems, hasUnknown)
	case types.StructType:
		return slices.ContainsFunc(x.Args, hasUnknown)
	case types.SumType:
		return slices.ContainsFunc(x.Args, hasUnknown)
	case types.NewType:
		return hasUnknown(x.Underlying)
	}
	return false
}

// unknownPartOf is the type of a part taken out of a value of type whole when
// nothing else says what it is: unknown, and able to hold a function with
// effects where whole is.
func unknownPartOf(whole types.Type) types.AnyType {
	a, ok := types.Unwrap(whole).(types.AnyType)
	return types.AnyType{Effect: ok && a.Effect}
}
