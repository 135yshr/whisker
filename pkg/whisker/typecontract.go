package whisker

import (
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/token"
)

// A struct takes requires clauses after its fields, on lines of their own or on
// the line of the closing brace:
//
//	type Range struct { lo Int, hi Int }
//	  requires lo <= hi
//
// No brace follows a type's clauses, so unlike a signature's they are told from
// the statement that may stand there instead: requires is a name like any other,
// and `requires := 4` after a type is still a binding.

// TypeClauseWords are the positions of the words that open the clauses of the
// types a file declares. The formatter lays each on a line of its own, and
// only the parser tells one from a statement.
func TypeClauseWords(tokens func(func(token.Token) bool)) []token.Position {
	p := New(tokens)
	p.Parse()
	return p.typeClauseWords
}

// typeClauseAhead reports whether a clause of the type declaration just read
// comes next, past any line breaks.
func (p *Parser) typeClauseAhead() bool {
	n := 0
	for p.peekAt(n).Type == token.NEWLINE {
		n++
	}
	word := p.peekAt(n)
	if word.Type != token.IDENT || word.Literal != "requires" && word.Literal != "ensures" {
		return false
	}
	switch p.peekAt(n + 1).Type {
	case token.ASSIGN, token.DEFINE:
		return false
	case token.LPAREN, token.LBRACKET, token.DOT, token.PIPE, token.NEWLINE, token.EOF:
		// In a file that binds the word, these say the name is used.
		if p.bindsWord(word.Literal) {
			return false
		}
	}
	return !p.defineOnLine(n + 1)
}

// defineOnLine reports whether a := stands outside every bracket between the
// token n places on and the end of its line: the line is then a binding with a
// written type, `requires Int := 4`, and no expression holds one there.
func (p *Parser) defineOnLine(n int) bool {
	depth := 0
	for ; ; n++ {
		switch p.peekAt(n).Type {
		case token.LPAREN, token.LBRACKET, token.LBRACE:
			depth++
		case token.RPAREN, token.RBRACKET, token.RBRACE:
			depth--
		case token.DEFINE:
			if depth <= 0 {
				return true
			}
		case token.NEWLINE:
			if depth <= 0 {
				return false
			}
		case token.EOF:
			return false
		}
	}
}

// bindsWord reports whether the file declares a function or a binding called
// word, anywhere in it.
func (p *Parser) bindsWord(word string) bool {
	for i, t := range p.toks {
		if t.Type != token.IDENT || t.Literal != word {
			continue
		}
		if i > 0 && p.toks[i-1].Type == token.FUNC || i+1 < len(p.toks) && p.toks[i+1].Type == token.DEFINE {
			return true
		}
	}
	return false
}

// parseTypeClauses reads the clauses after the declaration of the type called
// name. They are added to k; a declaration that is not a struct has none to add
// them to, and what says what it is instead.
func (p *Parser) parseTypeClauses(name string, k *ast.StructStmt, what string) {
	p.pushScope()
	defer p.popScope()
	if k != nil {
		// A field takes over a predeclared name, as a parameter does.
		for _, f := range k.Fields {
			p.bind(f.Name)
		}
	}
	refused := false
	for p.typeClauseAhead() {
		p.skipNewlines()
		kw, id, expr := p.parseClause()
		p.typeClauseWords = append(p.typeClauseWords, kw.Pos)
		switch {
		case k == nil:
			if !refused {
				p.errorf(kw.Pos, "only a struct takes requires clauses, and %s is %s", name, what)
				refused = true
			}
		case kw.Literal == "ensures":
			p.errorf(kw.Pos, "a type takes requires clauses, not ensures: write what holds of every value of %s with requires", name)
		case expr != nil:
			k.Requires = append(k.Requires, expr)
			k.RequiresIDs = withID(k.RequiresIDs, len(k.Requires)-1, id)
		}
		if !p.curIs(token.NEWLINE, token.EOF, token.RBRACE) && !p.isContractWord() {
			p.errorf(p.cur.Pos, "expected end of line but got %s", describe(p.cur))
			for !p.curIs(token.NEWLINE, token.EOF) {
				p.advance()
			}
		}
	}
}
