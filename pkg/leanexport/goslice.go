package leanexport

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// The slices, arrays and maps of a Go function that goreader reads, with the
// limits it reads them with (see checkWrites): a slice or a map from outside
// is only read, and one the function makes may be written to while it shares
// nothing, so each is a value, as in verify.
//
// A slice is a List of its elements, and a nil slice the empty one: two
// slices that share an array cannot be told apart, as nothing that shares
// one is written to. len(xs) is its length, xs[i] its element at i
// (xs[i]!), xs[i:j] its elements from i up to j, after .error .index where an
// index is out of range, as for the bytes of a string (see goloop.go); a
// bound j past the length is out of range too, as a slice from Whisker has no
// room past its elements. A slice the function makes is a list written out,
// []T{a, b} ([a, b]), make([]T, n) (List.replicate n z, of n zero values,
// after .error .index where n is negative or longer than every target of the
// architecture allocates, as verify asks) or nil ([]); xs[i] = v binds xs to
// xs.set i v, after .error .index where i is out of range, and xs =
// append(xs, a, b) to xs ++ [a, b].
//
// An array is a List of its length, which a value of Go's has: an index is
// checked against the length of the type, a constant one, which Go's type
// checker has seen is in range, not at all, and len is that length. An array
// is copied on assignment in Go, which a Lean value is as it stands.
//
// A map from strings is nil, none, or some list of its entries, a key and its
// value, sorted by the key's bytes with no key twice (Option (List (Bytes ×
// T))), so that two maps with the same entries are the same value, whatever
// the order they were put in. m[k] is the value under k or the zero value of
// the map's values, `v, ok := m[k]` both and whether m holds k, len(m) the
// length of the list, and m == nil is m.isNone. m[k] = v puts (k, v) in place
// of the entry of k or where the order wants it, after .error .nil where m is
// nil, as Go panics there; delete(m, k) takes the entry of k out, and leaves
// nil as it is.
//
// A write, xs[i] = v or m[k] = v, and each entry of a map written out, which
// gc puts as such a write, stops where Go stops: gc evaluates the function
// calls of the left side first, each with what it needs, as do its len,
// make, append, slice expressions and && and || (the language asks the calls
// to come in the order they are written, and before the calls of the value);
// then the value; then what is left of the left side, an index or a
// division; and only then checks the index against the length, or the map
// against nil (see writeOrder). So m[key()] = value() stops in key, and
// m[xs[i]] = 10 / n at the division.

// maxMakeLen is the longest slice make is written to make, the bound verify
// asks of make (see maxMake in pkg/verify): past it, as past what the target
// allocates, the function stops.
const maxMakeLen = 1 << 32

// isGoList reports whether t is a slice or an array, which is written as a
// List.
func isGoList(t goreader.Type) bool {
	return t.Kind == goreader.SliceKind || t.Kind == goreader.ArrayKind
}

