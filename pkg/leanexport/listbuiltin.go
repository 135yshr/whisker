package leanexport

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/types"
)

// The builtins written are those over lists that have a Lean counterpart
// with the same meaning, and the length of a string:
//
//   - len(xs) of a list or a string is its length, (xs.length : Int);
//   - a Rune is an Int32: toRunes is utf8.runes, the string's runes as Go
//     reads them, runesToString utf8.encodeRunes, runeToInt Int32.toInt, and
//     intToRune rt.IntToRune, an Option (see runeBuiltins);
//   - toBytes(s) is List.map of each byte's value over the string's bytes, a
//     List Int of values from 0 to 255, as the checker types it;
//   - map(xs, f) and parMap(xs, f) are List.map, filter(xs, p) List.filter,
//     and fold(xs, init, f) List.foldl, which folds from the left with f
//     taking what was folded so far first, as the runtime does; where f can
//     stop, they are List.mapM, List.filterM and List.foldlM, which go through
//     the list in order and give the first .error met, as the program stops
//     at the first element it stops on (parMap too, which stops at the lowest
//     index that fails);
//   - xs[i] is the element at i, and .error .index where i is negative or
//     past the end, as the program stops there; an index not known to be an
//     Int skips the function (the checker refuses a UInt one, on which the
//     program stops).
//
// A lambda handed to them is a Lean fun with the parameter types the checker
// gave it, and a function of the program is named. Any other builtin skips
// the function, with the builtin named.

// builtin writes a call of a builtin. ok is false for a call of anything else,
// which is left to the caller.
func (t *fnTranslator) builtin(e *ast.CallExpr, id *ast.Ident, parent int) (term, typ string, bad *unsupported, ok bool) {
	// A name in call position reaches the builtin unless a binding or a
	// function of the program took it over.
	if !builtins.Known(id.Name) || t.e.info.TakenByBinding[id] || t.e.info.FuncRefs[id] {
		return "", "", nil, false
	}
	switch id.Name {
	case "get", "put", "remove":
		term, typ, bad = t.dictBuiltin(e, id.Name, parent)
		return term, typ, bad, true
	case "keys":
		return "", "", unsup("keys of a Dict is not written"), true
	}
	// A value whose type the checker does not know may be of another one in
	// Lean, where a builtin takes it.
	for _, a := range e.Args {
		if t.untyped(a) {
			return "", "", unsup("the type of %s, handed to %s, is not known", shown(a), id.Name), true
		}
	}
	if sb, ok := strBuiltins[id.Name]; ok {
		term, typ, bad = t.strBuiltin(e, sb, parent)
		return term, typ, bad, true
	}
	arity := map[string]int{"len": 1, "toBytes": 1, "map": 2, "parMap": 2, "filter": 2, "fold": 3, "toRunes": 1, "runesToString": 1, "runeToInt": 1, "intToRune": 1,
		"toString": 1, "parseInt": 1, "toUInt": 1, "toInt": 1}
	n, written := arity[id.Name]
	if !written {
		return "", "", unsup("it calls the builtin %s, which is not written yet", id.Name), true
	}
	if len(e.Args) != n {
		return "", "", unsup("the call %s is not fully applied", shown(e)), true
	}
	switch id.Name {
	case "len":
		term, typ, bad = t.length(e)
	case "toBytes":
		term, typ, bad = t.toBytes(e, parent)
	case "map", "parMap":
		term, typ, bad = t.mapList(e, id.Name, parent)
	case "filter":
		term, typ, bad = t.filterList(e, parent)
	case "fold":
		term, typ, bad = t.foldList(e, parent)
	case "toString":
		term, typ, bad = t.toString(e, parent)
	case "parseInt", "toUInt", "toInt":
		term, typ, bad = t.convBuiltin(e, id.Name, parent)
	case "toRunes", "runesToString", "runeToInt", "intToRune":
		term, typ, bad = t.runeBuiltin(e, id.Name, parent)
	}
	return term, typ, bad, true
}

