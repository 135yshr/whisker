package verify

import (
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/types"
)

// A Dict[V] is translated to an SMT-LIB array from String to
// the Option of V: the key is not in the dict when the array holds None under
// it, and Some(v) when it is. That is the datatype `get` answers with, so
// get(d, k) is a select, and d[k] is the value inside the Some of a select
// that has to be there, an obligation as an index of a list is. A dict literal
// is a store for each entry, in order, on the array that holds None everywhere.
//
// What an array cannot say is how many keys it holds, so len(d) and keys(d) are
// refused, and so is d == e: the array is a total function, and two dicts
// are equal when they agree on every key, which `=` on arrays would also say,
// but the program cannot compare dicts at all (the runtime has no equality of
// two dicts, so the comparison is a defect and not a bool). A value can only
// be read, by key, so nothing a contract says can tell the array from a dict of
// finitely many keys: a model that holds a value under every key is
// cut down to one that holds None under all but the keys the model names
// (see finite), and the counterexample is shown for that one.
//
// put(d, k, v) is a store of Some(v) in that array, and remove(d, k) a store of
// None: each is a new array, as the program's is a new dict.
//
// A dict may be a field of a struct or of a variant of a sum type. Whatever
// holds one, at any depth, is then not compared (==, != or assertEq): the
// solver's = would compare the arrays. A dict is not translated as the element
// of a list or as the value of another dict, neither is a value that holds one,
// and a type that contains itself and holds one is refused.
//
// The checker does not hold what a dict holds to its type, so a value of
// another type than the dict holds is refused here, where it is put and where
// a dict made of it stands for one declared of another type.

// dict is the sort of a Dict[V]: an array from String to the Option of V.
func (r *sortReader) dict(t types.MapType, path []string) (s sort, reason string) {
	v, why := r.of(t.Val, path)
	switch {
	case why != "":
		return sort{}, fmt.Sprintf("the type %s is not supported: its values: %s", spellType(t), why)
	case v.isTuple():
		return sort{}, fmt.Sprintf("the type %s is not supported: a tuple is not something a dict can hold yet", spellType(t))
	case v.isDict():
		return sort{}, fmt.Sprintf("the type %s is not supported: a dict of dicts is not something a contract can say yet", spellType(t))
	case v.holdsDict():
		return sort{}, fmt.Sprintf("the type %s is not supported: a dict of values that hold a dict is not something a contract can say yet", spellType(t))
	case hasFloat(v):
		// A key holds an Option of the value, and the solver's = on it
		// compares a Float as bit patterns, where a program's == on a NaN is
		// false.
		return sort{}, fmt.Sprintf("the type %s is not supported: a dict of Floats is not something a contract can say yet", spellType(t))
	}
	opt := optionSort(v)
	return sort{dict: &opt}, ""
}

// optionSort is the sort of an Option of v, the one dataSortOf makes of the
// checker's Option[V]: the two have to be the same sort, since get(d, k) is a
// select.
func optionSort(v sort) sort {
	key := "T_" + prelude.Option + "$" + v.tag()
	some := variantSort{name: prelude.Some, show: shown(prelude.Some), ctor: key + "." + prelude.Some}
	some.fields = []fieldSort{{name: "value", sel: some.ctor + ".value", sort: v}}
	none := variantSort{name: prelude.None, show: shown(prelude.None), ctor: key + "." + prelude.None}
	return sort{data: &dataSort{name: key, base: prelude.Option, show: shown(prelude.Option), variants: []variantSort{some, none}}}
}

// dictParts are the Some and the None of the Option a dict holds under a key.
func dictParts(s sort) (some, none variantSort) {
	vs := s.dict.data.variants
	return vs[0], vs[1]
}

// dictValue is the sort of what a dict holds.
func dictValue(s sort) sort {
	some, _ := dictParts(s)
	return some.fields[0].sort
}

// dictEmpty is the dict with no key.
func dictEmpty(s sort) string {
	_, none := dictParts(s)
	return fmt.Sprintf("((as const %s) %s)", s.smt(), none.build(nil))
}

