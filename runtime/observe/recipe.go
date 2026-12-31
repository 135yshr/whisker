package observe

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"math/big"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A recipe is a value written in a call that is more than a number, a text or
// a list of them: a text, a Bool, a number as rttesting.EncodeValue writes
// one, [items] for a list, and (word, ...) for the rest, the word saying what
// is made.
type recipe struct {
	// text is a number, true or false as written, or what a quoted text says.
	text   string
	quoted bool
	list   bool
	// tag is the word a tuple is headed by, and items are its other parts, or
	// those of a list.
	tag   string
	items []recipe
}

var errRecipe = errors.New("a recipe that cannot be read")

// parseRecipe reads the recipe at the start of s, and answers what is left.
func parseRecipe(s string) (recipe, string, error) {
	switch {
	case s == "":
		return recipe{}, s, errRecipe
	case s[0] == '"':
		quoted, err := strconv.QuotedPrefix(s)
		if err != nil {
			return recipe{}, s, errRecipe
		}
		text, err := strconv.Unquote(quoted)
		return recipe{text: text, quoted: true}, s[len(quoted):], err
	case s[0] == '[' || s[0] == '(':
		out := recipe{list: s[0] == '['}
		closing := byte(']')
		if !out.list {
			closing = ')'
		}
		rest := s[1:]
		for rest != "" && rest[0] != closing {
			item, left, err := parseRecipe(rest)
			if err != nil {
				return out, s, err
			}
			out.items = append(out.items, item)
			rest = strings.TrimPrefix(strings.TrimPrefix(left, ","), " ")
		}
		if rest == "" {
			return out, s, errRecipe
		}
		if !out.list && len(out.items) > 0 && out.items[0].quoted {
			out.tag, out.items = out.items[0].text, out.items[1:]
		}
		return out, rest[1:], nil
	}
	end := strings.IndexAny(s, ",)] ")
	if end < 0 {
		end = len(s)
	}
	return recipe{text: s[:end]}, s[end:], nil
}

// build makes the value of type t that the token says, or says how that failed.
func build(token string, t reflect.Type, makers map[string]any) (v reflect.Value, why *Obs) {
	r, rest, err := parseRecipe(token)
	if err == nil && rest != "" {
		err = errRecipe
	}
	if err != nil {
		return v, &Obs{Kind: Broken, Text: err.Error()}
	}
	b := &builder{makers: makers}
	defer func() {
		if p := recover(); p != nil {
			why = &Obs{Kind: Unmade, Text: "panic"}
		}
	}()
	v = b.build(r, t)
	return v, b.why
}

type builder struct {
	makers map[string]any
	// why is the first failure.
	why *Obs
}

func (b *builder) fail(kind, text string, t reflect.Type) reflect.Value {
	if b.why == nil {
		b.why = &Obs{Kind: kind, Text: text}
	}
	return reflect.Zero(t)
}

// fit is v as a value of type t.
func (b *builder) fit(v reflect.Value, t reflect.Type) reflect.Value {
	switch {
	case v.Type().AssignableTo(t):
		out := reflect.New(t).Elem()
		out.Set(v)
		return out
	case v.Kind() == reflect.Pointer && v.Type().Elem().AssignableTo(t):
		if v.IsNil() {
			return b.fail(Unmade, "nil", t)
		}
		return v.Elem()
	case t.Kind() == reflect.Pointer && v.Type().AssignableTo(t.Elem()):
		p := reflect.New(t.Elem())
		p.Elem().Set(v)
		return p
	case t.Kind() == reflect.Interface && reflect.PointerTo(v.Type()).AssignableTo(t):
		// Its pointer has the methods asked for.
		p := reflect.New(v.Type())
		p.Elem().Set(v)
		return b.fit(p, t)
	case v.Type().ConvertibleTo(t) && v.Kind() == t.Kind():
		return v.Convert(t)
	}
	return b.fail(Broken, fmt.Sprintf("a %s is not a %s", v.Type(), t), t)
}