// length writes len of a list or a string, the number of its elements or
// bytes, as an Int.
//
// It asks nothing: the length of a string or a list of the program is a Go
// int, so it is an Int of the program, and a longer one built in Lean (s ++ s)
// is one the program never reaches. A theorem takes each string and each list
// in a parameter shorter than 2^63.
func (t *fnTranslator) length(e *ast.CallExpr) (term, typ string, bad *unsupported) {
	switch types.Unwrap(t.e.info.ExprTypes[e.Args[0]]).(type) {
	case types.StringType, types.ListType:
	case types.MapType:
		return "", "", unsup("len of a Dict is not written")
	default:
		return "", "", unsup("len of %s, which is not a list or a string, is not written", shown(e.Args[0]))
	}
	s, _, err := t.expr(e.Args[0], precAtom)
	if err != nil {
		return "", "", err
	}
	return "(" + atom(s) + ".length : Int)", "Int", nil
}

// toBytes writes the bytes of a string as the checker types them, a List Int:
// each byte's value, from 0 to 255.
func (t *fnTranslator) toBytes(e *ast.CallExpr, parent int) (term, typ string, bad *unsupported) {
	if _, isString := types.Unwrap(t.e.info.ExprTypes[e.Args[0]]).(types.StringType); !isString {
		return "", "", unsup("toBytes of %s, which is not a string, is not written", shown(e.Args[0]))
	}
	s, _, err := t.expr(e.Args[0], precAtom)
	if err != nil {
		return "", "", err
	}
	return wrapAt(fmt.Sprintf("List.map (fun (b : UInt8) => (b.toNat : Int)) %s", atom(s)), parent), "List Int", nil
}

// mapList writes map (or parMap) as List.map, or List.mapM where the function
// can stop. Lean would take a numeral the function gives for a Nat, so the
// list is given the type the checker gave it.
func (t *fnTranslator) mapList(e *ast.CallExpr, builtin string, parent int) (term, typ string, bad *unsupported) {
	xs, _, err := t.expr(e.Args[0], precAtom)
	if err != nil {
		return "", "", err
	}
	f, stops, err := t.fnArg(e.Args[1], builtin)
	if err != nil {
		return "", "", err
	}
	typ = t.typeOf(e)
	if stops {
		n := t.st.bind(fmt.Sprintf("List.mapM %s %s", f, xs), typ)
		if l, ok := e.Args[1].(*ast.LambdaExpr); ok && t.st.oneLine && typ != "" && t.misled(f, lambdaStmts(l)[0].(*ast.ReturnStmt).Value) {
			t.st.pre[len(t.st.pre)-1].of = t.e.defect
		}
		return n, typ, nil
	}
	term = fmt.Sprintf("List.map %s %s", f, xs)
	if typ != "" {
		return fmt.Sprintf("(%s : %s)", term, typ), typ, nil
	}
	return wrapAt(term, parent), typ, nil
}

// filterList writes filter as List.filter, or List.filterM where the
// predicate can stop.
func (t *fnTranslator) filterList(e *ast.CallExpr, parent int) (term, typ string, bad *unsupported) {
	xs, xt, err := t.expr(e.Args[0], precAtom)
	if err != nil {
		return "", "", err
	}
	p, stops, err := t.fnArg(e.Args[1], "filter")
	if err != nil {
		return "", "", err
	}
	if typ = t.typeOf(e); typ == "" {
		typ = xt
	}
	if stops {
		return t.st.bind(fmt.Sprintf("List.filterM %s %s", p, xs), typ), typ, nil
	}
	return wrapAt(fmt.Sprintf("List.filter %s %s", p, xs), parent), typ, nil
}

// foldList writes fold(xs, init, f) as List.foldl f init xs, which folds from
// the left, f taking what was folded so far and then the element, as the
// runtime does; List.foldlM where f can stop. A numeral init is given the
// type of what is folded.
func (t *fnTranslator) foldList(e *ast.CallExpr, parent int) (term, typ string, bad *unsupported) {
	xs, _, err := t.expr(e.Args[0], precAtom)
	if err != nil {
		return "", "", err
	}
	typ = t.typeOf(e)
	init, it, err := t.expr(e.Args[1], precAtom)
	if err != nil {
		return "", "", err
	}
	if serr := t.sink(e.Args[1], it, typ); serr != nil {
		return "", "", serr
	}
	if it == "" && typ != "" {
		init = fmt.Sprintf("(%s : %s)", init, typ)
	}
	f, stops, err := t.fnArg(e.Args[2], "fold")
	if err != nil {
		return "", "", err
	}
	if stops {
		return t.st.bind(fmt.Sprintf("List.foldlM %s %s %s", f, init, xs), typ), typ, nil
	}
	return wrapAt(fmt.Sprintf("List.foldl %s %s %s", f, init, xs), parent), typ, nil
}

