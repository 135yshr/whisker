package verify

import (
	"fmt"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/types"
)

// Some builtins that convert a value, and reverse, are translated as the
// runtime runs them (see runtime/rt): toString of an Int, a Bool or a String
// is its text, parseInt is strconv.ParseInt of the text without the spaces
// around it, in base 10 and 64 bits, toUInt is None of a negative Int and
// toInt of a UInt past the greatest Int, and reverse is the list from its last
// element to its first. Each is compared with the runtime's function by a
// test.

// isConvBuiltin reports whether name is a builtin translated here.
func isConvBuiltin(name string) bool {
	switch name {
	case "toString", "parseInt", "toUInt", "toInt", "reverse":
		return true
	}
	return false
}

func (t *translator) convBuiltin(name string, e *ast.CallExpr, shown ast.Expr, env scope, hint *sort) (val, error) {
	if len(e.Args) != 1 {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	t.converts = true
	refused := func() (val, error) {
		return val{}, unsup("%s is given something it is not supported for (%s)", name, ast.ExprString(shown))
	}
	var want *sort
	if name == "reverse" {
		want = hint
	}
	a, err := t.expr(e.Args[0], env, want)
	if err != nil {
		return val{}, err
	}
	if a.fn != nil {
		return refused()
	}
	i64 := sort{bits: 64, signed: true}
	// option is None where none holds, and Some of v elsewhere.
	option := func(of types.Type, none, v string) (val, error) {
		ty := t.info.ExprTypes[e]
		if ty == nil {
			ty = t.info.ExprTypes[shown]
		}
		// A pipe into the bare name (s |> parseInt) is typed as nothing
		// in particular: what the builtin gives is the same Option.
		if st, ok := t.info.SumTypes[prelude.Option]; ok && (ty == nil || types.IsAny(ty)) {
			st.Args = []types.Type{of}
			ty = st
		}
		rs, why := t.sortOf(ty)
		if why != "" || rs.data == nil {
			return refused()
		}
		some, hasSome := rs.data.variant(prelude.Some)
		no, hasNone := rs.data.variant(prelude.None)
		if !hasSome || !hasNone || len(some.fields) != 1 || len(no.fields) != 0 {
			return refused()
		}
		return val{term: fmt.Sprintf("(ite %s %s %s)", none, no.build(nil), some.build([]string{v})), sort: rs}, nil
	}
	switch name {
	case "toString":
		// What the runtime writes of a value goes by its type, and only that
		// of these three is modeled.
		switch types.Unwrap(t.info.ExprTypes[e.Args[0]]).(type) {
		case types.StringType:
			if a.sort.isStr {
				a.goErr = ""
				return a, nil
			}
		case types.BoolType:
			if a.sort.isBool {
				t.usesStrings = true
				return val{term: boolAsText(a.term), sort: stringSort}, nil
			}
		case types.IntType:
			if a.sort.equal(i64) {
				t.usesStrings = true
				return val{term: intText(t.define("int_text", a).term, i64), sort: stringSort}, nil
			}
		}
	case "parseInt":
		if a.sort.isStr {
			t.stringsFun()
			t.tieBytes(a.term)
			trimmed := t.define("trimmed", val{term: t.trimTerm(t.unicodePred("IsSpace"), a.term), sort: stringSort})
			p := parseNumber(trimmed.term, 64, true)
			return option(types.IntType{}, or(p.syntax, p.outOfRange), p.value)
		}
	case "toUInt":
		if a.sort.equal(i64) {
			a = t.define("to_uint", a)
			return option(types.UIntType{}, fmt.Sprintf("(bvslt %s %s)", a.term, bvLit(0, i64)), a.term)
		}
	case "toInt":
		if a.sort.equal(sort{bits: 64}) {
			a = t.define("to_int", a)
			return option(types.IntType{}, fmt.Sprintf("(bvugt %s (_ bv9223372036854775807 64))", a.term), a.term)
		}
	case "reverse":
		if a.sort.isList() {
			n := t.lengthOf(a).term
			term := fmt.Sprintf("(%s %s %s)", t.reverseFun(a.sort), a.term, nilOf(a.sort))
			t.lengthFact(a.sort, term, "", n)
			return val{term: term, sort: a.sort}, nil
		}
	}
	return refused()
}

// reverseFun is the recursive function that puts the elements of a list of the
// sort in front of another, the last of them first, defined once for each sort
// of list: of an empty one, it is the list reversed.
func (t *translator) reverseFun(s sort) string {
	name := "reverse_" + s.smt()
	if !t.declared[name] {
		t.declared[name] = true
		t.funs = append(t.funs, fmt.Sprintf(
			"(define-fun-rec %s ((l %s) (to %s)) %s (ite %s to (%s %s (cons_%s %s to))))",
			name, s.smt(), s.smt(), s.smt(), isNil(s, "l"), name, tl(s, "l"), s.smt(), hd(s, "l")))
	}
	return name
}