func (b *builder) build(r recipe, t reflect.Type) reflect.Value {
	switch {
	case r.tag != "":
		return b.tagged(r, t)
	case t.Kind() == reflect.Pointer:
		p := reflect.New(t.Elem())
		p.Elem().Set(b.build(r, t.Elem()))
		return p
	}
	out := reflect.New(t).Elem()
	switch {
	case r.list:
		switch t.Kind() {
		case reflect.Slice:
			out.Set(reflect.MakeSlice(t, len(r.items), len(r.items)))
			for i, item := range r.items {
				out.Index(i).Set(b.build(item, t.Elem()))
			}
		case reflect.Array:
			for i := range min(len(r.items), t.Len()) {
				out.Index(i).Set(b.build(r.items[i], t.Elem()))
			}
		case reflect.Map:
			out.Set(reflect.MakeMap(t))
			for _, pair := range r.items {
				if len(pair.items) == 2 {
					out.SetMapIndex(b.build(pair.items[0], t.Key()), b.build(pair.items[1], t.Elem()))
				}
			}
		default:
			return b.fail(Broken, "no list is a "+t.String(), t)
		}
		return out
	case r.quoted:
		switch {
		case t.Kind() == reflect.String:
			out.SetString(r.text)
		case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8:
			out.SetBytes([]byte(r.text))
		default:
			return b.fail(Broken, "no text is a "+t.String(), t)
		}
		return out
	}
	var err error
	switch {
	case t.Kind() == reflect.Bool:
		out.SetBool(r.text == "true")
	case out.CanInt():
		var n int64
		n, err = strconv.ParseInt(r.text, 10, 64)
		out.SetInt(n)
	case out.CanUint():
		var n uint64
		if n, err = strconv.ParseUint(r.text, 10, 64); err != nil {
			var i int64
			i, err = strconv.ParseInt(r.text, 10, 64)
			n = uint64(i)
		}
		out.SetUint(n)
	case out.CanFloat():
		var bits uint64
		bits, err = strconv.ParseUint(strings.TrimPrefix(r.text, "~"), 10, 64)
		out.SetFloat(math.Float64frombits(bits))
	default:
		return b.fail(Broken, "no number is a "+t.String(), t)
	}
	if err != nil {
		return b.fail(Broken, err.Error(), t)
	}
	return out
}

// text is what the i-th part of r says.
func text(r recipe, i int) string {
	if i < len(r.items) {
		return r.items[i].text
	}
	return ""
}

func number(r recipe, i int) int64 {
	n, _ := strconv.ParseInt(text(r, i), 10, 64)
	return n
}

// said is the fmt.Stringer of a recipe.
type said string

func (s said) String() string { return string(s) }

func (b *builder) tagged(r recipe, t reflect.Type) reflect.Value {
	of := func(v any) reflect.Value { return b.fit(reflect.ValueOf(v), t) }
	switch r.tag {
	case "nil":
		return reflect.Zero(t)
	case "s":
		if t.Kind() == reflect.Pointer {
			p := reflect.New(t.Elem())
			p.Elem().Set(b.tagged(r, t.Elem()))
			return p
		}
		out := reflect.New(t).Elem()
		if t.Kind() != reflect.Struct {
			return b.fail(Broken, "no fields make a "+t.String(), t)
		}
		for _, pair := range r.items {
			if len(pair.items) != 2 {
				continue
			}
			// A field one version alone has is left out.
			if f := out.FieldByName(pair.items[0].text); f.IsValid() && f.CanSet() {
				f.Set(b.build(pair.items[1], f.Type()))
			}
		}
		return out
	case "m":
		return b.made(r, t)
	case "any":
		if len(r.items) != 2 {
			return b.fail(Broken, errRecipe.Error(), t)
		}
		var v any
		switch item := r.items[1]; text(r, 0) {
		case "int":
			v = int(number(r, 1))
		case "string":
			v = item.text
		case "float":
			v = b.build(item, reflect.TypeFor[float64]()).Float()
		case "bool":
			v = item.text == "true"
		case "list":
			v = b.build(item, reflect.TypeFor[[]any]()).Interface()
		case "map":
			v = b.build(item, reflect.TypeFor[map[string]any]()).Interface()
		}
		if v == nil {
			return reflect.Zero(t)
		}
		return of(v)
	case "fn":
		if t.Kind() != reflect.Func {
			return b.fail(Broken, "no function is a "+t.String(), t)
		}
		return decides(t, number(r, 0))
	case "time":
		switch len(r.items) {
		case 2:
			return of(time.Unix(number(r, 0), number(r, 1)).UTC())
		case 4:
			return of(time.Unix(number(r, 0), number(r, 1)).In(time.FixedZone(text(r, 2), int(number(r, 3)))))
		}
		return of(time.Time{})
	case "utc":
		return of(time.UTC)
	case "url":
		u, err := url.Parse(text(r, 0))
		if err != nil {
			return b.fail(Unmade, "error", t)
		}
		return of(u)
	case "regexp":
		re, err := regexp.Compile(text(r, 0))
		if err != nil {
			return b.fail(Unmade, "error", t)
		}
		return of(re)
	case "big":
		n, ok := new(big.Int).SetString(text(r, 0), 10)
		if !ok {
			n = new(big.Int)
		}
		return of(n)
	case "reader":
		switch t {
		case reflect.TypeFor[*bytes.Buffer]():
			return of(bytes.NewBufferString(text(r, 0)))
		case reflect.TypeFor[*bytes.Reader]():
			return of(bytes.NewReader([]byte(text(r, 0))))
		}
		return of(strings.NewReader(text(r, 0)))
	case "writer":
		return of(new(bytes.Buffer))
	case "error":
		return of(errors.New(text(r, 0)))
	case "stringer":
		return of(said(text(r, 0)))
	case "context":
		return of(context.Background())
	}
	return b.fail(Broken, errRecipe.Error(), t)
}

