package rt

import (
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Decoders, in the way Elm has them: a Decoder says which parts of a value of
// no known type to read, and as what. Nothing here reads anything until Decode
// applies one to a value, and every decoder is pure: it builds a new value and
// leaves the one it was given as it was.
//
// A failure is a string that says where it happened and what was wanted:
//
//	at .users[2].age: expected Int, found String
//
// The place is the path from the value decoded, `.name` for a field and `[i]`
// for a list element counted from 0, and `the top` for the value itself.

// Decoder is a value that reads another value. run takes the value and the
// path to it, and answers what it read, or a failure message that is not
// empty; the message already has the path in it.
type Decoder struct {
	run func(v Value, path string) (Value, string)
}

func (d *Decoder) Type() string   { return "Decoder" }
func (d *Decoder) String() string { return "<" + Word("palate") + ">" }
func (d *Decoder) IsTruthy() bool { return true }

// failure is the message for a value that is not what a decoder wanted.
func failure(path, msg string) string {
	if path == "" {
		path = "the top"
	}
	return "at " + path + ": " + msg
}

// foundName is how a message names the type of a value it found: JSON's null
// is null, and the rest are written in the program's dialect's words.
func foundName(v Value) string {
	switch v := v.(type) {
	case nil, *UnitValue:
		return "null"
	case *Int:
		return Word("int")
	case *Float:
		return Word("float")
	case *String:
		return Word("string")
	case *Bool:
		return Word("bool")
	case *List:
		return Word("litter")
	case *Map:
		return Word("basket")
	default:
		return v.Type()
	}
}

func expected(path, want string, v Value) string {
	return failure(path, "expected "+want+", found "+foundName(v))
}

// The decoders of the four scalar types.
var (
	DecodeInt Value = &Decoder{run: func(v Value, path string) (Value, string) {
		switch x := v.(type) {
		case *Int:
			return NewInt(x.Val), ""
		case *Float:
			// A float is an int when it holds a whole number that an int can:
			// JSON reads every number as a float.
			if x.Val == math.Trunc(x.Val) && x.Val >= -(1<<63) && x.Val < 1<<63 {
				return NewInt(int64(x.Val)), ""
			}
		}
		return nil, expected(path, Word("int"), v)
	}}
	DecodeFloat Value = &Decoder{run: func(v Value, path string) (Value, string) {
		switch x := v.(type) {
		case *Int:
			return NewFloat(float64(x.Val)), ""
		case *Float:
			return NewFloat(x.Val), ""
		}
		return nil, expected(path, Word("float"), v)
	}}
	DecodeString Value = &Decoder{run: func(v Value, path string) (Value, string) {
		if x, ok := v.(*String); ok {
			return NewString(x.Val), ""
		}
		return nil, expected(path, Word("string"), v)
	}}
	DecodeBool Value = &Decoder{run: func(v Value, path string) (Value, string) {
		if x, ok := v.(*Bool); ok {
			return NewBool(x.Val), ""
		}
		return nil, expected(path, Word("bool"), v)
	}}
)

// elemPath is the path to the i-th element of a list at path.
func elemPath(path string, i int) string { return path + "[" + strconv.Itoa(i) + "]" }

// fieldPath is the path to the field of a basket at path.
func fieldPath(path, name string) string { return path + "." + name }

// DecodeList (asList) reads a list, each element with d.
func DecodeList(d Value) Value {
	elem := asDecoder("asList", d)
	return &Decoder{run: func(v Value, path string) (Value, string) {
		l, ok := v.(*List)
		if !ok {
			return nil, expected(path, Word("litter"), v)
		}
		out := make([]Value, len(l.Items))
		for i, item := range l.Items {
			got, msg := elem.run(item, elemPath(path, i))
			if msg != "" {
				return nil, msg
			}
			out[i] = got
		}
		return NewList(out...), ""
	}}
}

// DecodeDict (asDict) reads a basket, each value with d. The keys are
// visited in sorted order, so the failure reported is the same every run.
func DecodeDict(d Value) Value {
	elem := asDecoder("asDict", d)
	return &Decoder{run: func(v Value, path string) (Value, string) {
		m, ok := v.(*Map)
		if !ok {
			return nil, expected(path, Word("basket"), v)
		}
		out := make(map[string]Value, len(m.Items))
		for _, k := range slices.Sorted(maps.Keys(m.Items)) {
			got, msg := elem.run(m.Items[k], fieldPath(path, k))
			if msg != "" {
				return nil, msg
			}
			out[k] = got
		}
		return NewMap(out), ""
	}}
}

// fieldName reads the name a field decoder was given.
func fieldName(builtin string, name Value) string {
	s, f := TryAsString(name)
	if f != nil {
		Defect("Hiss! %s needs a string for the field name, got %s, nya~", builtin, typeNameOf(name))
	}
	return s
}

// Field (field) reads the field of a basket called name, with d. A
// field that is not there is a failure.
func Field(name, d Value) Value {
	key := fieldName("field", name)
	inner := asDecoder("field", d)
	return &Decoder{run: func(v Value, path string) (Value, string) {
		m, ok := v.(*Map)
		if !ok {
			return nil, expected(path, Word("basket"), v)
		}
		item, found := m.Get(key)
		if !found {
			return nil, failure(fieldPath(path, key), "missing field")
		}
		return inner.run(item, fieldPath(path, key))
	}}
}

// OptionalField (optionalField) reads the field of a basket called name, with d, as
// an Option: None when the field is not there or is null, Some of what d read
// when it is. A field that is there and is not what d wanted is a failure.
func OptionalField(name, d Value) Value {
	key := fieldName("optionalField", name)
	inner := asDecoder("optionalField", d)
	return &Decoder{run: func(v Value, path string) (Value, string) {
		m, ok := v.(*Map)
		if !ok {
			return nil, expected(path, Word("basket"), v)
		}
		item, found := m.Get(key)
		if !found || isNull(item) {
			return None(), ""
		}
		got, msg := inner.run(item, fieldPath(path, key))
		if msg != "" {
			return nil, msg
		}
		return Some(got), ""
	}}
}

// isNull reports whether v is what a JSON null or a Go nil arrives as.
func isNull(v Value) bool {
	switch v.(type) {
	case nil, *UnitValue:
		return true
	}
	return false
}

// mapN is DecodeMap and DecodeMap2..8: every decoder reads the same value, in
// order, and the function is called on what they read. The leftmost failure is
// the one reported.
func mapN(builtin string, f Value, ds ...Value) Value {
	decs := make([]*Decoder, len(ds))
	for i, d := range ds {
		decs[i] = asDecoder(builtin, d)
	}
	return &Decoder{run: func(v Value, path string) (Value, string) {
		got := make([]Value, len(decs))
		for i, d := range decs {
			x, msg := d.run(v, path)
			if msg != "" {
				return nil, msg
			}
			got[i] = x
		}
		return Call(f, got...), ""
	}}
}

// DecodeMap (decodeMap) is a decoder that reads with d and gives what f makes of
// it.
func DecodeMap(f, d Value) Value { return mapN("decodeMap", f, d) }

// DecodeMap2 to DecodeMap8 (decodeMap2 .. decodeMap8) read the one value with
// each decoder and give what f makes of everything read, in that order.
func DecodeMap2(f, a, b Value) Value { return mapN("decodeMap2", f, a, b) }
func DecodeMap3(f, a, b, c Value) Value {
	return mapN("decodeMap3", f, a, b, c)
}
func DecodeMap4(f, a, b, c, d Value) Value {
	return mapN("decodeMap4", f, a, b, c, d)
}
func DecodeMap5(f, a, b, c, d, e Value) Value {
	return mapN("decodeMap5", f, a, b, c, d, e)
}
func DecodeMap6(f, a, b, c, d, e, g Value) Value {
	return mapN("decodeMap6", f, a, b, c, d, e, g)
}
func DecodeMap7(f, a, b, c, d, e, g, h Value) Value {
	return mapN("decodeMap7", f, a, b, c, d, e, g, h)
}
func DecodeMap8(f, a, b, c, d, e, g, h, i Value) Value {
	return mapN("decodeMap8", f, a, b, c, d, e, g, h, i)
}

// DecodeAndThen (decodeAndThen) reads with d, then reads the same value, at the same
// path, with the decoder f makes of what d read. A function that makes
// anything else is a defect.
func DecodeAndThen(f, d Value) Value {
	first := asDecoder("decodeAndThen", d)
	return &Decoder{run: func(v Value, path string) (Value, string) {
		x, msg := first.run(v, path)
		if msg != "" {
			return nil, msg
		}
		next, ok := Call(f, x).(*Decoder)
		if !ok {
			Defect("Hiss! %s needs a function that makes a %s, nya~", "decodeAndThen", Word("palate"))
		}
		return next.run(v, path)
	}}
}

// DecodeSucceed (decodeSucceed) is a decoder that reads nothing and gives x.
func DecodeSucceed(x Value) Value {
	return &Decoder{run: func(Value, string) (Value, string) { return x, "" }}
}

// DecodeFail (decodeFail) is a decoder that always fails, with msg and where it
// failed.
func DecodeFail(msg Value) Value {
	text, f := TryAsString(msg)
	if f != nil {
		Defect("Hiss! %s needs a string for the message, got %s, nya~", "decodeFail", typeNameOf(msg))
	}
	return &Decoder{run: func(_ Value, path string) (Value, string) { return nil, failure(path, text) }}
}

// DecodeOneOf (decodeOneOf) reads with the first decoder of the list that can. When
// none can, the failure lists what each said.
func DecodeOneOf(list Value) Value {
	l, f := TryAsList(list)
	if f != nil {
		Defect("Hiss! %s needs a %s of decoders, got %s, nya~", "decodeOneOf", Word("litter"), typeNameOf(list))
	}
	decs := make([]*Decoder, len(l.Items))
	for i, d := range l.Items {
		decs[i] = asDecoder("decodeOneOf", d)
	}
	return &Decoder{run: func(v Value, path string) (Value, string) {
		msgs := make([]string, len(decs))
		for i, d := range decs {
			x, msg := d.run(v, path)
			if msg == "" {
				return x, ""
			}
			msgs[i] = "(" + strconv.Itoa(i+1) + ") " + msg
		}
		out := "none of " + strconv.Itoa(len(decs)) + " decoders matched"
		if len(msgs) > 0 {
			out += ": " + strings.Join(msgs, "; ")
		}
		return nil, out
	}}
}

// asDecoder reads what a builtin was given as a decoder; anything else is a
// defect, the same as any builtin handed the wrong kind of value.
func asDecoder(builtin string, v Value) *Decoder {
	if d, ok := v.(*Decoder); ok {
		return d
	}
	Defect("Hiss! %s needs a %s, got %s, nya~", builtin, Word("palate"), typeNameOf(v))
	return nil
}

// Decode (decode) applies a decoder to a value: Ok of what it read, or Err of
// the message that says where the value was not what the decoder wanted.
func Decode(d, v Value) Value {
	got, msg := asDecoder("decode", d).run(v, "")
	if msg != "" {
		return Err(NewString(msg))
	}
	return Ok(got)
}
