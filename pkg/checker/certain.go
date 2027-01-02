package checker

import (
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/types"
)

// This file refuses what is certain to stop the program when it runs, because
// the type of a value is known and the runtime takes no value of that type
// there: a member of a value that has none, an index of what has no index, and
// an argument a builtin does not take. A value whose type is not known, a type
// parameter included, is left to the running program. certain_test.go holds
// each refusal to what the runtime does.

// runsAs is the type a value of t is when the program runs, or false when that
// is not known here: a value from Go that Whisker does not read as one of its
// own types is left alone.
func runsAs(t types.Type) (types.Type, bool) {
	t = types.Unwrap(t)
	if g, ok := t.(types.GoType); ok {
		if g.Repr == nil {
			return nil, false
		}
		t = types.Peel(t)
		if _, unit := t.(types.UnitType); unit {
			return nil, false
		}
	}
	switch t.(type) {
	case nil, types.AnyType, types.TypeVar, types.GoType:
		return nil, false
	}
	return t, true
}

// --- members ---

// hasNoMembers reports whether no value of type t has a field or a method.
//
// A value read out of Go keeps the Go value it was read out of, and with it the
// methods of a named type, whatever type it is then given: a time.Duration
// passed as an Int still answers d.string(). So in a program that imports Go,
// only the types the bridge never reads a Go value into are held to this.
func (c *Checker) hasNoMembers(t types.Type) bool {
	switch types.Unwrap(t).(type) {
	case types.TupleType, types.DecoderType, types.TestType:
		return true
	case types.IntType, types.UIntType, types.FloatType, types.RuneType, types.StringType,
		types.BoolType, types.UnitType, types.ListType, types.MapType, types.FuncType:
		return len(c.goImports) == 0
	}
	return false
}

// noMember says that e reaches for a member of a value of type t, which has
// none, and what to write instead where there is one thing to write.
func (c *Checker) noMember(e *ast.MemberExpr, t types.Type, called bool) {
	recv := ast.ExprStringSpelled(e.Object)
	what, hint := "fields", ""
	if called {
		what = "methods"
	}
	name := e.Member
	switch name {
	case "length", "size", "count":
		name = "len"
	}
	if b, ok := builtins.Lookup(name); ok && !b.Const && c.reachesBuiltin(name) && takesFirst(name, t) {
		more := ""
		if b.Arity > 1 || name == "parallel" {
			more = ", …"
		}
		hint = fmt.Sprintf("; write %s(%s%s)", name, recv, more)
	} else if _, isDict := types.Unwrap(t).(types.MapType); isDict && !called {
		hint = fmt.Sprintf("; write %s[%q] to read a key", recv, e.Member)
	}
	c.addError(e.Token.Pos, "%s is %s, which has no %s%s", recv, c.typeName(t), what, hint)
}

// takesFirst reports whether the builtin takes a value of type t first. A
// builtin that takes anything there is not offered as what to write instead of
// a member, toString apart.
func takesFirst(name string, t types.Type) bool {
	if name == "toString" {
		return true
	}
	ps := builtinParams[name]
	if len(ps) == 0 || ps[0] == anyArg || ps[0] == checkedElsewhere {
		return false
	}
	return ps[0].takes(t)
}

// --- indexes ---

// checkIndexable refuses e where what is indexed is known to have no index, and
// a key of a Dict that is known not to be a String.
func (c *Checker) checkIndexable(e *ast.IndexExpr, container types.Type) {
	t, ok := runsAs(container)
	if !ok {
		return
	}
	switch t.(type) {
	case types.ListType:
	case types.MapType:
		if key, ok := runsAs(c.typeOf(e.Index)); ok {
			if _, isString := key.(types.StringType); !isString {
				c.addError(e.Index.Pos(), "a Dict key is a String, but this is %s", c.typeName(c.typeOf(e.Index)))
			}
		}
	default:
		hint := ""
		if _, isString := t.(types.StringType); isString {
			hint = fmt.Sprintf("; slice(%s, start, end) gives part of a String", ast.ExprStringSpelled(e.Left))
		}
		c.addError(e.Token.Pos, "cannot index %s: only a List and a Dict have indexes%s", c.typeName(container), hint)
	}
}

// --- arguments of builtins ---

// param is what a builtin takes as one of its arguments.
type param int

