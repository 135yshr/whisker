package verify

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// The comparison program and the model write a value the same way, a token
// with no space in it: a number, true or false, a string quoted as Go quotes
// it in ASCII with a space written \x20, a struct as {its fields, by commas},
// a slice as [its elements, by commas], a pointer as nil or & and what it
// points at, a map as nil or {its keys in the order of their bytes, each a
// string, a colon and its value, by commas}, and an error as nil or
// error(its message). A struct handed to
// the program is an *rt.List of its fields, a slice an *rt.List of its
// elements, a pointer an *rt.List of none (nil) or of what it points at, and
// a map the unit (nil) or an *rt.List of [key, value] lists.

// quoteToken quotes s as a token.
func quoteToken(s string) string {
	return strings.ReplaceAll(strconv.QuoteToASCII(s), " ", `\x20`)
}

// goToken writes v, a value of the Go type ty, as a token.
func goToken(v rt.Value, ty goreader.Type) string {
	switch ty.Kind {
	case goreader.TimeKind:
		return timeToken(v)
	case goreader.LocationKind:
		return locToken(v)
	case goreader.String:
		if s, ok := v.(*rt.String); ok {
			return quoteToken(s.Val)
		}
	case goreader.Struct:
		if l, ok := v.(*rt.List); ok && len(l.Items) == len(ty.Fields) {
			parts := make([]string, len(l.Items))
			for i, it := range l.Items {
				parts[i] = goToken(it, ty.Fields[i].Type)
			}
			return "{" + strings.Join(parts, ",") + "}"
		}
	case goreader.SliceKind, goreader.ArrayKind:
		if l, ok := v.(*rt.List); ok {
			parts := make([]string, len(l.Items))
			for i, it := range l.Items {
				parts[i] = goToken(it, *ty.Elem)
			}
			return "[" + strings.Join(parts, ",") + "]"
		}
	case goreader.PointerKind:
		if l, ok := v.(*rt.List); ok && len(l.Items) == 0 {
			return "nil"
		} else if ok && len(l.Items) == 1 {
			return "&" + goToken(l.Items[0], *ty.Elem)
		}
	case goreader.MapKind:
		if _, ok := v.(*rt.UnitValue); ok {
			return "nil"
		}
		if l, ok := v.(*rt.List); ok {
			parts := make([]string, len(l.Items))
			for i, it := range l.Items {
				kv := it.(*rt.List)
				parts[i] = goToken(kv.Items[0], goreader.Type{Kind: goreader.String}) + ":" + goToken(kv.Items[1], *ty.Elem)
			}
			return "{" + strings.Join(parts, ",") + "}"
		}
	}
	return goValue(v)
}

// genFor is the generator of the values of a Go parameter's type.
func genFor(ty goreader.Type) rttesting.Gen {
	switch ty.Kind {
	case goreader.Bool:
		return rttesting.BoolGen()
	case goreader.String:
		return goStringGen()
	case goreader.Struct:
		return goStructGen(ty)
	case goreader.SliceKind:
		return goSliceGen(ty)
	case goreader.ArrayKind:
		return goArrayGen(ty)
	case goreader.PointerKind:
		return goPointerGen(ty)
	case goreader.MapKind:
		return goMapGen(ty)
	case goreader.TimeKind:
		return timeGen()
	case goreader.LocationKind:
		return locGen()
	}
	return rttesting.WidthGen(ty.Bits, ty.Signed)
}

// goPointerGen generates pointers of ty: nil first and then one in four
// times, and otherwise a pointer to a value drawn.
func goPointerGen(ty goreader.Type) rttesting.Gen {
	el := genFor(*ty.Elem)
	return rttesting.Gen{
		Name: ty.Go,
		Generate: func(r *rand.Rand, i int) rt.Value {
			if i == 0 || r.IntN(4) == 0 {
				return rt.NewList()
			}
			return rt.NewList(el.Generate(r, i))
		},
		Shrink: func(v rt.Value) []rt.Value {
			l, ok := v.(*rt.List)
			if !ok || len(l.Items) == 0 {
				return nil
			}
			out := []rt.Value{rt.NewList()}
			for _, sh := range el.Shrink(l.Items[0]) {
				out = append(out, rt.NewList(sh))
			}
			return out
		},
	}
}

