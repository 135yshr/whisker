package checker

import (
	"regexp"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/desugar"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// Check checks a program. The predeclared types are declared before it, as if
// it began with them, and the sugar of `?` is rewritten to a match, so that
// what is checked, and what the code generator and the interpreter see after
// it, is the program with only the forms they know.
func (c *Checker) Check(prog *ast.Program) (*TypeInfo, []*TypeError) {
	prelude.Inject(prog)
	desugar.Values(prog)
	desugar.Program(prog)
	c.imported = prog.Imported
	info, errs := c.check(prog)
	if len(c.unread) > 0 {
		// Every use of what the files declare is an error too, and says less.
		errs = c.unread
	}
	for _, e := range errs {
		e.Message = shownNames(prog, e.Pos.File, e.Message)
	}
	return info, errs
}

var qualifiedName = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|[\p{L}\p{Nd}]+(?:` + dialect.LabelSep + `|\.)`)

// shownNames is msg, said of file, with each name of another file or of a Go
// package as file writes it: one of its own as it is, and one of a file it
// imports as money.addTax. What is quoted is a value of the program, and left.
func shownNames(prog *ast.Program, file, msg string) string {
	if prog.Labels == nil {
		return msg
	}
	calls := prog.Calls[file]
	return qualifiedName.ReplaceAllStringFunc(msg, func(m string) string {
		if own, ok := calls[m]; ok {
			return own
		}
		of, isLabel := strings.CutSuffix(m, dialect.LabelSep)
		switch {
		case !isLabel:
			return m
		case of == prog.Labels[file]:
			return ""
		}
		return of + "."
	})
}

// inferValue infers an expression used as a value. A Result is a value like
// any other, so this is inferExpr; what a program may do with one is held to
// the types of the operations it is used in.
func (c *Checker) inferValue(e ast.Expr) types.Type {
	return c.inferExpr(e)
}

// rejectUnused reports an expression statement whose value is never used. In a
// block, every expression statement but its last is run for what it does, so
// it must have no value (unit); one that has a value is a mistake or a
// failure dropped on the floor, and is refused. A value of unknown type is not:
// nothing says it is one. Writing `_ := e` discards a
// value on purpose.
func (c *Checker) rejectUnused(e ast.Expr, t types.Type) {
	if t == nil || types.IsAny(t) || isUnit(t) {
		return
	}
	if _, ok := types.Unwrap(t).(types.TestType); ok {
		c.addError(e.Pos(), "this Test is never used: bind it, as name := test(...)")
		return
	}
	c.addError(e.Pos(), "this %s is never used: use it, or write _ := … to discard it", c.typeName(t))
}

// inferTryMatch checks the exit form of a `?` (see pkg/desugar): where there is
// no function to return from, an Err (or a None) ends the program, and the
// value of the match is the one the Ok (or the Some) holds. What the arms say
// is not read: the code generator and the interpreter end the program
// themselves, so the `? f` that makes the error is checked here.
func (c *Checker) inferTryMatch(e *ast.MatchExpr) types.Type {
	t := c.inferExpr(e.Subject)
	value, ok := c.tryRules(e, t)
	if !ok {
		return types.AnyType{}
	}
	return value
}

// tryKind is what a `?` is applied to, or what the function around it returns.
type tryKind int

const (
	tryUnknown tryKind = iota
	tryResult
	tryOption
)

// tryRules holds a `?` to its rules. What it is applied to is a Result[T, E]
// or an Option[T]. Where it passes the failure on, the function around it
// returns a Result[U, E2] or an Option[U], and the pair has a meaning:
//
//	Result, r?        in a function that returns a Result: the E is assignable to E2
//	Result, r ? f     in a function that returns a Result: Err(f(x))
//	Option, o?        in a function that returns an Option: None
//	Option, o ? f     in a function that returns a Result: None gives Err(f())
//
// Every other pair is refused. It answers the T, and when the arms were written
// for a Result and the `?` is applied to an Option, makes them again.
func (c *Checker) tryRules(e *ast.MatchExpr, t types.Type) (value types.Type, ok bool) {
	pos := e.Try.Token.Pos
	if c.inContractClause && c.fn == c.contractFn {
		c.addError(pos, "? cannot be used in a contract clause: a clause states what is true and does not leave the function; work the value out in the body and state a fact about it")
	}
	subject := tryUnknown
	value, errType := types.Type(types.AnyType{}), types.Type(types.AnyType{})
	if u := types.Unwrap(t); !types.IsAny(u) {
		if v, er, isResult := c.resultOf(u); isResult {
			subject, value, errType = tryResult, v, er
		} else if v, isOption := c.optionOf(u); isOption {
			subject, value = tryOption, v
		} else {
			c.addError(pos, "? takes a Result[T, E] or an Option[T], but %s is %s: ? passes a failure on, and only those have one", ast.ExprStringSpelled(e.Subject), c.typeName(t))
			return nil, false
		}
	}
	if e.Try.Exit {
		if !c.checkExitMapper(e, t, subject) {
			return nil, false
		}
		if subject == tryOption {
			c.retargetTry(e)
		}
		return value, true
	}
	fn, want, ok := c.tryFunction(e)
	if !ok {
		return nil, false
	}
	if subject == tryUnknown {
		// What ? is applied to is not known, so the function says what the
		// failure is: one that returns an Option gets a None.
		if fn == tryOption {
			subject = tryOption
		}
	}
	name := c.fnName()
	subjectText := ast.ExprStringSpelled(e.Subject)
	switch {
	case subject == tryResult && fn == tryOption:
		c.addError(pos, "? passes the Err of %s on, but function %s returns an Option, which has no error to hold it: return a Result[T, E] from it, or take the Result apart with %s on %s and %s",
			subjectText, name, "match", "Ok", "Err")
		return nil, false
	case subject == tryOption && e.Try.Map == nil && fn == tryResult:
		c.addError(pos, "an Option has no error to pass on: write %s ? f to give one (f is a function name, a constructor or a lambda that takes nothing and makes the error), since function %s returns a Result",
			subjectText, name)
		return nil, false
	case subject == tryOption && e.Try.Map != nil && fn == tryOption:
		c.addError(pos, "%s ? f turns a None into an Err, but function %s returns an Option, which has none: write %s? to give back None", subjectText, name, subjectText)
		return nil, false
	}
	if subject == tryOption {
		if lam, isLambda := e.Try.Map.(*ast.LambdaExpr); isLambda && len(lam.Params) > 0 {
			c.addError(pos, "%s ? f calls f with nothing, because an Option holds no error: f takes no arguments, but this one takes %d", subjectText, len(lam.Params))
			return nil, false
		}
		c.retargetTry(e)
		return value, true
	}
	if e.Try.Map == nil && fn == tryResult {
		if types.IsAny(errType) || types.IsAny(types.Unwrap(want)) {
			return value, true
		}
		if !c.assignable(want, errType) {
			c.addError(pos, "? returns the Err of %s from function %s as it is, so its error type %s has to be assignable to the error type %s of the Result the function returns: write %s ? f to turn one into the other",
				subjectText, name, c.typeName(errType), c.typeName(want), subjectText)
			return nil, false
		}
	}
	return value, true
}

// checkExitMapper checks the f of `x ? f` where there is no function to return
// from, as the arms make it for the other forms: a Result passes its error to
// f, an Option calls f with nothing. The arms of the exit form are not read, so
// the call is made here and checked as it would be there.
func (c *Checker) checkExitMapper(e *ast.MatchExpr, t types.Type, subject tryKind) bool {
	f := e.Try.Map
	if f == nil {
		return true
	}
	before := len(c.errors)
	switch subject {
	case tryOption:
		if lam, isLambda := f.(*ast.LambdaExpr); isLambda && len(lam.Params) > 0 {
			c.addError(e.Try.Token.Pos, "%s ? f calls f with nothing, because an Option holds no error: f takes no arguments, but this one takes %d", ast.ExprStringSpelled(e.Subject), len(lam.Params))
			return false
		}
		c.requireWholeCall(e, f, c.inferExpr(&ast.CallExpr{Token: e.Try.Token, Fn: f}), "nothing")
	default:
		call, isCall := e.Arms[1].Body.(*ast.CallExpr)
		if !isCall || len(call.Args) != 1 {
			c.inferExpr(f)
			break
		}
		c.pushScope()
		c.checkPattern(e.Arms[1].Pattern, c.completeType(types.Unwrap(t)))
		c.requireWholeCall(e, f, c.inferExpr(call.Args[0]), "the error")
		c.popScope()
	}
	return len(c.errors) == before
}

// requireWholeCall refuses an f that the call of a `? f` leaves half applied.
// Inside a function the Err(f(x)) it makes would not match the error type the
// function declares; with no function to say what the error is, the call has
// to give the error itself and not a function that waits for more arguments.
func (c *Checker) requireWholeCall(e *ast.MatchExpr, f ast.Expr, made types.Type, given string) {
	if _, partial := types.Unwrap(made).(types.FuncType); partial {
		c.addError(e.Try.Token.Pos, "%s ? f calls f with %s, but %s takes more arguments than that, so the call gives a function and not an error",
			ast.ExprStringSpelled(e.Subject), given, ast.ExprStringSpelled(f))
	}
}

// fnName is the name of the function around a `?`, for a message.
func (c *Checker) fnName() string {
	if c.fn == nil {
		return ""
	}
	return c.fn.name
}

// tryFunction says what the function around a `?` returns: a Result (and its
// error type), an Option, or something the checker leaves to the running
// program (a lambda, or a result type of anything). A function that returns
// anything else cannot pass a failure on, and is refused.
func (c *Checker) tryFunction(e *ast.MatchExpr) (kind tryKind, want types.Type, ok bool) {
	f := c.fn
	if f == nil || f.lambda {
		// A lambda declares no result type, so what it returns is left to the
		// running program, as everything about a lambda is.
		return tryUnknown, nil, true
	}
	pos := e.Try.Token.Pos
	if !f.declared {
		c.addError(pos, "? returns a failure from function %s, which declares no result type: declare it as Result[T, E], with the E of what ? is applied to (or Option[T] for an Option)", f.name)
		return tryUnknown, nil, false
	}
	if types.IsAny(f.ret) {
		return tryUnknown, nil, true
	}
	if _, w, isResult := c.resultOf(f.ret); isResult {
		return tryResult, w, true
	}
	if _, isOption := c.optionOf(f.ret); isOption {
		return tryOption, nil, true
	}
	c.addError(pos, "? returns a failure from function %s, which returns %s and not a Result or an Option: declare its result type as Result[T, E], with the E of what ? is applied to (or Option[T] for an Option)", f.name, c.typeName(f.ret))
	return tryUnknown, nil, false
}

// retargetTry makes the arms of a `?` again for an Option: the desugaring wrote
// them for a Result, before the type of what `?` was applied to was known.
//
//	Some(v) => the rest         None => None                 (o?)
//	Some(v) => the rest         None => Err(f())             (o ? f)
//
// Where there is no function to return from nothing but the Try mark is read,
// so the arms are left as they are.
func (c *Checker) retargetTry(e *ast.MatchExpr) {
	if e.Try.Option || len(e.Arms) != 2 {
		return
	}
	e.Try.Option = true
	if e.Try.Exit {
		return
	}
	pos := e.Try.Token.Pos
	tok := func(name string) token.Token { return token.Token{Type: token.IDENT, Literal: name, Pos: pos} }
	if cp, ok := e.Arms[0].Pattern.(*ast.ConstructorPattern); ok {
		cp.Name = prelude.Some
		cp.Token = tok(prelude.Some)
	}
	var failure ast.Expr = &ast.Ident{Token: tok(prelude.None), Name: prelude.None}
	if f := e.Try.Map; f != nil {
		var made ast.Expr = &ast.CallExpr{Token: e.Try.Token, Fn: f}
		if id, isName := f.(*ast.Ident); isName && c.isNullaryVariant(id.Name) {
			// A constructor with no fields is the error itself.
			made = id
		}
		failure = &ast.CallExpr{Token: e.Try.Token, Fn: &ast.Ident{Token: tok(prelude.Err), Name: prelude.Err}, Args: []ast.Expr{made}}
	}
	e.Arms[1].Pattern = &ast.LiteralPattern{Token: tok(prelude.None), Value: &ast.Ident{Token: tok(prelude.None), Name: prelude.None}}
	e.Arms[1].Body = failure
	e.Arms[1].Tail = []ast.Stmt{&ast.ReturnStmt{Token: e.Try.Token, Synthetic: true, Value: failure}}
}

// checkBranchFailure holds the failure arm of a `?` that ends a branch, which
// is a value and not a return, to the error type of the Result the function
// returns, as a return of it would be: Err(f(x)) has to give an error the
// function can pass on.
func (c *Checker) checkBranchFailure(e *ast.MatchExpr, failure types.Type) {
	f := c.fn
	if f == nil || f.lambda || !f.declared || types.IsAny(f.ret) {
		return
	}
	_, want, ok := c.resultOf(f.ret)
	if !ok {
		return
	}
	_, got, ok := c.resultOf(failure)
	if !ok || types.IsAny(want) || types.IsAny(got) || c.assignable(want, got) {
		return
	}
	c.addError(e.Try.Token.Pos, "Return type mismatch: expected %s but got %s", f.ret, failure)
}

// retargetWraps makes the Ok(…) that the desugaring put around the values of
// the branches of an if or a match Some(…) when the failure the `?` around it
// passes on is an Option, before the if or match is checked, so that every
// branch is typed as what it is. A function that declares what it returns says
// which it is; where it does not (a lambda, or a result of anything) the
// operand of the first `?` in a branch does.
func (c *Checker) retargetWraps(e *ast.MatchExpr) {
	if len(e.Try.Wraps) == 0 {
		return
	}
	c.wrapped[e.Subject] = true
	if !c.failureIsOption(e) {
		return
	}
	for _, w := range e.Try.Wraps {
		if id, ok := w.Fn.(*ast.Ident); ok && id.Name == prelude.Ok {
			id.Name = prelude.Some
			id.Token.Literal = prelude.Some
		}
	}
}

// failureIsOption says whether the branches of the if or match that e binds
// give an Option rather than a Result.
func (c *Checker) failureIsOption(e *ast.MatchExpr) bool {
	if f := c.fn; f != nil && !f.lambda && f.declared && !types.IsAny(f.ret) {
		_, isOption := c.optionOf(f.ret)
		return isOption
	}
	for n := range ast.Preorder(e.Subject) {
		m, ok := n.(*ast.MatchExpr)
		if !ok || m.Try == nil || !m.Try.Branch {
			continue
		}
		before := len(c.errors)
		t := types.Unwrap(c.inferExpr(m.Subject))
		c.errors = c.errors[:before]
		_, isOption := c.optionOf(t)
		return isOption && m.Try.Map == nil
	}
	return false
}

// isNullaryVariant reports whether name is a variant that takes no fields.
func (c *Checker) isNullaryVariant(name string) bool {
	if c.info.VariantSum[name] == "" {
		return false
	}
	st, ok := c.info.SumTypes[c.info.VariantSum[name]]
	if !ok {
		return false
	}
	v, ok := st.Variant(name)
	return ok && len(v.Fields) == 0
}

// unplacedTry is the refusal of a `?` the desugar pass could not bind over the
// rest of its block.
func (c *Checker) unplacedTry(e *ast.TryExpr) types.Type {
	c.addError(e.Token.Pos, "? cannot be used here: it passes an Err on and carries on with the rest of the block, so it has to be in a statement of the function's own body, or of a branch of an if or an arm of a match in it, and not in a part that may not run (the right side of && or ||, a guard, a contract clause): work it out on a line of its own first")
	c.inferExpr(e.X)
	return types.AnyType{}
}

// listOf is the type of a list of the types of its items: the one they all
// fit (see types.Join), and a list of anything when there is none.
func (c *Checker) listOf(e *ast.ListLit, items []types.Type) types.Type {
	elem := items[0]
	for _, t := range items[1:] {
		if types.IsAny(elem) || types.IsAny(t) {
			if types.IsAny(t) && c.containsPureFunc(elem, map[string]bool{}) {
				// An element of no known type next to pure functions could be
				// a function that has effects: the list is of no known type.
				elem = types.AnyType{}
			}
			continue
		}
		if j := types.Join(elem, t); j != nil {
			// An element that has effects gives the list them.
			elem = joinEffects(joinEffects(j, elem), t)
		} else {
			// A list of mixed things is a list of anything.
			elem = types.AnyType{}
		}
	}
	return types.ListType{Elem: elem}
}

// convertedFrom is the type of toFloat given args: text may not be a
// number, so converting it gives an Option[number]; a number or a bool
// always converts, so it gives the number. What is not known to be either is
// left unknown.
//
// Whisker's toFloat is the narrow one: it takes an Int and gives the Float,
// and reading text is parseFloat's job.
func (c *Checker) convertedFrom(e *ast.CallExpr, args []ast.Expr, target types.Type) types.Type {
	if len(args) != 1 {
		return target
	}
	argType := types.Unwrap(c.typeOf(args[0]))
	if want, ok := builtinTakes("toFloat", argType); !ok {
		hint := ""
		if _, isText := argType.(types.StringType); isText {
			hint = ": to read text, write parseFloat"
		}
		c.addError(args[0].Pos(), "toFloat takes %s, but this is %s%s", want, c.typeName(argType), hint)
	}
	return target
}

// parsedFrom is the type of parseInt or parseFloat: they read text, and
// text is the only thing they take. What they give is an Option of the number,
// since text from outside the program may not be one: none says it was not.
func (c *Checker) parsedFrom(e *ast.CallExpr, args []ast.Expr, target types.Type) types.Type {
	c.takesArg(e, args, ast.ExprStringSpelled(e.Fn))
	return c.optionType(target)
}

// takesArg reports a builtin's one argument that is of a type it does not take
// (see builtinTakes).
func (c *Checker) takesArg(e *ast.CallExpr, args []ast.Expr, builtin string) {
	if len(args) != 1 {
		return
	}
	got := types.Unwrap(c.typeOf(args[0]))
	if want, ok := builtinTakes(builtin, got); !ok {
		c.addError(args[0].Pos(), "%s takes %s, but this is %s", ast.ExprStringSpelled(e.Fn), want, c.typeName(got))
	}
}

// builtinTakes reports whether the builtin takes a value of type got as its
// first argument, and names what it takes where it does not. It answers both
// for a call written out and for a builtin that another one calls. A value of
// no known type is checked when the program runs, and a list whose elements are
// not known is taken for one of the right kind. A builtin not listed takes
// anything, as far as this goes.
func builtinTakes(builtin string, got types.Type) (want string, ok bool) {
	got = types.Unwrap(got)
	if got == nil || types.IsAny(got) {
		return "", true
	}
	switch builtin {
	case "toFloat":
		switch got.(type) {
		case types.IntType, types.UIntType:
			return "", true
		}
		return "an Int or a UInt", false
	case "parseInt", "parseFloat":
		_, isString := got.(types.StringType)
		return "a String", isString
	case "toRunes":
		return "a String", types.StringType{}.Equals(got)
	case "truncate":
		_, isFloat := got.(types.FloatType)
		return "a Float", isFloat
	case "toUInt", "intToRune":
		return "an Int", types.IntType{}.Equals(got)
	case "toInt":
		return "a UInt", types.UIntType{}.Equals(got)
	case "runeToInt":
		return "a Rune", types.RuneType{}.Equals(got)
	case "runesToString":
		// A named Go slice is the list it is made of, as Equals reads it.
		l, isList := types.Peel(got).(types.ListType)
		return "a List[Rune]", isList && (types.IsAny(l.Elem) || types.RuneType{}.Equals(l.Elem))
	case "assert", "assertNot":
		_, isBool := got.(types.BoolType)
		return "a Bool", isBool
	}
	// The rest are held by the table that holds a call of them.
	if ps := builtinParams[builtin]; len(ps) == 1 && !ps[0].takes(got) {
		return ps[0].words(), false
	}
	return "", true
}

// reboundFrom is the type of toUInt, toInt and intToRune: they take a number of
// one type and answer an Option of another (to), since the value may not fit.
func (c *Checker) reboundFrom(e *ast.CallExpr, args []ast.Expr, builtin string, to types.Type) types.Type {
	c.takesArg(e, args, builtin)
	return c.optionType(to)
}

// truncatedFrom is the type of truncate: a Float in, the Int nearest zero out.
func (c *Checker) truncatedFrom(e *ast.CallExpr, args []ast.Expr) types.Type {
	c.takesArg(e, args, "truncate")
	return types.IntType{}
}

// checkPredicate refuses a function handed to filter that is known to answer
// with something other than a bool: there is no truthiness, so what it answers
// has to be true or false. One whose answer is not known is checked as filter
// runs.
func (c *Checker) checkPredicate(e *ast.CallExpr) {
	// The function is the second argument: a function written where the list
	// goes is reported as no list, and nothing more.
	args := c.callArgs(e)
	for _, arg := range args[min(1, len(args)):] {
		ft, ok := types.Unwrap(c.typeOf(arg)).(types.FuncType)
		if !ok || ft.Return == nil || types.IsAny(ft.Return) {
			continue
		}
		if _, isBool := types.Unwrap(ft.Return).(types.BoolType); !isBool {
			name := "filter"
			if c.builtinCallee(e) == "find" {
				name = "find"
			}
			if id, ok := e.Fn.(*ast.Ident); ok {
				name = id.Name
			}
			c.addError(arg.Pos(), "%s needs a function that answers bool, but this one answers %s", name, c.typeName(ft.Return))
		}
	}
}

// builtinCallee names the builtin a call reaches; "" when it reaches none.
func (c *Checker) builtinCallee(e *ast.CallExpr) string {
	id, ok := e.Fn.(*ast.Ident)
	if !ok {
		return ""
	}
	if c.reachesBuiltin(id.Name) {
		return id.Name
	}
	return ""
}

// checkPipedArg holds the value on the left of a pipe to the first parameter of
// the function a bare name on the right names, as a call is held to it.
func (c *Checker) checkPipedArg(e *ast.PipeExpr, ft types.FuncType, leftType types.Type) {
	p := ft.Params[0]
	c.checkUnknownFuncArg(0, e.Left, p)
	argType := leftType
	if argType != nil && !types.IsAny(argType) && !types.IsAny(p) && !c.assignable(p, argType) {
		c.addError(e.Token.Pos, "Argument 1: expected %s but got %s%s", c.typeName(p), c.typeName(argType), c.fitNote(p, argType))
	}
	c.checkDictValues(e.Left, p)
}

// unwrapOrResult is the type of unwrapOr(x, default) when x is a Result[T, E]:
// the T. unwrapOr takes an Option[T] or a Result[T, E] and gives the T (see
// the generic signature, which is the Option's). What is neither is left to the
// ordinary rule when it is not known, and refused when it is.
func (c *Checker) unwrapOrResult(e *ast.CallExpr, args []ast.Expr) (types.Type, bool) {
	t := types.Unwrap(c.typeOf(args[0]))
	if types.IsAny(t) {
		return nil, false
	}
	if v, _, ok := c.resultOf(t); ok {
		if d := c.typeOf(args[1]); d != nil && !types.IsAny(v) && !types.IsAny(d) && !c.assignable(v, d) {
			c.addError(e.Token.Pos, "%s: the default is %s, but the Result holds %s", ast.ExprStringSpelled(e.Fn), c.typeName(d), c.typeName(v))
		}
		return v, true
	}
	if st, ok := t.(types.SumType); ok && st.Name == prelude.Option {
		return nil, false
	}
	c.addError(args[0].Pos(), "%s needs an Option or a Result, but this is %s", ast.ExprStringSpelled(e.Fn), c.typeName(t))
	return types.AnyType{}, true
}