// collection writes the expressions of slices, arrays and maps; ok is false
// for any other.
func (t *goTranslator) collection(x goreader.Expr, parent int) (term, typ string, bad *unsupported, ok bool) {
	wrap := func(s string, prec int) string {
		if parent > prec {
			return "(" + s + ")"
		}
		return s
	}
	switch x := x.(type) {
	case *goreader.Len:
		xt := x.X.Type()
		if !isGoList(xt) && xt.Kind != goreader.MapKind {
			return "", "", nil, false
		}
		ty, err := t.e.goType(x.T)
		if err != nil {
			return "", "", unsup("%s: %s", x.At, err.reason), true
		}
		if xt.Kind == goreader.ArrayKind {
			// Go's len of an array is the constant of its type. Of the
			// array, gc evaluates only what it moves out, its calls and
			// the like, and not the indexing around them: none where it
			// holds no call, as the language says.
			first, rest, why := t.split(func() (err *unsupported) {
				_, _, err = t.expr(x.X, precAtom)
				return err
			})
			if why != nil {
				return "", "", why, true
			}
			t.st.pre = append(t.st.pre, first...)
			for _, s := range rest {
				if s.m == "" {
					t.st.checks--
				}
			}
			return fmt.Sprintf("(%d : %s)", xt.Len, ty), ty, nil, true
		}
		v, _, err := t.expr(x.X, precAtom)
		if err != nil {
			return "", "", err, true
		}
		if xt.Kind == goreader.MapKind {
			v = "(" + atom(v) + ".getD [])"
		}
		t.recordWord(x.Type())
		return wrap(fmt.Sprintf("%s.ofNat %s.length", ty, atom(v)), precApp), ty, nil, true
	case *goreader.Index:
		switch xt := x.X.Type(); {
		case isGoList(xt):
			term, typ, bad = t.at(x)
			return term, typ, bad, true
		case xt.Kind == goreader.MapKind:
			term, typ, bad = t.mapAt(x)
			return wrap(term, precApp), typ, bad, true
		}
	case *goreader.Slice:
		if x.X.Type().Kind == goreader.SliceKind {
			term, typ, bad = t.bytesPart(x, parent)
			return term, typ, bad, true
		}
	case *goreader.Composite:
		switch x.T.Kind {
		case goreader.SliceKind, goreader.ArrayKind:
			term, typ, bad = t.listLit(x)
			return term, typ, bad, true
		case goreader.MapKind:
			term, typ, bad = t.mapLit(x)
			return term, typ, bad, true
		}
	case *goreader.Make:
		term, typ, bad = t.makeList(x)
		return term, typ, bad, true
	case *goreader.Append:
		term, typ, bad = t.appendList(x)
		return wrap(term, 65), typ, bad, true
	case *goreader.Update:
		switch xt := x.X.Type(); {
		case isGoList(xt):
			term, typ, bad = t.setList(x)
			return wrap(term, precApp), typ, bad, true
		case xt.Kind == goreader.MapKind:
			term, typ, bad = t.putMap(x)
			return wrap(term, precApp), typ, bad, true
		}
	case *goreader.Delete:
		term, typ, bad = t.deleteMap(x)
		return wrap(term, precApp), typ, bad, true
	}
	return "", "", nil, false
}

// recordWord records the width of a Go int that a len gives, below 64 bits:
// a string, a slice or a map is then shorter than the largest such int, as a
// theorem assumes of each (see wordBits).
func (t *goTranslator) recordWord(ty goreader.Type) {
	if w := goBits(ty); w > 0 && w < 64 && (t.e.wordBits == 0 || w < t.e.wordBits) {
		t.e.wordBits = w
	}
}

// at writes s[i] of a string, the byte at i, or xs[i] of a slice or an
// array, the element at i, after .error .index where i is out of range, as Go
// panics there. Of an array, i is checked against the length of its type,
// and a constant i, which Go's type checker has seen is in range, not at all.
// The element a range reads at its own index is in range, as the index runs
// up to the length the range was held with, and is not checked either.
func (t *goTranslator) at(x *goreader.Index) (term, typ string, bad *unsupported) {
	ty, err := t.e.goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	v, _, err := t.expr(x.X, precAtom)
	if err != nil {
		return "", "", err
	}
	nat, num, neg, err := t.index(x.I)
	if err != nil {
		return "", "", err
	}
	s := atom(v)
	xt := x.X.Type()
	length := s + ".length"
	if xt.Kind == goreader.ArrayKind {
		length = fmt.Sprint(xt.Len)
	}
	if !t.inRange(x) {
		cond := num + " >= " + length
		if neg != "" {
			cond = neg + " || " + cond
		}
		t.checkOnce(cond, "index")
	}
	return fmt.Sprintf("%s[%s]!", s, nat), ty, nil
}

