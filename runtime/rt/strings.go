package rt

import "strings"

// requireString returns the value as a Go string, or a defect if it is not a
// String. A failure is not a String: it has to be handled before it is used.
func requireString(name, what string, v Value) string {
	s, ok := v.(*String)
	if !ok {
		typeName := "Unit"
		if v != nil {
			typeName = v.Type()
		}
		Defectf("error: %s requires a String %s, got %s", name, what, typeName)
	}
	return s.Val
}

// ToBytes returns the bytes of s as a List of Ints, each 0 to 255, in order. A
// String is a sequence of bytes, valid UTF-8 or not, and none is changed.
func ToBytes(s Value) Value {
	str := requireString("toBytes", "argument", s)
	items := make([]Value, len(str))
	for i := 0; i < len(str); i++ {
		items[i] = NewInt(int64(str[i]))
	}
	return NewList(items...)
}

// Contains reports whether s contains sub, as a Bool.
func Contains(s, sub Value) Value {
	str := requireString("contains", "haystack", s)
	needle := requireString("contains", "needle", sub)
	return NewBool(strings.Contains(str, needle))
}

// IndexOf returns the position of the first occurrence of sub in s, or -1 when it
// does not occur.
//
// The position counts characters, not bytes, so that it can be handed straight
// to Slice — the two would otherwise disagree on multi-byte text.
func IndexOf(s, sub Value) Value {
	str := requireString("indexOf", "haystack", s)
	needle := requireString("indexOf", "needle", sub)
	before, _, ok := strings.Cut(str, needle)
	if !ok {
		return NewInt(-1)
	}
	return NewInt(int64(len([]rune(before))))
}

// Split splits s around each occurrence of sep, returning a List of the pieces.
// An empty separator splits s into its individual characters.
func Split(s, sep Value) Value {
	str := requireString("split", "value", s)
	separator := requireString("split", "separator", sep)
	parts := strings.Split(str, separator)
	elems := make([]Value, len(parts))
	for i, p := range parts {
		elems[i] = NewString(p)
	}
	return NewList(elems...)
}

// Join concatenates the elements of a List into a single string, separated by
// sep. It is the inverse of Split.
func Join(list, sep Value) Value {
	l := requireList("join", list)
	separator := requireString("join", "separator", sep)
	parts := make([]string, 0, l.Len())
	for v := range l.Iter() {
		s := requireString("join", "element", v)
		parts = append(parts, s)
	}
	return NewString(strings.Join(parts, separator))
}

// Slice returns the substring of s from start up to but not including end,
// counted in characters rather than bytes so that multi-byte text behaves the
// way it reads. A negative index counts back from the end; the range is
// clamped to the bounds of s, and an inverted range yields "".
func Slice(s, start, end Value) Value {
	str := requireString("slice", "value", s)
	from, fb := TryAsInt(start)
	if fb != nil {
		return fb
	}
	to, fb := TryAsInt(end)
	if fb != nil {
		return fb
	}

	runes := []rune(str)
	n := int64(len(runes))
	from = clampIndex(from, n)
	to = clampIndex(to, n)
	if from >= to {
		return NewString("")
	}
	return NewString(string(runes[from:to]))
}

// clampIndex resolves a possibly negative index against a length of n and
// clamps it into [0, n].
func clampIndex(i, n int64) int64 {
	if i < 0 {
		i += n
	}
	if i < 0 {
		return 0
	}
	if i > n {
		return n
	}
	return i
}
