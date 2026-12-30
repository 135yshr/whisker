package checker

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// Effects.
//
// A function, a method or a lambda is either pure or marked as having effects
// (`effect fn`). The marker is part
// of a function's type, so that passing a function around does not lose it.
//
// The rules:
//
//   - a pure function or method may not call anything that has effects: an
//     effect builtin, a function, method or lambda whose type says it has
//     them, or a member of an imported package;
//   - a lambda that is not marked takes its effect from its body, so a lambda
//     that prints is a function with effects without being marked; the
//     violation surfaces where that function flows into something pure;
//   - a function with effects is not a pure function: it may not be passed
//     where a pure function type is wanted;
//   - the builtins that call the function they are given (map, filter, fold,
//     flatMap, decodeMap, decodeAndThen) take that function's effect: with a pure function the call is
//     pure, with one that has effects the call has effects itself;
//   - what such a builtin passes to that function has to fit its parameters,
//     as the argument of a call written out does (see checkPassedValues);
//   - the top level and the tests are where effects happen, so both may
//     call whatever they like;
//   - a contract clause is a pure place.
//
// Calling a value whose type is not known (the gradual `any`) is allowed
// anywhere: nothing can be said about it, and refusing it would make every
// program that mixes typed and untyped code unwritable. It is the escape hatch
// of the gradual system, and the one place a pure function can reach an effect.
//
// Strict mode (WithStrict) closes it, on the principle that what cannot be
// shown to hold is refused. There, what cannot be shown to have no side effects
// counts as having them, and goes through noteEffect like any other effect:
//
//   - calling a value whose type is not known (a name, a member, a pipe's
//     right-hand side, a function handed to map, filter and the like) is an
//     effect, so a pure function, method or contract clause may not do it, and
//     a lambda that does becomes a lambda with effects;
//   - calling a method of a Go value is an effect, as a member of an imported
//     package already is;
//   - a value whose type is not known may not stand where a pure function type
//     is wanted (an argument, a binding's value, a result, a field, an element
//     of a list or dict written out), since it could be a function with
//     effects; nor may a builtin that has them. The same goes for a type that
//     holds a pure function inside it (a list, an Option, a tuple, a struct
//     with a function field, a function that returns one).
//
// The way out is to give the value a type (read it with a decoder), or to
// declare the function as having effects. Outside strict mode nothing here
// applies.

// effectBuiltin reports whether a call of the builtin of that name has
// effects: one rated impure.
func effectBuiltin(name string) bool {
	b, ok := builtins.Lookup(name)
	return ok && b.Purity == builtins.Impure
}

// callbackBuiltins call the function they are given, and have its effect.
var callbackBuiltins = map[string]bool{
	"map": true, "filter": true, "fold": true, "flatMap": true, "find": true,
	"decodeMap": true, "decodeMap2": true, "decodeMap3": true, "decodeMap4": true, "decodeMap5": true,
	"decodeMap6": true, "decodeMap7": true, "decodeMap8": true, "decodeAndThen": true,
}

// effectWord is Whisker's word for the marker: effect.
func (c *Checker) effectWord() string { return "effect" }

// effectFn is how Whisker writes a function that has effects: effect fn.
func (c *Checker) effectFn() string { return c.effectWord() + " fn" }

// isEffectName reports whether a function's name marks it as an entry the
// test runner calls: a test, a property, a fuzz target or an example. They
// have effects without being marked, in a file that is imported too: what is
// said of a function does not depend on which file is run.
func (c *Checker) isEffectName(name string) bool {
	p := dialect.Whisker.Prefixes
	for _, prefix := range []string{p.Test, p.Prop, p.Fuzz, p.Output} {
		if prefix != "" && dialect.HasPrefix(dialect.Unqualified(name), prefix) {
			return true
		}
	}
	return false
}

// keptName says what calling fn, a function that has side effects for its name
// alone, does: the name is kept for what the test runner calls. It is "" for
// any other function.
func (c *Checker) keptName(fn string) string {
	// A parameter or a binding of the name is what a call there reaches, and
	// renaming the top-level function changes nothing about it.
	if !c.namedForRunner[fn] || c.shadowed(fn) {
		return ""
	}
	name := dialect.Unqualified(fn)
	kind, _ := c.testFuncKind(name)
	p := dialect.Whisker.Prefixes
	for _, prefix := range []string{p.Test, p.Prop, p.Fuzz, p.Output} {
		if dialect.HasPrefix(name, prefix) {
			a := "a"
			if kind == "example" {
				a = "an"
			}
			return fmt.Sprintf("%s, which its name makes %s %s: a name that starts with %s is kept for what the test runner calls, in any file, and counts as having side effects (give the function another name to call it here)", fn, a, kind, prefix)
		}
	}
	return ""
}

// declEffect reports whether a declared function has effects: it is
// marked so, or it is a test.
func (c *Checker) declEffect(fn *ast.FuncStmt) bool {
	return fn.Effect || c.isEffectName(fn.Name)
}

