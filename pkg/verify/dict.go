package verify

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/135yshr/whisker-site/pkg/ast"
	"github.com/135yshr/whisker-site/pkg/checker"
	"github.com/135yshr/whisker-site/pkg/dialect"
	"github.com/135yshr/whisker-site/pkg/prelude"
	"github.com/135yshr/whisker-site/pkg/types"
)

// A Dict[V] (meow's basket[V]) is translated to an SMT-LIB array from String to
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
// A dict is not translated as the element of a list, as a field of a struct or
// a sum type, or as the value of another dict: a list or a struct is compared
// by comparing what it holds, which is not something a dict can be.

// dictSortOf is the sort of a Dict[V]: an array from String to the Option of V.
func dictSortOf(d *dialect.Dialect, info *checker.TypeInfo, t types.MapType, path []string) (s sort, reason string) {
	v, why := sortPath(d, info, t.Val, path)
	switch {
	case why != "":
		return sort{}, fmt.Sprintf("the type %s is not supported: its values: %s", spellType(d, t), why)
	case v.isTuple():
		return sort{}, fmt.Sprintf("the type %s is not supported: a tuple is not something a dict can hold yet", spellType(d, t))
	case v.isDict():
		return sort{}, fmt.Sprintf("the type %s is not supported: a dict of dicts is not something a contract can say yet", spellType(d, t))
	case hasFloat(v):
		// A key holds an Option of the value, and the solver's = on it
		// compares a Float as bit patterns, where a program's == on a NaN is
		// false.
		return sort{}, fmt.Sprintf("the type %s is not supported: a dict of Floats is not something a contract can say yet", spellType(d, t))
	}
	opt := optionSort(d, v)
	return sort{dict: &opt}, ""
}

// optionSort is the sort of an Option of v, the one dataSortOf makes of the
// checker's Option[V]: the two have to be the same sort, since get(d, k) is a
// select.
func optionSort(d *dialect.Dialect, v sort) sort {
	key := "T_" + prelude.Option + "$" + v.tag()
	some := variantSort{name: prelude.Some, show: shown(d, prelude.Some), ctor: key + "." + prelude.Some}
	some.fields = []fieldSort{{name: "value", sel: some.ctor + ".value", sort: v}}
	none := variantSort{name: prelude.None, show: shown(d, prelude.None), ctor: key + "." + prelude.None}
	return sort{data: &dataSort{name: key, base: prelude.Option, show: shown(d, prelude.Option), variants: []variantSort{some, none}}}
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
		v, err := t.expr(e.Vals[i], env, vs)
		if err != nil {
			return val{}, err
		}
		if vs == nil {
			if v.sort.isTuple() || v.sort.isDict() {
				return val{}, unsup("a value of %s is a tuple or %s, which a dict does not hold yet", ast.ExprString(e), t.basketWord())
			}
			vs = &v.sort
		}
		if !v.sort.equal(*vs) {
			return val{}, unsup("a value of %s is not of the type the dict holds", ast.ExprString(e))
		}
		keys, vals = append(keys, kv.term), append(vals, v.term)
	}
	if vs == nil {
		return val{}, unsup("the type of the empty %s is not known here, so it is not supported; write it where its type is given, as a result or an argument", t.basketWord())
	}
	opt := optionSort(t.dialect, *vs)
	s := sort{dict: &opt}
	t.need(s)
	some, _ := dictParts(s)
	arr := dictEmpty(s)
	for i := range keys {
		arr = fmt.Sprintf("(store %s %s %s)", arr, keys[i], some.build([]string{vals[i]}))
	}
	return val{term: arr, sort: s}, nil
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
		return val{}, unsup("%s of something that is not %s is not supported", ast.ExprString(e.Fn), t.basketWord())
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

// readDict says how a counterexample reads a dict.
func readDict(s sort) *DictParam {
	some, none := dictParts(s)
	return &DictParam{Value: readAs(dictValue(s)), Some: some.ctor, None: none.ctor}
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
func decodeDict(v sexp, p Param) string {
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
		held[key] = entry{decode(some.list[1], p.Dict.Value), true}
	}
	slices.Sort(order)
	var parts []string
	for _, key := range order {
		if e := held[key]; e.there {
			parts = append(parts, strconv.Quote(key)+": "+e.shown)
		}
	}
	text := "{" + strings.Join(parts, ", ") + "}"
	if !p.Dict.isNone(def) {
		// The solver put a value under every key, which no dict has.
		text += " and a value under every other key"
	}
	return text
}

// finite says whether every dict of a model has finitely many keys: it holds
// None under every key it does not store. ok is false for a dict in a form that
// is not read.
func finite(params []Param, model map[string]sexp) (isFinite, ok bool) {
	isFinite = true
	for _, p := range params {
		if p.Dict == nil {
			continue
		}
		def, _, isDict := dictModel(valueOf(model, p))
		if !isDict {
			return false, false
		}
		if !p.Dict.isNone(def) {
			isFinite = false
		}
	}
	return isFinite, true
}

// finiteTemplate says that each dict parameter is the empty dict with an entry
// stored under each key the function reads or writes a dict under, each entry
// something the solver is free to choose, so that the dict has finitely many
// keys. A dict can only be read by key, so a dict that breaks the contract has
// one of this shape that breaks it too, unless what the function does with the
// dict as a whole is something a callee's contract says.
func finiteTemplate(params []Param, keys []string) string {
	var b strings.Builder
	n := 0
	for _, p := range params {
		if p.Dict == nil {
			continue
		}
		arr := render(emptyDict(p))
		entrySort := strings.TrimSuffix(strings.TrimPrefix(p.Sort, "(Array String "), ")")
		for _, k := range keys {
			n++
			entry := fmt.Sprintf("|dict entry %d|", n)
			fmt.Fprintf(&b, "(declare-const %s %s)\n", entry, entrySort)
			arr = fmt.Sprintf("(store %s %s %s)", arr, k, entry)
		}
		fmt.Fprintf(&b, "(assert (= %s %s))\n", p.Sym, arr)
	}
	return b.String()
}

// emptyDict is the array that holds None under every key, for the sort of p.
func emptyDict(p Param) sexp {
	cons := readSexps("(as const " + p.Sort + ")")[0]
	return sexp{list: []sexp{cons, {atom: p.Dict.None}}}
}