// goMapGen generates maps of ty: nil first and then one in eight times, and
// otherwise up to three keys drawn as strings are, each with a value drawn,
// held as an *rt.List of [key, value] lists in the order of the keys' bytes.
// nil is the unit.
func goMapGen(ty goreader.Type) rttesting.Gen {
	keys := goStringGen()
	el := genFor(*ty.Elem)
	build := func(m map[string]rt.Value) rt.Value {
		ks := make([]string, 0, len(m))
		for k := range m {
			ks = append(ks, k)
		}
		slices.Sort(ks)
		items := make([]rt.Value, len(ks))
		for i, k := range ks {
			items[i] = rt.NewList(rt.NewString(k), m[k])
		}
		return rt.NewList(items...)
	}
	return rttesting.Gen{
		Name: ty.Go,
		Generate: func(r *rand.Rand, i int) rt.Value {
			if i == 0 || r.IntN(8) == 0 {
				return rt.NewUnit()
			}
			m := map[string]rt.Value{}
			for j := range r.IntN(4) {
				k := keys.Generate(r, r.IntN(i+j+1)).(*rt.String).Val
				m[k] = el.Generate(r, i+j)
			}
			return build(m)
		},
		Shrink: func(v rt.Value) []rt.Value {
			l, ok := v.(*rt.List)
			if !ok {
				return nil
			}
			out := []rt.Value{rt.NewUnit()}
			for j := range l.Items {
				items := append(append([]rt.Value(nil), l.Items[:j]...), l.Items[j+1:]...)
				out = append(out, rt.NewList(items...))
			}
			return out
		},
	}
}

// goArrayGen generates arrays of ty: each of its elements drawn.
func goArrayGen(ty goreader.Type) rttesting.Gen {
	el := genFor(*ty.Elem)
	return rttesting.Gen{
		Name: ty.Go,
		Generate: func(r *rand.Rand, i int) rt.Value {
			items := make([]rt.Value, ty.Len)
			for j := range items {
				items[j] = el.Generate(r, i+j)
			}
			return rt.NewList(items...)
		},
		Shrink: func(v rt.Value) []rt.Value {
			l, ok := v.(*rt.List)
			if !ok {
				return nil
			}
			var out []rt.Value
			for j := range l.Items {
				for _, sh := range el.Shrink(l.Items[j]) {
					items := append([]rt.Value(nil), l.Items...)
					items[j] = sh
					out = append(out, rt.NewList(items...))
				}
			}
			return out
		},
	}
}

// goSliceLen is the longest slice goSliceGen draws.
const goSliceLen = 8

// goSliceGen generates slices of ty: up to goSliceLen elements, the empty one
// first, then one element, then any length.
func goSliceGen(ty goreader.Type) rttesting.Gen {
	el := genFor(*ty.Elem)
	return rttesting.Gen{
		Name: ty.Go,
		Generate: func(r *rand.Rand, i int) rt.Value {
			n := r.IntN(goSliceLen + 1)
			switch i {
			case 0:
				n = 0
			case 1:
				n = 1
			}
			items := make([]rt.Value, n)
			for j := range items {
				items[j] = el.Generate(r, i+j)
			}
			return rt.NewList(items...)
		},
		Shrink: func(v rt.Value) []rt.Value {
			l, ok := v.(*rt.List)
			if !ok || len(l.Items) == 0 {
				return nil
			}
			out := []rt.Value{rt.NewList(), rt.NewList(l.Items[:len(l.Items)/2]...)}
			for j := range l.Items {
				items := append(append([]rt.Value(nil), l.Items[:j]...), l.Items[j+1:]...)
				out = append(out, rt.NewList(items...))
			}
			for j := range l.Items {
				for _, sh := range el.Shrink(l.Items[j]) {
					items := append([]rt.Value(nil), l.Items...)
					items[j] = sh
					out = append(out, rt.NewList(items...))
				}
			}
			return out
		},
	}
}