// noteEffect says that the code being checked does what, which has effects.
// Where that is not allowed it is an error; in a lambda that is not marked it
// is what makes the lambda a function with effects.
func (c *Checker) noteEffect(pos token.Position, what string) {
	f := c.fn
	switch {
	case f != nil && f.lambda:
		if !f.markedEffect && !f.effect {
			f.effect, f.effectReason = true, what
		}
	case c.inContractClause:
		c.addError(pos, "a contract clause must be pure, so it cannot %s", what)
	case f != nil && !f.pure:
		if _, noted := c.info.Effects[c.topFunc]; !noted {
			c.info.Effects[c.topFunc] = what
		}
	case f != nil:
		c.doubt(f)
		c.addError(pos, "%s %s is pure, so it cannot %s; declare it as %s to let it have side effects", f.kind, f.name, what, c.effectFn())
	case c.imported[c.topStmt]:
		c.addError(pos, "%s is imported, so its top level cannot %s: put it in an %s that the file that is run calls", pos.File, what, c.effectFn())
	case c.topStmt != nil:
		if _, noted := c.info.TopLevelEffects[c.topStmt]; !noted {
			c.info.TopLevelEffects[c.topStmt] = what
		}
	}
}

// noteBuiltinEffect is noteEffect for a call of the builtin name, one that has
// side effects.
func (c *Checker) noteBuiltinEffect(pos token.Position, name string) {
	switch name {
	case "assert", "assertEq", "assertNot":
		if f := c.fn; f != nil && !f.lambda && !f.pure && !c.inContractClause {
			return // TypeInfo.Effects leaves it out
		}
	}
	c.noteEffect(pos, fmt.Sprintf("call %s, which has side effects", name))
}

// effectfulMember answers what to say about a call of a member of an
// imported package when that call has effects. A Go function that is read
// completely is pure and has none, nor has one that is not but is known to do
// nothing but give a result; any other that is looked at says where and why.
func (c *Checker) effectfulMember(m *ast.MemberExpr) (what string, ok bool) {
	obj, isIdent := m.Object.(*ast.Ident)
	if !isIdent || c.bound(obj.Name) {
		return "", false
	}
	if _, imported := c.info.ImportNames[obj.Name]; !imported {
		return "", false
	}
	what = fmt.Sprintf("call %s.%s, which has side effects", obj.Name, m.Member)
	if !c.goImports[obj.Name] {
		return what, true
	}
	member, found := c.goMember(m)
	if !found || member.Kind != types.GoFuncMember || member.Func == nil {
		return what, true
	}
	pure, why := c.goPure(m, member, c.info.GoReadFuncs)
	if pure {
		return "", false
	}
	if why != "" {
		what += " (" + why + ")"
	}
	return what, true
}

// goPure reports whether the Go function or method member, which m names, has no
// side effects, and notes it: in read when it is read completely, or in
// TypeInfo.GoRun. Where it is looked at and may have some, why says why.
func (c *Checker) goPure(m *ast.MemberExpr, member types.GoMember, read map[*ast.MemberExpr]types.GoMember) (pure bool, why string) {
	if purity, ok := c.goPackages.(types.GoPurity); ok {
		if pure, why = purity.Pure(member.Path, member.Name); pure {
			read[m] = member
			return true, ""
		}
	}
	if effects, ok := c.goPackages.(types.GoEffects); ok {
		free, does := effects.NoEffect(member.Path, member.Name)
		switch {
		case free:
			c.info.GoRun[m] = member
			return true, ""
		case why == "":
			why = does
		case does != "" && does != why:
			why += "; " + does
		}
	}
	return false, why
}

// goReadAsPure reports whether m names a function of a Go package imported
// with import go that is pure (see goPure). It answers purity
// only: a pipe into it is checked as the call by checkPipedGoCall, arity and
// argument type included.
func (c *Checker) goReadAsPure(m *ast.MemberExpr) bool {
	obj, isIdent := m.Object.(*ast.Ident)
	if !isIdent || c.bound(obj.Name) || !c.goImports[obj.Name] {
		return false
	}
	member, found := c.goMember(m)
	if !found || member.Kind != types.GoFuncMember || member.Func == nil {
		return false
	}
	pure, _ := c.goPure(m, member, c.info.GoReadFuncs)
	return pure
}

// goMethodReadAsPure reports whether m, called on a value of the Go type
// owner, names a method that is pure (see goPure); it notes the method for
// verify if so. Where it was looked at and is not, why says why.
func (c *Checker) goMethodReadAsPure(m *ast.MemberExpr, owner types.GoType) (pure bool, why string) {
	if owner.Pkg == "" || owner.Pointee != nil {
		return false, ""
	}
	sel, _, found := selectGo(owner, m.Member)
	if !found || sel.Kind != types.GoMethodMember || sel.Func == nil {
		return false, ""
	}
	if len(c.modeledParams(sel.Func)) > 0 {
		return false, "a method that takes an interface that has a model is not read"
	}
	name := owner.Name + "." + sel.Name
	return c.goPure(m, types.GoMember{Kind: types.GoMethodMember, Path: owner.Pkg, Name: name, Func: sel.Func}, c.info.GoReadMethods)
}

// noteCallEffects looks at the call of a function of type ft that has every
// argument it needs, and notes its effects, if it has any.
func (c *Checker) noteCallEffects(e *ast.CallExpr, ft types.FuncType, calleeName string) {
	if !ft.Effect {
		return
	}
	if calleeName == "" {
		calleeName = ast.ExprString(e.Fn)
	}
	if kept := c.keptName(calleeName); kept != "" {
		c.noteEffect(e.Token.Pos, "call "+kept)
		return
	}
	c.noteEffect(e.Token.Pos, fmt.Sprintf("call %s, which has side effects", calleeName))
}