// checkOnce adds a check unless the statement made it already: what it reads
// has not changed since, so it holds, as xs[i] += v checks i once. In a part
// of the left side of a write that gc moves out, a check of what is left of
// that side does not count, as it comes after (see writeOrder).
func (t *goTranslator) checkOnce(cond, kind string) {
	if !slices.ContainsFunc(t.st.pre, func(s step) bool {
		return s.m == "" && s.cond == cond && (t.st.span <= 0 || s.span != restSpan)
	}) {
		t.st.check(cond, kind)
	}
}

// inRange reports whether the index x reads is in range whatever the values:
// a constant index of an array, or the index of the loop a range is, of the
// slice the range holds (goreader names it range#n, and nothing assigns it).
func (t *goTranslator) inRange(x *goreader.Index) bool {
	if lit, ok := x.I.(*goreader.Lit); ok && lit.Int != nil && x.X.Type().Kind == goreader.ArrayKind {
		return true
	}
	if t.loop == nil {
		return false
	}
	held, ok := x.X.(*goreader.Var)
	if !ok || !strings.HasPrefix(held.Name, "range#") {
		return false
	}
	i, ok := x.I.(*goreader.Var)
	if !ok || i.Name != t.loop.s.Var {
		return false
	}
	n, ok := t.loop.s.To.(*goreader.Len)
	if !ok {
		return false
	}
	over, ok := n.X.(*goreader.Var)
	return ok && over.Name == held.Name
}

// listLit writes a slice or an array written out: the list of its elements,
// in order, the empty list of a nil slice.
func (t *goTranslator) listLit(x *goreader.Composite) (term, typ string, bad *unsupported) {
	ty, err := t.e.goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	parts := make([]string, len(x.Fields))
	for i, f := range x.Fields {
		v, _, err := t.expr(f, 0)
		if err != nil {
			return "", "", err
		}
		parts[i] = v
	}
	return "([" + strings.Join(parts, ", ") + "] : " + ty + ")", ty, nil
}

// makeList writes make([]T, n): n zero values, after .error .index where n is
// negative, which Go panics on, or past the longest slice every target
// allocates, which verify asks it is not (see maxMakeLen).
func (t *goTranslator) makeList(x *goreader.Make) (term, typ string, bad *unsupported) {
	ty, err := t.e.goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	most := min(x.Max, maxMakeLen)
	nat, num, neg, err := t.index(x.N)
	if err != nil {
		return "", "", err
	}
	z, _, err := t.expr(x.Zero, precAtom)
	if err != nil {
		return "", "", err
	}
	if lit, ok := x.N.(*goreader.Lit); !ok || lit.Int == nil || !lit.Int.IsUint64() || lit.Int.Uint64() > most {
		cond := fmt.Sprintf("%s > %d", num, most)
		if neg != "" {
			cond = neg + " || " + cond
		}
		t.st.check(cond, "index")
	}
	return fmt.Sprintf("(List.replicate %s %s : %s)", nat, z, ty), ty, nil
}

// appendList writes append(xs, a, b): xs ++ [a, b].
func (t *goTranslator) appendList(x *goreader.Append) (term, typ string, bad *unsupported) {
	ty, err := t.e.goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	v, _, err := t.expr(x.X, 66)
	if err != nil {
		return "", "", err
	}
	parts := make([]string, len(x.Elems))
	for i, el := range x.Elems {
		if parts[i], _, err = t.expr(el, 0); err != nil {
			return "", "", err
		}
	}
	return v + " ++ [" + strings.Join(parts, ", ") + "]", ty, nil
}

