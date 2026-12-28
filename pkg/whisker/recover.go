package whisker

import (
	"fmt"

	"github.com/135yshr/whisker/pkg/token"
)

// maxSyntaxErrors is how many errors end a parse: past them, reading on tells
// the writer nothing and, for a source that is wrong throughout, takes long.
const maxSyntaxErrors = 100

// syntaxError says the mistake at the token of index at, after which the
// parser does not know what it is reading: nothing more is said until the
// statement is given up (see resync). Where the mistake is a known way of
// writing something in another language, what to write is said instead.
func (p *Parser) syntaxError(at int, format string, args ...any) {
	if p.panicking {
		return
	}
	pos := p.toks[at].Pos
	if hint := p.hint(at); hint != "" {
		p.errorf(pos, "%s", hint)
	} else {
		p.errorf(pos, format, args...)
	}
	p.panicking, p.errTok = true, at
}

// resync gives up the statement that began at the token of index start and
// moves to where the next one begins: past the first line break after the
// mistake that no bracket of the statement is still open over, or before the
// brace that closes the block the statement is in. A declaration that begins a
// line at its first column is where the next one begins however the brackets
// stand, so that one bracket left open does not hide the rest of the file.
func (p *Parser) resync(start int) {
	p.panicking = false
	if len(p.errs) >= maxSyntaxErrors {
		panic(nestingEnd{})
	}
	var open []token.TokenType
	// The brace was left out where the mistake begins a line, or where none
	// follows on the line: at `a or b {` it is still to come.
	noBrace := p.noBrace && p.errTok > 0 && (p.toks[p.errTok-1].Type == token.NEWLINE || !p.braceAhead(p.errTok))
	p.noBrace = false
	end := len(p.toks) - 1 // the end of the file
	j := start
scan:
	for ; j < end; j++ {
		// Where the brace of a block was left out, what follows is read as
		// the block all the same, so that its closing brace closes it.
		if noBrace && j == p.errTok-1 {
			open = append(open, token.LBRACE)
		}
		switch t := p.toks[j].Type; t {
		case token.LBRACE, token.LPAREN, token.LBRACKET:
			open = append(open, t)
		case token.RBRACE, token.RPAREN, token.RBRACKET:
			opener := map[token.TokenType]token.TokenType{token.RBRACE: token.LBRACE, token.RPAREN: token.LPAREN, token.RBRACKET: token.LBRACKET}[t]
			i := len(open) - 1
			for i >= 0 && open[i] != opener {
				i--
			}
			if i >= 0 {
				open = open[:i]
			} else if t == token.RBRACE && p.blocks > 0 && j >= p.errTok {
				break scan
			}
		case token.NEWLINE:
			if j+1 < p.errTok {
				continue
			}
			next := j + 1
			for p.toks[next].Type == token.NEWLINE {
				next++
			}
			if p.startsDeclaration(next) || len(open) == 0 && !p.continues(next) {
				j++
				break scan
			}
		}
	}
	// A statement is never begun again where it began, so a parse ends.
	p.i = min(max(j, start+1), end)
	p.cur = p.toks[p.i]
}

// braceAhead reports whether a brace opens on the rest of the line of the token
// of index i.
func (p *Parser) braceAhead(i int) bool {
	for ; i < len(p.toks); i++ {
		switch p.toks[i].Type {
		case token.LBRACE:
			return true
		case token.NEWLINE, token.EOF:
			return false
		}
	}
	return false
}

// continues reports whether the token of index i, which begins a line, goes on
// with the statement above it.
func (p *Parser) continues(i int) bool {
	switch p.toks[i].Type {
	case token.PIPE, token.ELSE, token.LBRACE:
		return true
	}
	return false
}

// startsDeclaration reports whether a declaration begins at the token of index
// i, at the first column of its line.
func (p *Parser) startsDeclaration(i int) bool {
	t := p.toks[i]
	if t.Pos.Column != 1 || i+1 >= len(p.toks) {
		return false
	}
	next := p.toks[i+1].Type
	switch t.Type {
	case token.FUNC, token.TYPE:
		return next == token.IDENT
	case token.IMPORT:
		return true
	case token.IDENT:
		return t.Literal == "effect" && next == token.FUNC
	}
	return false
}