// runeBuiltins are the builtins that cross between a Rune, an Int32, and
// the rest: the function of Lean each is written as, the type it gives, and
// whether that function is a model of Whisker's Lean library.
var runeBuiltins = map[string]struct {
	fn, typ string
	model   bool
}{
	"toRunes":       {"utf8.runes", "List Int32", true},
	"runesToString": {"utf8.encodeRunes", "", true},
	"runeToInt":     {"Int32.toInt", "Int", false},
	"intToRune":     {"rt.IntToRune", "Option Int32", true},
}

// runeBuiltin writes a call of toRunes, runesToString, runeToInt or
// intToRune, none of which can stop.
func (t *fnTranslator) runeBuiltin(e *ast.CallExpr, builtin string, parent int) (term, typ string, bad *unsupported) {
	b := runeBuiltins[builtin]
	if b.model {
		if why := t.useModel(b.fn); why != "" {
			return "", "", unsup("%s", why)
		}
	}
	a, _, err := t.expr(e.Args[0], precAtom)
	if err != nil {
		return "", "", err
	}
	if typ = b.typ; typ == "" {
		typ = t.e.bytes
	}
	return wrapAt(b.fn+" "+atom(a), parent), typ, nil
}

// wrapAt parenthesizes an application where its context binds tighter.
func wrapAt(term string, parent int) string {
	if parent > precApp {
		return "(" + term + ")"
	}
	return term
}

// fnArg writes the function handed to a builtin, as an argument: a lambda as
// a fun, or a pure function of the program by its name. stops says whether it
// can stop, which makes it a function into an Except.
func (t *fnTranslator) fnArg(arg ast.Expr, builtin string) (term string, stops bool, bad *unsupported) {
	switch a := arg.(type) {
	case *ast.LambdaExpr:
		return t.lambda(a)
	case *ast.Ident:
		switch {
		case t.e.info.BuiltinRefs[a]:
			return "", false, unsup("it hands the builtin %s to %s, which is not written yet", a.Name, builtin)
		case t.e.info.FuncRefs[a]:
			callee, ok := t.e.funcs[a.Name]
			if !ok {
				break
			}
			if callee.Effect {
				return "", false, unsup("it hands %s, which has side effects, to %s", a.Name, builtin)
			}
			t.b.calls[a.Name] = true
			if a.Name == t.fn.Name {
				t.b.recursive = true
			}
			if len(callee.Requires) > 0 {
				term, bad = t.guardedValue(callee)
				return term, true, bad
			}
			if t.st.inRun && t.e.stops[a.Name] && !t.e.run[a.Name] {
				term, bad = t.liftedValue(callee)
				return term, true, bad
			}
			return name(a.Name), t.e.stops[a.Name], nil
		}
	}
	return "", false, unsup("it hands %s to %s, which is not a lambda or a function of the program", shown(arg), builtin)
}