// setList writes what xs[i] = v leaves in xs: xs.set i v, after .error .index
// where i is out of range. Go evaluates xs, i and v, in the order writeOrder
// puts them, before it checks i.
func (t *goTranslator) setList(x *goreader.Update) (term, typ string, bad *unsupported) {
	ty, err := t.e.goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	var v, nat, num, neg, val string
	err = t.writeOrder(func() (err *unsupported) {
		if v, _, err = t.expr(x.X, precAtom); err != nil {
			return err
		}
		nat, num, neg, err = t.index(x.I)
		return err
	}, func() (err *unsupported) {
		val, _, err = t.expr(x.V, precAtom)
		return err
	})
	if err != nil {
		return "", "", err
	}
	s := atom(v)
	xt := x.X.Type()
	length := s + ".length"
	if xt.Kind == goreader.ArrayKind {
		length = fmt.Sprint(xt.Len)
	}
	if lit, ok := x.I.(*goreader.Lit); !ok || lit.Int == nil || xt.Kind != goreader.ArrayKind {
		cond := num + " >= " + length
		if neg != "" {
			cond = neg + " || " + cond
		}
		t.checkOnce(cond, "index")
	}
	return fmt.Sprintf("%s.set %s %s", s, nat, val), ty, nil
}

// mapEntries writes the entries of a map: its list, of a map m, an atom.
func mapEntries(m string) string { return "(" + m + ".getD [])" }

// mapAt writes m[k]: the value under k, or the zero value of the map's values
// where m holds none, nil included.
func (t *goTranslator) mapAt(x *goreader.Index) (term, typ string, bad *unsupported) {
	ty, err := t.e.goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	m, _, err := t.expr(x.X, precAtom)
	if err != nil {
		return "", "", err
	}
	k, _, err := t.expr(x.I, precAtom)
	if err != nil {
		return "", "", err
	}
	z, err := t.goZero(*x.X.Type().Elem, x.At)
	if err != nil {
		return "", "", err
	}
	return fmt.Sprintf("(List.lookup %s %s).getD %s", k, mapEntries(atom(m)), atom(z)), ty, nil
}

// lookup writes `v, ok := m[k]`: the value under k, or the zero value, and
// whether m holds k.
func (t *goTranslator) lookup(x *goreader.Lookup) (get, has, typ string, bad *unsupported) {
	ty, err := t.e.goType(x.T)
	if err != nil {
		return "", "", "", unsup("%s: %s", x.At, err.reason)
	}
	m, _, err := t.expr(x.X, precAtom)
	if err != nil {
		return "", "", "", err
	}
	k, _, err := t.expr(x.K, precAtom)
	if err != nil {
		return "", "", "", err
	}
	z, err := t.goZero(*x.X.Type().Elem, x.At)
	if err != nil {
		return "", "", "", err
	}
	found := fmt.Sprintf("(List.lookup %s %s)", k, mapEntries(atom(m)))
	return found + ".getD " + atom(z), found + ".isSome", ty, nil
}

// putMap writes what m[k] = v leaves in m: the entries with keys before k, (k,
// v), and those with keys after it, after .error .nil where m is nil. Go
// evaluates m, k and v, in the order writeOrder puts them, before it looks
// at whether m is nil.
func (t *goTranslator) putMap(x *goreader.Update) (term, typ string, bad *unsupported) {
	ty, err := t.e.goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	var m, k, v string
	err = t.writeOrder(func() (err *unsupported) {
		if m, _, err = t.expr(x.X, precAtom); err != nil {
			return err
		}
		k, _, err = t.expr(x.I, precAtom)
		return err
	}, func() (err *unsupported) {
		v, _, err = t.expr(x.V, 0)
		return err
	})
	if err != nil {
		return "", "", err
	}
	m = selectable(x.X, m)
	t.st.check(m+".isNone", "nil")
	p, l := t.fresh("p"), mapEntries(m)
	return fmt.Sprintf("some (%s.filter (fun %s => %s.1 < %s) ++ (%s, %s) :: %s.filter (fun %s => %s < %s.1))", l, p, p, k, k, v, l, p, k, p), ty, nil
}

// deleteMap writes what delete(m, k) leaves in m: the entries but that of k,
// and nil where m is nil.
func (t *goTranslator) deleteMap(x *goreader.Delete) (term, typ string, bad *unsupported) {
	ty, err := t.e.goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	m, _, err := t.expr(x.X, precAtom)
	if err != nil {
		return "", "", err
	}
	k, _, err := t.expr(x.K, precAtom)
	if err != nil {
		return "", "", err
	}
	p := t.fresh("p")
	return fmt.Sprintf("Option.map (List.filter (fun %s => %s.1 != %s)) %s", p, p, k, atom(m)), ty, nil
}

