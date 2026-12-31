package leanprove

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

type tokenKind int

const (
	spaceToken  tokenKind = iota // spaces, new lines and comments
	nameToken                    // a name or a word, with its dots: Nat.succ, by, «end»
	numberToken                  // 12, 0x1F, 1.5e3
	charToken                    // 'a'
	stringToken                  // "a"
	symbolToken                  // one character of a symbol
)

type token struct {
	kind tokenKind
	text string
	at   int
}

// symbols are the characters of the symbols Lean has, but for the ` of
// quotations, which make syntax, and the letters. TestEveryKeywordOfLeanIsSorted
// compares them with Lean's.
const symbols = "!#$%&()*+,-./:;<=>?@[\\]^{|}~¬·×Σλ•‹›⁻¹←↑→↓↔↥↦⇐⇑⇒∀∃∅∈∉∎∘∣∧∨∩∪≈≍≟≠≤≥⊂⊃⊆⊇⊕⊢⋯▸⟨⟩⦃⦄ₐₛ"

// tokenize divides the text of a proof as Lean's tokenizer does
// (Lean/Parser/Basic.lean: tokenFn, whitespace, identFnAux, numberFnAux), but
// for a symbol, which it leaves in characters: the rules look at none longer
// than :=. What Lean would report as an error, or read in a way of its own, it
// refuses: after an error Lean goes on from a place of its choosing. So a word
// is never joined to a number, a character or a string, and the text ends
// outside every comment and string: one left open would take in what the file
// has after the text, a theorem's statement with it.
func tokenize(text string) ([]token, error) {
	if strings.Contains(text, "\r") {
		return nil, errors.New("has a carriage return")
	}
	var out []token
	joined := false // the token before is a name, a number or a literal, with no space after it
	for i := 0; i < len(text); {
		rest := text[i:]
		r, size := utf8.DecodeRuneInString(rest)
		t := token{at: i}
		var n int
		var err error
		switch {
		case r == ' ' || r == '\n':
			n = size
		case strings.HasPrefix(rest, "--") || strings.HasPrefix(rest, "/-"):
			// After a symbol the mark may be part of it: <-- is <- and -.
			if len(out) > 0 {
				if last := out[len(out)-1]; last.kind == symbolToken && !isIn(last.text, "()[]{}⟨⟩,;") {
					return nil, errors.New("has a comment joined to the symbol before it: put a space between them")
				}
			}
			n, err = commentEnd(rest)
			if err == nil && isDoc(rest) && !ahead(rest[n:]) {
				// Lean reads one as a comment where a declaration may start.
				err = errors.New("has a /-- or /-! comment that is not ahead of a theorem: write it as /- ... -/")
			}
		case isNameStart(r) || r == '«':
			t.kind = nameToken
			n, err = nameEnd(rest)
			if next := rest[max(n, 0):]; err == nil && (strings.HasPrefix(next, `"`) || strings.HasPrefix(next, "«") || text[i:i+n] == "r" && strings.HasPrefix(next, "#")) {
				err = fmt.Errorf("has %s joined to what follows it: put a space between them, and write a string as \"...\" only", text[i:i+n])
			}
		case isDigit(r):
			t.kind = numberToken
			n, err = numberEnd(rest)
			// After a dot it is a field, as in h.1.trans; else Lean takes the
			// dot of 1. and 1.x into the number.
			field := len(out) > 0 && out[len(out)-1].text == "."
			if next := rest[n:]; err == nil && !field && strings.HasPrefix(next, ".") && !strings.HasPrefix(next, "..") {
				err = errors.New("has a number with a dot after it and no digit: write 1.0 or (1).x")
			}
		case r == '"':
			t.kind = stringToken
			n, err = stringEnd(rest)
		case r == '\'':
			// ]', ×' and the like are symbols; else a ' starts a character.
			if last := len(out) - 1; last >= 0 && out[last].kind == symbolToken && isIn(out[last].text, "]×⊕Σ") {
				t.kind, n = symbolToken, size
				break
			}
			t.kind = charToken
			n, err = charEnd(rest)
		case strings.ContainsRune(symbols, r) && r != utf8.RuneError:
			t.kind, n = symbolToken, size
		default:
			err = fmt.Errorf("has the character %q, which a proof here may not use", r)
		}
		if err != nil {
			return nil, err
		}
		t.text = text[i : i+n]
		literal := t.kind == nameToken || t.kind == numberToken || t.kind == charToken || t.kind == stringToken
		if literal && joined {
			return nil, fmt.Errorf("has %s joined to what is before it: put a space between them", t.text)
		}
		joined = literal
		out = append(out, t)
		i += n
	}
	return out, nil
}