// noteUnknownCall notes the call of name, a value whose type is not known:
// in strict mode nothing says it has no side effects, and in either mode it
// may have them where a function that does went into it (t is its type).
func (c *Checker) noteUnknownCall(pos token.Position, name string, t types.Type) {
	if !c.strict {
		if c.carriesEffect(t) {
			c.noteEffect(pos, fmt.Sprintf("call %s, which may have side effects: its type is not known, and a function with side effects goes into it", name))
		}
		c.noteUnshown("call " + name + ", whose type is not known")
		return
	}
	c.noteEffect(pos, fmt.Sprintf("call %s, whose type is not known, so it cannot be shown to have no side effects (give it a type, for instance by reading it with decode)", name))
}

// noteGoMethodCall notes, in strict mode, the call of a method of a Go value:
// the checker cannot see what Go code does.
func (c *Checker) noteGoMethodCall(pos token.Position, name, why string) {
	if !c.strict {
		c.noteUnshown("call " + name + ", a method of a Go value")
		return
	}
	if why != "" {
		c.noteEffect(pos, fmt.Sprintf("call %s, a method of a Go value, which has side effects (%s)", name, why))
		return
	}
	c.noteEffect(pos, fmt.Sprintf("call %s, a method of a Go value, which cannot be shown to have no side effects", name))
}

// noteUnshown says in TypeInfo.Unshown that the top-level function being checked
// does what.
func (c *Checker) noteUnshown(what string) {
	if c.topFunc != "" && c.info.Unshown[c.topFunc] == "" {
		c.info.Unshown[c.topFunc] = what
	}
}

// isUnknownValue reports whether arg is a value whose type is not known.
func (c *Checker) isUnknownValue(arg ast.Expr) bool {
	if arg == nil {
		return false
	}
	if t := c.typeOf(arg); t == nil || !types.IsAny(types.Unwrap(t)) {
		return false
	}
	// Any expression of no known type is unknown (an if or a match whose
	// branches are unknown, a call, a member, ...): what is not shown to be
	// pure is not. A name that is not bound is an error of its own.
	if a, ok := arg.(*ast.Ident); ok {
		return c.boundOrEffectful(a.Name)
	}
	return true
}

// argText is how a message names an argument: as it is written, or "the
// value" for one too large to write out (an if, a match, a block).
func (c *Checker) argText(arg ast.Expr) string {
	s := ast.ExprStringSpelled(arg)
	if strings.Contains(s, "…") {
		return "the value"
	}
	return s
}

// noteUnknownArg notes, in strict mode, a value whose type is not known handed
// to a builtin that calls it.
func (c *Checker) noteUnknownArg(arg ast.Expr, what string) {
	if !c.isUnknownValue(arg) || (!c.strict && !c.carriesEffect(c.typeOf(arg))) {
		return
	}
	c.noteEffect(arg.Pos(), fmt.Sprintf("%s %s, whose type is not known, so it cannot be shown to have no side effects (give it a type, for instance by reading it with decode)", what, c.argText(arg)))
}

// checkUnknownFuncArg refuses, in strict mode, a value whose type is not known
// where a pure function type is wanted: it could be a function with effects,
// and the function that takes it would call it believing it pure.
func (c *Checker) checkUnknownFuncArg(i int, arg ast.Expr, param types.Type) {
	c.checkUnknownFuncSlot(fmt.Sprintf("Argument %d", i+1), "parameter", arg, param)
}

