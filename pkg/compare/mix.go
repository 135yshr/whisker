package compare

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/pkg/suggest"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// The inputs of a function are of three kinds, about a third each where the
// module says what it is called with: generated ones, those the module's own
// tests and documents hold, and ones made by changing those. A generated one has
// now and then its values set to each other, as callers have them: an index
// within a text, one text cut from another, numbers near one another.

// Seed is values the module itself calls a function with, one for each of
// Func.Params and nil where it says none, and where they are written.
type Seed struct {
	Args []rt.Value
	From string
}

// mixer makes the inputs of one function.
type mixer struct {
	f    Func
	in   *rttesting.Inputs
	r    *rand.Rand
	made int
	// next is the seed that is used as it is next.
	next int
}

// input is the values of one call, and where they come from: "" for generated
// ones.
func (m *mixer) input() (args []rt.Value, from string) {
	args = m.in.Next()
	i := m.made
	m.made++
	// The first are the generators' own edges.
	if i < 2 || len(m.f.Params) == 0 {
		return args, ""
	}
	class := i % 3
	if len(m.f.Seeds) == 0 || class == 0 {
		m.tune(args)
		return args, ""
	}
	seeds := m.f.Seeds
	seed := seeds[m.r.IntN(len(seeds))]
	asIs := class == 1 && m.next < len(seeds)
	if asIs {
		seed = seeds[m.next]
		m.next++
	}
	var given []int
	for n, v := range seed.Args {
		if v != nil && n < len(args) {
			args[n] = v
			given = append(given, n)
		}
	}
	if asIs {
		return args, "from " + seed.From
	}
	if len(given) == 0 {
		return args, ""
	}
	for range 1 + m.r.IntN(2) {
		n := given[m.r.IntN(len(given))]
		other := seeds[m.r.IntN(len(seeds))]
		var with rt.Value
		if n < len(other.Args) {
			with = other.Args[n]
		}
		args[n] = m.mutate(m.f.shape(n), m.f.Params[n], args[n], with, 0)
	}
	if m.r.IntN(6) == 0 {
		m.relate(args)
	}
	return args, "changed from one in " + seed.From
}

// tune sets some of the values of a generated input to what the function or
// one another make likely.
func (m *mixer) tune(args []rt.Value) {
	for n, p := range m.f.Params {
		if m.f.shape(n) != nil {
			continue
		}
		switch {
		case p.Kind == suggest.Int && n < len(m.f.Flags) && len(m.f.Flags[n]) > 0 && m.r.IntN(2) == 0:
			// Flags are given alone and together.
			flags := m.f.Flags[n]
			v := flags[m.r.IntN(len(flags))]
			for m.r.IntN(2) == 0 {
				v |= flags[m.r.IntN(len(flags))]
			}
			args[n] = within(p, rt.NewInt(v))
		case p.Kind == suggest.String && len(m.f.Alphabet) > 0 && m.r.IntN(6) == 0:
			var b strings.Builder
			for range 1 + m.r.IntN(8) {
				b.WriteString(m.f.Alphabet[m.r.IntN(len(m.f.Alphabet))])
				if m.r.IntN(4) == 0 {
					b.WriteByte("a1 "[m.r.IntN(3)])
				}
			}
			args[n] = rt.NewString(b.String())
		}
	}
	if m.r.IntN(4) == 0 {
		m.relate(args)
	}
}

// relate sets one value by another.
func (m *mixer) relate(args []rt.Value) {
	var ints, texts, lists []int
	for n := range m.f.Params {
		switch v := args[n].(type) {
		case *rt.Int:
			ints = append(ints, n)
		case *rt.String:
			texts = append(texts, n)
		case *rt.List:
			if len(v.Items) > 0 {
				lists = append(lists, n)
			}
		}
	}
	length := func(n int) int {
		switch v := args[n].(type) {
		case *rt.String:
			return len(v.Val)
		case *rt.List:
			return len(v.Items)
		}
		return 0
	}
	sized := slices.Concat(texts, lists)
	switch choice := m.r.IntN(4); {
	case choice == 0 && len(ints) > 0 && len(sized) > 0:
		// An index in and just out of what is given.
		// The ends are where the code is most likely to differ.
		of := length(sized[m.r.IntN(len(sized))])
		for _, n := range ints {
			at := []int{of - 1, 0, of, m.r.IntN(of+3) - 1}[m.r.IntN(4)]
			args[n] = within(m.f.Params[n], rt.NewInt(int64(at)))
		}
	case choice == 1 && len(texts) > 1:
		// A text cut from another, or starting as it does.
		a, b := args[texts[0]].(*rt.String).Val, args[texts[1]].(*rt.String).Val
		rs := []rune(a)
		from, to := m.r.IntN(len(rs)+1), m.r.IntN(len(rs)+1)
		from, to = min(from, to), max(from, to)
		switch m.r.IntN(3) {
		case 0:
			args[texts[1]] = rt.NewString(string(rs[from:to]))
		case 1:
			args[texts[1]] = rt.NewString(string(rs[:to]) + b)
		default:
			args[texts[1]] = rt.NewString(a)
		}
	case choice == 2 && len(ints) > 1:
		// Numbers near one another.
		v := args[ints[0]].(*rt.Int).Val
		for _, n := range ints[1:] {
			args[n] = within(m.f.Params[n], rt.NewInt(v+int64(m.r.IntN(5)-2)))
		}
	case len(lists) > 0:
		n := lists[m.r.IntN(len(lists))]
		items := slices.Clone(args[n].(*rt.List).Items)
		if m.r.IntN(2) == 0 {
			// The same ones more than once.
			for range 1 + m.r.IntN(3) {
				items = slices.Insert(items, m.r.IntN(len(items)+1), items[m.r.IntN(len(items))])
			}
		} else if s := m.f.shape(n); s != nil {
			items = m.inOrder(s, items)
		}
		args[n] = rt.NewList(items...)
	}
}