// mapPut puts the entry q in the sorted entries l, in place of the entry of
// its key or where the order wants it.
const mapPut = "fun l q => l.filter (fun p => p.1 < q.1) ++ q :: l.filter (fun p => q.1 < p.1)"

// mapLit writes a map written out, or made with make: its entries put one
// after another into the empty map, as Go puts them, a key written twice
// holding the last value; nil is none. Where every key is a constant the
// entries are sorted here; otherwise each is put in turn by a fold.
func (t *goTranslator) mapLit(x *goreader.Composite) (term, typ string, bad *unsupported) {
	ty, err := t.e.goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	if x.Zero {
		return "(none : " + ty + ")", ty, nil
	}
	type entry struct {
		key  string // the constant key, of a constant
		term string
	}
	entries := make([]entry, len(x.Keys))
	constant := true
	for i := range x.Keys {
		// gc puts each entry as m[k] = v (goreader refuses a constant key
		// after one that is not, which gc would put first).
		var k, v string
		err := t.writeOrder(func() (err *unsupported) {
			k, _, err = t.expr(x.Keys[i], 0)
			return err
		}, func() (err *unsupported) {
			v, _, err = t.expr(x.Fields[i], 0)
			return err
		})
		if err != nil {
			return "", "", err
		}
		lit, ok := x.Keys[i].(*goreader.Lit)
		constant = constant && ok
		if ok {
			entries[i].key = lit.Str
		}
		entries[i].term = "(" + k + ", " + v + ")"
	}
	if !constant {
		parts := make([]string, len(entries))
		for i, en := range entries {
			parts[i] = en.term
		}
		return fmt.Sprintf("(some ([%s].foldl (%s) []) : %s)", strings.Join(parts, ", "), mapPut, ty), ty, nil
	}
	// The last value of a key is the one it holds; the keys in the order of
	// their bytes, as Go compares strings.
	var kept []entry
	for i := len(entries) - 1; i >= 0; i-- {
		if !slices.ContainsFunc(kept, func(e entry) bool { return e.key == entries[i].key }) {
			kept = append(kept, entries[i])
		}
	}
	slices.SortFunc(kept, func(a, b entry) int { return cmp.Compare(a.key, b.key) })
	parts := make([]string, len(kept))
	for i, en := range kept {
		parts[i] = en.term
	}
	return "(some [" + strings.Join(parts, ", ") + "] : " + ty + ")", ty, nil
}

// writeOrder writes the left side of a write by left and its value by value,
// and puts their steps in the order gc evaluates them: first the steps of
// the parts of the left side gc moves out where it meets them (goHoisted),
// in the order they are written, then the value's, then the rest of the left
// side's. The value is written with the steps that come before it in that
// order, so that a check it makes once is not one that comes after it; a
// check of the rest that the value has made already is left out.
func (t *goTranslator) writeOrder(left, value func() *unsupported) *unsupported {
	first, rest, err := t.split(left)
	if err != nil {
		return err
	}
	t.st.pre = append(t.st.pre, first...)
	if err := value(); err != nil {
		return err
	}
	for _, s := range rest {
		if s.m == "" && slices.ContainsFunc(t.st.pre, func(p step) bool { return p.m == "" && p.cond == s.cond }) {
			t.st.checks--
			continue
		}
		t.st.pre = append(t.st.pre, s)
	}
	return nil
}