const (
	anyArg param = iota
	// checkedElsewhere is an argument another check holds, with words of its
	// own (builtinTakes, checkSliceBounds, unwrapOrResult, inferTestCall).
	checkedElsewhere
	stringArg
	intArg
	sizedArg
	listArg
	stringListArg
	orderedListArg
	resultListArg
	dictArg
	decoderArgument
	decoderListArg
	// fn0Arg and the rest up to fn8Arg are functions of that many arguments.
	fn0Arg
	fn1Arg
	fn2Arg
	fn3Arg
	fn4Arg
	fn5Arg
	fn6Arg
	fn7Arg
	fn8Arg
	// listMakerArg is a function of one argument that answers a List.
	listMakerArg
	// combine1Arg and the rest up to combine8Arg are the functions of
	// decodeMap to decodeMap8, which a decoder calls with that many values. One
	// that takes more answers a function of the rest, so only one that takes
	// fewer, and is not of no arguments, is certain to stop.
	combine1Arg
	combine2Arg
	combine3Arg
	combine4Arg
	combine5Arg
	combine6Arg
	combine7Arg
	combine8Arg
)

// builtinParams is what each builtin takes. Every builtin that is a function
// has a row, which certain_test.go holds to builtins.Names.
var builtinParams = func() map[string][]param {
	m := map[string][]param{
		"print": {anyArg}, "seed": {anyArg}, "exit": {intArg},
		"assert": {checkedElsewhere}, "assertNot": {checkedElsewhere}, "assertEq": {anyArg, anyArg},
		"assertViolates": {fn0Arg},
		"test":           {checkedElsewhere, checkedElsewhere}, "describe": {checkedElsewhere, checkedElsewhere},
		"toString": {anyArg},
		"toFloat":  {checkedElsewhere}, "parseInt": {checkedElsewhere}, "parseFloat": {checkedElsewhere},
		"truncate": {checkedElsewhere}, "toUInt": {checkedElsewhere}, "toInt": {checkedElsewhere},
		"toRunes": {checkedElsewhere}, "runeToInt": {checkedElsewhere}, "intToRune": {checkedElsewhere},
		"runesToString": {checkedElsewhere},
		"len":           {sizedArg},
		"head":          {listArg}, "tail": {listArg}, "reverse": {listArg}, "sort": {orderedListArg},
		"upper": {stringArg}, "lower": {stringArg}, "trim": {stringArg}, "toBytes": {stringArg},
		"split": {stringArg, stringArg}, "contains": {stringArg, stringArg}, "indexOf": {stringArg, stringArg},
		"replace": {stringArg, stringArg, stringArg}, "pad": {stringArg, intArg},
		"slice": {stringArg, checkedElsewhere, checkedElsewhere}, "join": {stringListArg, stringArg},
		"append": {listArg, anyArg},
		"map":    {listArg, fn1Arg}, "parMap": {listArg, fn1Arg}, "filter": {listArg, fn1Arg},
		"find": {listArg, fn1Arg}, "each": {listArg, fn1Arg}, "flatMap": {listArg, listMakerArg},
		"fold": {listArg, anyArg, fn2Arg}, "range": {intArg, intArg},
		"keys": {dictArg}, "get": {dictArg, stringArg}, "remove": {dictArg, stringArg},
		"put":      {dictArg, stringArg, anyArg},
		"unwrapOr": {checkedElsewhere, anyArg}, "partition": {resultListArg},
		"asList": {decoderArgument}, "asDict": {decoderArgument},
		"field": {stringArg, decoderArgument}, "optionalField": {stringArg, decoderArgument},
		"decode": {decoderArgument, anyArg}, "decodeAndThen": {combine1Arg, decoderArgument},
		"decodeSucceed": {anyArg}, "decodeFail": {stringArg}, "decodeOneOf": {decoderListArg},
	}
	for n := 1; n <= 8; n++ {
		name := "decodeMap"
		if n > 1 {
			name = fmt.Sprintf("decodeMap%d", n)
		}
		ps := []param{combine1Arg + param(n-1)}
		for range n {
			ps = append(ps, decoderArgument)
		}
		m[name] = ps
	}
	// parallel takes any number of them, each held to what this one is (see
	// checkBuiltinArgs).
	m["parallel"] = []param{fn0Arg}
	return m
}()

// arity is how many arguments a function passed here is called with, or false
// when this is not a function's place.
func (p param) arity() (int, bool) {
	switch {
	case p >= combine1Arg && p <= combine8Arg:
		return int(p-combine1Arg) + 1, true
	case p >= fn0Arg && p <= fn8Arg:
		return int(p - fn0Arg), true
	case p == listMakerArg:
		return 1, true
	}
	return 0, false
}

// wrongArity reports whether a function of got arguments, called with want of
// them in p's place, is certain to stop the program.
func (p param) wrongArity(got, want int) bool {
	if p >= combine1Arg {
		return got > 0 && got < want
	}
	return got != want
}

