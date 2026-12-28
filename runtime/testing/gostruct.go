package rttesting

import (
	"math/rand/v2"
	"reflect"

	"github.com/135yshr/whisker/runtime/rt"
)

// GoStruct describes a struct type a Go package declares, by the name name, so
// that values of it can be generated: every field has to be exported, since one
// that is not holds something only its package knows how to set, and of a type
// made of numbers, texts, bools, slices and structs. A type that is not so has
// no generator.
func GoStruct[T any](name string) TypeDecl {
	return TypeDecl{Name: name, goType: reflect.TypeFor[T]()}
}

// goGen makes values of a Go type.
type goGen struct {
	edges    int
	generate func(r *rand.Rand, i int) reflect.Value
	shrink   func(v reflect.Value) []reflect.Value
}

// goRecord fills in g as the generator of the values of the Go struct t, as a
// program reads them.
func goRecord(g *Gen, t reflect.Type) bool {
	if t.Kind() != reflect.Struct {
		return false
	}
	gg, ok := goGenOf(t, MaxDepth)
	if !ok {
		return false
	}
	g.Edges = gg.edges
	g.Generate = func(r *rand.Rand, i int) rt.Value { return rt.FromGo(gg.generate(r, i).Interface()) }
	g.Shrink = func(v rt.Value) []rt.Value {
		from, ok := goStructOf(v)
		if !ok || from.Type() != t {
			return nil
		}
		var out []rt.Value
		for _, c := range gg.shrink(from) {
			out = append(out, rt.FromGo(c.Interface()))
		}
		return out
	}
	return true
}

// goStructOf is the Go struct v was read from, if it was from one.
func goStructOf(v rt.Value) (reflect.Value, bool) {
	m, ok := v.(*rt.Map)
	if !ok || m.Origin() == nil {
		return reflect.Value{}, false
	}
	from := reflect.ValueOf(m.Origin())
	return from, from.Kind() == reflect.Struct
}

// like is v made much as of is: of itself, or for two structs of one Go type, v
// with most of the fields of of. What compares two values turns on where they
// are the same, which two made apart seldom are.
func like(r *rand.Rand, of, v rt.Value) rt.Value {
	a, okA := goStructOf(of)
	b, okB := goStructOf(v)
	if !okA || !okB || a.Type() != b.Type() {
		return of
	}
	next := reflect.New(b.Type()).Elem()
	next.Set(b)
	for i := range next.NumField() {
		if r.IntN(4) != 0 {
			next.Field(i).Set(a.Field(i))
		}
	}
	return rt.FromGo(next.Interface())
}

func goGenOf(t reflect.Type, depth int) (goGen, bool) {
	// scalar makes a t from what of makes, set by set and read back by get.
	scalar := func(of Gen, set func(to reflect.Value, v rt.Value), get func(reflect.Value) rt.Value) (goGen, bool) {
		conv := func(v rt.Value) reflect.Value {
			to := reflect.New(t).Elem()
			set(to, v)
			return to
		}
		return goGen{
			edges:    of.Edges,
			generate: func(r *rand.Rand, i int) reflect.Value { return conv(of.Generate(r, i)) },
			shrink: func(v reflect.Value) []reflect.Value {
				var out []reflect.Value
				for _, c := range of.Shrink(get(v)) {
					out = append(out, conv(c))
				}
				return out
			},
		}, true
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return scalar(IntGen(), func(to reflect.Value, v rt.Value) { to.SetInt(v.(*rt.Int).Val) },
			func(v reflect.Value) rt.Value { return rt.NewInt(v.Int()) })
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return scalar(UIntGen(), func(to reflect.Value, v rt.Value) { to.SetUint(v.(*rt.UInt).Val) },
			func(v reflect.Value) rt.Value { return rt.NewUInt(v.Uint()) })
	case reflect.Float32, reflect.Float64:
		return scalar(FloatGen(), func(to reflect.Value, v rt.Value) { to.SetFloat(v.(*rt.Float).Val) },
			func(v reflect.Value) rt.Value { return rt.NewFloat(v.Float()) })
	case reflect.Bool:
		return scalar(BoolGen(), func(to reflect.Value, v rt.Value) { to.SetBool(v.(*rt.Bool).Val) },
			func(v reflect.Value) rt.Value { return rt.NewBool(v.Bool()) })
	case reflect.String:
		return scalar(StringGen(), func(to reflect.Value, v rt.Value) { to.SetString(v.(*rt.String).Val) },
			func(v reflect.Value) rt.Value { return rt.NewString(v.String()) })
	case reflect.Slice:
		if depth > 0 {
			return goSliceGen(t, depth)
		}
	case reflect.Struct:
		if depth > 0 {
			return goStructGen(t, depth)
		}
	}
	return goGen{}, false
}

func goSliceGen(t reflect.Type, depth int) (goGen, bool) {
	elem, ok := goGenOf(t.Elem(), depth-1)
	if !ok {
		return goGen{}, false
	}
	return goGen{
		edges: 1,
		generate: func(r *rand.Rand, i int) reflect.Value {
			s := reflect.Zero(t)
			if i == 0 {
				return s
			}
			for j := range r.IntN(maxPieces + 1) {
				s = reflect.Append(s, elem.generate(r, edgeSkip+j))
			}
			return s
		},
		shrink: func(v reflect.Value) []reflect.Value {
			if v.Len() == 0 {
				return nil
			}
			out := []reflect.Value{reflect.Zero(t)}
			for j := range v.Len() {
				// A new slice each time: one that shares the elements of v
				// would change with it.
				without := reflect.MakeSlice(t, 0, v.Len())
				without = reflect.AppendSlice(without, v.Slice(0, j))
				out = append(out, reflect.AppendSlice(without, v.Slice(j+1, v.Len())))
			}
			for j := range v.Len() {
				for _, c := range elem.shrink(v.Index(j)) {
					next := reflect.AppendSlice(reflect.MakeSlice(t, 0, v.Len()), v)
					next.Index(j).Set(c)
					out = append(out, next)
				}
			}
			return out
		},
	}, true
}

func goStructGen(t reflect.Type, depth int) (goGen, bool) {
	fields := make([]goGen, t.NumField())
	edges := 0
	for i := range fields {
		f := t.Field(i)
		if !f.IsExported() {
			return goGen{}, false
		}
		var ok bool
		if fields[i], ok = goGenOf(f.Type, depth-1); !ok {
			return goGen{}, false
		}
		edges = max(edges, fields[i].edges)
	}
	return goGen{
		edges: edges,
		generate: func(r *rand.Rand, i int) reflect.Value {
			v := reflect.New(t).Elem()
			for j, f := range fields {
				v.Field(j).Set(f.generate(r, i+j))
			}
			return v
		},
		shrink: func(v reflect.Value) []reflect.Value {
			var out []reflect.Value
			for j, f := range fields {
				for _, c := range f.shrink(v.Field(j)) {
					next := reflect.New(t).Elem()
					next.Set(v)
					next.Field(j).Set(c)
					out = append(out, next)
				}
			}
			return out
		},
	}, true
}