// made is what the function of makers that r names gives.
func (b *builder) made(r recipe, t reflect.Type) reflect.Value {
	maker, ok := b.makers[text(r, 0)]
	if !ok {
		return b.fail(Broken, "no function "+text(r, 0), t)
	}
	fn := reflect.ValueOf(maker)
	in := b.arguments(fn.Type(), nil, r.items[1:])
	if b.why != nil {
		return reflect.Zero(t)
	}
	out := fn.Call(in)
	if len(out) == 2 && !isNil(out[1]) {
		return b.fail(Unmade, "error", t)
	}
	return b.fit(out[0], t)
}

// arguments are what a function of type ft is given: first, and then what args
// make, a context being the background one.
func (b *builder) arguments(ft reflect.Type, first []reflect.Value, args []recipe) []reflect.Value {
	in := first
	for i := len(first); i < ft.NumIn(); i++ {
		pt := ft.In(i)
		if pt == contextType {
			in = append(in, reflect.ValueOf(context.Background()))
			continue
		}
		if len(args) == 0 {
			break // the one that repeats
		}
		in = append(in, b.build(args[0], pt))
		args = args[1:]
	}
	return in
}

// history makes the calls token lists on recv, or says how that failed. What a
// call gives is left alone, an error too.
func history(token string, recv reflect.Value, makers map[string]any) (why *Obs) {
	calls, rest, err := parseRecipe(token)
	if err != nil || rest != "" || !calls.list {
		return &Obs{Kind: Broken, Text: errRecipe.Error()}
	}
	b := &builder{makers: makers}
	defer func() {
		if recover() != nil {
			why = &Obs{Kind: Unmade, Text: "panic"}
		}
	}()
	for _, c := range calls.items {
		method, ok := makers[text(c, 0)]
		if !ok || len(c.items) == 0 {
			return &Obs{Kind: Broken, Text: "no method " + text(c, 0)}
		}
		fn := reflect.ValueOf(method)
		in := b.arguments(fn.Type(), []reflect.Value{recv}, c.items[1:])
		if b.why != nil {
			return b.why
		}
		fn.Call(in)
	}
	return nil
}

// decides is a function of type t with no side effects: what it gives is told
// by seed and by what it is given, so that it gives the same each time and in
// both versions.
func decides(t reflect.Type, seed int64) reflect.Value {
	return reflect.MakeFunc(t, func(in []reflect.Value) []reflect.Value {
		h := fnv.New64a()
		fmt.Fprint(h, seed)
		e := &encoder{path: map[uintptr]bool{}}
		for _, v := range in {
			n := e.encode(v)
			fmt.Fprint(h, n.Kind, n.Value, n.Parts, ";")
		}
		sum := h.Sum64()
		out := make([]reflect.Value, t.NumOut())
		for i := range out {
			out[i] = answered(t.Out(i), sum>>(8*i))
		}
		return out
	})
}

// answered is a value of type t that sum tells.
func answered(t reflect.Type, sum uint64) reflect.Value {
	out := reflect.New(t).Elem()
	switch {
	case t.Kind() == reflect.Bool:
		out.SetBool(sum&1 == 0)
	case out.CanInt():
		out.SetInt(int64(sum%7) - 3)
	case out.CanUint():
		out.SetUint(sum % 7)
	case out.CanFloat():
		out.SetFloat(float64(int64(sum%7)-3) / 2)
	case t.Kind() == reflect.String:
		out.SetString([]string{"", "a", "b", "A", " ", "ab", "1"}[sum%7])
	case t == errorType:
		if sum%8 == 0 {
			out.Set(reflect.ValueOf(errors.New("error")))
		}
	}
	return out
}
