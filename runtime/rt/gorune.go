package rt

import "strings"

// Runes makes a Rune of what a Go call or member answered where the program's
// types say Go gave a rune.
//
// The bridge reads Go values by reflection, and reflection cannot tell a rune
// from an int32: both come back as an Int. The checker can, since it reads the
// types Go declares. It writes the shape of the type, and the generated
// program and the interpreter both call this with it, so that a compiled
// program and the playground read the same Go value the same way.
//
// A shape is one of
//
//	r        a rune
//	[s]      a list or slice of s
//	(s,s)    a tuple
//	O(s)     an Option of s
//	R(s)     a Result of s
//	_        anything else, left as it is
//
// A Go rune that is not a code point is a defect, since no Rune holds it.
func Runes(v Value, shape string) Value {
	out, _ := retype(v, shape)
	return out
}

// retype applies the shape that starts shape to v, and returns what is left of
// shape after it.
func retype(v Value, shape string) (out Value, rest string) {
	if shape == "" {
		return v, ""
	}
	switch shape[0] {
	case 'r':
		if n, ok := v.(*Int); ok {
			if !ValidRune(n.Val) {
				Defect("error: Go gave %#x as a rune, which is not a code point", n.Val)
			}
			return NewRune(rune(n.Val)), shape[1:]
		}
		return v, shape[1:]
	case '[':
		inner := shape[1:]
		rest := skipShape(inner)
		l, ok := v.(*List)
		if !ok {
			return v, rest[1:]
		}
		items := make([]Value, len(l.Items))
		for i, it := range l.Items {
			items[i], _ = retype(it, inner)
		}
		return NewList(items...), rest[1:]
	case '(':
		rest := shape[1:]
		t, ok := v.(*Tuple)
		var elems []Value
		for i := 0; rest != "" && rest[0] != ')'; i++ {
			var e Value
			if ok && i < len(t.Elems) {
				e, rest = retype(t.Elems[i], rest)
				elems = append(elems, e)
			} else {
				rest = skipShape(rest)
			}
			if rest != "" && rest[0] == ',' {
				rest = rest[1:]
			}
		}
		if !ok {
			return v, rest[1:]
		}
		return NewTuple(elems...), rest[1:]
	case 'O', 'R':
		inner := shape[2:]
		rest := skipShape(inner)
		k, ok := v.(*Struct)
		if !ok || len(k.FieldNames) != 1 || k.Sum == "" {
			return v, rest[1:]
		}
		isSome := shape[0] == 'O' && k.Sum == SumOption && k.TypeName == VariantSome
		isOk := shape[0] == 'R' && k.Sum == SumResult && k.TypeName == VariantOk
		if !isSome && !isOk {
			return v, rest[1:]
		}
		got, _ := retype(k.Fields[k.FieldNames[0]], inner)
		if isSome {
			return Some(got), rest[1:]
		}
		return Ok(got), rest[1:]
	}
	return v, shape[1:]
}

// skipShape returns what follows the first shape in s.
func skipShape(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '[':
		return skipShape(s[1:])[1:]
	case 'O', 'R':
		return skipShape(s[2:])[1:]
	case '(':
		rest := s[1:]
		for rest != "" && rest[0] != ')' {
			rest = skipShape(rest)
			rest = strings.TrimPrefix(rest, ",")
		}
		return rest[1:]
	}
	return s[1:]
}
