package compare

import (
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/suggest"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// The values that are more than a number, a text or a list of them are written
// as a recipe, which the program that makes the call follows (see
// observe.Serve): a list for a slice, an array or a map, and a tuple headed by
// one of these words for the rest.
const (
	recipeNil      = "nil"
	recipeStruct   = "s"
	recipeMade     = "m"
	recipeAny      = "any"
	recipeFunc     = "fn"
	recipeTime     = "time"
	recipeUTC      = "utc"
	recipeURL      = "url"
	recipeRegexp   = "regexp"
	recipeBig      = "big"
	recipeReader   = "reader"
	recipeWriter   = "writer"
	recipeError    = "error"
	recipeStringer = "stringer"
	recipeContext  = "context"
)

// The words a seed's recipe is headed by.
const (
	RecipeNil    = recipeNil
	RecipeStruct = recipeStruct
	RecipeMade   = recipeMade
	RecipeAny    = recipeAny
	RecipeTime   = recipeTime
	RecipeURL    = recipeURL
	RecipeRegexp = recipeRegexp
	RecipeReader = recipeReader
	RecipeError  = recipeError
)

// AsMaker starts the name of a maker that gives the value it takes, written
// field by field, as a value of an interface.
const AsMaker = "as "

// Recipe is a recipe headed by the word tag.
func Recipe(tag string, rest ...rt.Value) rt.Value { return tagged(tag, rest...) }

// ShapeKind is the sort of value a Shape makes.
type ShapeKind int

// The sorts of Shape.
const (
	// ShapePlain is a number, a Bool, a text or a list of one of them.
	ShapePlain ShapeKind = iota + 1
	ShapePointer
	ShapeSlice
	ShapeArray
	ShapeMap
	// ShapeBuilt is a value of a type, made by one of Makers or built from Fields.
	ShapeBuilt
	// ShapeAny is a value of an interface that asks for nothing.
	ShapeAny
	// ShapeFunc is a function with no side effects, which decides what it gives by
	// what it is given.
	ShapeFunc
	ShapeTime
	ShapeUTC
	ShapeURL
	ShapeRegexp
	ShapeBigInt
	ShapeReader
	ShapeWriter
	ShapeError
	ShapeStringer
	ShapeContext
	// ShapeHistory is a few calls of the methods in Makers, made on a receiver
	// before the call of the function.
	ShapeHistory
)

// Shape is what a value of a Go type is made as.
type Shape struct {
	Kind ShapeKind
	// Name is the type, as a call shows it.
	Name string
	// Plain is the type of a ShapePlain value.
	Plain suggest.Type
	// Elem is what a Pointer, a Slice, an Array or the values of a Map hold,
	// and Key the keys of a Map.
	Elem, Key *Shape
	// Len is the length of an Array.
	Len int
	// Fields are those of a type whose fields are all exported, which a value
	// is built from where HasFields says so.
	Fields    []Field
	HasFields bool
	// Zero says that the zero value of a type that keeps its state to itself
	// can be written, and is tried.
	Zero bool
	// Makers are the functions of the package that make a value.
	Makers []Maker
	// Raw is what a type that is a slice, a map or a number is written as,
	// which a value of it can be made from without a function.
	Raw *Shape
}

// Field is a field of a struct.
type Field struct {
	Name  string
	Shape *Shape
}

// Maker is a function that makes a value: its name, and what it is given.
type Maker struct {
	Name   string
	Params []*Shape
}

// gen is the generator of recipes of the shape s. The generators of the plain
// values are those of the process at the time it is made.
func (s *Shape) gen() rttesting.Gen {
	plain := map[*Shape]rttesting.Gen{}
	var prepare func(s *Shape)
	prepare = func(s *Shape) {
		if s == nil {
			return
		}
		if s.Kind == ShapePlain {
			if g, ok := rttesting.GenFor(typeName(s.Plain)); ok {
				plain[s] = g
			}
			return
		}
		prepare(s.Elem)
		prepare(s.Key)
		prepare(s.Raw)
		for _, f := range s.Fields {
			prepare(f.Shape)
		}
		for _, m := range s.Makers {
			for _, p := range m.Params {
				prepare(p)
			}
		}
	}
	prepare(s)
	m := &making{plain: plain, text: rttesting.StringGen(), whole: rttesting.IntGen()}
	return rttesting.Gen{
		// Not the name of a generator of a plain value.
		Name:     "go " + s.Name,
		Generate: func(r *rand.Rand, i int) rt.Value { return m.draw(s, r, i) },
		Shrink:   func(v rt.Value) []rt.Value { return m.shrink(s, v) },
	}
}

type making struct {
	plain       map[*Shape]rttesting.Gen
	text, whole rttesting.Gen
}

func tagged(tag string, rest ...rt.Value) rt.Value {
	return rt.NewTuple(append([]rt.Value{rt.NewString(tag)}, rest...)...)
}

// untagged is the word a recipe is headed by, and the rest of it.
func untagged(v rt.Value) (tag string, rest []rt.Value) {
	t, ok := v.(*rt.Tuple)
	if !ok || len(t.Elems) == 0 {
		return "", nil
	}
	head, ok := t.Elems[0].(*rt.String)
	if !ok {
		return "", nil
	}
	return head.Val, t.Elems[1:]
}

// pair is a key and its value, or a field's name and its value: a list, which
// no word heads.
func pair(key, value rt.Value) rt.Value { return rt.NewList(key, value) }

func paired(v rt.Value) (key, value rt.Value, ok bool) {
	l, ok := v.(*rt.List)
	if !ok || len(l.Items) != 2 {
		return nil, nil, false
	}
	return l.Items[0], l.Items[1], true
}

// few is how many parts a value made has: most often none, one or two.
func few(r *rand.Rand) int {
	return []int{0, 1, 1, 2, 2, 3, 4, 6}[r.IntN(8)]
}

// part is the i-th input of a part: now and then one of its edge values.
func part(r *rand.Rand) int {
	if r.IntN(3) == 0 {
		return r.IntN(8)
	}
	return 1 << 20
}

func (m *making) string(r *rand.Rand) rt.Value { return m.text.Generate(r, part(r)) }

func (m *making) int(r *rand.Rand) rt.Value { return m.whole.Generate(r, part(r)) }

// draw makes a recipe of s for the i-th input of a run: the first have nothing
// in them.
func (m *making) draw(s *Shape, r *rand.Rand, i int) rt.Value {
	switch s.Kind {
	case ShapePlain:
		g := m.plain[s]
		return within(s.Plain, g.Generate(r, i))
	case ShapePointer:
		if i == 0 || r.IntN(8) == 0 {
			return tagged(recipeNil)
		}
		return m.draw(s.Elem, r, part(r))
	case ShapeSlice:
		if i == 0 {
			return tagged(recipeNil)
		}
		if i == 1 {
			return rt.NewList()
		}
		var items []rt.Value
		for range few(r) {
			items = append(items, m.draw(s.Elem, r, part(r)))
		}
		return rt.NewList(items...)
	case ShapeArray:
		items := make([]rt.Value, s.Len)
		for n := range items {
			items[n] = m.draw(s.Elem, r, part(r))
		}
		return rt.NewList(items...)
	case ShapeMap:
		if i == 0 {
			return tagged(recipeNil)
		}
		var items []rt.Value
		if i > 1 {
			for range few(r) {
				items = append(items, pair(m.draw(s.Key, r, part(r)), m.draw(s.Elem, r, part(r))))
			}
		}
		return rt.NewList(items...)
	case ShapeBuilt:
		if s.Zero && (i == 0 || r.IntN(8) == 0 || len(s.Makers) == 0) {
			return tagged(recipeStruct)
		}
		// What the package makes is what it is given in use, so it comes more
		// often than what is built field by field.
		if len(s.Makers) > 0 && (!s.HasFields && s.Raw == nil || r.IntN(4) != 0) {
			maker := s.Makers[r.IntN(len(s.Makers))]
			rest := []rt.Value{rt.NewString(maker.Name)}
			for _, p := range maker.Params {
				rest = append(rest, m.draw(p, r, i))
			}
			return tagged(recipeMade, rest...)
		}
		if s.Raw != nil {
			return m.draw(s.Raw, r, i)
		}
		var fields []rt.Value
		for _, f := range s.Fields {
			// Most fields of a value in use are left as they start.
			if i == 0 || r.IntN(3) == 0 {
				continue
			}
			fields = append(fields, pair(rt.NewString(f.Name), m.draw(f.Shape, r, part(r))))
		}
		return tagged(recipeStruct, fields...)
	case ShapeAny:
		return m.any(r, i, 0)
	case ShapeFunc:
		return tagged(recipeFunc, rt.NewInt(int64(r.IntN(1000))))
	case ShapeTime:
		if i == 0 {
			return tagged(recipeTime)
		}
		at := []rt.Value{rt.NewInt(r.Int64N(4e9) - 1e9), rt.NewInt(int64(r.IntN(2)) * r.Int64N(1e9))}
		if r.IntN(3) == 0 {
			// In a zone of its own: a name a zone may have, and seconds east of UTC.
			at = append(at, rt.NewString(zoneNames[r.IntN(len(zoneNames))]), rt.NewInt(int64(r.IntN(29)-14)*1800+int64(r.IntN(2))*int64(r.IntN(3600))))
		}
		return tagged(recipeTime, at...)
	case ShapeUTC:
		return tagged(recipeUTC)
	case ShapeURL:
		if r.IntN(3) != 0 {
			url := urls[r.IntN(len(urls))]
			// A mark written twice, as dots and slashes are by mistake.
			for range r.IntN(3) {
				if at := marksIn(url); len(at) > 0 {
					n := at[r.IntN(len(at))]
					url = url[:n+1] + url[n:]
				}
			}
			return tagged(recipeURL, rt.NewString(url))
		}
		return tagged(recipeURL, m.string(r))
	case ShapeRegexp:
		patterns := []string{"", "a", "a*", ".", "[0-9]+", "^x$", "(a|b)+"}
		return tagged(recipeRegexp, rt.NewString(patterns[r.IntN(len(patterns))]))
	case ShapeBigInt:
		if r.IntN(3) == 0 {
			return tagged(recipeBig, rt.NewString(edgeNumbers[r.IntN(len(edgeNumbers))]))
		}
		return tagged(recipeBig, m.int(r))
	case ShapeReader:
		return tagged(recipeReader, m.string(r))
	case ShapeWriter:
		return tagged(recipeWriter)
	case ShapeError:
		if i == 0 || r.IntN(4) == 0 {
			return tagged(recipeNil)
		}
		return tagged(recipeError, m.string(r))
	case ShapeStringer:
		return tagged(recipeStringer, m.string(r))
	case ShapeContext:
		return tagged(recipeContext)
	case ShapeHistory:
		// Most receivers are as they are made.
		var calls []rt.Value
		if i > 1 && r.IntN(2) == 0 {
			for range 1 + r.IntN(3) {
				method := s.Makers[r.IntN(len(s.Makers))]
				rest := []rt.Value{rt.NewString(method.Name)}
				for _, p := range method.Params {
					rest = append(rest, m.draw(p, r, part(r)))
				}
				calls = append(calls, tagged(recipeMade, rest...))
			}
		}
		return rt.NewList(calls...)
	}
	return tagged(recipeNil)
}

// any is a value of an interface that asks for nothing: a plain one, or a list
// or a map of them.
func (m *making) any(r *rand.Rand, i, depth int) rt.Value {
	if i == 0 {
		return tagged(recipeNil)
	}
	kinds := 7
	if depth > 1 {
		kinds = 5
	}
	switch r.IntN(kinds) {
	case 0:
		return tagged(recipeAny, rt.NewString("int"), m.int(r))
	case 1:
		return tagged(recipeAny, rt.NewString("string"), m.string(r))
	case 2:
		return tagged(recipeAny, rt.NewString("float"), rt.NewFloat(float64(r.IntN(2001)-1000)/8))
	case 3:
		return tagged(recipeAny, rt.NewString("bool"), rt.NewBool(r.IntN(2) == 0))
	case 4:
		return tagged(recipeNil)
	case 5:
		var items []rt.Value
		for range few(r) {
			items = append(items, m.any(r, 1, depth+1))
		}
		return tagged(recipeAny, rt.NewString("list"), rt.NewList(items...))
	}
	var items []rt.Value
	for range few(r) {
		items = append(items, pair(m.string(r), m.any(r, 1, depth+1)))
	}
	return tagged(recipeAny, rt.NewString("map"), rt.NewList(items...))
}

// within is v as a number that the Go type t holds.
func within(t suggest.Type, v rt.Value) rt.Value {
	n, ok := v.(*rt.Int)
	if !ok || t.Bits == 0 || t.Bits >= 64 {
		return v
	}
	cut := n.Val << (64 - t.Bits)
	if t.Unsigned {
		return rt.NewInt(int64(uint64(cut) >> (64 - t.Bits)))
	}
	return rt.NewInt(cut >> (64 - t.Bits))
}

// shrink lists recipes of s simpler than v, the simplest first.
func (m *making) shrink(s *Shape, v rt.Value) []rt.Value {
	tag, rest := untagged(v)
	if tag == recipeNil {
		return nil
	}
	// each gives v with one of items made simpler, as put gives it back.
	var out []rt.Value
	each := func(items []rt.Value, shape func(int) *Shape, put func([]rt.Value) rt.Value) {
		for n := range items {
			at := shape(n)
			if at == nil {
				continue
			}
			for _, c := range m.shrink(at, items[n]) {
				less := slices.Clone(items)
				less[n] = c
				out = append(out, put(less))
			}
		}
	}
	switch s.Kind {
	case ShapePlain:
		g := m.plain[s]
		for _, c := range g.Shrink(v) {
			out = append(out, within(s.Plain, c))
		}
	case ShapePointer:
		out = append(out, tagged(recipeNil))
		out = append(out, m.shrink(s.Elem, v)...)
	case ShapeSlice, ShapeArray, ShapeMap:
		list, ok := v.(*rt.List)
		if !ok {
			return nil
		}
		if s.Kind != ShapeArray {
			out = append(out, tagged(recipeNil))
			if len(list.Items) > 0 {
				out = append(out, rt.NewList())
			}
			for n := range list.Items {
				out = append(out, rt.NewList(slices.Delete(slices.Clone(list.Items), n, n+1)...))
			}
		}
		if s.Kind != ShapeMap {
			each(list.Items, func(int) *Shape { return s.Elem }, func(l []rt.Value) rt.Value { return rt.NewList(l...) })
		}
	case ShapeBuilt:
		if s.Raw != nil && tag != recipeMade {
			return m.shrink(s.Raw, v)
		}
		if tag == recipeStruct {
			for n := range rest {
				out = append(out, tagged(tag, slices.Delete(slices.Clone(rest), n, n+1)...))
			}
			for n, field := range rest {
				key, value, ok := paired(field)
				if !ok {
					continue
				}
				name := key.(*rt.String).Val
				at := slices.IndexFunc(s.Fields, func(f Field) bool { return f.Name == name })
				if at < 0 {
					continue
				}
				for _, c := range m.shrink(s.Fields[at].Shape, value) {
					less := slices.Clone(rest)
					less[n] = pair(key, c)
					out = append(out, tagged(tag, less...))
				}
			}
			break
		}
		if maker, ok := s.maker(rest); ok {
			each(rest[1:], func(n int) *Shape { return maker.Params[n] }, func(args []rt.Value) rt.Value {
				return tagged(tag, append([]rt.Value{rest[0]}, args...)...)
			})
		}
	case ShapeAny:
		out = append(out, tagged(recipeNil))
	case ShapeHistory:
		list, ok := v.(*rt.List)
		if !ok {
			return nil
		}
		if len(list.Items) > 0 {
			out = append(out, rt.NewList())
		}
		for n, call := range list.Items {
			out = append(out, rt.NewList(slices.Delete(slices.Clone(list.Items), n, n+1)...))
			_, of := untagged(call)
			method, ok := s.maker(of)
			if !ok {
				continue
			}
			each(of[1:], func(i int) *Shape { return method.Params[i] }, func(args []rt.Value) rt.Value {
				calls := slices.Clone(list.Items)
				calls[n] = tagged(recipeMade, append([]rt.Value{of[0]}, args...)...)
				return rt.NewList(calls...)
			})
		}
	case ShapeReader, ShapeError, ShapeStringer, ShapeURL:
		if len(rest) == 1 {
			for _, c := range m.text.Shrink(rest[0]) {
				out = append(out, tagged(tag, c))
			}
		}
	}
	return out
}

// maker is the maker the rest of a recipe names.
func (s *Shape) maker(rest []rt.Value) (Maker, bool) {
	if len(rest) == 0 {
		return Maker{}, false
	}
	name, ok := rest[0].(*rt.String)
	at := -1
	if ok {
		at = slices.IndexFunc(s.Makers, func(m Maker) bool { return m.Name == name.Val })
	}
	if at < 0 || len(s.Makers[at].Params) != len(rest)-1 {
		return Maker{}, false
	}
	return s.Makers[at], true
}

// written is the value the recipe v of s makes, as Go writes it, more or less.
func (s *Shape) written(v rt.Value) string {
	tag, rest := untagged(v)
	all := func(items []rt.Value, shape func(int) *Shape) string {
		out := make([]string, len(items))
		for n, item := range items {
			out[n] = shape(n).written(item)
		}
		return strings.Join(out, ", ")
	}
	text := func() string {
		if len(rest) == 0 {
			return ""
		}
		return rttesting.Shown(rest[0])
	}
	switch {
	case tag == recipeNil:
		return "nil"
	case s.Kind == ShapePointer:
		// A reader or a writer is written as the pointer it is.
		if s.Elem.Kind == ShapeReader || s.Elem.Kind == ShapeWriter {
			return s.Elem.written(v)
		}
		return "&" + s.Elem.written(v)
	}
	switch s.Kind {
	case ShapePlain:
		if s.Name != "" {
			return s.Name + "(" + rttesting.Shown(v) + ")"
		}
		return rttesting.Shown(v)
	case ShapeSlice, ShapeArray:
		if list, ok := v.(*rt.List); ok {
			return s.Name + "{" + all(list.Items, func(int) *Shape { return s.Elem }) + "}"
		}
	case ShapeMap:
		if list, ok := v.(*rt.List); ok {
			out := make([]string, 0, len(list.Items))
			for _, item := range list.Items {
				if key, value, ok := paired(item); ok {
					out = append(out, s.Key.written(key)+": "+s.Elem.written(value))
				}
			}
			return s.Name + "{" + strings.Join(out, ", ") + "}"
		}
	case ShapeBuilt:
		if maker, ok := s.maker(rest); ok && tag == recipeMade {
			// A value of a type that has the methods is written as itself.
			if typ, as := strings.CutPrefix(maker.Name, AsMaker); as && len(rest) == 2 {
				if strings.HasPrefix(typ, "*") {
					return "&" + maker.Params[0].written(rest[1])
				}
				return maker.Params[0].written(rest[1])
			}
			return maker.Name + "(" + all(rest[1:], func(n int) *Shape { return maker.Params[n] }) + ")"
		}
		if s.Raw != nil {
			return s.Raw.written(v)
		}
		var fields []string
		for _, field := range rest {
			key, value, ok := paired(field)
			if !ok {
				continue
			}
			name := key.(*rt.String).Val
			if at := slices.IndexFunc(s.Fields, func(f Field) bool { return f.Name == name }); at >= 0 {
				fields = append(fields, name+": "+s.Fields[at].Shape.written(value))
			}
		}
		return s.Name + "{" + strings.Join(fields, ", ") + "}"
	case ShapeAny:
		return writtenAny(v)
	case ShapeFunc:
		return "func#" + text()
	case ShapeTime:
		if len(rest) == 4 {
			return "time.Unix(" + rttesting.Shown(rest[0]) + ", " + rttesting.Shown(rest[1]) + ").In(time.FixedZone(" + rttesting.Shown(rest[2]) + ", " + rttesting.Shown(rest[3]) + "))"
		}
		if len(rest) == 2 {
			return "time.Unix(" + rttesting.Shown(rest[0]) + ", " + rttesting.Shown(rest[1]) + ")"
		}
		return "time.Time{}"
	case ShapeUTC:
		return "time.UTC"
	case ShapeURL:
		return "url.Parse(" + text() + ")"
	case ShapeRegexp:
		return "regexp.MustCompile(" + text() + ")"
	case ShapeBigInt:
		if len(rest) == 1 {
			if digits, ok := rest[0].(*rt.String); ok {
				return "bigInt(" + rttesting.Shown(digits) + ")"
			}
		}
		return "big.NewInt(" + text() + ")"
	case ShapeReader:
		switch {
		case strings.HasSuffix(s.Name, "bytes.Buffer"):
			return "bytes.NewBufferString(" + text() + ")"
		case strings.HasSuffix(s.Name, "bytes.Reader"):
			return "bytes.NewReader([]byte(" + text() + "))"
		}
		return "strings.NewReader(" + text() + ")"
	case ShapeWriter:
		return "new(bytes.Buffer)"
	case ShapeError:
		return "errors.New(" + text() + ")"
	case ShapeStringer:
		return "stringer(" + text() + ")"
	case ShapeContext:
		return "context.Background()"
	case ShapeHistory:
		out := ""
		if list, ok := v.(*rt.List); ok {
			for _, call := range list.Items {
				_, rest := untagged(call)
				if method, ok := s.maker(rest); ok {
					out += method.Name + "(" + all(rest[1:], func(n int) *Shape { return method.Params[n] }) + ")"
				}
			}
		}
		return out
	}
	return rttesting.Shown(v)
}

func writtenAny(v rt.Value) string {
	tag, rest := untagged(v)
	if tag != recipeAny || len(rest) != 2 {
		return "nil"
	}
	kind := rest[0].(*rt.String).Val
	list, _ := rest[1].(*rt.List)
	switch kind {
	case "list":
		out := make([]string, len(list.Items))
		for i, item := range list.Items {
			out[i] = writtenAny(item)
		}
		return "[]any{" + strings.Join(out, ", ") + "}"
	case "map":
		var out []string
		for _, item := range list.Items {
			if key, value, ok := paired(item); ok {
				out = append(out, rttesting.Shown(key)+": "+writtenAny(value))
			}
		}
		return "map[string]any{" + strings.Join(out, ", ") + "}"
	case "float":
		return "float64(" + rttesting.Shown(rest[1]) + ")"
	}
	return rttesting.Shown(rest[1])
}

// edgeNumbers are whole numbers at and beside the widths numbers are read into,
// which no number of the language reaches past 64 bits.
var edgeNumbers = []string{
	"2147483647", "2147483648", "-2147483649", "4294967295", "4294967296",
	"9223372036854775807", "9223372036854775808", "-9223372036854775809",
	"18446744073709551615", "18446744073709551616", "-18446744073709551616",
	"340282366920938463463374607431768211456", "100000000000000000000000000000",
}

// NumberTexts are texts that a reader of numbers is likely to get wrong: past a
// width, and small ones that round to zero.
var NumberTexts = append([]string{"-0", "-0.0", "-0.001", "-0.0000001", "0.5", "-0.5", "1e400", "9223372036854775808.5"}, edgeNumbers...)

// zoneNames are names time zones have: letters, numbers as many zones are
// named, one letter, and none.
var zoneNames = []string{"", "UTC", "GMT", "JST", "CET", "A", "z", "+09", "-03", "+0530", "-00", "UTC+9", "Local", "a/b c"}

// urls have the parts what reads a URL treats by themselves.
var urls = []string{
	"", "http://example.com", "https://user@example.com:8080/a/b?c=d#e", "/a b", "file:///x", "//host",
	"HTTP://User@Www.Example.COM.:80/A/./b/../c/?z=1&a=2&a=1#", "https://[::1]:443/%7ea%2fb?q=%20+x", "http://127.0.0.1/index.html",
}

// marksIn are where the ASCII punctuation of s is.
func marksIn(s string) (at []int) {
	for n := range len(s) {
		if strings.IndexByte(".,/:?&=#@-_%+;", s[n]) >= 0 {
			at = append(at, n)
		}
	}
	return at
}