// checkUnknownFuncSlot is checkUnknownFuncArg for any place a value is held to
// a type: slot names it in a message ("the binding f", "the result of pick",
// "field f of Box") and noun says what to declare with effects instead
// ("parameter", "binding", "result", "field"). A list or dict written out is
// held to its element type, item by item. Only a pure function type counts: a
// type that has effects accepts anything. A value of no known type is also
// refused where the type merely holds a pure function (see containsPureFunc),
// since taking it apart would give a function believed pure.
func (c *Checker) checkUnknownFuncSlot(slot, noun string, arg ast.Expr, want types.Type) {
	if arg == nil || want == nil || (!c.strict && !c.carriesEffect(c.typeOf(arg))) {
		return
	}
	switch t := types.Unwrap(want).(type) {
	case types.ListType:
		if lit, ok := arg.(*ast.ListLit); ok {
			for _, item := range lit.Items {
				c.checkUnknownFuncSlot("an element of "+slot, noun, item, t.Elem)
			}
			return
		}
	case types.MapType:
		if lit, ok := arg.(*ast.MapLit); ok {
			for _, v := range lit.Vals {
				c.checkUnknownFuncSlot("a value of "+slot, noun, v, t.Val)
			}
			return
		}
	}
	ft, ok := types.Unwrap(want).(types.FuncType)
	if !ok || ft.Effect {
		// Not itself a pure function type: a value of no known type is still
		// refused where the type holds a pure function somewhere inside, and
		// so is one whose type is only partly known.
		if c.isUnknownValue(arg) {
			if c.containsPureFunc(want, map[string]bool{}) {
				c.taintAll(want)
				c.addError(arg.Pos(), "%s: %s has no known type, so it cannot be shown to hold only pure functions of type %s; give it a type, for instance by reading it with decode",
					slot, c.argText(arg), c.typeName(want))
			}
		} else if c.hidesPureFunc(want, c.typeOf(arg)) {
			c.taintAll(want)
			c.addError(arg.Pos(), "%s: %s holds values of no known type, so it cannot be shown to hold only pure functions of type %s; give it a type, for instance by reading it with decode",
				slot, c.argText(arg), c.typeName(want))
		}
		return
	}
	// A builtin that has effects has no function type to compare, so it is
	// not caught by the check of the arguments' types.
	if id, isIdent := arg.(*ast.Ident); isIdent && c.info.BuiltinRefs[id] && effectBuiltin(id.Name) {
		c.taint(ft)
		c.addError(arg.Pos(), "%s: expected %s but got %s, which has side effects%s",
			slot, c.typeName(ft), id.Name, c.effectNote(ft, types.FuncType{Effect: true}))
		return
	}
	if !c.isUnknownValue(arg) {
		// A function whose result is not known could hand back a function
		// with effects where this type promises a pure one. Its parameters
		// are not looked at: what it is given is the caller's to know.
		if got, isFunc := types.Unwrap(c.typeOf(arg)).(types.FuncType); isFunc && ft.Return != nil && got.Return != nil &&
			c.hidesPureFunc(ft.Return, got.Return) {
			c.taintAll(ft.Return)
			c.addError(arg.Pos(), "%s: %s gives back a value of no known type, so it cannot be shown to be a pure function of type %s; give its result a type",
				slot, c.argText(arg), c.typeName(want))
		}
		return
	}
	c.taintAll(ft)
	c.addError(arg.Pos(), "%s: %s has no known type, so it cannot be shown to be a pure function of type %s; give it a type, for instance by reading it with decode, or declare the %s as %s",
		slot, c.argText(arg), c.typeName(want), noun, c.typeName(types.FuncType{Params: ft.Params, Return: ft.Return, Effect: true}))
}

// noteBareCall is noteCallEffects for a name that a pipe calls without
// writing a call: `x |=| print`.
func (c *Checker) noteBareCall(e ast.Expr, t types.Type) {
	switch r := e.(type) {
	case *ast.Ident:
		if c.reachesBuiltin(r.Name) {
			if effectBuiltin(r.Name) {
				c.noteBuiltinEffect(r.Token.Pos, r.Name)
			}
			return
		}
		if ft, ok := types.Unwrap(t).(types.FuncType); ok && ft.Effect && len(ft.Params) <= 1 {
			c.noteEffect(r.Token.Pos, fmt.Sprintf("call %s, which has side effects", r.Name))
		} else if c.boundOrEffectful(r.Name) && types.IsAny(types.Unwrap(t)) {
			c.noteUnknownCall(r.Token.Pos, r.Name, t)
		}
	case *ast.MemberExpr:
		if c.goReadAsPure(r) {
			// A Go function read completely is pure here as in a call.
			return
		}
		if what, ok := c.effectfulMember(r); ok {
			c.noteEffect(r.Token.Pos, what)
		} else if _, ok := goOwnerOf(c.typeOf(r.Object)); ok {
			c.noteGoMethodCall(r.Token.Pos, ast.ExprStringSpelled(r), "")
		} else if t != nil && types.IsAny(types.Unwrap(t)) {
			c.noteUnknownCall(r.Token.Pos, ast.ExprStringSpelled(r), t)
		}
	case *ast.CallExpr:
	default:
		if t != nil && types.IsAny(types.Unwrap(t)) {
			c.noteUnknownCall(e.Pos(), ast.ExprStringSpelled(e), t)
		}
	}
}

// isEffectValue reports whether an argument is a function that has effects,
// and what gave it them when that is known.
func (c *Checker) isEffectValue(arg ast.Expr) (reason string, ok bool) {
	if id, isIdent := arg.(*ast.Ident); isIdent && c.info.BuiltinRefs[id] && effectBuiltin(id.Name) {
		return id.Name + " has side effects", true
	}
	ft, isFunc := types.Unwrap(c.typeOf(arg)).(types.FuncType)
	if !isFunc || !ft.Effect {
		return "", false
	}
	if lam, isLambda := arg.(*ast.LambdaExpr); isLambda {
		if why := c.lambdaEffects[lam]; why != "" {
			return "it can " + why, true
		}
		return "it is marked " + c.effectWord(), true
	}
	return "it has side effects", true
}

// noteCallbackEffects notes the effect of a call of a builtin that calls the
// function it is given: if that function has effects, so does the call.
func (c *Checker) noteCallbackEffects(e *ast.CallExpr, name string) {
	if !callbackBuiltins[name] {
		return
	}
	for _, arg := range c.callArgs(e) {
		if _, ok := c.isEffectValue(arg); ok {
			if id, isIdent := arg.(*ast.Ident); isIdent {
				if kept := c.keptName(id.Name); kept != "" {
					c.noteEffect(e.Token.Pos, fmt.Sprintf("call %s with %s", name, kept))
					return
				}
			}
			c.noteEffect(e.Token.Pos, fmt.Sprintf("call %s with a function that has side effects", name))
			return
		}
	}
	// The function they call is the first argument of a decoder builtin
	// (decodeMap(f, d), decodeAndThen(f, d)) and the last of the others
	// (map(xs, f), fold(xs, init, f)).
	if args := c.callArgs(e); len(args) > 0 {
		fn := args[len(args)-1]
		if strings.HasPrefix(name, "decode") {
			fn = args[0]
		}
		if id, ok := fn.(*ast.Ident); !ok || !c.info.BuiltinRefs[id] {
			c.noteUnknownArg(fn, "call "+name+" with")
		}
	}
}