// hint answers what to say of a syntax error at the token of index at when it
// is a known way of writing something in another language, and "" otherwise.
// It only words an error that is already one.
func (p *Parser) hint(at int) string {
	tok := p.toks[at]
	var prev, next token.Token
	if at > 0 {
		prev = p.toks[at-1]
	}
	if at+1 < len(p.toks) {
		next = p.toks[at+1]
	}
	adjacent := func(a, b token.Token) bool {
		return a.Pos.Line == b.Pos.Line && a.Pos.Column+len(a.Literal) == b.Pos.Column
	}
	if tok.Type == token.ILLEGAL {
		switch {
		case tok.Literal == ";":
			return "Whisker has no semicolons: write each statement on a line of its own"
		case tok.Literal == "#":
			return "a comment begins with //, not #"
		case tok.Literal == "&":
			return "and is written &&"
		case tok.Literal != "" && tok.Literal[0] == '"':
			return `this string is never closed: add the closing "`
		case len(tok.Literal) > 1 && tok.Literal[:2] == "/*":
			return "this comment is never closed: add the closing */"
		}
		return ""
	}

	// The first token of the line the error is on, and whether a match or a
	// type declaration is open on the way to it.
	first := at
	for first > 0 && p.toks[first-1].Type != token.NEWLINE {
		first--
	}
	head := p.toks[first]
	var second token.Token
	if first+1 < len(p.toks) {
		second = p.toks[first+1]
	}

	if head.Type == token.IDENT && second.Type == token.IDENT && (first+2 >= len(p.toks) || p.toks[first+2].Type != token.DEFINE) {
		switch head.Literal {
		case "func", "def", "function", "fun":
			return fmt.Sprintf("a function is declared with fn, not %s: fn %s(x Int) Int { ... }", head.Literal, second.Literal)
		case "class", "struct":
			return fmt.Sprintf("there is no %s: a type with fields is written type %s struct { name String }, and what works on it is a function that takes it", head.Literal, second.Literal)
		case "enum":
			return fmt.Sprintf("there is no enum: write type %s struct { A, B }", second.Literal)
		case "interface", "trait":
			return fmt.Sprintf("there is no %s: use a sum type for a closed set of cases, or pass the function itself", head.Literal)
		case "switch":
			return fmt.Sprintf("there is no switch: write match %s { 1 => ... _ => ... }", second.Literal)
		}
	}
	if head.Type == token.IDENT && (head.Literal == "case" || head.Literal == "default") &&
		second.Type != token.DEFINE && second.Type != token.ASSIGN && p.matchBefore(first) {
		return fmt.Sprintf("a match arm has no %s: write pattern => value, and _ => value for the rest", head.Literal)
	}
	for i := first; i <= at; i++ {
		switch w := p.toks[i].Literal; w {
		case "elif", "elsif", "elseif":
			// Only where an else would be: elsewhere it is a name.
			if p.toks[i].Type == token.IDENT && p.afterBlock(i) {
				return fmt.Sprintf("there is no %s: write else if", w)
			}
		}
	}
	// and, or and not: the word is at the error, or just before it.
	for _, t := range []token.Token{tok, prev} {
		// A name the program bound is that name.
		if t.Type != token.IDENT || p.boundFrom(t.Literal, 0) {
			continue
		}
		switch t.Literal {
		case "and":
			return "and is written &&"
		case "or":
			return "or is written ||"
		case "not":
			return "not is written !"
		}
	}

	switch {
	case tok.Type == token.ARROW:
		return "=> is only for a match arm: a function value is written fn(x Int) { x + 1 }"
	case tok.Type == token.MINUS && next.Type == token.GT && adjacent(tok, next):
		if p.matchBefore(at) {
			return "a match arm is written with =>, not ->"
		}
		return "there is no ->: the result type follows the parameters, as in fn f(x Int) Int"
	case tok.Type == token.COLON && prev.Type == token.RPAREN && next.Type == token.IDENT && isCapitalised(next.Literal):
		return "no colon comes before a result type: write fn f(x Int) Int"
	case tok.Type == token.COLON && prev.Type == token.IDENT && next.Type == token.IDENT && isCapitalised(next.Literal) && p.declaresAt(at-1):
		return fmt.Sprintf("no colon comes between a name and its type: write %s %s", prev.Literal, next.Literal)
	case tok.Type == token.LT && prev.Type == token.IDENT && (isCapitalised(prev.Literal) || at > 1 && p.toks[at-2].Type == token.FUNC):
		return fmt.Sprintf("type arguments are written in brackets: %s[T]", prev.Literal)
	case tok.Type == token.LBRACKET && next.Type == token.RBRACKET:
		return "a list type is written List[Int], not []Int"
	case tok.Type == token.ASSIGN && (prev.Type == token.PLUS || prev.Type == token.MINUS || prev.Type == token.STAR || prev.Type == token.SLASH) && adjacent(prev, tok),
		tok.Type == token.PLUS && prev.Type == token.PLUS && adjacent(prev, tok):
		return "a binding is never changed: bind a new name, as total := count + 1"
	case tok.Type == token.ASSIGN && prev.Type == token.NEQ && adjacent(prev, tok):
		return "not equal is written !="
	case tok.Type == token.ASSIGN && prev.Type == token.EQ && adjacent(prev, tok):
		return "equal is written =="
	case prev.Type == token.IDENT && prev.Literal == "new" && tok.Type == token.IDENT:
		return fmt.Sprintf("there is no new: call the type's name to build a value, as %s(...)", tok.Literal)
	case tok.Type == token.STRING && prev.Type == token.IDENT && prev.Literal == "f" && adjacent(prev, tok):
		return `there is no string interpolation: join with +, as "hello " + name`
	case tok.Type == token.LBRACE && head.Type == token.TYPE && prev.Type != token.EQ:
		return fmt.Sprintf("a type with fields or variants needs the word struct: type %s struct { ... }", second.Literal)
	case tok.Type == token.LBRACE && prev.Type == token.IDENT && isCapitalised(prev.Literal) && adjacent(prev, tok):
		return fmt.Sprintf("a struct value is built by calling its name with the fields in order: %s(1, 2)", prev.Literal)
	}
	return ""
}