// goStringLen is the longest string goStringGen draws.
const goStringLen = 80

// goStringGen generates Go strings: runs of bytes, most of them printable
// ASCII, of up to goStringLen bytes. Its edges are the empty string, single
// bytes at the ends of ASCII and of a byte, and printable runs of lengths
// around the ones a check of a length is likely to name.
func goStringGen() rttesting.Gen {
	// UTF-8 of each width, and each way it is invalid: a stray continuation
	// byte, an encoding cut short, an overlong one, a surrogate, one above
	// U+10FFFF.
	edges := []string{"", "a", " ", "~", "\x00", "\x7f", "\x80", "\xff", "é", "日本", "😀x",
		"\xe6\x97", "a\xc3", "\xc0\xaf", "\xe0\x80\x80", "\xed\xa0\x80", "\xf4\x90\x80\x80", "\xf0\x9f\x98"}
	for _, n := range []int{8, 11, 12, 13, 16, 32, 63, 64, 65} {
		edges = append(edges, strings.Repeat("a", n))
	}
	return rttesting.Gen{
		Name: "string",
		Generate: func(r *rand.Rand, i int) rt.Value {
			if i >= 0 && i < len(edges) {
				return rt.NewString(edges[i])
			}
			b := make([]byte, r.IntN(goStringLen+1))
			odd := r.IntN(3) == 0
			for j := range b {
				if odd && r.IntN(8) == 0 {
					b[j] = byte(r.IntN(256))
				} else {
					b[j] = byte(0x21 + r.IntN(0x5e))
				}
			}
			return rt.NewString(string(b))
		},
		Shrink: func(v rt.Value) []rt.Value {
			s, ok := v.(*rt.String)
			if !ok || s.Val == "" {
				return nil
			}
			b := s.Val
			out := []rt.Value{rt.NewString(""), rt.NewString(b[:len(b)/2]), rt.NewString(b[len(b)/2:])}
			for i := 0; i < len(b) && i < 16; i++ {
				out = append(out, rt.NewString(b[:i]+b[i+1:]))
			}
			for i := 0; i < len(b) && i < 16; i++ {
				if b[i] != 'a' {
					out = append(out, rt.NewString(b[:i]+"a"+b[i+1:]))
				}
			}
			return out
		},
	}
}

// goStructGen generates structs of ty, field by field.
func goStructGen(ty goreader.Type) rttesting.Gen {
	gens := make([]rttesting.Gen, len(ty.Fields))
	for i, f := range ty.Fields {
		gens[i] = genFor(f.Type)
	}
	return rttesting.Gen{
		Name: ty.Go,
		Generate: func(r *rand.Rand, i int) rt.Value {
			items := make([]rt.Value, len(gens))
			for j, g := range gens {
				items[j] = g.Generate(r, i+j)
			}
			return rt.NewList(items...)
		},
		Shrink: func(v rt.Value) []rt.Value {
			l, ok := v.(*rt.List)
			if !ok {
				return nil
			}
			var out []rt.Value
			for j, g := range gens {
				for _, s := range g.Shrink(l.Items[j]) {
					items := append([]rt.Value(nil), l.Items...)
					items[j] = s
					out = append(out, rt.NewList(items...))
				}
			}
			return out
		},
	}
}