// passedValue is what a builtin passes to its callback: its type, and where it
// is written out in the call (the items of a list, the initial value of fold)
// the expressions it is.
type passedValue struct {
	typ       types.Type
	isWritten bool
	written   []ast.Expr
}

// checkPassedValues holds what a builtin passes to its callback to what an
// argument of a call written out is held to: map(xs, f) is refused when f(x)
// would be, for the type of x (see checkPassedTypes) or for a function with
// effects given where a pure one is wanted; in strict mode, one that cannot be
// shown to have none as well. It reads the callback's type, so it does not
// matter what expression the callback is; one of no known type is left as it
// is.
func (c *Checker) checkPassedValues(e *ast.CallExpr, name string) {
	args := c.callArgs(e)
	if want, wrong := builtins.Wrong(name, len(args)); wrong || want <= 0 {
		return
	}
	typeOf := func(i int) types.Type {
		if t := c.typeOf(args[i]); t != nil {
			return types.Peel(t)
		}
		return nil
	}
	elem := func(i int) passedValue {
		if lit, ok := args[i].(*ast.ListLit); ok {
			if t, ok := typeOf(i).(types.ListType); ok {
				return passedValue{typ: t.Elem, isWritten: true, written: lit.Items}
			}
		}
		switch t := typeOf(i).(type) {
		case types.ListType:
			if !decoderMapper(name) {
				return passedValue{typ: t.Elem}
			}
		case types.DecoderType:
			if decoderMapper(name) {
				return passedValue{typ: t.Elem}
			}
		case types.AnyType:
			return passedValue{typ: t}
		}
		return passedValue{}
	}
	// passed holds, for each parameter of the callback, the values the builtin
	// passes to it.
	var fn int
	var passed [][]passedValue
	switch name {
	case "map", "parMap", "filter", "find", "each", "flatMap":
		fn, passed = 1, [][]passedValue{{elem(0)}}
	case "fold":
		// The accumulator is the initial value, then what the callback gave
		// back the last time.
		fn, passed = 2, [][]passedValue{{{typ: typeOf(1), isWritten: true, written: args[1:2]}}, {elem(0)}}
		if ft, ok := typeOf(2).(types.FuncType); ok {
			passed[0] = append(passed[0], passedValue{typ: ft.Return})
		}
	default:
		if !decoderMapper(name) {
			return
		}
		for i := 1; i < len(args); i++ {
			passed = append(passed, []passedValue{elem(i)})
		}
	}
	callee := "the function"
	switch args[fn].(type) {
	case *ast.Ident, *ast.MemberExpr:
		callee = c.argText(args[fn])
	}
	if id, ok := args[fn].(*ast.Ident); ok && c.info.BuiltinRefs[id] {
		// A builtin named has no function type to read, only what a call of
		// it is held to.
		c.checkPassedToBuiltin(id, name, passed[0][0].typ)
		return
	}
	ft, ok := typeOf(fn).(types.FuncType)
	if !ok {
		return
	}
	if !c.checkPassedTypes(args[fn], name, callee, ft, passed) {
		// One mistake, one error.
		return
	}
	for i := range min(len(ft.Params), len(passed)) {
		slot := fmt.Sprintf("Argument %d of %s, which %s calls", i+1, callee, name)
		want := ft.Params[i]
		for _, got := range passed[i] {
			if !c.effectsFit(want, got.typ) {
				c.addError(e.Token.Pos, "%s: expected %s but got %s%s",
					slot, c.typeName(want), c.typeName(got.typ), c.fitNote(want, got.typ))
				break
			}
			if !c.strict && !c.carriesEffect(got.typ) {
				continue
			}
			for _, w := range got.written {
				c.checkUnknownFuncSlot(slot, "parameter", w, want)
			}
			if !got.isWritten && c.hidesPureFunc(want, got.typ) {
				c.taintAll(want)
				c.addError(e.Token.Pos, "%s: what it is given has no known type, so it cannot be shown to hold only pure functions of type %s; give it a type, for instance by reading it with decode",
					slot, c.typeName(want))
				break
			}
		}
	}
}

