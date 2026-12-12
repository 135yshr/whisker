package types

import "strings"

// RuneShape says where a Rune sits in a type that came from Go, in the words
// runtime/rt.Runes reads: r for a rune, [s] for a list, (s,s) for a tuple,
// O(s) for an Option and R(s) for a Result, and _ for what holds none. It is
// empty when the type holds no Rune at all, so there is nothing to do.
//
// Reflection cannot tell a Go rune from an int32, so a value that came from
// Go is made a Rune by this shape, in a compiled program and in the
// interpreter alike.
func RuneShape(t Type) string {
	s := runeShape(t)
	if !strings.Contains(s, "r") {
		return ""
	}
	return s
}

func runeShape(t Type) string {
	if t == nil {
		return "_"
	}
	switch t := Peel(t).(type) {
	case RuneType:
		return "r"
	case ListType:
		if e := runeShape(t.Elem); strings.Contains(e, "r") {
			return "[" + e + "]"
		}
	case TupleType:
		parts := make([]string, len(t.Elems))
		hasRune := false
		for i, e := range t.Elems {
			parts[i] = runeShape(e)
			hasRune = hasRune || strings.Contains(parts[i], "r")
		}
		if hasRune {
			return "(" + strings.Join(parts, ",") + ")"
		}
	case SumType:
		if len(t.Args) == 0 {
			return "_"
		}
		e := runeShape(t.Args[0])
		if !strings.Contains(e, "r") {
			return "_"
		}
		switch t.Name {
		case "__Option":
			return "O(" + e + ")"
		case "__Result":
			return "R(" + e + ")"
		}
	}
	return "_"
}
