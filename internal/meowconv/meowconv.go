// Package meowconv rewrites a Meow program as a Whisker one. It is a throwaway:
// it exists to move what was written in the Meow dialect (testdata/*.nyan and
// the Meow sources inside Go tests) to Whisker, and is deleted once that is done.
//
// The conversion works on the Meow lexer's tokens. Most tokens are one word for
// one word; the rewrites that are not are `nyan x = v` (a binding), `sniff (c)`
// and `peek (v)` (parentheses that Whisker does not write), `kitty`, `breed` and
// `collar` (type declarations), `nab "p" tag a` (an import's alias), and, in a
// test file, `meow test_x()` (a test is a value in Whisker).
package meowconv

import (
	"fmt"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/parser"
	"github.com/135yshr/whisker/pkg/token"
)

// words are the words that have exactly one Whisker spelling wherever they stand.
var words = map[string]string{
	"meow": "fn", "paw": "fn", "pounce": "effect",
	"sniff": "if", "scratch": "else", "peek": "match", "nab": "import",
	"yarn": "true", "hairball": "false",
	"int": "Int", "float": "Float", "uint": "UInt", "string": "String", "bool": "Bool", "unit": "Unit",
	"litter": "List", "basket": "Dict",
	"hunt": "Option", "landing": "Result",
	"caught": "Some", "missed": "None", "landed": "Ok", "tumbled": "Err",
	"beg": "requires", "vow": "ensures", "prey": "result",
}

// typeWords are the names that mean a type only where a type is written.
var typeWords = map[string]string{"mystery": "Dynamic", "palate": "Decoder"}

// reservedInWhisker are Whisker's reserved words, which a Meow program may use
// as a name.
var reservedInWhisker = map[string]bool{
	"let": true, "fn": true, "return": true, "if": true, "else": true, "for": true,
	"break": true, "continue": true, "match": true, "type": true, "import": true,
}

type tok struct {
	typ        token.TokenType
	lit        string
	start, end int
	gap        string // the source between the previous token and this one
	text       string // what this token is written as
	skipGap    bool
	typePos    bool // a name written where a type is
	fixed      bool // already written, and not to be written again
}

// Convert rewrites the Meow source as Whisker. A file whose name ends in
// _test.nyan has its test_ functions written as test values.
func Convert(src, filename string) (string, error) {
	src = strings.TrimPrefix(strings.ReplaceAll(src, "\r\n", "\n"), "\xEF\xBB\xBF")
	meow := dialect.Meow
	toks, err := lex(src, filename, meow)
	if err != nil {
		return "", err
	}
	prog, errs := parser.New(lexer.NewWithDialect(src, filename, meow).Tokens()).Parse()
	if len(errs) > 0 {
		return "", fmt.Errorf("%s: not a valid meow program: %v", filename, errs[0])
	}
	typeAt := typePositions(prog)
	c := &conv{toks: toks, isTest: strings.HasSuffix(filename, "_test.nyan"), meow: meow}
	for i := range c.toks {
		t := &c.toks[i]
		t.text = src[t.start:t.end]
		line, col := lineCol(src, t.start)
		t.typePos = typeAt[[2]int{line, col}]
	}
	if err := c.run(); err != nil {
		return "", fmt.Errorf("%s: %w", filename, err)
	}
	return c.output(), nil
}

// lex reads the source as Meow and finds where each token starts and ends.
func lex(src, filename string, d *dialect.Dialect) ([]tok, error) {
	starts := lineStarts(src)
	var out []tok
	prev := 0
	for t := range lexer.NewWithDialect(src, filename, d).Tokens() {
		if t.Type == token.ILLEGAL {
			return nil, fmt.Errorf("%s:%d:%d: illegal token %q", filename, t.Pos.Line, t.Pos.Column, t.Literal)
		}
		start := offset(src, starts, t.Pos.Line, t.Pos.Column)
		var end int
		switch {
		case t.Type == token.EOF:
			end = len(src)
			start = len(src)
		case t.Type == token.STRING:
			end = start + len(t.Literal) + 2
		case t.Type == token.COMMENT && t.BlockComment:
			end = start + len(d.BlockOpen) + len(t.Literal) + len(d.BlockClose)
		default:
			end = start + len(t.Literal)
		}
		out = append(out, tok{typ: t.Type, lit: t.Literal, start: start, end: end, gap: src[prev:start]})
		prev = end
		if t.Type == token.EOF {
			break
		}
	}
	return out, nil
}

