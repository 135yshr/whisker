package dialect

import "github.com/135yshr/whisker/pkg/token"

// Whisker is the plain-spoken dialect: eleven reserved words, `fn` for every
// function and `type` for every type declaration. Its specification is
// docs/spec.md.
//
// true, false, nil and the type names are not reserved: they are predeclared
// identifiers a program may bind again, so the lexer leaves them as IDENT and
// the parser decides what each one means where it is written.
var Whisker = &Dialect{
	Name:        "whisker",
	Ext:         ".wsk",
	LineComment: "//",
	BlockOpen:   "/*",
	BlockClose:  "*/",
	Pipe:        "|>",
	// A test function is testXxx: the prefix is followed by a capital.
	Prefixes: Prefixes{Test: "test", Prop: "prop", Fuzz: "fuzz", Output: "example"},
	// catwalk_ is the output-comparing prefix of the language Whisker was
	// forked from, and test_, prop_, fuzz_ and example_ were Whisker's own: a
	// function still written with one is refused with the name to write
	// instead.
	RetiredPrefixes: map[string]string{"catwalk_": "example", "test_": "test", "prop_": "prop", "fuzz_": "fuzz", "example_": "example"},
	// to_int and round are not in the core: the core has exactly seven
	// conversions, and finer ones go through Go packages. to_bytes and
	// to_runes are the old spellings of toBytes and toRunes, which give the
	// bytes and the code points of a String.
	Retired: map[string]string{
		"to_int":   "parseInt(s) reads text, truncate(x) drops the fraction of a Float",
		"to_bytes": "write toBytes(s)",
		"to_runes": "write toRunes(s)",
		"round":    "rounding is Go's: import go \"math\" and write math.round(x)",
		// par2 to par8 were one builtin for each count of functions, which
		// parallel takes any number of.
		"par2": parRetired,
		"par3": parRetired,
		"par4": parRetired,
		"par5": parRetired,
		"par6": parRetired,
		"par7": parRetired,
		"par8": parRetired,
	},
	Foreign: map[string]string{
		"length":    "len gives how many elements there are",
		"size":      "len gives how many elements there are",
		"toStr":     "write toString(x)",
		"str":       "write toString(x)",
		"String":    "write toString(x)",
		"println":   "write print(x)",
		"printf":    "write print(x), joining text with + and toString",
		"sprintf":   "join text with + and toString",
		"format":    "join text with + and toString",
		"echo":      "write print(x)",
		"forEach":   "write each(xs, f)",
		"foreach":   "write each(xs, f)",
		"push":      "append(xs, x) gives a new list",
		"True":      "write true",
		"False":     "write false",
		"null":      "a missing value is None, of an Option",
		"undefined": "a missing value is None, of an Option",
		"NULL":      "a missing value is None, of an Option",
		"none":      "write None",
		"some":      "write Some(x)",
	},
	// Whisker reaches Go's packages directly and has no packages of its own:
	// each of these names is answered with what to write instead.
	GoInstead: map[string]string{
		"file":    `import go "os"`,
		"env":     `import go "os"`,
		"http":    `import go "net/http"`,
		"clock":   `import go "time"`,
		"random":  `import go "math/rand/v2"`,
		"json":    `import go "encoding/json"`,
		"testing": "assert, assertEq and assertNot, which need no import",
	},
	ReturnWord: "return",
	// The words of docs/spec.md, "Contracts in English".
	Reading: Reading{
		ForEvery: "For every",
		SuchThat: "such that",
		When:     "When",
		Returns:  "returns without stopping",
		Result:   "its result",
		Is:       "is",
		True:     "true",
		False:    "false",
		And:      "and",
		Or:       "or",
		Not:      "not",
		Compare: map[token.TokenType]string{
			token.EQ:  "equal to",
			token.NEQ: "not equal to",
			token.LT:  "less than",
			token.LTE: "at most",
			token.GT:  "greater than",
			token.GTE: "at least",
		},
		Arith: map[token.TokenType]string{
			token.PLUS:    "%s plus %s",
			token.MINUS:   "%s minus %s",
			token.STAR:    "%s times %s",
			token.SLASH:   "%s divided by %s",
			token.PERCENT: "the remainder of %s divided by %s",
		},
		Minus:     "minus",
		Case:      "when",
		Otherwise: "otherwise",
	},
	keywords: map[string]token.TokenType{
		"let":    token.LET,
		"fn":     token.FUNC,
		"return": token.RETIRED, // the return statement was removed; the parser says so
		"if":     token.IF,
		"else":   token.ELSE,
		// Loops were removed; the words stay reserved so the parser can say so.
		"for":      token.RETIRED,
		"break":    token.RETIRED,
		"continue": token.RETIRED,
		"match":    token.MATCH,
		"type":     token.TYPE,
		"import":   token.IMPORT,
	},
	tokenNames: map[token.TokenType]string{
		token.LET:      "let",
		token.FUNC:     "fn",
		token.RETURN:   "return",
		token.IF:       "if",
		token.ELSE:     "else",
		token.MATCH:    "match",
		token.TYPE:     "type",
		token.IMPORT:   "import",
		token.IDENT:    "a name",
		token.INT:      "an integer",
		token.FLOAT:    "a float",
		token.UINT:     "an unsigned integer",
		token.STRING:   "a string",
		token.CHAR:     "a rune",
		token.NEWLINE:  "end of line",
		token.EOF:      "end of file",
		token.ASSIGN:   "=",
		token.DEFINE:   ":=",
		token.LPAREN:   "(",
		token.RPAREN:   ")",
		token.LBRACE:   "{",
		token.RBRACE:   "}",
		token.LBRACKET: "[",
		token.RBRACKET: "]",
		token.COMMA:    ",",
		token.COLON:    ":",
		token.ARROW:    "=>",
		token.PIPE:     "|>",
		token.BAR:      "|",
		token.DOTDOT:   "..",
		token.DOT:      ".",
	},
}

// parRetired is what is said of each of par2 to par8.
const parRetired = "write parallel(f1, f2, …), which takes two or more functions"