// dictLit translates a dict literal: a store for each entry, in order, on the
// array that holds nothing. The checker does not know what a literal holds, so
// its sort is the one it stands in the place of, and for a literal with no hint
// the sort of its first value; an empty literal with neither is refused.
func (t *translator) dictLit(e *ast.MapLit, env scope, hint *sort) (val, error) {
	var vs *sort
	if s, why := t.sortOf(t.info.ExprTypes[e]); why == "" && s.isDict() {
		v := dictValue(s)
		vs = &v
	} else if hint != nil && hint.isDict() {
		v := dictValue(*hint)
		vs = &v
	}
	var keys, vals []string
	for i, k := range e.Keys {
		kv, err := t.dictKey(k, env)
		if err != nil {
			return val{}, err
		}
		v, err := t.dictEntry(e, e.Vals[i], env, vs)
		if err != nil {
			return val{}, err
		}
		vs = &v.sort
		keys, vals = append(keys, kv.term), append(vals, v.term)
	}
	if vs == nil {
		return val{}, unsup("the type of the empty dict {} is not known here, so it is not supported; write it where its type is given, as a result or an argument")
	}
	out := t.emptyDictOf(*vs)
	for i := range keys {
		out = stored(out, keys[i], vals[i])
	}
	return out, nil
}

// dictEntry translates value, what a literal or a put (e) gives a dict that
// holds values of the sort vs, or of any a dict can hold when vs is nil.
func (t *translator) dictEntry(e, value ast.Expr, env scope, vs *sort) (val, error) {
	// A literal is an Int in a run, whatever stands beside it, so where the
	// dict holds a UInt the value is read with no hint and has to be one. A
	// UInt literal is a UInt in the same way, where the dict holds an Int.
	hint := vs
	if vs != nil {
		kinds := intKinds(*vs, map[*dataSort]bool{})
		if kinds.unsigned || kinds.signed && writesUInt(value) {
			hint = nil
		}
	}
	v, err := t.expr(value, env, hint)
	if err != nil {
		return val{}, err
	}
	switch {
	case v.fn != nil || v.sort.isTuple() || v.sort.holdsDict() || hasFloat(v.sort):
		return val{}, unsup("a value of %s is a tuple, a Float or a value that holds a dict, which a dict does not hold yet", ast.ExprString(e))
	case vs != nil && !v.sort.equal(*vs):
		return val{}, unsup("a value of %s is not of the type the dict holds", ast.ExprString(e))
	}
	return v, nil
}

// writesUInt reports whether a UInt literal is written anywhere in e.
func writesUInt(e ast.Expr) bool {
	for n := range ast.Preorder(e) {
		if _, ok := n.(*ast.UIntLit); ok {
			return true
		}
	}
	return false
}

// emptyDictOf is the dict with no key that holds values of the sort.
func (t *translator) emptyDictOf(value sort) val {
	opt := optionSort(value)
	s := sort{dict: &opt}
	t.need(s)
	return val{term: dictEmpty(s), sort: s}
}

// stored is the dict d with value under the key.
func stored(d val, key, value string) val {
	some, _ := dictParts(d.sort)
	return val{term: fmt.Sprintf("(store %s %s %s)", d.term, key, some.build([]string{value})), sort: d.sort}
}

