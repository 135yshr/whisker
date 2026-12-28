package lexer

import (
	"iter"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/token"
)

// Lexer tokenizes Whisker source code.
type Lexer struct {
	input   string
	file    string
	pos     int
	line    int
	col     int
	dialect *dialect.Dialect
	labels  bool
}

// ReadLabels has l read a name with the label of the file that declares it (see
// dialect.LabelSep), which no program can write: the compiler does, in the
// calls it adds to a program of several files.
func (l *Lexer) ReadLabels() { l.labels = true }

// New creates a new Lexer for Whisker source.
func New(input, file string) *Lexer {
	return NewWithDialect(input, file, dialect.Whisker)
}

// NewWithDialect creates a new Lexer that reads the source with the given
// tables: its keywords, its comments and its pipe. The formatter passes
// dialect.Whisker.WithReturn() to read the return statements of an old source;
// every other reader uses New.
func NewWithDialect(input, file string, d *dialect.Dialect) *Lexer {
	// A line ends the same way however the file was checked out: Git writes
	// CRLF on Windows, and a string that runs over a line would hold the CR.
	input = strings.ReplaceAll(input, "\r\n", "\n")
	// A byte order mark is how some editors mark a UTF-8 file; it is not source.
	input = strings.TrimPrefix(input, "\uFEFF")
	return &Lexer{
		input:   input,
		file:    file,
		pos:     0,
		line:    1,
		col:     1,
		dialect: d,
	}
}

// at reports whether the input continues with s from the current position.
func (l *Lexer) at(s string) bool {
	return s != "" && strings.HasPrefix(l.input[l.pos:], s)
}

// skip advances past n runes.
func (l *Lexer) skip(n int) {
	for range n {
		l.advance()
	}
}

func (l *Lexer) peek() rune {
	if l.pos >= len(l.input) {
		return 0
	}
	r, _ := utf8.DecodeRuneInString(l.input[l.pos:])
	return r
}

func (l *Lexer) advance() rune {
	if l.pos >= len(l.input) {
		return 0
	}
	r, size := utf8.DecodeRuneInString(l.input[l.pos:])
	l.pos += size
	if r == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return r
}

func (l *Lexer) peekAt(offset int) rune {
	p := l.pos + offset
	if p >= len(l.input) {
		return 0
	}
	r, _ := utf8.DecodeRuneInString(l.input[p:])
	return r
}

func (l *Lexer) makeToken(typ token.TokenType, lit string, pos token.Position) token.Token {
	return token.Token{Type: typ, Literal: lit, Pos: pos}
}

func (l *Lexer) currentPos() token.Position {
	return token.Position{File: l.file, Line: l.line, Column: l.col}
}

func (l *Lexer) skipWhitespace() {
	for l.pos < len(l.input) {
		r := l.peek()
		if r == ' ' || r == '\t' || r == '\r' {
			l.advance()
		} else {
			break
		}
	}
}

func (l *Lexer) readString() token.Token {
	pos := l.currentPos()
	l.advance() // skip opening quote
	start := l.pos
	for l.pos < len(l.input) {
		r := l.peek()
		if r == '"' {
			lit := l.input[start:l.pos]
			l.advance() // skip closing quote
			return l.makeToken(token.STRING, lit, pos)
		}
		if r == '\\' {
			l.advance() // skip backslash
		}
		l.advance()
	}
	// With its quote, so that it is known for a string that is not closed.
	return l.makeToken(token.ILLEGAL, l.input[start-1:l.pos], pos)
}

// readRune reads a rune literal: the text between single quotes, kept as
// written. A backslash takes the next character with it, so \' does not close
// the literal. One that is not closed on its line is ILLEGAL.
func (l *Lexer) readRune() token.Token {
	pos := l.currentPos()
	l.advance() // skip opening quote
	start := l.pos
	for l.pos < len(l.input) {
		r := l.peek()
		if r == '\n' {
			break
		}
		if r == '\'' {
			lit := l.input[start:l.pos]
			l.advance() // skip closing quote
			return l.makeToken(token.CHAR, lit, pos)
		}
		if r == '\\' && l.peekAt(1) != '\n' {
			l.advance() // skip backslash
		}
		l.advance()
	}
	return l.makeToken(token.ILLEGAL, l.input[start:l.pos], pos)
}

func (l *Lexer) readNumber() token.Token {
	if l.peek() == '0' && (l.peekAt(1) == 'x' || l.peekAt(1) == 'X') {
		return l.readHex()
	}
	pos := l.currentPos()
	start := l.pos
	isFloat := false
	for l.pos < len(l.input) {
		r := l.peek()
		if r == '.' && unicode.IsDigit(l.peekAt(1)) {
			if isFloat {
				break
			}
			isFloat = true
			l.advance()
			continue
		}
		if !unicode.IsDigit(r) {
			break
		}
		l.advance()
	}
	lit := l.input[start:l.pos]
	if isFloat {
		return l.makeToken(token.FLOAT, lit, pos)
	}
	if l.peek() == 'u' && !isIdentRune(l.peekAt(1)) {
		l.advance() // the suffix of an unsigned literal, kept in its text
		return l.makeToken(token.UINT, l.input[start:l.pos], pos)
	}
	return l.makeToken(token.INT, lit, pos)
}