// isIn says whether the character of a symbolToken is one of set.
func isIn(symbol, set string) bool { return strings.Contains(set, symbol) }

func isDigit(r rune) bool { return '0' <= r && r <= '9' }

func isHexDigit(r rune) bool { return isDigit(r) || 'a' <= r && r <= 'f' || 'A' <= r && r <= 'F' }

// isNameStart is Lean's isIdFirst: the letters a name may start with.
func isNameStart(r rune) bool {
	switch {
	case 'a' <= r && r <= 'z', 'A' <= r && r <= 'Z', r == '_':
		return true
	case r == 'λ', r == 'Π', r == 'Σ', r == '×', r == '÷':
		return false
	}
	return 0x3b1 <= r && r <= 0x3c9 || 0x391 <= r && r <= 0x3a9 || 0x3ca <= r && r <= 0x3fb ||
		0x1f00 <= r && r <= 0x1ffe || 0x2100 <= r && r <= 0x214f || 0x1d49c <= r && r <= 0x1d59f ||
		0xc0 <= r && r <= 0x17f
}

// isNameRest is Lean's isIdRest: what may follow in a name. The subscript
// letters are refused where they are no part of one.
func isNameRest(r rune) bool {
	return isNameStart(r) || isDigit(r) || strings.ContainsRune("'!?", r) ||
		0x2080 <= r && r <= 0x2089 || 0x2090 <= r && r <= 0x209c || 0x1d62 <= r && r <= 0x1d6a || r == 0x2c7c
}

// spanEnd is how much of s the characters that in takes make up.
func spanEnd(s string, in func(rune) bool) int {
	for i, r := range s {
		if !in(r) {
			return i
		}
	}
	return len(s)
}

// nameEnd is where the name that s starts with ends. It goes on past a dot
// that a letter or a « follows.
func nameEnd(s string) (int, error) {
	n := 0
	for {
		if strings.HasPrefix(s[n:], "«") {
			name := quoted.FindString(s[n:])
			if name == "" || !strings.HasPrefix(s[n:], name) {
				return 0, errors.New("has a « that does not start a name of letters, digits, _ and ', or of one and # with a number")
			}
			n += len(name)
		} else {
			n += spanEnd(s[n:], isNameRest)
		}
		after, ok := strings.CutPrefix(s[n:], ".")
		if !ok {
			return n, nil
		}
		if r, _ := utf8.DecodeRuneInString(after); r != '«' && !isNameStart(r) {
			return n, nil
		}
		n++
	}
}

// numberEnd is where the number that s starts with ends. Its digits may have
// single _ between them.
func numberEnd(s string) (int, error) {
	bad := errors.New("has a number that is not one of Lean's")
	digits := func(at int, in func(rune) bool) (int, error) {
		n := at + spanEnd(s[at:], func(r rune) bool { return r == '_' || in(r) })
		if n == at || s[n-1] == '_' {
			return 0, bad
		}
		return n, nil
	}
	if len(s) > 1 && s[0] == '0' {
		switch s[1] {
		case 'x', 'X':
			return digits(2, isHexDigit)
		case 'b', 'B':
			return digits(2, func(r rune) bool { return r == '0' || r == '1' })
		case 'o', 'O':
			return digits(2, func(r rune) bool { return '0' <= r && r <= '7' })
		}
	}
	n, err := digits(0, isDigit)
	if err != nil {
		return 0, err
	}
	if len(s) > n+1 && s[n] == '.' && isDigit(rune(s[n+1])) {
		if n, err = digits(n+1, isDigit); err != nil {
			return 0, err
		}
	}
	if len(s) > n && (s[n] == 'e' || s[n] == 'E') {
		n++
		if len(s) > n && (s[n] == '+' || s[n] == '-') {
			n++
		}
		if len(s) > n && s[n] == '_' {
			return 0, bad
		}
		return digits(n, isDigit)
	}
	return n, nil
}