// declaresAt reports whether the name at the token of index i is where one
// that takes a type is written: first on its line, or a parameter of a
// function's declaration or of a lambda.
func (p *Parser) declaresAt(i int) bool {
	if i == 0 || p.toks[i-1].Type == token.NEWLINE {
		return true
	}
	if t := p.toks[i-1].Type; t != token.LPAREN && t != token.COMMA {
		return false
	}
	// The bracket the name is in, and what stands before it.
	depth := 0
	for j := i - 1; j > 0; j-- {
		switch p.toks[j].Type {
		case token.RPAREN:
			depth++
		case token.LPAREN:
			if depth == 0 {
				before := p.toks[j-1].Type
				return before == token.FUNC || j > 1 && p.toks[j-2].Type == token.FUNC
			}
			depth--
		case token.NEWLINE:
			if depth == 0 {
				return false
			}
		}
	}
	return false
}

// afterBlock reports whether the token of index i follows the brace that
// closes a block, past line breaks: where an else is written.
func (p *Parser) afterBlock(i int) bool {
	for i--; i >= 0 && p.toks[i].Type == token.NEWLINE; i-- {
	}
	return i >= 0 && p.toks[i].Type == token.RBRACE
}

// matchBefore reports whether the token of index at is inside the braces of a
// match.
func (p *Parser) matchBefore(at int) bool {
	closed := 0
	for i := at - 1; i >= 0; i-- {
		switch p.toks[i].Type {
		case token.RBRACE:
			closed++
		case token.LBRACE:
			if closed > 0 {
				closed--
				continue
			}
			// A brace still open: a match's, if match is on its line.
			for j := i - 1; j >= 0 && p.toks[j].Type != token.NEWLINE && p.toks[j].Type != token.LBRACE; j-- {
				if p.toks[j].Type == token.MATCH {
					return true
				}
			}
		}
		if p.startsDeclaration(i) {
			break
		}
	}
	return false
}
