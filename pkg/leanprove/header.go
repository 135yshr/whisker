package leanprove

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A theorem's header runs from the word theorem to the := that starts its
// proof, and may span several lines: a line of its own for each hypothesis, a
// comment between two of them. A := in it that is not the proof's, that of a
// default value or of a let in the statement, is told apart by where it
// stands.

var (
	// theoremStart matches the first line of a theorem.
	theoremStart = regexp.MustCompile(`^(?:protected )?theorem(?:\s|$)`)
	// declarationStart matches a line that starts a declaration or ends the
	// namespace: no header runs on to one.
	declarationStart = regexp.MustCompile(`^(?:(?:protected )?theorem|def|end|namespace)(?:\s|$)`)
)

// theoremHead is the header of a theorem and how its proof begins.
type theoremHead struct {
	// name is the theorem's, and statement its text from the word theorem to
	// the := of its proof.
	name, statement string
	// by says that the proof is tactics, `:= by`, and sorry that they are
	// sorry alone, the place a proof goes.
	by, sorry bool
	// byLine is the line, counted from the header's first, that the word by is
	// on, and byEnd the bytes of that line up to the end of the word.
	byLine, byEnd int
	// lastLine is the line, counted the same way, that the header ends on: the
	// sorry's, when sorry follows by.
	lastLine int
}

// lineStarts answers where each of lines starts in the text they were split
// from.
func lineStarts(lines []string) []int {
	starts := make([]int, len(lines))
	at := 0
	for i, l := range lines {
		starts[i] = at
		at += len(l) + len("\n")
	}
	return starts
}

// readHead reads the header of the theorem that src starts with, on a line
// theoremStart matches; what comes after the theorem may follow it. ok is false
// when no := starts its proof before the next declaration.
func readHead(src string) (h theoremHead, ok bool) {
	s := &scanner{src: src}
	tok, start := s.next()
	if tok == "protected" {
		tok, start = s.next()
	}
	if tok != "theorem" {
		return h, false
	}
	h.name, _ = s.next()
	// depth counts the brackets open, and lets the let and have of the
	// statement whose := is still to come.
	depth, lets := 0, 0
	for {
		tok, at := s.next()
		// What stands in a comment is no token, so starts no declaration.
		if s.src[at-1] == '\n' {
			if line, _, _ := strings.Cut(s.src[at:], "\n"); declarationStart.MatchString(line) {
				return h, false
			}
		}
		switch tok {
		case "":
			return h, false
		case "(", "[", "{", "⟨", "⦃":
			depth++
		case ")", "]", "}", "⟩", "⦄":
			depth--
		case "let", "have", "letI", "haveI":
			if depth == 0 {
				lets++
			}
		case ":=":
			switch {
			case depth != 0:
			case lets > 0:
				lets--
			default:
				h.statement = strings.TrimRight(s.src[start:at], " \t\r\n")
				h.proofStart(s)
				return h, true
			}
		}
	}
}

// proofStart reads what follows the := of the proof.
func (h *theoremHead) proofStart(s *scanner) {
	line := func(at int) int { return strings.Count(s.src[:at], "\n") }
	h.lastLine = line(s.at)
	tok, at := s.next()
	if tok != "by" {
		return
	}
	h.by = true
	h.byLine = line(at)
	h.lastLine = h.byLine
	h.byEnd = at + len(tok) - (strings.LastIndexByte(s.src[:at], '\n') + 1)
	tok, at = s.next()
	if tok != "sorry" {
		return
	}
	h.lastLine = line(at)
	rest, _, _ := strings.Cut(s.src[at+len(tok):], "\n")
	rest = strings.TrimSpace(rest)
	h.sorry = rest == "" || strings.HasPrefix(rest, "--")
}

// endsItsLine says that nothing but a sorry and a comment follow the word by
// on its line, as in a file Assemble wrote.
func (h theoremHead) endsItsLine(lines []string) bool {
	rest := strings.TrimSpace(lines[h.byLine][h.byEnd:])
	rest = strings.TrimSpace(strings.TrimPrefix(rest, "sorry"))
	return rest == "" || strings.HasPrefix(rest, "--")
}

// scanner reads Lean text a token at a time, with its comments passed over: a
// name (dotted and «quoted» parts with it), a string, a character, :=, or one
// other character.
type scanner struct {
	src string
	at  int
}

// next answers the next token and where it starts, "" at the end.
func (s *scanner) next() (tok string, start int) {
	s.skip()
	start = s.at
	if start >= len(s.src) {
		return "", start
	}
	rest := s.src[start:]
	r, size := utf8.DecodeRuneInString(rest)
	switch {
	case strings.HasPrefix(rest, ":="):
		s.at += 2
	case r == '"':
		s.quoted('"')
	case r == '\'' && isChar(rest):
		s.quoted('\'')
	case isNameRune(r):
		for s.at < len(s.src) {
			r, size = utf8.DecodeRuneInString(s.src[s.at:])
			if r == '«' {
				end := strings.Index(s.src[s.at:], "»")
				if end < 0 {
					s.at = len(s.src)
					break
				}
				s.at += end + len("»")
				continue
			}
			if !isNameRune(r) && !strings.ContainsRune("'!?.", r) {
				break
			}
			s.at += size
		}
	default:
		s.at += size
	}
	return s.src[start:s.at], start
}

// skip passes over spaces and comments, a block comment with those inside it.
func (s *scanner) skip() {
	depth := 0
	for s.at < len(s.src) {
		rest := s.src[s.at:]
		switch {
		case strings.HasPrefix(rest, "/-"):
			depth++
			s.at += 2
		case depth > 0 && strings.HasPrefix(rest, "-/"):
			depth--
			s.at += 2
		case depth > 0:
			s.at++
		case strings.HasPrefix(rest, "--"):
			end := strings.IndexByte(rest, '\n')
			if end < 0 {
				end = len(rest)
			}
			s.at += end
		case strings.ContainsRune(" \t\r\n", rune(rest[0])):
			s.at++
		default:
			return
		}
	}
}

// quoted passes over a string or a character that starts here.
func (s *scanner) quoted(q byte) {
	for s.at++; s.at < len(s.src); s.at++ {
		switch s.src[s.at] {
		case '\\':
			s.at++
		case q:
			s.at++
			return
		}
	}
	s.at = len(s.src)
}

// isChar says whether s, which starts with ', is a character rather than a
// stray mark.
func isChar(s string) bool {
	if strings.HasPrefix(s, `'\`) {
		return true
	}
	_, size := utf8.DecodeRuneInString(s[1:])
	return size > 0 && strings.HasPrefix(s[1+size:], "'")
}

// isNameRune says whether r may start a name, or a number.
func isNameRune(r rune) bool {
	return r == '_' || r == '«' || unicode.IsLetter(r) || unicode.IsDigit(r)
}
