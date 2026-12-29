package verify

import (
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A Go table (see goreader.Table) is a package variable that nothing writes:
// a use of it is a use of what is written for it. A list of n constants is
// defined once, as a constant of the script, and what is read of it is said
// without a recursion over the list: its length is n, its element at an index a
// choice by halves among the n, and the value under a key of a map a choice
// among its keys, one after another. Where the list itself is asked for, handed
// on or compared, it is the same list.

// goTable is a table of the script: a list of elems, or a map of keys and
// elems, its keys in order. at names the function that reads it, "" until one
// is asked for, and has the one that says a map holds a key.
type goTable struct {
	sort        sort
	keys, elems []string
	at, has     string
}

// goTableVal is the value of the table tb: a symbol, for a list or a map.
func (t *translator) goTableVal(tb *goreader.Table) (val, error) {
	if v, ok := t.tableVals[tb]; ok {
		return v, nil
	}
	v, gt, err := t.goConstant(tb.Value)
	if err != nil {
		return val{}, err
	}
	name := t.fresh("table." + tb.Name)
	t.defs = append(t.defs, fmt.Sprintf("(define-fun %s () %s %s)", name, v.sort.smt(), v.term))
	v.term = name
	if t.tableVals == nil {
		t.tableVals = map[*goreader.Table]val{}
		t.tables = map[string]*goTable{}
	}
	t.tableVals[tb] = v
	if gt != nil {
		t.tables[name] = gt
	}
	return v, nil
}

// goConstant is the value of e, made of constants alone, as one term that
// defines nothing, and what a table of it is where it is a list or a map.
func (t *translator) goConstant(e goreader.Expr) (val, *goTable, error) {
	switch e := e.(type) {
	case *goreader.Lit, *goreader.Nil:
		v, err := t.goNode(nil, e, nil)
		return v, nil, err
	case *goreader.Ref:
		x, _, err := t.goConstant(e.X)
		if err != nil {
			return val{}, nil, err
		}
		s := t.goSort(e.T)
		return val{term: ptrTo(s, x.term), sort: s}, nil, nil
	case *goreader.Composite:
		s := t.goSort(e.T)
		fields := make([]val, len(e.Fields))
		for i, f := range e.Fields {
			v, _, err := t.goConstant(f)
			if err != nil {
				return val{}, nil, err
			}
			fields[i] = v
		}
		switch e.T.Kind {
		case goreader.Struct:
			return val{term: t.goBuild(s, fields), sort: s}, nil, nil
		case goreader.SliceKind, goreader.ArrayKind:
			isNil := "false"
			if e.Zero {
				isNil = "true"
			}
			gt := &goTable{sort: s}
			for _, f := range fields {
				gt.elems = append(gt.elems, f.term)
			}
			return val{term: constList(s, gt.elems), sort: s, isNil: isNil}, gt, nil
		case goreader.MapKind:
			if e.Zero {
				return val{term: mapNil(s), sort: s}, nil, nil
			}
			return t.goConstantMap(s, e.Keys, fields)
		}
	}
	return val{}, nil, unsup("%s: a value of the type %s in a table is not translated", e.Pos(), e.Type())
}

// goConstantMap is the map of the keys, constants, to vals. Its keys are in
// the order of their bytes, as put leaves them (see mapFuns); no two are the
// same, which Go refuses of constants.
func (t *translator) goConstantMap(s sort, keys []goreader.Expr, vals []val) (val, *goTable, error) {
	names := make([]string, len(keys))
	order := make([]int, len(keys))
	for i, k := range keys {
		l, ok := k.(*goreader.Lit)
		if !ok || l.T.Kind != goreader.String {
			return val{}, nil, unsup("%s: a key of a table that is not a constant string is not translated", k.Pos())
		}
		names[i], order[i] = l.Str, i
	}
	slices.SortStableFunc(order, func(a, b int) int { return strings.Compare(names[a], names[b]) })
	gt := &goTable{sort: s}
	for n, i := range order {
		if n > 0 && names[order[n-1]] == names[i] {
			return val{}, nil, unsup("%s: a key written twice in a table is not translated", keys[i].Pos())
		}
		gt.keys = append(gt.keys, stringLit(names[i]))
		gt.elems = append(gt.elems, vals[i].term)
	}
	t.mapFuns(s)
	ks, vs, _ := mapParts(s)
	return val{term: fmt.Sprintf("(%s %s %s)", s.data.variants[1].ctor, constList(ks, gt.keys), constList(vs, gt.elems)), sort: s}, gt, nil
}

// constList is the list, of the sort s, of the terms elems.
func constList(s sort, elems []string) string {
	var b strings.Builder
	for _, e := range elems {
		fmt.Fprintf(&b, "(cons_%s %s ", s.smt(), e)
	}
	b.WriteString(nilOf(s))
	b.WriteString(strings.Repeat(")", len(elems)))
	return b.String()
}

// tableLen is the length of the table x, a list or a map, where x is one.
func (t *translator) tableLen(x val) (val, bool) {
	gt, ok := t.tables[x.term]
	if !ok {
		return val{}, false
	}
	n := sort{bits: 64, signed: true}
	return val{term: bvLit(int64(len(gt.elems)), n), sort: n}, true
}

// tableAt is the element of the table x, a list, at the index at, a 64-bit
// integer that is asked to be in range where it is read: past the end, it is
// the last.
func (t *translator) tableAt(x val, at string) (val, bool) {
	gt, ok := t.tables[x.term]
	if !ok || !gt.sort.isList() || len(gt.elems) == 0 {
		return val{}, false
	}
	elem := *gt.sort.elem
	if gt.at == "" {
		gt.at = t.fresh(x.term + ".at")
		n := sort{bits: 64, signed: true}
		var among func(lo, hi int) string
		among = func(lo, hi int) string {
			if hi-lo == 1 {
				return gt.elems[lo]
			}
			mid := (lo + hi) / 2
			l, r := among(lo, mid), among(mid, hi)
			if l == r {
				return l
			}
			return fmt.Sprintf("(ite (bvslt i %s) %s %s)", bvLit(int64(mid), n), l, r)
		}
		t.defs = append(t.defs, fmt.Sprintf("(define-fun %s ((i (_ BitVec 64))) %s %s)", gt.at, elem.smt(), among(0, len(gt.elems))))
	}
	return val{term: fmt.Sprintf("(%s %s)", gt.at, at), sort: elem}, true
}

// tableGet is the value under the key k of the table m, a map, or z where it
// holds none, and whether it holds k.
func (t *translator) tableGet(m, k, z val) (got val, has string, ok bool) {
	gt, ok := t.tables[m.term]
	if !ok || !isGoMap(gt.sort) {
		return val{}, "", false
	}
	if gt.at == "" {
		gt.at, gt.has = t.fresh(m.term+".at"), t.fresh(m.term+".has")
		var at, held strings.Builder
		for i, key := range gt.keys {
			fmt.Fprintf(&at, "(ite (= k %s) %s ", key, gt.elems[i])
			fmt.Fprintf(&held, " (= k %s)", key)
		}
		at.WriteString("z" + strings.Repeat(")", len(gt.keys)))
		t.defs = append(t.defs,
			fmt.Sprintf("(define-fun %s ((k String) (z %s)) %s %s)", gt.at, z.sort.smt(), z.sort.smt(), at.String()),
			fmt.Sprintf("(define-fun %s ((k String)) Bool (or false%s))", gt.has, held.String()))
	}
	return val{term: fmt.Sprintf("(%s %s %s)", gt.at, k.term, z.term), sort: z.sort}, fmt.Sprintf("(%s %s)", gt.has, k.term), true
}