// smtGoValue writes an input value of the Go type ty as a term of sort s.
func smtGoValue(v rt.Value, ty goreader.Type, s sort) string {
	switch ty.Kind {
	case goreader.TimeKind:
		return smtTimeValue(v)
	case goreader.LocationKind:
		return smtLocValue(v)
	case goreader.String:
		if str, ok := v.(*rt.String); ok {
			return stringLit(str.Val)
		}
	case goreader.Struct:
		if l, ok := v.(*rt.List); ok && s.data != nil && len(l.Items) == len(ty.Fields) {
			fields := s.data.variants[0].fields
			parts := make([]string, len(fields))
			for i, f := range fields {
				switch {
				case !f.hidden:
					parts[i] = smtGoValue(l.Items[i], ty.Fields[i].Type, f.sort)
				case f.sort.isBool:
					// The runner makes a slice of what it is given, never
					// nil, with no elements past its length.
					parts[i] = "false"
				default:
					parts[i] = nilOf(f.sort)
				}
			}
			return s.data.variants[0].build(parts)
		}
	case goreader.SliceKind, goreader.ArrayKind:
		if l, ok := v.(*rt.List); ok && s.isList() {
			term := nilOf(s)
			for i := len(l.Items) - 1; i >= 0; i-- {
				term = fmt.Sprintf("(cons_%s %s %s)", s.smt(), smtGoValue(l.Items[i], *ty.Elem, *s.elem), term)
			}
			return term
		}
	case goreader.PointerKind:
		if l, ok := v.(*rt.List); ok && isGoPtr(s) {
			if len(l.Items) == 0 {
				return ptrNil(s)
			}
			return ptrTo(s, smtGoValue(l.Items[0], *ty.Elem, deref(s, "").sort))
		}
	case goreader.MapKind:
		if !isGoMap(s) {
			break
		}
		if _, ok := v.(*rt.UnitValue); ok {
			return mapNil(s)
		}
		if l, ok := v.(*rt.List); ok {
			ks, vs, el := mapParts(s)
			kt, vt := nilOf(ks), nilOf(vs)
			for i := len(l.Items) - 1; i >= 0; i-- {
				kv := l.Items[i].(*rt.List)
				kt = fmt.Sprintf("(cons_%s %s %s)", ks.smt(), smtGoValue(kv.Items[0], goreader.Type{Kind: goreader.String}, stringSort), kt)
				vt = fmt.Sprintf("(cons_%s %s %s)", vs.smt(), smtGoValue(kv.Items[1], *ty.Elem, el), vt)
			}
			return fmt.Sprintf("(%s %s %s)", s.data.variants[1].ctor, kt, vt)
		}
	}
	return smtValue(v, s)
}

// longestString is the length of the longest string or slice in an input
// value: the value itself, a field of a struct or an element of a slice,
// however deep. A loop over either runs no further.
// smallInt is the integer v, when it is one no further from zero than
// maxSmallInt, as a number of iterations: a loop it bounds is worked out at
// each index below it (see DiffGo).
func smallInt(v rt.Value) int {
	if n, ok := v.(*rt.Int); ok && n.Val >= -maxSmallInt && n.Val <= maxSmallInt {
		return int(max(n.Val, -n.Val))
	}
	return 0
}

// maxSmallInt is the largest integer smallInt takes.
const maxSmallInt = 1024

// longestList is the length of the longest list v is, or holds: the number of
// iterations of a loop over a slice of it.
func longestList(v rt.Value) int {
	l, ok := v.(*rt.List)
	if !ok {
		return 0
	}
	n := len(l.Items)
	for _, it := range l.Items {
		n = max(n, longestList(it))
	}
	return n
}

func longestString(v rt.Value) int {
	switch v := v.(type) {
	case *rt.String:
		return len(v.Val)
	case *rt.List:
		n := len(v.Items)
		for _, it := range v.Items {
			n = max(n, longestString(it))
		}
		return n
	}
	return 0
}

