package verify

import (
	"fmt"

	"github.com/135yshr/whisker/pkg/ast"
)

// The string builtins of Whisker are translated as the runtime runs them
// (see runtime/rt), on the models of the functions of strings it calls (see
// stdstrings.go): upper is strings.ToUpper, trim strings.TrimSpace, split
// strings.Split, and so on. What the runtime counts in characters (indexOf,
// slice, pad) it counts in the runes of the string as Go decodes it, a byte
// that is not valid UTF-8 one U+FFFD, as toRunes does. An input on which the
// runtime stops with a defect (replace with nothing to search for, pad wider
// than it allows) is an obligation.

// isStringBuiltin reports whether name is a builtin translated here.
func isStringBuiltin(name string) bool {
	switch name {
	case "upper", "lower", "trim", "replace", "pad", "contains", "indexOf", "split", "join", "slice":
		return true
	}
	return false
}

// maxPad is the widest pad the runtime pads to (rt.maxPad).
const maxPad = 1 << 20

func (t *translator) stringBuiltin(name string, e *ast.CallExpr, shown ast.Expr, env scope) (val, error) {
	arity := map[string]int{"upper": 1, "lower": 1, "trim": 1, "replace": 3, "pad": 2, "contains": 2, "indexOf": 2, "split": 2, "join": 2, "slice": 3}[name]
	if len(e.Args) != arity {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	args := make([]val, arity)
	for i, a := range e.Args {
		v, err := t.expr(a, env, nil)
		if err != nil {
			return val{}, err
		}
		args[i] = v
	}
	i64 := sort{bits: 64, signed: true}
	want := func(sorts ...sort) error {
		for i, s := range sorts {
			if !args[i].sort.equal(s) {
				return unsup("%s is given something it is not supported for (%s)", name, ast.ExprString(shown))
			}
		}
		return nil
	}
	t.stringsFun()
	for _, a := range args {
		if a.sort.isStr {
			t.tieBytes(a.term)
		}
	}
	str := func(term string) val { return val{term: term, sort: stringSort} }
	switch name {
	case "upper", "lower", "trim":
		if err := want(stringSort); err != nil {
			return val{}, err
		}
		if name == "trim" {
			return str(t.trimTerm(t.unicodePred("IsSpace"), args[0].term)), nil
		}
		f, err := t.unicodeCaseFun(map[string]string{"upper": "ToUpper", "lower": "ToLower"}[name])
		if err != nil {
			return val{}, err
		}
		return str(t.mapTerm(f, args[0].term)), nil
	case "contains":
		if err := want(stringSort, stringSort); err != nil {
			return val{}, err
		}
		return val{term: fmt.Sprintf("(str.contains %s %s)", args[0].term, args[1].term), sort: boolSort}, nil
	case "replace":
		if err := want(stringSort, stringSort, stringSort); err != nil {
			return val{}, err
		}
		t.defect("defect", fmt.Sprintf("%s searches for something (replace needs a search string that is not empty)", ast.ExprString(shown)),
			fmt.Sprintf("(= %s \"\")", args[1].term))
		return str(fmt.Sprintf("(s_replace %s %s %s (- 1))", args[0].term, args[1].term, args[2].term)), nil
	case "split":
		if err := want(stringSort, stringSort); err != nil {
			return val{}, err
		}
		return val{term: t.splitTerm(args[0].term, args[1].term, "0", "(- 1)"), sort: stringList}, nil
	case "join":
		if err := want(stringList, stringSort); err != nil {
			return val{}, err
		}
		return str(fmt.Sprintf("(s_join %s %s)", args[0].term, args[1].term)), nil
	case "indexOf":
		if err := want(stringSort, stringSort); err != nil {
			return val{}, err
		}
		// The runes of what comes before the first match, or -1.
		i := fmt.Sprintf("(str.indexof %s %s 0)", args[0].term, args[1].term)
		before := t.utf8Decode(str(fmt.Sprintf("(str.substr %s 0 %s)", args[0].term, i)), runeSort)
		n := t.lengthOf(before)
		return val{term: fmt.Sprintf("(ite (>= %s 0) %s %s)", i, n.term, bvLit(-1, i64)), sort: i64}, nil
	case "pad":
		if err := want(stringSort, i64); err != nil {
			return val{}, err
		}
		w := args[1].term
		t.defect("defect", fmt.Sprintf("the width %s pads to is at most %d either way", ast.ExprString(shown), maxPad),
			fmt.Sprintf("(or (bvslt %s %s) (bvsgt %s %s))", w, bvLit(-maxPad, i64), w, bvLit(maxPad, i64)))
		runes := t.utf8Decode(args[0], runeSort)
		n := t.lengthOf(runes)
		abs := fmt.Sprintf("(ite (bvslt %s %s) (bvneg %s) %s)", w, bvLit(0, i64), w, w)
		missing := fmt.Sprintf("(bvsub %s %s)", abs, n.term)
		spaces := fmt.Sprintf("(s_repeat \" \" (bv2nat %s))", missing)
		padded := fmt.Sprintf("(ite (bvsge %s %s) (str.++ %s %s) (str.++ %s %s))", w, bvLit(0, i64), args[0].term, spaces, spaces, args[0].term)
		return str(fmt.Sprintf("(ite (bvsle %s %s) %s %s)", missing, bvLit(0, i64), args[0].term, padded)), nil
	case "slice":
		if err := want(stringSort, i64, i64); err != nil {
			return val{}, err
		}
		runes := t.utf8Decode(args[0], runeSort)
		n := t.lengthOf(runes).term
		clamp := func(i string) string {
			back := fmt.Sprintf("(ite (bvslt %s %s) (bvadd %s %s) %s)", i, bvLit(0, i64), i, n, i)
			return fmt.Sprintf("(let ((j %s)) (ite (bvslt j %s) %s (ite (bvsgt j %s) %s j)))", back, bvLit(0, i64), bvLit(0, i64), n, n)
		}
		from := t.define("slice_from", val{term: clamp(args[1].term), sort: i64})
		to := t.define("slice_to", val{term: clamp(args[2].term), sort: i64})
		sub := fmt.Sprintf("(%s %s %s %s)", t.subFun(runes.sort), runes.term, from.term, to.term)
		t.madeBy(sub, "sub", runes.sort, runes.term, from.term, to.term)
		t.lengthFact(runes.sort, sub, fmt.Sprintf("(and (bvsle (_ bv0 64) %s) (bvsle %s %s) (bvsle %s %s))", from.term, from.term, to.term, to.term, n), fmt.Sprintf("(bvsub %s %s)", to.term, from.term))
		enc := t.utf8Encode(val{term: sub, sort: runes.sort})
		return str(fmt.Sprintf("(ite (bvsge %s %s) \"\" %s)", from.term, to.term, enc.term)), nil
	}
	return val{}, unsup("%s is not supported", name)
}
