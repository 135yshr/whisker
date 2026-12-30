package leandiff

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// A value either side gives is read from a token into a value, and two values
// are compared as they are shown: the program's tokens (rttesting.EncodeValue
// for a Whisker function, verify's for a Go function) and the ones the Lean
// file writes (see encoder) are read alike. A token is a decimal number, true
// or false, ~ and the bits of a float, a string quoted as Go quotes it, #[its
// bytes] for a string Lean writes, [a list], (a tuple), {a struct's fields},
// @, a variant's name and {its fields}, {a map's key:value pairs}, %{a dict's
// key:value pairs}, nil, or &
// and what a pointer points at. A dict's entries have no order, and the first
// under a key is the one under it, as Whisker.Dict.get reads the model's.

// value is a token read.
type value struct {
	kind  valueKind
	text  string // a number's digits, a bool's word
	bits  uint64 // a float's
	bytes []byte // a string's
	elems []value
	// name is a variant's.
	name string
}

type valueKind int

const (
	vNumber valueKind = iota
	vBool
	vFloat
	vBytes
	vList
	vTuple
	vStruct
	vNil
	vPointer
	vVariant
	// vEntry is a key and its value, in a map.
	vEntry
	// vDict is a dict: its entries, one for each key, in the keys' order.
	vDict
	// vSentinel is a Go error that is a sentinel, by its key, and vError one
	// that is another, by its message. nil is vNil.
	vSentinel
	vError
)

// parseValue reads a whole token.
func parseValue(s string) (value, error) {
	v, rest, err := parseAt(s)
	if err != nil {
		return value{}, err
	}
	if rest != "" {
		return value{}, fmt.Errorf("%q is left after a value", rest)
	}
	return v, nil
}

// parseAt reads the token at the start of s, and answers what is left.
func parseAt(s string) (value, string, error) {
	switch {
	case s == "":
		return value{}, s, fmt.Errorf("a value is missing")
	case strings.HasPrefix(s, "#["):
		v, rest, err := parseSeq(s[1:], "[", "]", vList)
		if err != nil {
			return v, rest, err
		}
		out := value{kind: vBytes}
		for _, e := range v.elems {
			n, perr := strconv.ParseUint(e.text, 10, 8)
			if e.kind != vNumber || perr != nil {
				return value{}, rest, fmt.Errorf("a byte is a number below 256, not %s", e.show())
			}
			out.bytes = append(out.bytes, byte(n))
		}
		return out, rest, nil
	case strings.HasPrefix(s, "sentinel("), strings.HasPrefix(s, "error("):
		head, body, _ := strings.Cut(s, "(")
		v, rest, err := parseAt(body)
		if err != nil {
			return value{}, rest, err
		}
		after, closed := strings.CutPrefix(rest, ")")
		if v.kind != vBytes || !closed {
			return value{}, s, fmt.Errorf("%q is not an error", s)
		}
		v.kind = vError
		if head == "sentinel" {
			v.kind = vSentinel
		}
		return v, after, nil
	case s[0] == '"':
		q, err := strconv.QuotedPrefix(s)
		if err != nil {
			return value{}, s, fmt.Errorf("%q is not a quoted string", s)
		}
		str, err := strconv.Unquote(q)
		return value{kind: vBytes, bytes: []byte(str)}, s[len(q):], err
	case s[0] == '[':
		return parseSeq(s, "[", "]", vList)
	case s[0] == '(':
		return parseSeq(s, "(", ")", vTuple)
	case s[0] == '{':
		return parseSeq(s, "{", "}", vStruct)
	case strings.HasPrefix(s, "%{"):
		v, rest, err := parseSeq(s[1:], "{", "}", vDict)
		if err != nil {
			return v, rest, err
		}
		v.elems, err = byKey(v.elems)
		return v, rest, err
	case s[0] == '@':
		name, body, ok := strings.Cut(s[1:], "{")
		if !ok || name == "" {
			return value{}, s, fmt.Errorf("%q is not a variant", s)
		}
		v, rest, err := parseSeq("{"+body, "{", "}", vVariant)
		v.name = name
		return v, rest, err
	case s[0] == '&':
		el, rest, err := parseAt(s[1:])
		return value{kind: vPointer, elems: []value{el}}, rest, err
	case strings.HasPrefix(s, "nil"):
		return value{kind: vNil}, s[3:], nil
	case strings.HasPrefix(s, "true"):
		return value{kind: vBool, text: "true"}, s[4:], nil
	case strings.HasPrefix(s, "false"):
		return value{kind: vBool, text: "false"}, s[5:], nil
	case s[0] == '~':
		tok, rest := digits(s[1:])
		bits, err := strconv.ParseUint(tok, 10, 64)
		return value{kind: vFloat, bits: bits}, rest, err
	}
	tok, rest := digits(s)
	if tok == "" || tok == "-" {
		return value{}, s, fmt.Errorf("%q is not a value", s)
	}
	return value{kind: vNumber, text: tok}, rest, nil
}

