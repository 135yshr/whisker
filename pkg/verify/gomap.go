package verify

import (
	"fmt"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A Go map from strings (see goreader.MapKind) is a datatype of the solver's:
// nil, or a map of two lists, its keys in increasing order of their bytes and
// the value under each, at the same index. That is the order encoding/json
// writes them in. Every map the model makes is so: the empty one, and what
// put and del make of one that is. A map that the solver chooses, a
// parameter's, may not be, which only adds runs that no Go map has: what is
// proved of all holds of those Go has.
//
// Reading a key looks along the keys; writing one puts it where it belongs,
// in place of the key it equals or before the first that is greater. The
// empty string is compared apart: z3's simplifier rewrites str.< of it into
// an equality it then leaves, so a model would not be worked out to its
// value.

// goMap is the datatype of a map from strings to what ty's values are, built
// once for them.
func (r *sortReader) goMap(ty goreader.Type) sort {
	el := r.goField(*ty.Elem)
	same := "gomap:" + el.same()
	if s, ok := r.built[same]; ok {
		return s
	}
	name := "GoMap_" + symbolPart(el.tag())
	keys := sort{elem: &stringSort}
	vals := sort{elem: &el}
	d := &dataSort{name: name, same: same, base: name, show: ty.Go, variants: []variantSort{
		{name: "nil", show: "nil", ctor: name + "_nil"},
		{name: "map", show: "map", ctor: name + "_map", fields: []fieldSort{
			{name: "keys", sel: name + "_keys", sort: keys},
			{name: "vals", sel: name + "_vals", sort: vals},
		}},
	}}
	r.built[same] = sort{data: d}
	return r.built[same]
}

// isGoMap reports whether the sort is of a Go map.
func isGoMap(s sort) bool {
	return s.data != nil && len(s.data.same) > 6 && s.data.same[:6] == "gomap:"
}

// holdsGoMap reports whether a value of the sort s is a Go map, or holds one.
func holdsGoMap(s sort) bool {
	switch {
	case isGoMap(s):
		return true
	case isGoPtr(s):
		return holdsGoMap(deref(s, "").sort)
	case s.isList():
		return holdsGoMap(*s.elem)
	case isGoStruct(s):
		for _, f := range s.data.variants[0].fields {
			if holdsGoMap(f.sort) {
				return true
			}
		}
	}
	return false
}

// mapParts are the sorts of the keys, of the list of values and of a value of
// the map sort s.
func mapParts(s sort) (keys, vals, val sort) {
	fs := s.data.variants[1].fields
	return fs[0].sort, fs[1].sort, *fs[1].sort.elem
}

// mapNil is the nil map of the sort s.
func mapNil(s sort) string { return s.data.variants[0].ctor }

// isNilMap is whether the map x of the sort s is nil.
func isNilMap(s sort, x string) string {
	return fmt.Sprintf("((_ is %s) %s)", mapNil(s), x)
}

// mapEmpty is the empty map of the sort s, which is not nil.
func mapEmpty(s sort) string {
	ks, vs, _ := mapParts(s)
	return fmt.Sprintf("(%s %s %s)", s.data.variants[1].ctor, nilOf(ks), nilOf(vs))
}

// mapFuns defines the functions of the map sort s, once, and answers their
// names: of the keys and of the values of a map (nil's are none), the value
// under a key or a zero given, whether a key is held, and the map of keys and
// values with a key put or deleted.
type mapFunNames struct {
	keys, vals, at, has, put, del string
}

func (t *translator) mapFuns(s sort) mapFunNames {
	n := s.data.name
	f := mapFunNames{keys: n + "_ks", vals: n + "_vs", at: n + "_at", has: n + "_has", put: n + "_put", del: n + "_del"}
	if t.declared[f.keys] {
		return f
	}
	t.declared[f.keys] = true
	t.need(s)
	ks, vs, v := mapParts(s)
	mk := s.data.variants[1].ctor
	ksel, vsel := s.data.variants[1].fields[0].sel, s.data.variants[1].fields[1].sel
	consK := func(h, tl string) string { return fmt.Sprintf("(cons_%s %s %s)", ks.smt(), h, tl) }
	consV := func(h, tl string) string { return fmt.Sprintf("(cons_%s %s %s)", vs.smt(), h, tl) }
	t.funs = append(t.funs,
		fmt.Sprintf("(define-fun %s ((m %s)) %s (ite %s %s (%s m)))", f.keys, n, ks.smt(), isNilMap(s, "m"), nilOf(ks), ksel),
		fmt.Sprintf("(define-fun %s ((m %s)) %s (ite %s %s (%s m)))", f.vals, n, vs.smt(), isNilMap(s, "m"), nilOf(vs), vsel),
		fmt.Sprintf("(define-fun-rec %s ((ks %s) (vs %s) (k String) (z %s)) %s (ite %s z (ite (= %s k) %s (%s %s %s k z))))",
			f.at, ks.smt(), vs.smt(), v.smt(), v.smt(), isNil(ks, "ks"), hd(ks, "ks"), hd(vs, "vs"), f.at, tl(ks, "ks"), tl(vs, "vs")),
		fmt.Sprintf("(define-fun-rec %s ((ks %s) (k String)) Bool (ite %s false (or (= %s k) (%s %s k))))",
			f.has, ks.smt(), isNil(ks, "ks"), hd(ks, "ks"), f.has, tl(ks, "ks")),
		fmt.Sprintf(`(define-fun-rec %s ((ks %s) (vs %s) (k String) (v %s)) %s
 (ite %s (%s %s %s)
 (ite (= %s k) (%s %s %s)
 (ite (ite (= %s "") false (ite (= k "") true (str.< k %s))) (%s %s %s)
 (let ((r (%s %s %s k v))) (%s %s %s))))))`,
			f.put, ks.smt(), vs.smt(), v.smt(), n,
			isNil(ks, "ks"), mk, consK("k", nilOf(ks)), consV("v", nilOf(vs)),
			hd(ks, "ks"), mk, consK("k", tl(ks, "ks")), consV("v", tl(vs, "vs")),
			hd(ks, "ks"), hd(ks, "ks"), mk, consK("k", "ks"), consV("v", "vs"),
			f.put, tl(ks, "ks"), tl(vs, "vs"), mk, consK(hd(ks, "ks"), fmt.Sprintf("(%s r)", ksel)), consV(hd(vs, "vs"), fmt.Sprintf("(%s r)", vsel))),
		fmt.Sprintf(`(define-fun-rec %s ((ks %s) (vs %s) (k String)) %s
 (ite %s (%s %s %s)
 (ite (= %s k) (%s %s %s)
 (let ((r (%s %s %s k))) (%s %s %s)))))`,
			f.del, ks.smt(), vs.smt(), n,
			isNil(ks, "ks"), mk, nilOf(ks), nilOf(vs),
			hd(ks, "ks"), mk, tl(ks, "ks"), tl(vs, "vs"),
			f.del, tl(ks, "ks"), tl(vs, "vs"), mk, consK(hd(ks, "ks"), fmt.Sprintf("(%s r)", ksel)), consV(hd(vs, "vs"), fmt.Sprintf("(%s r)", vsel))),
	)
	return f
}

// mapGet is m[k] of the map m: the value under k, or z.
func (t *translator) mapGet(m, k, z val) val {
	f := t.mapFuns(m.sort)
	return val{term: fmt.Sprintf("(%s (%s %s) (%s %s) %s %s)", f.at, f.keys, m.term, f.vals, m.term, k.term, z.term), sort: z.sort}
}

// mapHas is whether the map m holds the key k.
func (t *translator) mapHas(m, k val) string {
	f := t.mapFuns(m.sort)
	return fmt.Sprintf("(%s (%s %s) %s)", f.has, f.keys, m.term, k.term)
}

// mapPut is the map m with v under k; m is not nil.
func (t *translator) mapPut(m, k, v val) val {
	f := t.mapFuns(m.sort)
	if !isAtom(m.term) {
		// m is written twice: named, a literal of n keys stays of a size
		// linear in n.
		m = t.define("go_map", m)
	}
	return val{term: fmt.Sprintf("(%s (%s %s) (%s %s) %s %s)", f.put, f.keys, m.term, f.vals, m.term, k.term, v.term), sort: m.sort}
}

// mapDel is the map m without k: nil where m is.
func (t *translator) mapDel(m, k val) val {
	f := t.mapFuns(m.sort)
	return val{term: fmt.Sprintf("(ite %s %s (%s (%s %s) (%s %s) %s))", isNilMap(m.sort, m.term), m.term, f.del, f.keys, m.term, f.vals, m.term, k.term), sort: m.sort}
}

// mapLen is len(m): the number of its keys, a 64-bit integer.
func (t *translator) mapLen(m val) val {
	if n, ok := t.tableLen(m); ok {
		return n
	}
	f := t.mapFuns(m.sort)
	ks, _, _ := mapParts(m.sort)
	return t.lengthOf(val{term: fmt.Sprintf("(%s %s)", f.keys, m.term), sort: ks})
}

// goMapExpr translates the expressions the reader reads of a map.
func (t *translator) goMapExpr(fr *goFrame, e goreader.Expr, env map[string]val) (val, bool, error) {
	ev := func(x goreader.Expr) (val, error) { return t.goExpr(fr, x, env) }
	switch e := e.(type) {
	case *goreader.Composite:
		if e.T.Kind != goreader.MapKind {
			return val{}, false, nil
		}
		s := t.goSort(e.T)
		if e.Zero {
			return val{term: mapNil(s), sort: s}, true, nil
		}
		// Each entry is put as a statement of its own, in the order they are
		// written, and a key written twice holds the last value. Within one,
		// Go calls the functions of the key and of the value first, and what
		// is left of the value before what is left of the key (see
		// goorder.go).
		ks := make([]val, len(e.Keys))
		vs := make([]val, len(e.Keys))
		for i := range e.Keys {
			err := t.goGroup(fr, env, []goreader.Expr{e.Keys[i], e.Fields[i]}, func() error {
				v, err := ev(e.Fields[i])
				if err != nil {
					return err
				}
				k, err := ev(e.Keys[i])
				if err != nil {
					return err
				}
				ks[i], vs[i] = k, v
				return nil
			})
			if err != nil {
				return val{}, true, err
			}
		}
		m := val{term: mapEmpty(s), sort: s}
		for i := range ks {
			m = t.mapPut(m, ks[i], vs[i])
		}
		return m, true, nil
	case *goreader.Index:
		if e.X.Type().Kind != goreader.MapKind {
			return val{}, false, nil
		}
		m, err := ev(e.X)
		if err != nil {
			return val{}, true, err
		}
		k, err := ev(e.I)
		if err != nil {
			return val{}, true, err
		}
		z := t.goZero(*e.X.Type().Elem)
		if v, _, ok := t.tableGet(m, k, z); ok {
			return v, true, nil
		}
		return t.mapGet(m, k, z), true, nil
	case *goreader.Update:
		if e.X.Type().Kind != goreader.MapKind {
			return val{}, false, nil
		}
		m, err := ev(e.X)
		if err != nil {
			return val{}, true, err
		}
		// What is left of the value comes before what is left of the key.
		v, err := ev(e.V)
		if err != nil {
			return val{}, true, err
		}
		k, err := ev(e.I)
		if err != nil {
			return val{}, true, err
		}
		// Go panics on a write to a nil map.
		t.goObligation("nil", fmt.Sprintf("the map written at %s is not nil (in %s)", e.At, fr.f.Qualified), isNilMap(m.sort, m.term))
		return t.mapPut(m, k, v), true, nil
	case *goreader.Delete:
		m, err := ev(e.X)
		if err != nil {
			return val{}, true, err
		}
		k, err := ev(e.K)
		if err != nil {
			return val{}, true, err
		}
		return t.mapDel(m, k), true, nil
	case *goreader.Len:
		if e.X.Type().Kind != goreader.MapKind {
			return val{}, false, nil
		}
		m, err := ev(e.X)
		if err != nil {
			return val{}, true, err
		}
		n := t.mapLen(m)
		to := t.goSort(e.T)
		return val{term: extend(n.term, n.sort, to.bits), sort: to}, true, nil
	case *goreader.Nil:
		if e.T.Kind != goreader.MapKind {
			return val{}, false, nil
		}
		s := t.goSort(e.T)
		return val{term: mapNil(s), sort: s}, true, nil
	case *goreader.IsNil:
		if e.X.Type().Kind != goreader.MapKind {
			return val{}, false, nil
		}
		m, err := ev(e.X)
		if err != nil {
			return val{}, true, err
		}
		return val{term: isNilMap(m.sort, m.term), sort: boolSort}, true, nil
	}
	return val{}, false, nil
}

// goLookup is v, ok := m[k]: the value under k, or the zero value, and
// whether m holds k.
func (t *translator) goLookup(fr *goFrame, e *goreader.Lookup, env map[string]val) ([]val, error) {
	m, err := t.goExpr(fr, e.X, env)
	if err != nil {
		return nil, err
	}
	k, err := t.goExpr(fr, e.K, env)
	if err != nil {
		return nil, err
	}
	if v, has, ok := t.tableGet(m, k, t.goZero(e.T)); ok {
		return []val{v, {term: has, sort: boolSort}}, nil
	}
	return []val{t.mapGet(m, k, t.goZero(e.T)), {term: t.mapHas(m, k), sort: boolSort}}, nil
}

// mapToDict is the Go map r, the result of written, as the Dict of the sort
// ws that the bridge reads it as: a nil map is (), so that it is not is an
// obligation; each key holds Some of its value, widened to the Int Whisker
// reads where it is an integer.
func (t *translator) mapToDict(r val, ws sort, written string) (val, error) {
	if !ws.isDict() {
		return val{}, unsup("the result of %s is a Go map, and is not read as a Dict (%s)", written, ws.tag())
	}
	_, vs, gv := mapParts(r.sort)
	wv := dictValue(ws)
	conv := func(x string) (string, bool) {
		switch {
		case gv.equal(wv):
			return x, true
		case gv.isInt() && wv.isInt() && !wv.isRune && gv.bits <= wv.bits && (gv.signed == wv.signed || wv.bits > gv.bits):
			return extend(x, gv, wv.bits), true
		}
		return "", false
	}
	if _, ok := conv("x"); !ok {
		return val{}, unsup("the result of %s is a Go map of values that are not of the type the Dict holds", written)
	}
	t.goObligation("result", fmt.Sprintf("%s gives a Go map that is not nil", written), isNilMap(r.sort, r.term))
	t.need(ws)
	f := t.mapFuns(r.sort)
	ks, _, _ := mapParts(r.sort)
	name := "dict_of_" + r.sort.data.name + "_" + symbolPart(ws.tag())
	if !t.declared[name] {
		t.declared[name] = true
		some, _ := dictParts(ws)
		v, _ := conv(hd(vs, "vs"))
		t.funs = append(t.funs, fmt.Sprintf("(define-fun-rec %s ((ks %s) (vs %s)) %s (ite %s %s (store (%s %s %s) %s %s)))",
			name, ks.smt(), vs.smt(), ws.smt(), isNil(ks, "ks"), dictEmpty(ws), name, tl(ks, "ks"), tl(vs, "vs"), hd(ks, "ks"), some.build([]string{v})))
	}
	return val{term: fmt.Sprintf("(%s (%s %s) (%s %s))", name, f.keys, r.term, f.vals, r.term), sort: ws}, nil
}