// modelToken writes a value the solver gave, of the Go type ty and sort s, as
// a token; named are the sentinel errors an error may be. A value the solver
// shares with let is read through it.
func modelToken(v sexp, ty goreader.Type, s sort, named []*goreader.Sentinel) string {
	v = unwrapAs(expandLets(v))
	switch ty.Kind {
	case goreader.TimeKind:
		return modelTimeToken(v)
	case goreader.LocationKind:
		return modelLocToken(v)
	case goreader.Bool:
		return v.atom
	case goreader.String:
		if str, ok := stringValue(v); ok {
			return quoteToken(str)
		}
		return "(a string the solver did not write out)"
	case goreader.Error:
		if v.isAtom() || len(v.list) != 3 || v.list[0].atom != "goerr" {
			return "(an error the solver did not write out)"
		}
		if n := number(v.list[1].atom, Param{Bits: 32}); n.Sign() == 0 {
			return "nil"
		}
		if msg, ok := stringValue(v.list[2]); ok {
			return "error(" + quoteToken(msg) + ")"
		}
		return "(an error the solver did not write out)"
	case goreader.Struct:
		if s.data == nil {
			break
		}
		fields := s.data.variants[0].fields
		var args []sexp
		switch {
		case v.isAtom() && len(fields) == 0:
		case !v.isAtom() && len(v.list) == len(fields)+1:
			args = v.list[1:]
		default:
			return "(a struct the solver did not write out)"
		}
		parts := make([]string, len(ty.Fields))
		for i := range ty.Fields {
			parts[i] = modelToken(args[i], ty.Fields[i].Type, fields[i].sort, named)
		}
		return "{" + strings.Join(parts, ",") + "}"
	case goreader.SliceKind, goreader.ArrayKind:
		if !s.isList() {
			break
		}
		var parts []string
		for {
			if v.isAtom() && v.atom == nilOf(s) {
				return "[" + strings.Join(parts, ",") + "]"
			}
			if v.isAtom() || len(v.list) != 3 || !v.list[0].isAtom() || v.list[0].atom != "cons_"+s.smt() {
				return "(a slice the solver did not write out)"
			}
			parts = append(parts, modelToken(v.list[1], *ty.Elem, *s.elem, named))
			v = unwrapAs(expandLets(v.list[2]))
		}
	case goreader.PointerKind:
		if !isGoPtr(s) {
			break
		}
		if v.isAtom() && v.atom == ptrNil(s) {
			return "nil"
		}
		if v.isAtom() || len(v.list) != 2 || !v.list[0].isAtom() || v.list[0].atom != s.data.variants[1].ctor {
			return "(a pointer the solver did not write out)"
		}
		return "&" + modelToken(v.list[1], *ty.Elem, deref(s, "").sort, named)
	}
	if ty.Kind == goreader.MapKind && isGoMap(s) {
		if v.isAtom() && v.atom == mapNil(s) {
			return "nil"
		}
		if v.isAtom() || len(v.list) != 3 || !v.list[0].isAtom() || v.list[0].atom != s.data.variants[1].ctor {
			return "(a map the solver did not write out)"
		}
		ks, vs, el := mapParts(s)
		k, w := unwrapAs(expandLets(v.list[1])), unwrapAs(expandLets(v.list[2]))
		var parts []string
		for {
			if k.isAtom() && k.atom == nilOf(ks) {
				return "{" + strings.Join(parts, ",") + "}"
			}
			if k.isAtom() || w.isAtom() || len(k.list) != 3 || len(w.list) != 3 || k.list[0].atom != "cons_"+ks.smt() || w.list[0].atom != "cons_"+vs.smt() {
				return "(a map the solver did not write out)"
			}
			parts = append(parts, modelToken(k.list[1], goreader.Type{Kind: goreader.String}, stringSort, named)+":"+modelToken(w.list[1], *ty.Elem, el, named))
			k, w = unwrapAs(expandLets(k.list[2])), unwrapAs(expandLets(w.list[2]))
		}
	}
	return number(v.atom, Param{Bits: s.bits, Signed: s.signed}).String()
}

// argToken writes v, the i-th argument of f, as a token.
func argToken(f *goreader.Func, i int, v rt.Value) string {
	if i < len(f.Params) {
		return goToken(v, f.Params[i].Type)
	}
	return goValue(v)
}