// lambda writes a lambda as a Lean fun, in parentheses, its parameters of the
// types the checker gave them. A body that can stop is a do block into an
// Except, its own: what stops it stops the builtin that applies it, there.
// A contract is written on one line, where only a lambda of one expression
// fits.
func (t *fnTranslator) lambda(l *ast.LambdaExpr) (term string, stops bool, bad *unsupported) {
	ft, ok := types.Unwrap(t.e.info.ExprTypes[l]).(types.FuncType)
	if !ok || len(ft.Params) != len(l.Params) {
		return "", false, unsup("the type of the lambda is unknown")
	}
	binders := make([]string, len(l.Params))
	vars := make([]boundVar, len(l.Params))
	for i, p := range l.Params {
		lt, why := t.e.leanType(ft.Params[i])
		if why != "" {
			return "", false, unsup("parameter %s of the lambda: %s", p.Name, why)
		}
		binders[i] = fmt.Sprintf("(%s : %s)", varName(p.Name), lt)
		vars[i] = boundVar{p.Name, lt}
	}
	if _, why := t.e.leanType(ft.Return); why != "" {
		return "", false, unsup("the result of the lambda: %s", why)
	}
	stmts := lambdaStmts(l)
	if t.st.oneLine {
		if len(stmts) != 1 || !isReturn(stmts[0]) {
			return "", false, unsup("the lambda has statements, which a contract cannot write on its one line")
		}
	}
	restore := t.bind(vars)
	defer restore()
	ret := t.ret
	defer func() { t.ret = ret }()
	t.ret, _ = t.e.leanType(ft.Return)
	outer := t.monadic
	defer func() { t.monadic = outer }()
	// Whether the body can stop is known once it is written: it is written as
	// a value first, and again into an Except when anything in it can stop.
	var body string
	write := func(monadic bool) {
		t.monadic = monadic
		t.st.aside(func() { body, bad = t.block(stmts, "") })
	}
	before := t.st.n
	write(false)
	if bad != nil {
		return "", false, bad
	}
	head := "fun " + strings.Join(binders, " ") + " =>"
	if t.st.n == before {
		if strings.Contains(body, "\n") {
			return "(" + head + "\n" + indent(body) + ")", false, nil
		}
		return "(" + head + " " + body + ")", false, nil
	}
	write(true)
	if bad != nil {
		return "", false, bad
	}
	if t.st.oneLine {
		return "(" + head + " " + body + ")", true, nil
	}
	return "(" + head + " do\n" + indent(body) + ")", true, nil
}

func isReturn(s ast.Stmt) bool {
	_, ok := s.(*ast.ReturnStmt)
	return ok
}

// lambdaStmts answers the body of a lambda as the statements of a function's:
// its expression, or the trailing expression of its block, is what it returns.
func lambdaStmts(l *ast.LambdaExpr) []ast.Stmt {
	if l.Block == nil {
		return []ast.Stmt{ast.ReturnOfIf(&ast.ReturnStmt{Token: l.Token, Value: l.Body})}
	}
	stmts := slices.Clone(l.Block)
	if n := len(stmts); n > 0 {
		if es, ok := stmts[n-1].(*ast.ExprStmt); ok {
			stmts[n-1] = ast.ReturnOfIf(&ast.ReturnStmt{Token: es.Token, Value: es.Expr})
		}
	}
	return stmts
}

// index writes d[k] of a dict (see dictIndex), and xs[i] of a list as the element at i, and .error .index where i
// is negative or past the end, as the program stops there. An index that is a
// UInt is not written: the runtime stops on it, whatever its value.
func (t *fnTranslator) index(e *ast.IndexExpr) (term, typ string, bad *unsupported) {
	// A dict is one the checker knows to be, or, for d["a"]["b"], whose type
	// only its term says.
	if _, ok := types.Unwrap(t.e.info.ExprTypes[e.Left]).(types.MapType); ok || t.untyped(e.Left) {
		d, elem, err := t.dictOf(e.Left)
		if err != nil {
			return "", "", err
		}
		if elem == "" {
			return "", "", unsup("the type of the values of the Dict %s is not known", shown(e.Left))
		}
		return t.dictIndex(e, d, elem)
	}
	if _, ok := types.Unwrap(t.e.info.ExprTypes[e.Left]).(types.ListType); !ok {
		return "", "", unsup("the index %s is not of a list or a Dict, and only theirs is written", shown(e))
	}
	// The checker refuses an index it knows not to be an Int, a UInt among
	// them; one it does not know the type of is not written either.
	if intKindOf(t.e.info.ExprTypes[e.Index]) != signedInt {
		return "", "", unsup("the index in %s is not known to be an Int", shown(e))
	}
	xs, _, err := t.expr(e.Left, precAtom)
	if err != nil {
		return "", "", err
	}
	var at string
	if lit, ok := e.Index.(*ast.IntLit); ok && lit.Value >= 0 {
		at = strconv.FormatInt(lit.Value, 10)
	} else {
		i, _, err := t.expr(e.Index, precAtom)
		if err != nil {
			return "", "", err
		}
		t.st.check(i+" < 0", "index")
		at = atom(i) + ".toNat"
	}
	v := "v"
	for t.nameTaken(v) {
		v += "_"
	}
	typ = t.typeOf(e)
	m := fmt.Sprintf("match %s[%s]? with | some %s => %s %s | none => .error .index", atom(xs), at, v, t.st.pureName(), v)
	return t.st.place(t.st.lift(m, false), typ), typ, nil
}
