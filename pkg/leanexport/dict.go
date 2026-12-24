package leanexport

import (
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// A Dict[V] is Whisker.Dict V of Whisker's Lean library (lean/Whisker/Dict.lean),
// and get, put, remove, d[k] and a literal are its get, put, remove, get (with
// .error .index where the key is not there, as the program stops) and empty
// with a put for each entry. A dict has no == in Lean, as comparing one stops
// the program, so a type that holds one derives none, and a function that
// compares one is left out. len and keys are not written.
//
// The checker does not know the type of d[k], nor of the values of a literal,
// and takes put of a value of another type: what it does not tell apart Lean
// does, or worse, quietly converts (a Nat to an Int, a numeral to a Float).
// So in a function that uses a dict, the Lean types of what meets are held to
// be the same ones (see sink, settle and dictValue), and the function is left
// out where they cannot be shown to be.

// dictType is the name of the library's type.
func (e *exporter) dictType() string { return e.lang + ".Dict" }

// dictLean writes Dict[val].
func (e *exporter) dictLean(val types.Type) (lean, reason string) {
	if !e.library {
		return "", "it uses a Dict, which is written as a type of Whisker's Lean library, which the file cannot import, since it declares a name the library declares"
	}
	if val == nil || types.IsAny(types.Unwrap(val)) {
		return "", "it uses a dict (Dict) whose values have no known type"
	}
	if types.IsHeldError(val) {
		return "", "it uses a dict of Go errors, which is not written"
	}
	el, why := e.leanType(val)
	if why != "" {
		return "", "it uses a dict (Dict) whose values Lean cannot say: " + why
	}
	return e.dictType() + " " + atom(el), ""
}

// elemType answers the Lean type of what a term of the type typ holds, typ
// being head applied to it, or "".
func elemType(typ, head string) string {
	el, ok := strings.CutPrefix(typ, head+" ")
	if !ok {
		return ""
	}
	if wrapped(el) {
		return el[1 : len(el)-1]
	}
	return el
}

// holdsDict reports whether a value of type t is or holds a Dict.
func (e *exporter) holdsDict(t types.Type) bool {
	seen := map[string]bool{}
	var walk func(t types.Type) bool
	walk = func(t types.Type) bool {
		switch tt := types.Unwrap(t).(type) {
		case types.MapType:
			return true
		case types.ListType:
			return walk(tt.Elem)
		case types.TupleType:
			return slices.ContainsFunc(tt.Elems, walk)
		case types.StructType, types.SumType, types.NewType:
			key, args, _ := e.dataKey(tt)
			if slices.ContainsFunc(args, walk) {
				return true
			}
			if seen[key] {
				return false
			}
			seen[key] = true
			var fields []types.StructFieldType
			if st, ok := e.info.SumTypes[key]; ok {
				for _, v := range st.Variants {
					fields = append(fields, v.Fields...)
				}
			} else if nt, ok := e.info.NewTypes[key]; ok {
				fields = []types.StructFieldType{{Type: nt.Underlying}}
			} else if st, ok := e.info.StructTypes[key]; ok {
				fields = st.Fields
			}
			return slices.ContainsFunc(fields, func(f types.StructFieldType) bool { return walk(f.Type) })
		}
		return false
	}
	return walk(t)
}

// usesDict reports whether any expression of a function, its contracts
// included, is or holds a Dict.
func (e *exporter) usesDict(fn *ast.FuncStmt) bool {
	nodes := []ast.Node{fn}
	for _, c := range slices.Concat(fn.Requires, fn.Ensures) {
		nodes = append(nodes, c)
	}
	for _, root := range nodes {
		for n := range ast.Preorder(root) {
			if x, ok := n.(ast.Expr); ok {
				if _, lit := x.(*ast.MapLit); lit || e.holdsDict(e.info.ExprTypes[x]) {
					return true
				}
			}
		}
	}
	return false
}

// untyped reports whether, in a function that uses a dict, the checker does
// not know the type of x.
func (t *fnTranslator) untyped(x ast.Expr) bool {
	if !t.dicts {
		return false
	}
	ty, ok := t.e.info.ExprTypes[x]
	return ok && (ty == nil || types.IsAny(types.Unwrap(ty)))
}

// litType answers the Lean type of x, written as a term of the type typ: a
// numeral, which Lean takes for any type of number it is put among, is of the
// one the program makes it.
func litType(x ast.Expr, typ string) string {
	switch x := x.(type) {
	case *ast.IntLit:
		return "Int"
	case *ast.UIntLit:
		return "Nat"
	case *ast.UnaryExpr:
		if _, ok := x.Right.(*ast.IntLit); ok && x.Op == token.MINUS {
			return "Int"
		}
	}
	return typ
}

// sink says why x, a term of the type got, cannot stand where a want is
// wanted, or nil: only in a function that uses a dict, and where both types
// are known.
func (t *fnTranslator) sink(x ast.Expr, got, want string) *unsupported {
	if !t.dicts || want == "" {
		return nil
	}
	if got = litType(x, got); got == "" || got == want {
		return nil
	}
	return unsup("%s gives a value of the Lean type %s where %s is wanted, which the checker does not tell apart", quoted(x), got, want)
}

// polymorphic reports whether x is an empty value that Lean takes for the
// type want: [], {} or None.
func (t *fnTranslator) polymorphic(x ast.Expr, want string) bool {
	switch x := x.(type) {
	case *ast.ListLit:
		return len(x.Items) == 0 && strings.HasPrefix(want, "List ")
	case *ast.MapLit:
		return len(x.Keys) == 0 && strings.HasPrefix(want, t.e.dictType()+" ")
	case *ast.Ident:
		return t.e.info.VariantRefs[x] && x.Name == prelude.None && strings.HasPrefix(want, "Option ")
	}
	return false
}

// settle answers the one Lean type both operands of e are of, where the
// checker does not know the type of one of them: a number, a Bool or a
// string, of those the operator takes.
func (t *fnTranslator) settle(e *ast.BinaryExpr, lt, rt string) (string, *unsupported) {
	l, r := litType(e.Left, lt), litType(e.Right, rt)
	var ok bool
	switch e.Op {
	case token.EQ, token.NEQ:
		ok = l == "Int" || l == "Nat" || l == "Float" || l == "Bool" || l == t.e.bytes
	case token.AND, token.OR:
		ok = l == "Bool"
	case token.PLUS:
		ok = l == "Int" || l == "Nat" || l == "Float" || l == t.e.bytes
	case token.PERCENT:
		ok = l == "Int" || l == "Nat"
	default:
		ok = l == "Int" || l == "Nat" || l == "Float"
	}
	if l != r || !ok {
		return "", unsup("the operands of %s are not known to be of one type the operator takes", quoted(e))
	}
	return l, nil
}

// boolCond says why the condition x, a term of the type typ, is not one, or
// nil.
func (t *fnTranslator) boolCond(x ast.Expr, typ string) *unsupported {
	if t.untyped(x) && typ != "Bool" {
		return unsup("the condition %s is not known to be a Bool", quoted(x))
	}
	return nil
}

// comparesDict reports whether x, a term of the type typ, is compared as a
// Dict or as a value that holds one.
func (t *fnTranslator) comparesDict(x ast.Expr, typ string) bool {
	return t.e.holdsDict(t.e.info.ExprTypes[x]) || strings.Contains(typ, t.e.dictType()+" ")
}

// agree says why the operands of e, whose types the checker knows, are not of
// one type in Lean, or nil: only in a function that uses a dict.
func (t *fnTranslator) agree(e *ast.BinaryExpr, lt, rt string) *unsupported {
	if !t.dicts {
		return nil
	}
	if lt == "" {
		lt = t.typeOf(e.Left)
	}
	if rt == "" {
		rt = t.typeOf(e.Right)
	}
	l, r := litType(e.Left, lt), litType(e.Right, rt)
	if l != "" && r != "" && l != r {
		return unsup("the operands of %s are not known to be of one type", quoted(e))
	}
	return nil
}

// slot says why x, a term of the type got, cannot be a field of the type ft,
// or nil.
func (t *fnTranslator) slot(x ast.Expr, got string, ft types.Type) *unsupported {
	want, why := t.e.leanType(ft)
	if why != "" || want == "" {
		want = ""
	}
	if t.untyped(x) && (want == "" || got == "" && !t.polymorphic(x, want)) {
		return unsup("the type of %s, a field of a constructor, is not known", quoted(x))
	}
	return t.sink(x, got, want)
}

// patternsAgree says why a literal of a pattern is not of the type st of a
// subject the checker does not know the type of, or nil.
func (t *fnTranslator) patternsAgree(e *ast.MatchExpr, st string) *unsupported {
	if !t.untyped(e.Subject) {
		return nil
	}
	for _, a := range e.Arms {
		var lits []ast.Expr
		switch p := a.Pattern.(type) {
		case *ast.LiteralPattern:
			lits = []ast.Expr{p.Value}
		case *ast.RangePattern:
			lits = []ast.Expr{p.Low, p.High}
		}
		for _, x := range lits {
			if st == "" || litType(x, t.typeOf(x)) != st {
				return unsup("the pattern %s is not known to be of the type of what is matched", quoted(x))
			}
		}
	}
	return nil
}

// armsAgree says why the arms of a match do not give values of one type, or
// nil: only in a function that uses a dict.
func (t *fnTranslator) armsAgree(e *ast.MatchExpr, a *armBodies) *unsupported {
	bodies := make([]ast.Expr, len(e.Arms))
	for i, arm := range e.Arms {
		bodies[i] = arm.Body
	}
	return t.valuesAgree("arms", e, bodies, a)
}

// valuesAgree says why the bodies of e, written as a, do not give values of
// one type, or nil: only in a function that uses a dict. what is what the
// reason calls the bodies.
func (t *fnTranslator) valuesAgree(what string, e ast.Expr, bodies []ast.Expr, a *armBodies) *unsupported {
	if !t.dicts {
		return nil
	}
	of := ""
	unknown := t.untyped(e)
	for i, lit := range a.lits {
		unknown = unknown || t.untyped(valueOf(bodies[i]))
		if of == "" {
			of = lit
		}
		if lit != "" && lit != of {
			return unsup("the %s of %s are not of one type", what, quoted(e))
		}
	}
	for i, lit := range a.lits {
		if unknown && lit == "" && !t.polymorphic(valueOf(bodies[i]), of) {
			return unsup("the %s of %s are not known to be of one type", what, quoted(e))
		}
	}
	return nil
}

// dictOf writes x, the dict an operation is given, and answers the type of
// its values, "" where nothing says it, as of {}.
func (t *fnTranslator) dictOf(x ast.Expr) (term, elem string, bad *unsupported) {
	term, typ, err := t.expr(x, precAtom)
	if err != nil {
		return "", "", err
	}
	if typ == "" {
		typ = t.typeOf(x)
	}
	elem = elemType(typ, t.e.dictType())
	if elem == "" && typ != "" {
		return "", "", unsup("%s is not known to be a Dict", quoted(x))
	}
	return term, elem, nil
}

// dictKey writes the key of an operation on a dict.
func (t *fnTranslator) dictKey(x ast.Expr) (string, *unsupported) {
	term, typ, err := t.expr(x, precAtom)
	if err != nil {
		return "", err
	}
	if _, str := types.Unwrap(t.e.info.ExprTypes[x]).(types.StringType); typ != t.e.bytes && !str {
		return "", unsup("the key %s is not known to be a String", quoted(x))
	}
	return term, nil
}

// dictValue writes a value put into a dict whose values are of the type elem,
// "" where the value says it, and answers that type. Nothing else holds the
// value to the dict's type, so it must be seen to be of it.
func (t *fnTranslator) dictValue(x ast.Expr, elem string) (term, typ string, bad *unsupported) {
	term, typ, err := t.expr(x, precAtom)
	if err != nil {
		return "", "", err
	}
	got := litType(x, typ)
	if got == "" && !t.untyped(x) {
		got = t.typeOf(x)
	}
	switch {
	case got == "" && elem != "" && t.polymorphic(x, elem):
		return term, elem, nil
	case got == "":
		return "", "", unsup("the type of %s, put into a Dict, is not known", quoted(x))
	case elem == "":
		return term, got, nil
	case got != elem:
		return "", "", unsup("%s gives a value of the Lean type %s where %s is wanted, so a Dict would hold values of more than one type", quoted(x), got, elem)
	}
	return term, elem, nil
}

// emptyDict is {} with the type of its values said.
func (t *fnTranslator) emptyDict(elem string) string {
	return "(" + t.e.dictType() + ".empty : " + t.e.dictType() + " " + atom(elem) + ")"
}

// dictBuiltin writes get, put or remove.
func (t *fnTranslator) dictBuiltin(e *ast.CallExpr, builtin string, parent int) (term, typ string, bad *unsupported) {
	if why := t.e.dictNeedsLibrary(); why != "" {
		return "", "", unsup("%s", why)
	}
	arity := map[string]int{"get": 2, "put": 3, "remove": 2}[builtin]
	if len(e.Args) != arity {
		return "", "", unsup("the call %s is not fully applied", quoted(e))
	}
	d, elem, err := t.dictOf(e.Args[0])
	if err != nil {
		return "", "", err
	}
	k, err := t.dictKey(e.Args[1])
	if err != nil {
		return "", "", err
	}
	parts := []string{t.e.dictType() + "." + builtin, d, k}
	if builtin == "put" {
		v, vt, err := t.dictValue(e.Args[2], elem)
		if err != nil {
			return "", "", err
		}
		if elem == "" {
			if d != t.e.dictType()+".empty" {
				return "", "", unsup("the type of the values of the Dict %s is not known", quoted(e.Args[0]))
			}
			parts[1] = t.emptyDict(vt)
		}
		elem = vt
		parts = append(parts, v)
	}
	if elem == "" {
		return "", "", unsup("the type of the values of the Dict %s is not known", quoted(e.Args[0]))
	}
	typ = t.e.dictType() + " " + atom(elem)
	if builtin == "get" {
		typ = "Option " + atom(elem)
	}
	return wrapAt(strings.Join(parts, " "), parent), typ, nil
}

// dictNeedsLibrary says why no operation on a dict can be written, or "".
func (e *exporter) dictNeedsLibrary() string {
	if e.library {
		return ""
	}
	_, why := e.dictLean(nil)
	return why
}

// mapLit writes a dict literal: {} with a put for each entry, in the order
// the program works them out. A key written twice is refused: the program
// does not build.
func (t *fnTranslator) mapLit(e *ast.MapLit, parent int) (term, typ string, bad *unsupported) {
	if why := t.e.dictNeedsLibrary(); why != "" {
		return "", "", unsup("%s", why)
	}
	if len(e.Keys) == 0 {
		typ = t.typeOf(e)
		return t.e.dictType() + ".empty", typ, nil
	}
	seen := map[string]bool{}
	var keys, values []string
	elem := ""
	for i, x := range e.Keys {
		key, ok := x.(*ast.StringLit)
		if !ok {
			return "", "", unsup("the key %s of a Dict literal is not a string literal", quoted(x))
		}
		if seen[key.Value] {
			return "", "", unsup("the Dict literal writes the key %q twice", key.Value)
		}
		seen[key.Value] = true
		v, vt, err := t.dictValue(e.Vals[i], elem)
		if err != nil {
			return "", "", err
		}
		elem = vt
		keys = append(keys, t.e.bytesLit(key.Value))
		values = append(values, v)
	}
	out := t.emptyDict(elem)
	for i := range keys {
		if i > 0 {
			out = "(" + out + ")"
		}
		out = fmt.Sprintf("%s.put %s %s %s", t.e.dictType(), out, keys[i], values[i])
	}
	return wrapAt(out, parent), t.e.dictType() + " " + atom(elem), nil
}

// dictIndex writes d[k], d written already with values of the type elem: the
// value under the key, and .error .index where the key is not there, as the
// program stops there.
func (t *fnTranslator) dictIndex(e *ast.IndexExpr, d, elem string) (term, typ string, bad *unsupported) {
	k, err := t.dictKey(e.Index)
	if err != nil {
		return "", "", err
	}
	v := "v"
	for t.nameTaken(v) {
		v += "_"
	}
	m := fmt.Sprintf("match %s.get %s %s with | some %s => %s %s | none => .error .index", t.e.dictType(), d, k, v, t.st.pureName(), v)
	return t.st.place(m, elem), elem, nil
}