// byKey keeps the first of the entries under each key, in the keys' order.
func byKey(entries []value) ([]value, error) {
	seen := map[string]bool{}
	var out []value
	for _, e := range entries {
		if e.kind != vEntry || e.elems[0].kind != vBytes {
			return nil, fmt.Errorf("%s is not an entry of a dict", e.show())
		}
		if k := string(e.elems[0].bytes); !seen[k] {
			seen[k] = true
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b value) int { return bytes.Compare(a.elems[0].bytes, b.elems[0].bytes) })
	return out, nil
}

// parseSeq reads the values between open and closing, by commas.
func parseSeq(s, open, closing string, kind valueKind) (value, string, error) {
	rest := strings.TrimPrefix(s, open)
	v := value{kind: kind}
	for i := 0; ; i++ {
		if after, ok := strings.CutPrefix(rest, closing); ok {
			return v, after, nil
		}
		if i > 0 {
			after, ok := strings.CutPrefix(rest, ",")
			if !ok {
				return value{}, rest, fmt.Errorf("%q does not go on with , or %s", rest, closing)
			}
			rest = after
		}
		el, after, err := parseAt(rest)
		if err != nil {
			return value{}, after, err
		}
		if afterKey, ok := strings.CutPrefix(after, ":"); ok && (kind == vStruct || kind == vDict) {
			var val value
			if val, after, err = parseAt(afterKey); err != nil {
				return value{}, after, err
			}
			el = value{kind: vEntry, elems: []value{el, val}}
		}
		v.elems = append(v.elems, el)
		rest = after
	}
}

// digits cuts the decimal number at the start of s, a - included.
func digits(s string) (tok, rest string) {
	i := 0
	if strings.HasPrefix(s, "-") {
		i = 1
	}
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i], s[i:]
}

// show writes a value as a report shows it: a string quoted as Go quotes it,
// a float as Go formats it, the rest as its token is written with a space
// after each comma.
func (v value) show() string {
	switch v.kind {
	case vNumber, vBool:
		return v.text
	case vFloat:
		f := math.Float64frombits(v.bits)
		switch {
		case math.IsNaN(f):
			return "NaN"
		case math.IsInf(f, 1):
			return "+Inf"
		case math.IsInf(f, -1):
			return "-Inf"
		}
		s := strconv.FormatFloat(f, 'g', -1, 64)
		if !strings.ContainsAny(s, ".eEn") {
			s += ".0"
		}
		return s
	case vBytes:
		return strconv.Quote(string(v.bytes))
	case vNil:
		return "nil"
	case vSentinel:
		return "the sentinel " + string(v.bytes)
	case vError:
		return "error(" + strconv.Quote(string(v.bytes)) + ")"
	case vPointer:
		return "&" + v.elems[0].show()
	case vEntry:
		return v.elems[0].show() + ": " + v.elems[1].show()
	}
	parts := make([]string, len(v.elems))
	for i, e := range v.elems {
		parts[i] = e.show()
	}
	if v.kind == vVariant {
		if len(parts) == 0 {
			return v.name
		}
		return v.name + "(" + strings.Join(parts, ", ") + ")"
	}
	open, closing := "[", "]"
	switch v.kind {
	case vTuple:
		open, closing = "(", ")"
	case vStruct, vDict:
		open, closing = "{", "}"
	}
	return open + strings.Join(parts, ", ") + closing
}

// equal says whether two values are one: as they are shown, every NaN alike.
func (v value) equal(w value) bool {
	return v.show() == w.show()
}