// inOrder gives the number fields of items values that rise from one item to
// the next, one starting now and then where another ends.
func (m *mixer) inOrder(s *Shape, items []rt.Value) []rt.Value {
	if s.Elem == nil {
		return items
	}
	elem := s.Elem
	if elem.Kind == ShapePointer {
		elem = elem.Elem
	}
	var numbers []Field
	for _, f := range elem.Fields {
		if f.Shape.Kind == ShapePlain && f.Shape.Plain.Kind == suggest.Int {
			numbers = append(numbers, f)
		}
	}
	if len(numbers) == 0 {
		return items
	}
	out := slices.Clone(items)
	at := int64(m.r.IntN(5))
	for i, item := range out {
		tag, rest := untagged(item)
		if tag != recipeStruct {
			continue
		}
		fields := slices.DeleteFunc(slices.Clone(rest), func(v rt.Value) bool {
			key, _, ok := paired(v)
			name, _ := key.(*rt.String)
			return ok && name != nil && slices.ContainsFunc(numbers, func(f Field) bool { return f.Name == name.Val })
		})
		for _, f := range numbers {
			fields = append(fields, pair(rt.NewString(f.Name), within(f.Shape.Plain, rt.NewInt(at))))
			at += int64(m.r.IntN(4))
		}
		out[i] = tagged(recipeStruct, fields...)
	}
	return out
}

// marks are what is put into a text that is changed.
var marks = []string{" ", "-", "_", ".", ",", ":", "/", "\\", "0", "1", "9", "a", "A", "é", "字", "\n", "\"", "'", "%", "+", "*", "?", "{", "}", "[", "]", "(", ")", "#", "=", "&", "|", "~", "^", "$", "!", "@", "<", ">"}

// text is s with a piece of it deleted, put in, moved or repeated, joined with
// other, or a number in it made one more or less.
func (m *mixer) text(s, other string) string {
	rs := []rune(s)
	span := func() (int, int) {
		from := m.r.IntN(len(rs) + 1)
		to := from + 1 + m.r.IntN(3)
		return from, min(to, len(rs))
	}
	switch m.r.IntN(7) {
	case 0:
		from, to := span()
		return string(rs[:from]) + string(rs[to:])
	case 1:
		piece := marks[m.r.IntN(len(marks))]
		if len(m.f.Alphabet) > 0 && m.r.IntN(2) == 0 {
			piece = m.f.Alphabet[m.r.IntN(len(m.f.Alphabet))]
		} else if o := []rune(other); len(o) > 0 && m.r.IntN(2) == 0 {
			from := m.r.IntN(len(o))
			piece = string(o[from:min(from+1+m.r.IntN(4), len(o))])
		}
		at := m.r.IntN(len(rs) + 1)
		return string(rs[:at]) + piece + string(rs[at:])
	case 2:
		if len(rs) > 1 {
			a, b := m.r.IntN(len(rs)), m.r.IntN(len(rs))
			out := slices.Clone(rs)
			out[a], out[b] = out[b], out[a]
			return string(out)
		}
	case 3:
		from, to := span()
		return string(rs[:to]) + string(rs[from:])
	case 4:
		if other != "" {
			between := []string{"", " ", ",", "-"}[m.r.IntN(4)]
			return s + between + other
		}
	case 5:
		start := strings.IndexAny(s, "0123456789")
		if start >= 0 {
			end := start
			for end < len(s) && s[end] >= '0' && s[end] <= '9' {
				end++
			}
			if n, err := strconv.ParseInt(s[start:end], 10, 64); err == nil {
				n = []int64{n + 1, n - 1, n * 10, 0, n + 1000}[m.r.IntN(5)]
				return s[:start] + strconv.FormatInt(n, 10) + s[end:]
			}
		}
	}
	if len(rs) > 0 {
		return string(rs[:m.r.IntN(len(rs))])
	}
	return marks[m.r.IntN(len(marks))]
}