// readHex reads a hexadecimal integer, 0x or 0X and its digits, kept as
// written; a u at the end makes it a UInt (0xffu). It runs to the end of the
// word, so 0x with no digits, or with a letter that is not one (0xg), is one
// token the parser refuses with what is wrong, not a number and then a name.
func (l *Lexer) readHex() token.Token {
	pos := l.currentPos()
	start := l.pos
	l.skip(2) // 0x
	for isIdentRune(l.peek()) {
		l.advance()
	}
	lit := l.input[start:l.pos]
	if strings.HasSuffix(lit, "u") {
		return l.makeToken(token.UINT, lit, pos)
	}
	return l.makeToken(token.INT, lit, pos)
}

// isIdentRune reports whether r can continue a name.
func isIdentRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func (l *Lexer) readIdent() token.Token {
	pos := l.currentPos()
	start := l.pos
	for l.pos < len(l.input) {
		r := l.peek()
		if !isIdentRune(r) && (!l.labels || string(r) != dialect.LabelSep) {
			break
		}
		l.advance()
	}
	lit := l.input[start:l.pos]
	return l.makeToken(l.dialect.Lookup(lit), lit, pos)
}

func (l *Lexer) readLineComment() token.Token {
	pos := l.currentPos()
	start := l.pos
	for l.pos < len(l.input) && l.peek() != '\n' {
		l.advance()
	}
	return l.makeToken(token.COMMENT, l.input[start:l.pos], pos)
}

func (l *Lexer) readBlockComment() token.Token {
	pos := l.currentPos()
	l.skip(utf8.RuneCountInString(l.dialect.BlockOpen))
	start := l.pos
	for l.pos < len(l.input) {
		if l.at(l.dialect.BlockClose) {
			lit := l.input[start:l.pos]
			l.skip(utf8.RuneCountInString(l.dialect.BlockClose))
			tok := l.makeToken(token.COMMENT, lit, pos)
			tok.BlockComment = true
			return tok
		}
		l.advance()
	}
	return l.makeToken(token.ILLEGAL, l.input[start-len(l.dialect.BlockOpen):l.pos], pos)
}

// Tokens returns an iterator over all tokens in the source.
func (l *Lexer) Tokens() iter.Seq[token.Token] {
	return func(yield func(token.Token) bool) {
		for {
			l.skipWhitespace()
			if l.pos >= len(l.input) {
				yield(l.makeToken(token.EOF, "", l.currentPos()))
				return
			}
			pos := l.currentPos()
			r := l.peek()

			switch {
			case r == '\n':
				l.advance()
				if !yield(l.makeToken(token.NEWLINE, "\n", pos)) {
					return
				}
			case r == '"':
				if !yield(l.readString()) {
					return
				}
			case r == '\'':
				if !yield(l.readRune()) {
					return
				}
			case unicode.IsDigit(r):
				if !yield(l.readNumber()) {
					return
				}
			case unicode.IsLetter(r) || r == '_':
				if !yield(l.readIdent()) {
					return
				}
			// Comments and the pipe are spelled by the dialect, and each
			// opens with a character that is also an operator of its own, so
			// they are tried before the operators are.
			case l.at(l.dialect.BlockOpen):
				if !yield(l.readBlockComment()) {
					return
				}
			case l.at(l.dialect.LineComment):
				if !yield(l.readLineComment()) {
					return
				}
			case l.at(l.dialect.Pipe):
				l.skip(utf8.RuneCountInString(l.dialect.Pipe))
				if !yield(l.makeToken(token.PIPE, l.dialect.Pipe, pos)) {
					return
				}
			default:
				if !yield(l.readOperator(pos)) {
					return
				}
			}
		}
	}
}

// twoCharOperators are the operators written with two characters. Each begins
// with a character that is an operator of its own, or nothing at all, so the
// longer one is tried first.
var twoCharOperators = map[string]token.TokenType{
	"==": token.EQ,
	"=>": token.ARROW,
	"!=": token.NEQ,
	"<=": token.LTE,
	">=": token.GTE,
	">>": token.COMPOSE_R,
	"<<": token.COMPOSE_L,
	"&&": token.AND,
	"||": token.OR,
	"..": token.DOTDOT,
	"~>": token.TILDEARROW,
	":=": token.DEFINE,
}

// oneCharOperators are the operators and delimiters written with one
// character.
var oneCharOperators = map[rune]token.TokenType{
	'+': token.PLUS,
	'-': token.MINUS,
	'*': token.STAR,
	'/': token.SLASH,
	'%': token.PERCENT,
	'=': token.ASSIGN,
	'!': token.NOT,
	'<': token.LT,
	'>': token.GT,
	'.': token.DOT,
	'(': token.LPAREN,
	')': token.RPAREN,
	'{': token.LBRACE,
	'}': token.RBRACE,
	'[': token.LBRACKET,
	']': token.RBRACKET,
	',': token.COMMA,
	':': token.COLON,
	'|': token.BAR,
	'?': token.QUESTION,
}

// readOperator reads an operator or a delimiter. A character that is neither
// is ILLEGAL, and so is one that only begins an operator — a lone &.
func (l *Lexer) readOperator(pos token.Position) token.Token {
	r := l.advance()
	two := string(r) + string(l.peek())
	if typ, ok := twoCharOperators[two]; ok {
		l.advance()
		return l.makeToken(typ, two, pos)
	}
	if typ, ok := oneCharOperators[r]; ok {
		return l.makeToken(typ, string(r), pos)
	}
	return l.makeToken(token.ILLEGAL, string(r), pos)
}
