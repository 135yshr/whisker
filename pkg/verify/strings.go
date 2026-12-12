package verify

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/token"
)

// A String is translated to the SMT-LIB sort String, whose characters are code
// points. A program's strings are bytes, and the two agree on strings that are
// valid UTF-8: equal strings are equal byte for byte exactly when they are
// equal code point for code point, and concatenation is the same. So a proof is a proof about strings that are valid UTF-8 and use code
// points up to U+2FFFF, the solver's largest, which is what text a program
// reads or writes is, and a literal that is not is refused. The length of a
// string is not translated: len counts bytes, and the solver counts characters.

// maxSMTChar is the largest code point z3 has in its String sort.
const maxSMTChar = 0x2FFFF

// hasStrings reports whether the script being written uses the theory of
// strings: a parameter, a local or a datatype of String, or a literal.
func (t *translator) hasStrings() bool {
	if t.usesStrings {
		return true
	}
	for _, group := range [][]string{t.datatypes, t.funs, t.decls, t.defs} {
		for _, d := range group {
			if strings.Contains(d, "String") {
				return true
			}
		}
	}
	return false
}

// stringLit writes a string as a literal of SMT-LIB: a quote is doubled, a
// printable ASCII character stands for itself, and anything else, a backslash
// included, is \u{...}, which is also how the solver writes it back.
func stringLit(v string) (string, error) {
	if !utf8.ValidString(v) {
		return "", unsup("the string literal %q is not valid UTF-8, which the solver's strings are", v)
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range v {
		switch {
		case r > maxSMTChar:
			return "", unsup("the string literal %q has a character the solver's strings do not have", v)
		case r == '"':
			b.WriteString(`""`)
		case r >= 0x20 && r <= 0x7E && r != '\\':
			b.WriteRune(r)
		default:
			fmt.Fprintf(&b, `\u{%x}`, r)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}

// stringOp translates a concatenation of two strings; == and != are the same
// for every sort and are not here. The checker allows no other operator on
// strings (< and its kin compare numbers only), so there is no ordering to
// translate: that is also why the difference between a program's byte-wise
// comparison and the solver's code point one never comes up.
func (t *translator) stringOp(e *ast.BinaryExpr, l, r val) (val, error) {
	if e.Op == token.PLUS {
		return val{term: fmt.Sprintf("(str.++ %s %s)", l.term, r.term), sort: stringSort}, nil
	}
	return val{}, unsup("the operator in %s is not supported on strings", ast.ExprString(e))
}

// readString reads a string the solver wrote, `"a""b\u{e9}"`, as the text it
// is. ok is false for anything that is not such a literal.
func readString(lit string) (s string, ok bool) {
	if len(lit) < 2 || lit[0] != '"' || lit[len(lit)-1] != '"' {
		return "", false
	}
	body := lit[1 : len(lit)-1]
	var b strings.Builder
	for i := 0; i < len(body); {
		switch {
		case body[i] == '"' && i+1 < len(body) && body[i+1] == '"':
			b.WriteByte('"')
			i += 2
		case body[i] == '\\' && i+2 < len(body) && body[i+1] == 'u' && body[i+2] == '{':
			end := strings.IndexByte(body[i:], '}')
			if end < 0 {
				return "", false
			}
			n, err := strconv.ParseUint(body[i+3:i+end], 16, 32)
			if err != nil {
				return "", false
			}
			b.WriteRune(rune(n))
			i += end + 1
		case body[i] == '\\' && i+5 < len(body) && body[i+1] == 'u':
			n, err := strconv.ParseUint(body[i+2:i+6], 16, 32)
			if err != nil {
				return "", false
			}
			b.WriteRune(rune(n))
			i += 6
		default:
			b.WriteByte(body[i])
			i++
		}
	}
	return b.String(), true
}

// showString writes a string of the solver's the way the program would write
// it: quoted, with what is not printable escaped. When source is set it is
// written as Whisker source instead (see quoteSource).
func showString(v sexp, source bool) string {
	if s, ok := stringValue(v); ok {
		return quote(s, source)
	}
	return "(a string the solver did not write out)"
}

// quote writes s quoted: as Go escapes it to be shown, or, when source is
// set, as Whisker source (see quoteSource).
func quote(s string, source bool) string {
	if source {
		return quoteSource(s)
	}
	return strconv.Quote(s)
}

// quoteSource writes s as a Whisker string literal. Whisker has escapes for a
// quote, a backslash, a newline, a tab and a carriage return only, so every
// other character is written as it is: \a or \x01, as Go would write them, do
// not parse.
func quoteSource(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// maxShownString caps the text a counterexample's string is read to, since
// str.power can ask for any number of copies.
const maxShownString = 1 << 12

// stringValue reads a string's value as the solver gives it: a literal, or, as
// z3 sometimes writes one, literals joined with str.++ and repeated with
// str.power.
func stringValue(v sexp) (string, bool) {
	if v.isAtom() {
		return readString(v.atom)
	}
	if len(v.list) == 0 || !v.list[0].isAtom() {
		return "", false
	}
	switch args := v.list[1:]; v.list[0].atom {
	case "str.++":
		var b strings.Builder
		for _, a := range args {
			s, ok := stringValue(a)
			if !ok || b.Len()+len(s) > maxShownString {
				return "", false
			}
			b.WriteString(s)
		}
		return b.String(), true
	case "str.power":
		if len(args) != 2 || !args[1].isAtom() {
			return "", false
		}
		s, ok := stringValue(args[0])
		n, err := strconv.Atoi(args[1].atom)
		if !ok || err != nil || n < 0 || (s != "" && n > maxShownString/len(s)) {
			return "", false
		}
		return strings.Repeat(s, n), true
	}
	return "", false
}
