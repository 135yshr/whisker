package checker

import (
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
	return c.carries(t, map[string]bool{})
}

func (c *Checker) carries(t types.Type, seen map[string]bool) bool {
	if t == nil {
		return false
	}
	any := func(ts []types.Type) bool {
		for _, t := range ts {
			if c.carries(t, seen) {
				return true
			}
		}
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
		return any(x.Elems)
	case types.NewType:
		if !seen["newtype "+x.Name] {
			seen["newtype "+x.Name] = true
			return c.carries(x.Underlying, seen)
		}
	case types.StructType:
		if any(x.Args) {
			return true
		}
		if st, ok := c.completeType(x).(types.StructType); ok && !seen["struct "+x.Name] {
			seen["struct "+x.Name] = true
			for _, f := range st.Fields {
				if c.carries(f.Type, seen) {
					return true
				}
			}
		}
	case types.SumType:
		if any(x.Args) {
			return true
		}
		if st, ok := c.completeType(x).(types.SumType); ok && !seen["sum "+x.Name] {
			seen["sum "+x.Name] = true
			for _, v := range st.Variants {
				for _, f := range v.Fields {
					if c.carries(f.Type, seen) {
						return true
					}
				}
			}
		}
	}
	return false
}

// checkForwardReads checks prog again where a top-level binding that was read
// above where it is bound turned out to hold a function with effects: the
// body that read it did not know. What only that check says is added.
func (c *Checker) checkForwardReads(prog *ast.Program) {
	known := map[string]bool{}
	for name := range c.effectGlobals {
		known[name] = true
	}
	for name := range c.readForward {
		if t, ok := c.scopes[0][name]; ok && !known[name] && c.carriesEffect(t) {
			known[name] = true
		}
	}
	if len(known) == len(c.effectGlobals) {
		return
	}
	s := newChecker()
	s.strict, s.testFile = c.strict, c.testFile
	s.goPackages, s.info.GoPackages = c.goPackages, c.goPackages
	s.goMemberErrors = c.goMemberErrors
	s.effectGlobals = known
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

// unknownPartOf is the type of a part taken out of a value of type whole when
// nothing else says what it is: unknown, and able to hold a function with
// effects where whole is.
func unknownPartOf(whole types.Type) types.Type {
	a, ok := types.Unwrap(whole).(types.AnyType)
	return types.AnyType{Effect: ok && a.Effect}
}

// markEffect is t with every unknown type in it, and in what a function of it
// returns, saying it may hold a function that has side effects.
func markEffect(t types.Type) types.Type {
	all := func(ts []types.Type) []types.Type {
		if ts == nil {
			return nil
		}
		out := make([]types.Type, len(ts))
		for i, t := range ts {
			out[i] = markEffect(t)
		}
		return out
	}
	switch x := t.(type) {
	case types.AnyType:
		x.Effect = true
		return x
	case types.AliasType:
		x.Underlying = markEffect(x.Underlying)
		return x
	case types.FuncType:
		x.Return = markEffect(x.Return)
		return x
	case types.ListType:
		x.Elem = markEffect(x.Elem)
		return x
	case types.MapType:
		x.Val = markEffect(x.Val)
		return x
	case types.DecoderType:
		x.Elem = markEffect(x.Elem)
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