// split writes by f what gc evaluates in two parts, and takes the steps f
// adds out of those gathered: first those of the parts gc moves out where it
// meets them (goHoisted), in the order they are written, and then the rest.
// Each step is marked with the span it was made in, whichever list of steps
// it was gathered in (the right side of && is gathered apart), so the
// steps can be told apart when they are all back. Each step taken out
// belongs then to the span around f.
func (t *goTranslator) split(f func() *unsupported) (first, rest []step, err *unsupported) {
	from, outer := len(t.st.pre), t.st.span
	t.st.span = restSpan
	err = f()
	t.st.span = outer
	for _, s := range t.st.pre[from:] {
		moved := s.span > 0
		s.span = outer
		if moved {
			first = append(first, s)
		} else {
			rest = append(rest, s)
		}
	}
	t.st.pre = t.st.pre[:from]
	return first, rest, err
}

// goHoisted reports whether gc evaluates x where it meets it, ahead of what
// is left of the expression around it (cmd/compile/internal/walk, order.go;
// see goorder.go in pkg/verify): a call, len, make, append, a slice
// expression, []rune(s), a map written out, and && and ||.
func goHoisted(x goreader.Expr) bool {
	switch x := x.(type) {
	case *goreader.Call, *goreader.Std, *goreader.Len, *goreader.Make, *goreader.Append, *goreader.Slice, *goreader.Runes:
		return true
	case *goreader.Binary:
		return x.Op == "&&" || x.Op == "||"
	case *goreader.Composite:
		return x.T.Kind == goreader.MapKind
	}
	return false
}

// goZero writes the zero value of a Go type: 0, false, the empty string, nil
// (none) of a pointer or a map, the empty slice, an array of zeros, and a
// struct of zeros.
func (t *goTranslator) goZero(ty goreader.Type, at goreader.Pos) (string, *unsupported) {
	lean, err := t.e.goType(ty)
	if err != nil {
		return "", unsup("%s: %s", at, err.reason)
	}
	switch ty.Kind {
	case goreader.Int, goreader.UInt:
		return "(0 : " + lean + ")", nil
	case goreader.Bool:
		return "false", nil
	case goreader.String:
		return t.e.bytesLit(""), nil
	case goreader.PointerKind, goreader.MapKind:
		return "(none : " + lean + ")", nil
	case goreader.SliceKind:
		return "([] : " + lean + ")", nil
	case goreader.ArrayKind:
		z, err := t.goZero(*ty.Elem, at)
		if err != nil {
			return "", err
		}
		return "([" + strings.Repeat(z+", ", max(ty.Len-1, 0)) + strings.Repeat(z, min(ty.Len, 1)) + "] : " + lean + ")", nil
	case goreader.Struct:
		parts := make([]string, len(ty.Fields))
		for i, f := range ty.Fields {
			z, err := t.goZero(f.Type, at)
			if err != nil {
				return "", err
			}
			parts[i] = goIdent(f.Name) + " := " + z
		}
		return "{ " + strings.Join(parts, ", ") + " : " + lean + " }", nil
	}
	return "", unsup("%s: the zero value of the Go type %s is not supported", at, ty.Go)
}

// settleMaps settles, after the assignment s, that a map it gives a value
// that is not nil is not nil: a map written out or made, one written to,
// which stopped where it was nil, and one deleted from that was not nil
// before, by what was settled before (before).
func (t *goTranslator) settleMaps(s *goreader.Assign, before map[string]bool) {
	if len(s.Targets) != len(s.Values) {
		return
	}
	for j, target := range s.Targets {
		notNil := false
		switch v := s.Values[j].(type) {
		case *goreader.Composite:
			notNil = v.T.Kind == goreader.MapKind && !v.Zero
		case *goreader.Update:
			notNil = v.T.Kind == goreader.MapKind
		case *goreader.Delete:
			m, ok := v.X.(*goreader.Var)
			notNil = ok && before[goIdent(m.Name)+".isNone"]
		}
		if notNil && kept(s.Targets, j) {
			t.st.settled = maps.Clone(t.st.settled)
			if t.st.settled == nil {
				t.st.settled = map[string]bool{}
			}
			t.st.settled[goIdent(target)+".isNone"] = true
		}
	}
}