// escapeEnd is how long the escape after a \ at the start of s is, or 0 when
// Lean has no such escape.
func escapeEnd(s string) int {
	if s == "" {
		return 0
	}
	digits := 0
	switch s[0] {
	case '\\', '"', '\'', 'r', 'n', 't':
	case 'x':
		digits = 2
	case 'u':
		digits = 4
	default:
		return 0
	}
	if len(s) < 1+digits || spanEnd(s[1:1+digits], isHexDigit) != digits {
		return 0
	}
	return 1 + digits
}

// stringEnd is where the string that s starts with ends.
func stringEnd(s string) (int, error) {
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			n := escapeEnd(s[i+1:])
			if n == 0 {
				return 0, errors.New("has a string with an escape Lean does not have")
			}
			i += n
		case '"':
			return i + 1, nil
		}
	}
	return 0, errors.New("has a string that does not end")
}

// charEnd is where the character literal that s starts with ends.
func charEnd(s string) (int, error) {
	r, size := utf8.DecodeRuneInString(s[1:])
	n := 1 + size
	if r == '\\' {
		n += escapeEnd(s[2:])
	}
	if size == 0 || r == '\'' || n == 2 && r == '\\' || !strings.HasPrefix(s[n:], "'") {
		return 0, errors.New("has a ' that is no part of a name and starts no character")
	}
	return n + 1, nil
}

// isDoc says whether the comment that s starts with is a /-- or a /-!, which is
// a token of Lean's with the comment after it, and no space between tokens.
func isDoc(s string) bool { return strings.HasPrefix(s, "/--") || strings.HasPrefix(s, "/-!") }

// theoremAhead is what a theorem starts with.
var theoremAhead = regexp.MustCompile(`^\s*(?:@\[|(?:theorem|lemma|private|protected|noncomputable|nonrec)\s)`)

// ahead says whether what follows a comment, further comments passed over,
// starts a theorem.
func ahead(s string) bool {
	for {
		s = strings.TrimLeft(s, " \n")
		if !strings.HasPrefix(s, "--") && !strings.HasPrefix(s, "/-") {
			return theoremAhead.MatchString(s)
		}
		n, err := commentEnd(s)
		if err != nil {
			return false
		}
		s = s[n:]
	}
}

// commentEnd is where the comment that s starts with ends: the end of the
// line, or the -/ of a block, which may hold others.
func commentEnd(s string) (int, error) {
	if strings.HasPrefix(s, "--") {
		return spanEnd(s, func(r rune) bool { return r != '\n' }), nil
	}
	unclear := errors.New("has a comment that starts with another mark of a comment: put a word first")
	at := len("/-")
	if isDoc(s) {
		at++
		// Lean passes over the spaces after the mark, and over comments too.
		if t := strings.TrimSpace(s[at:]); strings.HasPrefix(t, "--") || strings.HasPrefix(t, "/-") {
			return 0, unclear
		}
	}
	if strings.HasPrefix(s[at:], "/") {
		return 0, unclear
	}
	for depth := 1; at < len(s); {
		switch {
		case strings.HasPrefix(s[at:], "/-"):
			depth++
			at += 2
		case strings.HasPrefix(s[at:], "-/"):
			depth--
			at += 2
			if depth == 0 {
				return at, nil
			}
		default:
			at++
		}
	}
	return 0, errors.New("has a comment that does not end")
}