// checkPassedTypes refuses a value a builtin passes to its callback that the
// parameter it goes to does not take, by the rule a direct call is checked by
// (see argMisfits), and reports whether all of them fit. fold calls its
// function again with what it answered, so that is held to the first parameter
// too. A generic function is instantiated afresh for each of the two calls, as
// for two calls written out. A parameter a lambda writes no type for has none
// of its own: what the checker takes it for is a guess from the other
// arguments, and refuses nothing.
func (c *Checker) checkPassedTypes(fn ast.Expr, name, callee string, ft types.FuncType, passed [][]passedValue) bool {
	ft, isCtor := c.constructorCallback(fn, ft)
	lam, _ := fn.(*ast.LambdaExpr)
	// call checks the first n of a call of the callback with arguments of the
	// types given, and answers what it gives back.
	call := func(given []types.Type, n int, note string) (types.Type, bool) {
		params, result, unmet := c.instantiateFor(ft, given)
		for i := range min(len(params), n) {
			if lam != nil && i < len(lam.Params) && lam.Params[i].TypeAnn == nil {
				continue
			}
			want := params[i]
			if isCtor {
				want = types.Unwrap(want)
			}
			if c.argMisfits(want, given[i]) {
				c.addError(fn.Pos(), "Argument %d of %s, which %s calls: expected %s but got %s%s%s",
					i+1, callee, name, c.typeName(want), c.typeName(given[i]), note, c.fitNote(want, given[i]))
				return nil, false
			}
		}
		if unmet != "" {
			c.addError(fn.Pos(), "%s, which %s calls: %s", callee, name, unmet)
			return nil, false
		}
		return result, true
	}
	given := make([]types.Type, len(passed))
	for i, values := range passed {
		given[i] = values[0].typ
	}
	result, ok := call(given, len(given), "")
	if !ok || name != "fold" || result == nil || len(ft.Params) != 2 {
		return ok
	}
	given[0] = result
	_, ok = call(given, 1, ", which it answered the time before")
	return ok
}

// argMisfits reports whether a call written out refuses a value of type got for
// a parameter of type want, leaving effects aside: those are compared, and
// reported, on their own (see effectsFit). A value or a parameter of no known
// type refuses nothing.
func (c *Checker) argMisfits(want, got types.Type) bool {
	if want == nil || got == nil {
		return false
	}
	if isGoErrorParam(want) {
		return isString(got) && !types.IsGoError(got)
	}
	return !types.IsAny(got) && !types.IsAny(want) && (types.MakesGoError(want, got) || !want.Equals(got))
}

// constructorCallback is the signature of a callback that names the constructor
// of a struct or a variant, and reports whether fn does: a generic one, which
// as a value has its parameters erased, is checked by the signature a call of
// it is.
func (c *Checker) constructorCallback(fn ast.Expr, ft types.FuncType) (types.FuncType, bool) {
	id, ok := fn.(*ast.Ident)
	if !ok || (!c.info.VariantRefs[id] && !c.info.CtorRefs[id]) {
		return ft, false
	}
	kt, ok := c.info.StructTypes[id.Name]
	if !ok {
		return ft, false
	}
	if len(kt.Params) > 0 {
		return c.constructorSig(kt), true
	}
	return ft, true
}

// instantiateFor is the signature of ft for a call with arguments of the types
// given: its parameters, its result, and what is wrong where a type parameter is
// bound to a type its constraint does not allow.
func (c *Checker) instantiateFor(ft types.FuncType, given []types.Type) (params []types.Type, result types.Type, unmet string) {
	if len(ft.TypeParams) == 0 {
		return ft.Params, ft.Return, ""
	}
	vars, m := map[int]bool{}, map[int]types.Type{}
	for _, v := range ft.TypeParams {
		vars[v.ID] = true
	}
	for i := range min(len(ft.Params), len(given)) {
		if given[i] != nil {
			types.Bind(ft.Params[i], given[i], vars, m)
		}
	}
	params = make([]types.Type, len(ft.Params))
	for i, p := range ft.Params {
		params[i] = types.Instantiate(p, ft.TypeParams, m)
	}
	result = types.Instantiate(ft.Return, ft.TypeParams, m)
	for _, v := range ft.TypeParams {
		bound, ok := m[v.ID]
		if v.Constraint != "" && ok && !types.IsAny(bound) && !satisfies(v.Constraint, bound) {
			unmet = fmt.Sprintf("%s must be %s, but %s is not", v.Name, v.Constraint, c.typeName(bound))
			break
		}
	}
	return params, result, unmet
}

// checkPassedToBuiltin is checkPassedTypes for a builtin given by name as the
// callback: it takes what a call of it written out takes.
func (c *Checker) checkPassedToBuiltin(fn *ast.Ident, name string, got types.Type) {
	if want, ok := builtinTakes(fn.Name, got); !ok {
		c.addError(fn.Pos(), "Argument 1 of %s, which %s calls: %s takes %s, but it is given %s",
			fn.Name, name, fn.Name, want, c.typeName(types.Unwrap(got)))
	}
}

// keptEffects is the result of a builtin, with the effects of what goes into
// it. The generic signature takes the type of a parameter from the first
// argument that has it, which says nothing of the effects of a later one.
func (c *Checker) keptEffects(name string, result types.Type, args []ast.Expr) types.Type {
	if want, wrong := builtins.Wrong(name, len(args)); wrong || want <= 0 {
		return result
	}
	// What is made of a value that may hold a function with effects, and of
	// pure functions, holds either.
	// What map and flatMap give is made by the function alone, so what they
	// are given says nothing of it.
	for _, arg := range args {
		if name != "map" && name != "flatMap" && hasEffectUnknown(c.typeOf(arg)) {
			result = markEffect(result, true)
			break
		}
	}
	switch name {
	case "append":
		// A list of no known element type has none to join the effects to, so
		// an appended function with effects says what the elements are.
		if l, ok := types.Unwrap(result).(types.ListType); ok && types.IsAny(types.Unwrap(l.Elem)) {
			if added := c.typeOf(args[1]); c.containsFunc(added, effectfulFunc, map[string]bool{}) {
				return types.ListType{Elem: added}
			}
		}
		return joinEffects(result, types.ListType{Elem: c.typeOf(args[1])})
	case "put":
		return joinEffects(result, types.MapType{Val: c.typeOf(args[2])})
	case "unwrapOr":
		return joinEffects(result, c.typeOf(args[1]))
	case "fold":
		if ft, ok := types.Unwrap(c.typeOf(args[2])).(types.FuncType); ok {
			return joinEffects(result, ft.Return)
		}
	}
	return result
}