// takes reports whether a value of type got may be what p takes. What is not
// known may be anything.
func (p param) takes(got types.Type) bool {
	t, ok := runsAs(got)
	if !ok {
		return true
	}
	if _, isFn := p.arity(); isFn {
		_, isFunc := t.(types.FuncType)
		return isFunc
	}
	list := func(elem func(types.Type) bool) bool {
		l, isList := t.(types.ListType)
		if !isList {
			return false
		}
		e, known := runsAs(l.Elem)
		return !known || elem(e)
	}
	switch p {
	case stringArg:
		_, ok = t.(types.StringType)
	case intArg:
		_, ok = t.(types.IntType)
	case sizedArg:
		switch t.(type) {
		case types.StringType, types.ListType, types.MapType:
		default:
			ok = false
		}
	case listArg:
		_, ok = t.(types.ListType)
	case stringListArg:
		ok = list(func(e types.Type) bool { _, is := e.(types.StringType); return is })
	case orderedListArg:
		ok = list(func(e types.Type) bool {
			switch e.(type) {
			case types.StringType, types.IntType, types.UIntType, types.FloatType, types.RuneType:
				return true
			}
			return false
		})
	case resultListArg:
		ok = list(func(e types.Type) bool { s, is := e.(types.SumType); return is && s.Name == prelude.Result })
	case dictArg:
		_, ok = t.(types.MapType)
	case decoderArgument:
		_, ok = t.(types.DecoderType)
	case decoderListArg:
		ok = list(func(e types.Type) bool { _, is := e.(types.DecoderType); return is })
	}
	return ok
}

// words is what p takes, as a message says it.
func (p param) words() string {
	if n, isFn := p.arity(); isFn {
		s := "s"
		if n == 1 {
			s = ""
		}
		return fmt.Sprintf("a function of %d argument%s", n, s)
	}
	return map[param]string{
		stringArg: "a String", intArg: "an Int", sizedArg: "a String, a List or a Dict",
		listArg: "a List", stringListArg: "a List[String]",
		orderedListArg: "a List of numbers, Strings or Runes", resultListArg: "a List of Results",
		dictArg: "a Dict", decoderArgument: "a Decoder", decoderListArg: "a List of Decoders",
	}[p]
}

// checkBuiltinArgs holds the arguments of a call of a builtin to what it takes.
// A call with the wrong number of arguments is reported for that alone.
func (c *Checker) checkBuiltinArgs(name string, args []ast.Expr) {
	ps := builtinParams[name]
	if name == "exit" && len(args) == 0 {
		return
	}
	if name == "parallel" && len(args) >= builtins.MinParallel {
		ps = slices.Repeat(ps, len(args))
	}
	if len(args) != len(ps) {
		return
	}
	for i, arg := range args {
		c.checkBuiltinArg(name, ps[i], arg, c.typeOf(arg))
	}
}

func (c *Checker) checkBuiltinArg(name string, p param, arg ast.Expr, got types.Type) {
	if p == anyArg || p == checkedElsewhere {
		return
	}
	n, isFn := p.arity()
	if isFn {
		// A builtin named as a value has no function type to read: how many
		// arguments it takes is the table's to say.
		if id, ok := arg.(*ast.Ident); ok && c.info.BuiltinRefs[id] {
			if b, _ := builtins.Lookup(id.Name); b.Const {
				c.addError(arg.Pos(), "%s takes %s, but this is %s", name, p.words(), c.typeName(got))
				return
			}
			if want, ok := builtins.Lookup(id.Name); ok && want.Arity != builtins.Variadic && p.wrongArity(want.Arity, n) {
				c.addError(arg.Pos(), "%s takes %s, but %s takes %d", name, p.words(), id.Name, want.Arity)
			}
			return
		}
	}
	if !p.takes(got) {
		c.addError(arg.Pos(), "%s takes %s, but this is %s", name, p.words(), c.typeName(got))
		return
	}
	if !isFn {
		return
	}
	ft, ok := types.Unwrap(got).(types.FuncType)
	if !ok {
		return
	}
	// A function of Go may take any number of arguments, whatever its type says.
	if _, member := arg.(*ast.MemberExpr); member && len(c.goImports) > 0 {
		return
	}
	if p.wrongArity(len(ft.Params), n) {
		c.addError(arg.Pos(), "%s takes %s, but this one takes %d", name, p.words(), len(ft.Params))
		return
	}
	if p == listMakerArg && ft.Return != nil {
		if r, known := runsAs(ft.Return); known {
			if _, isList := r.(types.ListType); !isList {
				c.addError(arg.Pos(), "%s needs a function that answers a List, but this one answers %s",
					name, strings.TrimSpace(c.typeName(ft.Return)))
			}
		}
	}
}
