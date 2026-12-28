package rt

import "strings"

// written is what a value that holds others reads as.
func written(v Value) string {
	var b strings.Builder
	writeValue(&b, v)
	return b.String()
}

// writeValue writes v to b as its String does. A value that holds others
// writes them into the same builder: a string made of each value inside another
// would be copied once for every value it is inside, which is a time that grows
// with the square of the depth.
func writeValue(b *strings.Builder, v Value) {
	switch v := v.(type) {
	case *List:
		nested()
		b.WriteByte('[')
		writeElements(b, v.Items)
		b.WriteByte(']')
	case *Tuple:
		// A tuple is written as a list is, element by element, in parentheses:
		// (1, a). A string is not quoted, as in a list.
		nested()
		b.WriteByte('(')
		writeElements(b, v.Elems)
		b.WriteByte(')')
	case *Map:
		nested()
		b.WriteByte('{')
		first := true
		for k, v := range v.All() {
			if !first {
				b.WriteString(", ")
			}
			first = false
			b.WriteString(k)
			b.WriteString(": ")
			writeValue(b, v)
		}
		b.WriteByte('}')
	case *Struct:
		writeStruct(b, v)
	default:
		b.WriteString(v.String())
	}
}

func writeElements(b *strings.Builder, items []Value) {
	for i, item := range items {
		if i > 0 {
			b.WriteString(", ")
		}
		writeValue(b, item)
	}
}

func writeStruct(b *strings.Builder, k *Struct) {
	nested()
	// A variant reads the way it is written: Some(3), None. The predeclared
	// ones are spelled in the program's dialect. A record names its fields.
	open, end, named := "{", "}", true
	if k.Sum != "" {
		open, end, named = "(", ")", false
	}
	b.WriteString(displayName(k.TypeName))
	if !named && len(k.FieldNames) == 0 {
		return
	}
	b.WriteString(open)
	for i, name := range k.FieldNames {
		if i > 0 {
			b.WriteString(", ")
		}
		if named {
			b.WriteString(name)
			b.WriteString(": ")
		}
		writeValue(b, k.Fields[name])
	}
	b.WriteString(end)
}