// mutate is v, a value of the shape s or, where s is nil, of the plain type t,
// changed a little: what it is made of stays what it was. other is a value of
// the same parameter, or nil.
func (m *mixer) mutate(s *Shape, t suggest.Type, v, other rt.Value, depth int) rt.Value {
	if s != nil && s.Kind == ShapePlain {
		s, t = nil, s.Plain
	}
	switch x := v.(type) {
	case *rt.Int:
		n := x.Val
		if o, ok := other.(*rt.Int); ok && m.r.IntN(4) == 0 {
			n = o.Val
		} else {
			n = []int64{n + 1, n - 1, n + int64(m.r.IntN(21)-10), n * 2, -n, 0}[m.r.IntN(6)]
		}
		return within(t, rt.NewInt(n))
	case *rt.String:
		o, _ := other.(*rt.String)
		if o == nil {
			return rt.NewString(m.text(x.Val, ""))
		}
		return rt.NewString(m.text(x.Val, o.Val))
	}
	if depth > maxShapeNesting {
		return v
	}
	if s == nil {
		if list, ok := v.(*rt.List); ok && t.Kind == suggest.List {
			return m.items(list, nil, suggest.Type{Kind: t.Elem}, other, depth)
		}
		return v
	}
	tag, rest := untagged(v)
	switch {
	case tag == recipeNil:
		if other != nil {
			return other
		}
		return v
	case s.Kind == ShapePointer:
		return m.mutate(s.Elem, t, v, other, depth+1)
	case s.Kind == ShapeSlice:
		if list, ok := v.(*rt.List); ok {
			return m.items(list, s.Elem, suggest.Type{}, other, depth)
		}
	case s.Kind == ShapeArray:
		if list, ok := v.(*rt.List); ok && len(list.Items) > 0 {
			out := slices.Clone(list.Items)
			i := m.r.IntN(len(out))
			out[i] = m.mutate(s.Elem, t, out[i], nil, depth+1)
			return rt.NewList(out...)
		}
	case s.Kind == ShapeMap:
		if list, ok := v.(*rt.List); ok && len(list.Items) > 0 {
			out := slices.Clone(list.Items)
			i := m.r.IntN(len(out))
			switch key, value, ok := paired(out[i]); {
			case !ok:
			case m.r.IntN(4) == 0:
				out = slices.Delete(out, i, i+1)
			case m.r.IntN(2) == 0:
				out[i] = pair(m.mutate(s.Key, t, key, nil, depth+1), value)
			default:
				out[i] = pair(key, m.mutate(s.Elem, t, value, nil, depth+1))
			}
			return rt.NewList(out...)
		}
	case s.Kind == ShapeBuilt && s.Raw != nil && tag != recipeMade:
		return m.mutate(s.Raw, t, v, other, depth+1)
	case s.Kind == ShapeBuilt && tag == recipeStruct && len(rest) > 0:
		out := slices.Clone(rest)
		i := m.r.IntN(len(out))
		if key, value, ok := paired(out[i]); ok {
			name, _ := key.(*rt.String)
			for _, f := range s.Fields {
				if name != nil && f.Name == name.Val {
					out[i] = pair(key, m.mutate(f.Shape, t, value, nil, depth+1))
				}
			}
		}
		return tagged(tag, out...)
	case s.Kind == ShapeBuilt && tag == recipeMade && len(rest) > 1:
		if maker, ok := s.maker(rest); ok {
			out := slices.Clone(rest)
			i := m.r.IntN(len(maker.Params))
			out[i+1] = m.mutate(maker.Params[i], t, out[i+1], nil, depth+1)
			return tagged(tag, out...)
		}
	case (s.Kind == ShapeReader || s.Kind == ShapeError || s.Kind == ShapeStringer || s.Kind == ShapeURL) && len(rest) == 1:
		return tagged(tag, m.mutate(nil, suggest.Type{Kind: suggest.String}, rest[0], nil, depth+1))
	}
	return v
}

// maxShapeNesting is how deep a value is changed.
const maxShapeNesting = 6

// items is the list with an item deleted, put in, moved, repeated or changed.
func (m *mixer) items(list *rt.List, s *Shape, t suggest.Type, other rt.Value, depth int) rt.Value {
	out := slices.Clone(list.Items)
	var more []rt.Value
	if o, ok := other.(*rt.List); ok {
		more = o.Items
	}
	if len(out) == 0 {
		return rt.NewList(more...)
	}
	i := m.r.IntN(len(out))
	switch m.r.IntN(5) {
	case 0:
		out = slices.Delete(out, i, i+1)
	case 1:
		out = slices.Insert(out, i, out[m.r.IntN(len(out))])
	case 2:
		j := m.r.IntN(len(out))
		out[i], out[j] = out[j], out[i]
	case 3:
		if len(more) > 0 {
			out = append(out, more[:1+m.r.IntN(len(more))]...)
			break
		}
		fallthrough
	default:
		out[i] = m.mutate(s, t, out[i], nil, depth+1)
	}
	return rt.NewList(out...)
}