func effectfulFunc(ft types.FuncType) bool { return ft.Effect }

// decoderMapper reports whether the builtin calls its first argument with what
// the decoders after it read.
func decoderMapper(builtin string) bool {
	return builtin == "decodeAndThen" || strings.HasPrefix(builtin, "decodeMap")
}

// argOrder is the order in which the arguments of a call are inferred: as they
// are written, except that a lambda a decoder builtin calls comes after the
// decoders, so that it can be told what they read.
func (c *Checker) argOrder(e *ast.CallExpr, builtin string) []int {
	order := make([]int, len(e.Args))
	for i := range order {
		order[i] = i
	}
	if decoderMapper(builtin) && len(order) > 1 && c.pipedArgs(e) == 0 {
		if _, ok := e.Args[0].(*ast.LambdaExpr); ok {
			order = append(order[1:], 0)
		}
	}
	return order
}

// trimDecoderHint keeps, of what a decoder builtin tells a lambda to expect,
// only the types that hold a function: a call of one may be an effect of the
// lambda, and what it is given has to fit it. The other parameters stay of
// unknown type.
func (c *Checker) trimDecoderHint(builtin string, arg ast.Expr) {
	lam, ok := arg.(*ast.LambdaExpr)
	if !ok || !decoderMapper(builtin) {
		return
	}
	hint, ok := c.lambdaHint[lam]
	if !ok {
		return
	}
	params := make([]types.Type, len(hint.Params))
	for i, p := range hint.Params {
		params[i] = types.AnyType{}
		if c.containsFunc(p, anyFunc, map[string]bool{}) {
			params[i] = p
		}
	}
	hint.Params = params
	c.lambdaHint[lam] = hint
}

// parWords are the builtins that run functions on several goroutines: parMap,
// whose function is the last argument, and par2 to par8, whose arguments are
// all functions.
var parWords = map[string]bool{
	"parMap": true, "par2": true, "par3": true, "par4": true,
	"par5": true, "par6": true, "par7": true, "par8": true,
}

// checkParMapArg refuses a function given to parMap, or to par2 .. par8, that
// is not shown to be pure. They run it on several goroutines, where an effect
// would happen in no fixed order, so the refusal is an error wherever the call
// is, and a function of unknown type is refused always, not only under strict.
// parMap's function is its last argument; every argument of par2 .. par8 is
// one, and each is checked. It is checked as -strict checks it: without
// -strict the call is only noted, and checked once the program is, strictly
// (see parpass.go).
func (c *Checker) checkParMapArg(e *ast.CallExpr, name string) {
	if !parWords[name] {
		return
	}
	if !c.strict {
		// Checked once the program is, strictly (see parpass.go).
		c.parCalled = true
		return
	}
	args := c.callArgs(e)
	if len(args) == 0 {
		return
	}
	if name == "parMap" {
		args = args[len(args)-1:]
	}
	for _, fn := range args {
		if reason, ok := c.isEffectValue(fn); ok {
			what := c.argText(fn) + " has side effects"
			if _, isLambda := fn.(*ast.LambdaExpr); isLambda {
				what = "this one " + strings.TrimPrefix(reason, "it ")
			}
			c.parError(e.Token.Pos, "%s takes only a pure function, and %s; %s", name, what, parAlternative(name))
			continue
		}
		if c.isUnknownValue(fn) {
			c.parError(e.Token.Pos, "%s takes only a pure function, and the type of %s is not known, so it cannot be shown to have no side effects; give it a function type", name, c.argText(fn))
		}
	}
}

// checkParallelRef refuses parMap and par2 .. par8 named other than where they
// are called. Each takes only pure functions, and that is checked at the call
// that hands them over; held as a value and called through a binding or a
// parameter, the function would reach it unchecked.
func (c *Checker) checkParallelRef(e *ast.Ident) {
	if c.called[e] || !parWords[e.Name] {
		return
	}
	c.addError(e.Token.Pos, "%s can only be called, not used as a value: it takes only pure functions, and that is checked where it is called", e.Name)
}

// parAlternative is what a par message points to instead.
func parAlternative(name string) string {
	if name == "parMap" {
		return "use map for a function that has side effects"
	}
	return "call the functions one after another for ones that have side effects"
}

// effectNote explains, for a message, why a function type does not fit another
// one that has no effects.
func (c *Checker) effectNote(dst, src types.FuncType) string {
	return fmt.Sprintf(" (the function has side effects, which %s does not allow; declare the type as %s)",
		c.typeName(dst), c.typeName(types.FuncType{Params: dst.Params, Return: dst.Return, Effect: true}))
}