// dictChange translates put(d, k, v) and remove(d, k): a store of Some(v), or
// of None, under the key. An empty literal for d takes its type from where the
// result goes, or else from the value put.
func (t *translator) dictChange(name string, e *ast.CallExpr, shown ast.Expr, env scope, hint *sort) (val, error) {
	want := 2
	if name == "put" {
		want = 3
	}
	if len(e.Args) != want {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	if hint != nil && !hint.isDict() {
		hint = nil
	}
	lit, isLit := e.Args[0].(*ast.MapLit)
	untyped := name == "put" && hint == nil && isLit && len(lit.Keys) == 0
	var d val
	var err error
	if !untyped {
		if d, err = t.expr(e.Args[0], env, hint); err != nil {
			return val{}, err
		}
		if !d.sort.isDict() {
			return val{}, unsup("%s of something that is not %s is not supported", ast.ExprString(e.Fn), t.dictWord())
		}
	}
	k, err := t.dictKey(e.Args[1], env)
	if err != nil {
		return val{}, err
	}
	if name == "remove" {
		_, none := dictParts(d.sort)
		return val{term: fmt.Sprintf("(store %s %s %s)", d.term, k.term, none.build(nil)), sort: d.sort}, nil
	}
	var vs *sort
	if !untyped {
		held := dictValue(d.sort)
		vs = &held
	}
	v, err := t.dictEntry(shown, e.Args[2], env, vs)
	if err != nil {
		return val{}, err
	}
	if untyped {
		d = t.emptyDictOf(v.sort)
	}
	return stored(d, k.term, v.term), nil
}

// dictKey translates the key given to a dict.
func (t *translator) dictKey(e ast.Expr, env scope) (val, error) {
	k, err := t.expr(e, env, &stringSort)
	if err != nil {
		return val{}, err
	}
	if !k.sort.isStr {
		return val{}, unsup("the key %s is not a string", ast.ExprString(e))
	}
	if !contains(t.dictKeys, k.term) {
		t.dictKeys = append(t.dictKeys, k.term)
	}
	return k, nil
}

// dictIndex translates d[k]: the value under the key, which has to be there. A
// key that is not is a defect at run time, so it is something to prove cannot
// happen, wherever it is reached, as an index of a list is.
func (t *translator) dictIndex(e *ast.IndexExpr, d val, env scope) (val, error) {
	k, err := t.dictKey(e.Index, env)
	if err != nil {
		return val{}, err
	}
	some, _ := dictParts(d.sort)
	entry := fmt.Sprintf("(select %s %s)", d.term, k.term)
	t.requireIndex(e, fmt.Sprintf("(not %s)", d.sort.dict.data.tester(some, entry)), fmt.Sprintf("the key of %s is in the dict", ast.ExprString(e)))
	return val{term: fmt.Sprintf("(%s %s)", some.fields[0].sel, entry), sort: dictValue(d.sort)}, nil
}

// dictGet translates get(d, k): what the dict holds under the key, as an Option.
func (t *translator) dictGet(e *ast.CallExpr, shown ast.Expr, env scope) (val, error) {
	if len(e.Args) != 2 {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	d, err := t.expr(e.Args[0], env, nil)
	if err != nil {
		return val{}, err
	}
	if !d.sort.isDict() {
		return val{}, unsup("%s of something that is not %s is not supported", ast.ExprString(e.Fn), t.dictWord())
	}
	k, err := t.dictKey(e.Args[1], env)
	if err != nil {
		return val{}, err
	}
	return val{term: fmt.Sprintf("(select %s %s)", d.term, k.term), sort: *d.sort.dict}, nil
}

// requireIndex records that the access e must not fail, where out holds when it
// does: in the function itself an obligation, and what is met after it may
// assume it held, since a run that failed stopped there. In a callee being
// expanded it is only that assumption, and in a contract that is only read
// nothing is added.
func (t *translator) requireIndex(e ast.Expr, out, desc string) {
	fact := t.guard(fmt.Sprintf("(not %s)", out))
	if !t.inContract {
		t.pendings = append(t.pendings, pending{
			kind: "index", desc: desc,
			goal:   and(t.pc, out),
			assume: t.assume, reached: len(t.reached),
		})
		t.reached = append(t.reached, fact)
	} else if t.expand {
		t.reached = append(t.reached, fact)
	}
}

// DictParam says how to read a Dict in a counterexample.
type DictParam struct {
	Value Param  // how to read what it holds
	Some  string // the constructor of an entry that is there
	None  string // the constructor of one that is not
}

// dict says how a counterexample reads a dict.
func (r paramReader) dict(s sort) *DictParam {
	some, none := dictParts(s)
	return &DictParam{Value: r.as(dictValue(s)), Some: some.ctor, None: none.ctor}
}

// dictModel reads the value the solver gave a dict: the default under every key
// the array does not store, and what it stores, in order. ok is false for a
// value in any other form.
func dictModel(v sexp) (def sexp, stores [][2]sexp, ok bool) {
	switch {
	case v.isAtom():
		return sexp{}, nil, false
	case len(v.list) == 4 && v.list[0].isAtom() && v.list[0].atom == "store":
		def, stores, ok = dictModel(v.list[1])
		return def, append(stores, [2]sexp{v.list[2], v.list[3]}), ok
	case len(v.list) == 2 && !v.list[0].isAtom() && len(v.list[0].list) == 3 &&
		v.list[0].list[0].atom == "as" && v.list[0].list[1].atom == "const":
		return v.list[1], nil, true
	}
	return sexp{}, nil, false
}

// isNone says that an entry of the solver's is the one that is not there.
func (p *DictParam) isNone(v sexp) bool {
	v = unwrapAs(v)
	return v.isAtom() && v.atom == p.None
}

// decodeDict writes a dict of the solver's as the program prints it: {"a": 1,
// "b": 2}, with the keys in order. A key stored twice is the last one, and one
// that holds None is not there. A value that is not an array of stores is
// written as the solver wrote it.
func decodeDict(v sexp, p Param, src *sourceOut) string {
	def, stores, ok := dictModel(v)
	if !ok {
		return render(v)
	}
	type entry struct {
		shown string
		there bool
	}
	held := map[string]entry{}
	var order []string
	for _, st := range stores {
		key, isStr := readString(st[0].atom)
		if !isStr {
			return render(v)
		}
		if _, seen := held[key]; !seen {
			order = append(order, key)
		}
		if p.Dict.isNone(st[1]) {
			held[key] = entry{}
			continue
		}
		some := unwrapAs(st[1])
		if some.isAtom() || len(some.list) != 2 {
			return render(v)
		}
		held[key] = entry{write(some.list[1], p.Dict.Value, src), true}
	}
	slices.Sort(order)
	var parts []string
	for _, key := range order {
		if e := held[key]; e.there {
			parts = append(parts, quote(key, src)+": "+e.shown)
		}
	}
	text := "{" + strings.Join(parts, ", ") + "}"
	if !p.Dict.isNone(def) {
		// The solver put a value under every key, which no dict has.
		text += " and a value under every other key"
	}
	return text
}

// holdsDictParam reports whether a parameter, or a field, is a dict or a struct
// or a variant that holds one. No list or tuple inside one does (see
// sort.holdsDict), and a type that holds one does not contain itself.
func holdsDictParam(p Param, seen map[*DataParam]bool) bool {
	switch {
	case p.Dict != nil:
		return true
	case p.Data != nil && !seen[p.Data]:
		seen[p.Data] = true
		for _, v := range p.Data.Variants {
			for _, f := range v.Fields {
				if holdsDictParam(f, seen) {
					return true
				}
			}
		}
	}
	return false
}

// finite says whether every dict of a model has finitely many keys: it holds
// None under every key it does not store. ok is false for a dict, or a value
// that holds one, in a form that is not read.
func finite(params []Param, model map[string]sexp) (isFinite, ok bool) {
	isFinite = true
	for _, p := range params {
		f, read := finiteValue(valueOf(model, p), p)
		if !read {
			return false, false
		}
		isFinite = isFinite && f
	}
	return isFinite, true
}

// finiteValue is finite for the value v of one parameter or field.
func finiteValue(v sexp, p Param) (isFinite, ok bool) {
	if p.Dict != nil {
		def, _, isDict := dictModel(v)
		return isDict && p.Dict.isNone(def), isDict
	}
	if !holdsDictParam(p, map[*DataParam]bool{}) {
		return true, true
	}
	v = unwrapAs(v)
	ctor, args := v.atom, []sexp(nil)
	if !v.isAtom() && len(v.list) > 0 {
		ctor, args = v.list[0].atom, v.list[1:]
	}
	for _, vp := range p.Data.Variants {
		if vp.Ctor != ctor || len(vp.Fields) != len(args) {
			continue
		}
		isFinite = true
		for i, a := range args {
			f, read := finiteValue(a, vp.Fields[i])
			if !read {
				return false, false
			}
			isFinite = isFinite && f
		}
		return isFinite, true
	}
	return false, false
}

// finiteTemplate says that each dict of the parameters, one in a field of
// theirs included, is the empty dict with an entry stored under each key the
// function reads or writes a dict under, each entry something the solver is
// free to choose, so that the dict has finitely many keys. A dict can only be
// read by key, so a dict that breaks the contract has one of this shape that
// breaks it too, unless what the function does with the dict as a whole is
// something a callee's contract says.
func finiteTemplate(params []Param, keys []string) string {
	var b strings.Builder
	n := 0
	// shape says it of the value term, of a parameter or a field p, where
	// guards hold: a field is there only in the variant that has it.
	var shape func(term string, p Param, guards []string)
	shape = func(term string, p Param, guards []string) {
		if !holdsDictParam(p, map[*DataParam]bool{}) {
			return
		}
		if p.Data != nil {
			for _, v := range p.Data.Variants {
				is := append(slices.Clone(guards), fmt.Sprintf("((_ is %s) %s)", v.Ctor, term))
				for _, f := range v.Fields {
					shape(fmt.Sprintf("(%s %s)", f.Sym, term), f, is)
				}
			}
			return
		}
		arr := render(emptyDict(p))
		entrySort := strings.TrimSuffix(strings.TrimPrefix(p.Sort, "(Array String "), ")")
		for _, k := range keys {
			n++
			entry := fmt.Sprintf("|dict entry %d|", n)
			fmt.Fprintf(&b, "(declare-const %s %s)\n", entry, entrySort)
			arr = fmt.Sprintf("(store %s %s %s)", arr, k, entry)
		}
		same := fmt.Sprintf("(= %s %s)", term, arr)
		if len(guards) > 0 {
			same = fmt.Sprintf("(=> %s %s)", and(guards...), same)
		}
		fmt.Fprintf(&b, "(assert %s)\n", same)
	}
	for _, p := range params {
		shape(p.Sym, p, nil)
	}
	return b.String()
}

// emptyDict is the array that holds None under every key, for the sort of p.
func emptyDict(p Param) sexp {
	cons := readSexps("(as const " + p.Sort + ")")[0]
	return sexp{list: []sexp{cons, {atom: p.Dict.None}}}
}
