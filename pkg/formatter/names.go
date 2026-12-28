package formatter

import (
	"slices"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/whisker"
)

// oldTypes are the spellings Whisker's built-in types had before they were
// PascalCase, each with the name that replaced it.
var oldTypes = map[string]string{
	"int":    "Int",
	"float":  "Float",
	"string": "String",
	"bool":   "Bool",
	"error":  "Error",
	"list":   "List",
	"dict":   "Dict",
	"unit":   "Unit",
}

// migrateNames moves a Whisker source over to the spellings it has now, where
// that can be done by reading tokens alone, so that it works on a source the
// parser no longer reads:
//
//   - the built-in types are PascalCase: int is Int, list[int] is List[Int];
//   - string(v) is toString(v), the one old conversion that has one new name;
//   - a name with an underscore is camelCase: unwrap_or is unwrapOr, test_add
//     is testAdd, parse_age is parseAge, and so are fields and parameters;
//   - a member is written with a lowercase first letter: strings.ToUpper is
//     strings.toUpper. What a file imported declares keeps its capital.
//
// int(v) and float(v) are left as written: which of parseInt, truncate,
// parseFloat and toFloat is meant depends on the type of v, and the compiler's
// message for them says so. Strings and comments are never touched.
func migrateNames(toks []token.Token) []token.Token {
	// A type word a program binds for itself is that name, not the type.
	bound := map[string]bool{}
	for i, t := range toks {
		if t.Type != token.IDENT {
			continue
		}
		if _, isType := oldTypes[t.Literal]; !isType {
			continue
		}
		// `x float := 1` annotates x with the type; `float := 1` binds float.
		binds := i+1 < len(toks) && toks[i+1].Type == token.DEFINE && startsStatement(toks, i)
		if binds || i > 0 && toks[i-1].Type == token.FUNC {
			bound[t.Literal] = true
		}
	}
	// In a program with a model, error is the type of a Go error.
	modelLines := modelLayout(toks)
	if len(modelLines) > 0 {
		bound["error"] = true
	}
	files := whisker.ImportedFiles(slices.DeleteFunc(slices.Clone(toks), func(t token.Token) bool { return t.Type == token.COMMENT }))
	out := make([]token.Token, len(toks))
	copy(out, toks)
	// before is the token n places before the one at i, comments aside.
	before := func(i, n int) token.Token {
		for i--; i >= 0; i-- {
			if toks[i].Type == token.COMMENT {
				continue
			}
			n--
			if n == 0 {
				return toks[i]
			}
		}
		return token.Token{Type: token.NEWLINE}
	}
	// ofFile reports whether the member at i is one of a file imported, which
	// can be in parentheses: money.Price, or (money).Price.
	ofFile := func(i int) bool {
		n := 2
		for before(i, n).Type == token.RPAREN {
			n++
		}
		in := n - 2
		if !files[before(i, n).Literal] {
			return false
		}
		for range in {
			n++
			if before(i, n).Type != token.LPAREN {
				return false
			}
		}
		last := before(i, n+1).Type
		return last != token.DOT && (in == 0 || last != token.IDENT && last != token.RPAREN && last != token.RBRACKET)
	}
	for i, t := range toks {
		if t.Type != token.IDENT && t.Type != token.TYPE_UNIT {
			continue
		}
		lit := t.Literal
		member := i > 0 && toks[i-1].Type == token.DOT
		next := token.EOF
		if i+1 < len(toks) {
			next = toks[i+1].Type
		}
		renamed := lit
		switch {
		case member && i >= 3 && toks[i-3].Literal == "model" && startsStatement(toks, i-3):
			// The interface of a model keeps the spelling of the type.
		case modelLines[i]:
			// So does the method a line of a model names.
		case member && ofFile(i):
			// A name another file declares, of a type or a constructor too.
			renamed = camelName(lit)
		case member:
			renamed = lowerMember(lit)
		case oldTypes[lit] != "" && !bound[lit]:
			switch {
			case next == token.COLON:
			case (next == token.DEFINE || next == token.ASSIGN) && startsStatement(toks, i):
			case next == token.LPAREN:
				if lit == "string" {
					renamed = "toString"
				}
			default:
				renamed = oldTypes[lit]
			}
		default:
			renamed = camelName(lit)
		}
		if renamed != lit {
			out[i].Literal = renamed
			out[i].Type = token.IDENT
		}
	}
	return out
}

// lowerMember writes a member name with a lowercase first letter, and as
// camelCase: ToUpper is toUpper, to_upper is toUpper, and an initialism that
// is the whole name is lowercase, URL being url.
func lowerMember(name string) string {
	if name == "" {
		return name
	}
	if name == strings.ToUpper(name) && !strings.Contains(name, "_") {
		return strings.ToLower(name)
	}
	name = camelName(name)
	r := []rune(name)
	if unicode.IsUpper(r[0]) {
		r[0] = unicode.ToLower(r[0])
	}
	return string(r)
}

// camelName writes a snake_case name as camelCase, and leaves any other name
// alone. A constructor or type, which starts with a capital, is PascalCase
// instead, and a name in capitals (MAX_SIZE) is lowered first.
func camelName(name string) string {
	// A name the compiler made, such as __s, is not the program's to spell.
	if name == "_" || !strings.Contains(name, "_") || strings.HasPrefix(name, "__") {
		return name
	}
	if rest, ok := strings.CutPrefix(name, "catwalk_"); ok {
		return "example" + dialect.Pascal(rest)
	}
	if name == strings.ToUpper(name) {
		name = strings.ToLower(name)
	}
	if unicode.IsUpper([]rune(name)[0]) {
		return dialect.Pascal(name)
	}
	return dialect.Camel(strings.TrimLeft(name, "_"))
}

// RewriteNames applies the name migration of migrateNames to source and
// changes nothing else in it: no whitespace is reformatted and no comment
// touched, which is what a caller that holds a source inside another text (an
// example in a test, a code block in a document) needs.
func RewriteNames(source, filename string) string {
	var toks []token.Token
	for tok := range lexer.NewWithDialect(source, filename, readsReturn).Tokens() {
		toks = append(toks, tok)
		if tok.Type == token.EOF {
			break
		}
	}
	moved := migrateNames(toks)
	lines := strings.Split(source, "\n")
	// Edits go from the last token to the first, so an earlier column is still
	// where it was read.
	for i := len(toks) - 1; i >= 0; i-- {
		if toks[i].Literal == moved[i].Literal || toks[i].Type != token.IDENT {
			continue
		}
		line := []rune(lines[toks[i].Pos.Line-1])
		col := toks[i].Pos.Column - 1
		n := len([]rune(toks[i].Literal))
		if col < 0 || col+n > len(line) || string(line[col:col+n]) != toks[i].Literal {
			continue
		}
		lines[toks[i].Pos.Line-1] = string(line[:col]) + moved[i].Literal + string(line[col+n:])
	}
	return strings.Join(lines, "\n")
}

// startsStatement reports whether the token at i begins a statement, so that a
// name followed by := there is the name being bound and not a type.
func startsStatement(toks []token.Token, i int) bool {
	if i == 0 {
		return true
	}
	switch toks[i-1].Type {
	case token.NEWLINE, token.LBRACE, token.RBRACE, token.COMMENT:
		return true
	}
	return false
}