// containsPureFunc reports whether t is, or holds anywhere inside it, a
// function type that has no effects (see containsFunc).
func (c *Checker) containsPureFunc(t types.Type, seen map[string]bool) bool {
	return c.containsFunc(t, func(ft types.FuncType) bool { return !ft.Effect }, seen)
}

// anyFunc picks every function type, for containsFunc.
func anyFunc(types.FuncType) bool { return true }

// containsFunc reports whether t is, or holds anywhere inside it, a function
// type that pick picks: a list or dict of them, a type argument,
// a tuple member, a field of a struct or a variant, or the parameters or result
// of a function type. Type variables and unknown types hold nothing. seen
// guards a recursive type: the type arguments of a struct, a sum or a newtype are
// always looked at (they are finite), but its fields and variants are expanded
// once per declaration name, not per instantiation, since a generic type can
// instantiate itself with ever larger arguments (Nest[T] holding
// List[Nest[List[T]]]). A function introduced through a type argument is
// found through the arguments.
func (c *Checker) containsFunc(t types.Type, pick func(types.FuncType) bool, seen map[string]bool) bool {
	switch tt := c.completeType(types.Unwrap(t)).(type) {
	case types.FuncType:
		if pick(tt) {
			return true
		}
		for _, p := range tt.Params {
			if c.containsFunc(p, pick, seen) {
				return true
			}
		}
		return tt.Return != nil && c.containsFunc(tt.Return, pick, seen)
	case types.ListType:
		return c.containsFunc(tt.Elem, pick, seen)
	case types.MapType:
		return c.containsFunc(tt.Val, pick, seen)
	case types.DecoderType:
		return c.containsFunc(tt.Elem, pick, seen)
	case types.TupleType:
		for _, e := range tt.Elems {
			if c.containsFunc(e, pick, seen) {
				return true
			}
		}
	case types.NewType:
		if !seen["newtype "+tt.Name] {
			seen["newtype "+tt.Name] = true
			return c.containsFunc(tt.Underlying, pick, seen)
		}
	case types.StructType:
		for _, a := range tt.Args {
			if c.containsFunc(a, pick, seen) {
				return true
			}
		}
		if seen["struct "+tt.Name] {
			return false
		}
		seen["struct "+tt.Name] = true
		for _, f := range tt.Fields {
			if c.containsFunc(f.Type, pick, seen) {
				return true
			}
		}
	case types.SumType:
		for _, a := range tt.Args {
			if c.containsFunc(a, pick, seen) {
				return true
			}
		}
		if seen["sum "+tt.Name] {
			return false
		}
		seen["sum "+tt.Name] = true
		for _, v := range tt.Variants {
			for _, f := range v.Fields {
				if c.containsFunc(f.Type, pick, seen) {
					return true
				}
			}
		}
	}
	return false
}

// hidesPureFunc reports whether a value of type got, only partly unknown,
// hides a pure function where want holds one: walking both types together, at
// some position want is or holds a pure function type (see containsPureFunc)
// and got is of no known type. A wholly unknown value is the caller's case.
func (c *Checker) hidesPureFunc(want, got types.Type) bool {
	return c.hides(want, got, 0)
}

// maxHideDepth bounds the walk of hides; the types it walks are finite, but a
// bound keeps a pathological one from costing much.
const maxHideDepth = 32

func (c *Checker) hides(want, got types.Type, depth int) bool {
	if want == nil || got == nil || depth > maxHideDepth {
		return false
	}
	want, got = types.Unwrap(want), types.Unwrap(got)
	if types.IsAny(got) {
		return c.containsPureFunc(want, map[string]bool{})
	}
	switch w := c.completeType(want).(type) {
	case types.ListType:
		if g, ok := c.completeType(got).(types.ListType); ok {
			return c.hides(w.Elem, g.Elem, depth+1)
		}
	case types.MapType:
		if g, ok := c.completeType(got).(types.MapType); ok {
			return c.hides(w.Val, g.Val, depth+1)
		}
	case types.DecoderType:
		if g, ok := c.completeType(got).(types.DecoderType); ok {
			return c.hides(w.Elem, g.Elem, depth+1)
		}
	case types.TupleType:
		if g, ok := c.completeType(got).(types.TupleType); ok && len(g.Elems) == len(w.Elems) {
			return c.hidesAll(w.Elems, g.Elems, depth)
		}
	case types.FuncType:
		if g, ok := c.completeType(got).(types.FuncType); ok {
			if c.hidesAll(w.Params, g.Params, depth) {
				return true
			}
			return w.Return != nil && g.Return != nil && c.hides(w.Return, g.Return, depth+1)
		}
	case types.StructType:
		if g, ok := c.completeType(got).(types.StructType); ok && g.Name == w.Name {
			return c.hidesAll(w.Args, g.Args, depth)
		}
	case types.SumType:
		if g, ok := c.completeType(got).(types.SumType); ok && g.Name == w.Name {
			return c.hidesAll(w.Args, g.Args, depth)
		}
	}
	return false
}

// hidesAll is hides for two lists of types, position by position.
func (c *Checker) hidesAll(want, got []types.Type, depth int) bool {
	for i := 0; i < len(want) && i < len(got); i++ {
		if c.hides(want[i], got[i], depth+1) {
			return true
		}
	}
	return false
}