func lineStarts(src string) []int {
	starts := []int{0}
	for i, r := range src {
		if r == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// offset is the byte offset of a 1-based line and rune column.
func offset(src string, starts []int, line, col int) int {
	p := starts[line-1]
	for range col - 1 {
		_, n := utf8.DecodeRuneInString(src[p:])
		p += n
	}
	return p
}

func lineCol(src string, off int) (line, col int) {
	line, col = 1, 1
	for i, r := range src {
		if i >= off {
			break
		}
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

// typePositions are the positions of the names the program writes as a type.
func typePositions(prog *ast.Program) map[[2]int]bool {
	at := map[[2]int]bool{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Struct:
			if nt, ok := v.Interface().(ast.NamedType); ok {
				at[[2]int{nt.Token.Pos.Line, nt.Token.Pos.Column}] = true
			}
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		}
	}
	walk(reflect.ValueOf(prog))
	return at
}

type conv struct {
	toks   []tok
	isTest bool
	meow   *dialect.Dialect

	// bound is every name the program writes for itself, and used the Whisker
	// name of every builtin it calls: a name in both is a clash.
	bound    map[string]bool
	used     map[string]bool
	declared map[string]bool
	shadows  map[string]bool
	err      error
}

func (c *conv) prev(i int) *tok {
	for j := i - 1; j >= 0; j-- {
		if c.toks[j].typ != token.COMMENT && c.toks[j].typ != token.NEWLINE {
			return &c.toks[j]
		}
	}
	return nil
}

func (c *conv) next(i int) int {
	for j := i + 1; j < len(c.toks); j++ {
		if c.toks[j].typ != token.COMMENT && c.toks[j].typ != token.NEWLINE {
			return j
		}
	}
	return len(c.toks) - 1
}

// match is the index of the token that closes the one at i.
func (c *conv) match(i int) int {
	open := c.toks[i].typ
	var closer token.TokenType
	switch open {
	case token.LPAREN:
		closer = token.RPAREN
	case token.LBRACE:
		closer = token.RBRACE
	default:
		closer = token.RBRACKET
	}
	depth := 0
	for j := i; j < len(c.toks); j++ {
		switch c.toks[j].typ {
		case open:
			depth++
		case closer:
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

func (c *conv) run() error {
	c.bound = map[string]bool{}
	c.used = map[string]bool{}
	c.declared = map[string]bool{}
	c.shadows = map[string]bool{}
	// A function the program declares is its own wherever it is named, even
	// when a builtin has the name too. A binding of such a name is not: before
	// it the name is the builtin, so which one a use means needs a reader.
	for i, t := range c.toks {
		if n := c.next(i); t.typ == token.FUNC && c.toks[n].typ == token.IDENT {
			c.declared[c.toks[n].lit] = true
		} else if t.typ == token.LET && c.toks[n].typ == token.IDENT {
			c.shadows[c.toks[n].lit] = true
		}
	}
	for i := 0; i < len(c.toks); i++ {
		t := &c.toks[i]
		switch t.typ {
		case token.COMMENT:
			c.comment(t)
		case token.LET:
			c.let(i)
		case token.IF:
			t.text = "if"
			c.unparen(i)
		case token.MATCH:
			t.text = "match"
			c.unparen(i)
		case token.STRUCT:
			t.text = "type"
			c.kitty(i)
		case token.ALIAS:
			t.text = "type"
		case token.NEWTYPE:
			t.text = "type"
			c.collar(i)
		case token.IMPORT:
			c.imp(i)
		case token.FUNC:
			if err := c.fn(i); err != nil {
				return err
			}
		case token.PIPE:
			t.text = "|>"
		default:
			c.word(i)
		}
	}
	if c.err != nil {
		return c.err
	}
	for name := range c.used {
		if c.bound[name] {
			return fmt.Errorf("the name %s is both a builtin it calls and a name the program writes", name)
		}
	}
	return nil
}

func (c *conv) comment(t *tok) {
	if t.text == "" {
		return
	}
	if strings.HasPrefix(t.text, c.meow.BlockOpen) {
		t.text = "/*" + t.lit + "*/"
		return
	}
	t.text = "//" + strings.TrimPrefix(t.lit, c.meow.LineComment)
}

// drop removes token i, and the space that stood before it too when its own
// gap is dropped.
func (c *conv) drop(i int, ownGap bool) {
	c.toks[i].text = ""
	if ownGap {
		c.toks[i].skipGap = true
	}
}

// let writes `nyan x = v` as `x := v` and `nyan (a, b) = v` as `(a, b) := v`.
func (c *conv) let(i int) {
	c.drop(i, false)
	j := c.next(i)
	c.toks[j].skipGap = true
	depth := 0
	for k := i + 1; k < len(c.toks); k++ {
		switch c.toks[k].typ {
		case token.LPAREN, token.LBRACKET, token.LBRACE:
			depth++
		case token.RPAREN, token.RBRACKET, token.RBRACE:
			depth--
		case token.ASSIGN:
			if depth == 0 {
				c.toks[k].text = ":="
				return
			}
		case token.NEWLINE, token.EOF:
			if depth == 0 {
				return
			}
		}
	}
}

// unparen removes the parentheses that follow sniff and peek.
func (c *conv) unparen(i int) {
	j := c.next(i)
	if c.toks[j].typ != token.LPAREN {
		return
	}
	k := c.match(j)
	if k < 0 {
		return
	}
	// `sniff(c)` has no space before the parenthesis, and `sniff c` needs one.
	if c.toks[j].gap == "" {
		c.toks[j].gap = " "
	}
	c.toks[j].text = ""
	c.toks[c.next(j)].skipGap = true
	c.toks[k].text = ""
	c.toks[k].skipGap = true
}

// kitty writes `kitty T { fields }` as `type T struct { fields }`, a field's
// `name: type` as `name type`.
func (c *conv) kitty(i int) {
	open := -1
	for j := i + 1; j < len(c.toks); j++ {
		if c.toks[j].typ == token.LBRACE {
			open = j
			break
		}
	}
	if open < 0 {
		return
	}
	closer := c.match(open)
	c.toks[open].text = "struct {"
	for j := open + 1; j < closer; j++ {
		if c.toks[j].typ != token.COLON {
			continue
		}
		c.toks[j].text = ""
		c.toks[j].skipGap = true
		if n := c.next(j); c.toks[n].gap == "" {
			c.toks[n].gap = " "
		}
	}
}

// collar writes `collar T = U` as `type T U`.
func (c *conv) collar(i int) {
	for j := i + 1; j < len(c.toks); j++ {
		if c.toks[j].typ == token.ASSIGN {
			c.toks[j].text = ""
			c.toks[j].skipGap = true
			return
		}
		if c.toks[j].typ == token.NEWLINE {
			return
		}
	}
}

// imp writes `nab go "p" tag a` as `import go a "p"`.
func (c *conv) imp(i int) {
	c.toks[i].text = "import"
	str, tag := -1, -1
	for j := i + 1; j < len(c.toks) && c.toks[j].typ != token.NEWLINE && c.toks[j].typ != token.EOF; j++ {
		switch {
		case c.toks[j].typ == token.STRING:
			str = j
		case c.toks[j].typ == token.IDENT && c.toks[j].lit == "tag" && str >= 0:
			tag = j
		}
	}
	if str < 0 || tag < 0 {
		return
	}
	alias := c.next(tag)
	name := dialect.Camel(c.toks[alias].lit)
	c.bound[name] = true
	c.toks[str].text = name + " " + c.toks[str].text
	c.toks[tag].text, c.toks[tag].skipGap, c.toks[tag].fixed = "", true, true
	c.toks[alias].text, c.toks[alias].skipGap, c.toks[alias].fixed = "", true, true
}

// fn writes the declaration of a function. In a test file, a test_ function is a
// test value: `testX := test("test_x", fn() { ... })`.
func (c *conv) fn(i int) error {
	c.toks[i].text = "fn"
	n := c.next(i)
	name := c.toks[n]
	if name.typ != token.IDENT {
		return nil
	}
	c.bound[c.rename(name.lit)] = true
	if !c.isTest || !strings.HasPrefix(name.lit, "test_") {
		return nil
	}
	lp := c.next(n)
	if c.toks[lp].typ != token.LPAREN || c.toks[c.next(lp)].typ != token.RPAREN {
		return fmt.Errorf("a test function takes no parameters: %s", name.lit)
	}
	open := c.next(c.next(lp))
	if c.toks[open].typ != token.LBRACE {
		return fmt.Errorf("a test function has no return type: %s", name.lit)
	}
	closer := c.match(open)
	effect := false
	if p := c.prev(i); p != nil && p.typ == token.EFFECT {
		effect = true
		for j := i - 1; j >= 0; j-- {
			if c.toks[j].typ == token.EFFECT {
				c.toks[j].text = ""
				c.toks[j].fixed = true
				break
			}
		}
	}
	c.toks[i].text = ""
	c.toks[i].skipGap = effect
	c.toks[n].skipGap = true
	c.toks[n].fixed = true
	fnWord := "fn"
	if effect {
		fnWord = "effect fn"
	}
	c.toks[n].text = c.rename(name.lit) + ` := test("` + name.lit + `", ` + fnWord
	c.toks[closer].text += ")"
	return nil
}

// rename writes a name of the program the way Whisker does: camelCase, and
// example for catwalk_.
func (c *conv) rename(name string) string {
	if rest, ok := strings.CutPrefix(name, "catwalk_"); ok {
		return "example" + dialect.Pascal(rest)
	}
	if strings.HasPrefix(name, "_") {
		return name
	}
	if r, _ := utf8.DecodeRuneInString(name); unicode.IsUpper(r) {
		return dialect.Pascal(name)
	}
	return dialect.Camel(name)
}

// lowerLeadingCapitals lowers the run of capitals a Go name starts with:
// ToUpper is toUpper, UTC is utc, HTMLEscape is htmlEscape. It is
// pkg/checker's rule for a member name.
func lowerLeadingCapitals(name string) string {
	r := []rune(name)
	n := 0
	for n < len(r) && unicode.IsUpper(r[n]) {
		n++
	}
	if n > 1 && n < len(r) && unicode.IsLower(r[n]) {
		n--
	}
	for i := range n {
		r[i] = unicode.ToLower(r[i])
	}
	return string(r)
}

// word writes an identifier or a word-like token.
func (c *conv) word(i int) {
	t := &c.toks[i]
	if t.fixed {
		return
	}
	afterDot := false
	if p := c.prev(i); p != nil && p.typ == token.DOT {
		afterDot = true
	}
	switch {
	case t.typ == token.EFFECT:
		t.text = "effect"
	case t.typ == token.IDENT || t.typ.IsKeyword() || t.typ == token.TYPE_INT:
		if afterDot {
			// A member of a Go package, or a field. Go's own spelling
			// (ToValidUTF8, UTC) lowers its leading capitals; snake_case is
			// camelCased.
			t.text = lowerLeadingCapitals(c.rename(t.lit))
			return
		}
		if w, ok := words[t.lit]; ok {
			t.text = w
			return
		}
		if w, ok := typeWords[t.lit]; ok && t.typePos {
			t.text = w
			return
		}
		if t.typ.IsKeyword() && t.typ != token.IDENT {
			t.text = c.builtin(t)
			return
		}
		if t.typ == token.IDENT {
			c.ident(t)
		}
	}
}

// builtin writes a keyword that is a builtin's name.
func (c *conv) builtin(t *tok) string {
	if name, ok := dialect.Whisker.BuiltinName(t.lit); ok {
		c.used[name] = true
		return name
	}
	return t.lit
}

var canon = func() map[string]bool {
	m := map[string]bool{}
	for _, n := range builtins.Names() {
		m[n] = true
	}
	return m
}()

func (c *conv) ident(t *tok) {
	if canon[t.lit] && !c.declared[t.lit] {
		if c.shadows[t.lit] && c.err == nil {
			c.err = fmt.Errorf("%q is a builtin and also a name the program binds: convert by hand", t.lit)
		}
		name, _ := dialect.Whisker.BuiltinName(t.lit)
		name = dialect.Camel(name)
		t.text = name
		c.used[name] = true
		return
	}
	t.text = c.rename(t.lit)
	if reservedInWhisker[t.text] {
		t.text += "Value"
	}
	c.bound[t.text] = true
}

func (c *conv) output() string {
	var b strings.Builder
	for _, t := range c.toks {
		if !t.skipGap {
			b.WriteString(t.gap)
		}
		b.WriteString(t.text)
	}
	return b.String()
}
