// Package dialect holds what one surface language on top of the shared
// compiler spells differently from another: which words are reserved and which
// token each one lexes to, how a comment is
// written, how the pipe is written, how a token is named in an error
// message, and the words a contract is said in.
//
// Everything past the parser — the AST, the checker, codegen, the interpreter
// and the runtime — reads Whisker's table: dialect.Whisker is the one language
// offered.
package dialect

import (
	"maps"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/token"
)

// Dialect is one surface language.
type Dialect struct {
	// Name is the dialect's own name, as the CLI is called: "whisker".
	Name string
	// Ext is the source file extension, dot included.
	Ext string
	// LineComment opens a comment that runs to the end of the line. The
	// comment token's literal keeps it.
	LineComment string
	// BlockOpen and BlockClose delimit a block comment. The comment token's
	// literal is what lies between them.
	BlockOpen, BlockClose string
	// Pipe is how the pipe operator is written.
	Pipe string
	// Prefixes are the name prefixes that mark a test function in a test file.
	Prefixes Prefixes
	// RetiredPrefixes maps a prefix the dialect no longer reads to the one that
	// replaced it, so a function still written with the old one can be refused
	// with a rename instead of being left unrun. Nil when nothing was retired.
	RetiredPrefixes map[string]string
	// GoInstead, when set, means the dialect has no packages of its own
	// (file, http, ...): each such name is mapped to what a program writes instead, a Go
	// package to import or a sentence saying what to use.
	GoInstead map[string]string
	// ReturnWord is the word that was the return statement. It
	// is reserved (token.RETIRED) and the parser refuses it; only the
	// formatter, which migrates old sources, reads it as token.RETURN (see
	// WithReturn).
	ReturnWord string
	// Retired maps a builtin name that is gone, as the dialect wrote it, to
	// what its programs write instead. The builtin itself is not in
	// pkg/builtins any more: the name is only kept to say so.
	Retired map[string]string
	// Foreign holds what to write instead of a name of another language, by
	// that name. It only words the error of a name a program never defined.
	Foreign map[string]string
	// Reading holds the words a contract clause is said in, in plain English,
	// above the theorem `export lean` writes of it.
	Reading Reading

	keywords map[string]token.TokenType
	// tokenNames overrides how a token type is named in an error message.
	tokenNames map[token.TokenType]string
}

// Prefixes are the name prefixes by which a test file marks its functions.
// Every one is a table entry, so no prefix is written into codegen, the
// compiler or the CLI.
type Prefixes struct {
	// Test marks a function that asserts: it passes unless it fails.
	Test string
	// Prop marks a property test, run on generated inputs.
	Prop string
	// Fuzz marks a fuzz target, and the file prefix of a fuzz file.
	Fuzz string
	// Output marks a function whose printed output is compared with the
	// comment block at the end of its body (`Output:`), as Go's Example
	// functions are.
	Output string
}

// Reading is how a contract is said in English: one fixed form for each
// operator and for a match, so that the sentence is read off the clause and
// says nothing the clause does not. A call, a field, an index, a literal and
// whatever else has no form here is written as the program wrote it.
type Reading struct {
	// ForEvery and SuchThat open a theorem about parameters, and When one
	// about none that has a requires: "For every s such that allUsable(s):".
	ForEvery, SuchThat, When string
	// Returns is said of the call, before what its ensures says of the
	// result: "password2(s) returns without stopping".
	Returns string
	// Result is the returned value, written on its own: "its result".
	Result string
	// Is joins a value to what is said of it: "len(s) is less than 12". Of
	// two such in a row about one value, the second leaves out the value and
	// Is: "len(s) is less than 12 or greater than 64".
	Is string
	// True and False are said of a value that is a Bool: "its result is
	// true", and with Not, "flag is false".
	True, False string
	// And, Or and Not are &&, || and !.
	And, Or, Not string
	// Compare are the comparisons, said after Is: "less than".
	Compare map[token.TokenType]string
	// Arith are the operators of arithmetic, each with %s where its left
	// operand and its right go: "%s plus %s". Minus is - written before one
	// value.
	Arith map[token.TokenType]string
	Minus string
	// Case opens an arm of a match, and Otherwise is the arm of _: "when its
	// result is Some(x), x is greater than 0; otherwise, false".
	Case, Otherwise string
}

// RenamedPrefix reports whether name starts with a prefix the dialect retired,
// and if so returns name written with the prefix that replaced it.
func (d *Dialect) RenamedPrefix(name string) (renamed string, ok bool) {
	for _, old := range slices.Sorted(maps.Keys(d.RetiredPrefixes)) {
		if rest, found := strings.CutPrefix(name, old); found {
			return d.RetiredPrefixes[old] + Pascal(rest), true
		}
	}
	return "", false
}

// HasPrefix reports whether name carries the test prefix: the prefix must be
// followed by a capital or a digit, so that testimony is not a test and
// testParse is. A name of an imported file carries none: the test runner calls
// what the file it is run on declares.
func HasPrefix(name, prefix string) bool {
	rest, ok := strings.CutPrefix(name, prefix)
	if !ok || prefix == "" {
		return ok
	}
	if rest == "" {
		return false
	}
	if strings.Contains(name, LabelSep) {
		return false
	}
	r := rune(rest[0])
	return r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}

// TrimPrefix is name without the prefix (see HasPrefix). What is left starts
// with a capital: testParse is Parse.
func TrimPrefix(name, prefix string) string {
	return strings.TrimPrefix(name, prefix)
}

// Pascal writes a snake_case name as PascalCase: read_file is ReadFile.
func Pascal(name string) string {
	var b strings.Builder
	up := true
	for _, r := range name {
		if r == '_' {
			up = true
			continue
		}
		if up {
			b.WriteString(strings.ToUpper(string(r)))
			up = false
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Camel writes a snake_case name as camelCase: read_file is readFile. A name
// with no underscore is returned as it is, and leading and trailing
// underscores are dropped.
func Camel(name string) string {
	if !strings.Contains(name, "_") {
		return name
	}
	p := Pascal(name)
	if p == "" {
		return name
	}
	return strings.ToLower(p[:1]) + p[1:]
}

// Lookup returns the token type a word lexes to: a keyword's own type, or
// IDENT for anything the dialect does not reserve.
func (d *Dialect) Lookup(word string) token.TokenType {
	if t, ok := d.keywords[word]; ok {
		return t
	}
	return token.IDENT
}

// WithReturn is a copy of the dialect whose keyword table still maps
// ReturnWord to token.RETURN, so that an old source with a return statement
// can be read. It is for the formatter alone, which rewrites the returns it can;
// the compiler, the linter, the playground and every other reader use the
// dialect itself, which refuses the word.
func (d *Dialect) WithReturn() *Dialect {
	c := *d
	c.keywords = maps.Clone(d.keywords)
	c.keywords[d.ReturnWord] = token.RETURN
	return &c
}

// Keywords lists the dialect's reserved words, in order.
func (d *Dialect) Keywords() []string {
	return slices.Sorted(maps.Keys(d.keywords))
}

// Spelling returns the word the dialect writes a keyword token as.
func (d *Dialect) Spelling(t token.TokenType) (string, bool) {
	for word, kt := range d.keywords {
		if kt == t {
			return word, true
		}
	}
	return "", false
}

// TokenName is how an error message names a token type.
func (d *Dialect) TokenName(t token.TokenType) string {
	if name, ok := d.tokenNames[t]; ok {
		return name
	}
	return t.String()
}

// SumPrefix opens the internal name of a built-in sum type or constructor: the
// AST holds Some as __Some, so that a program may declare a variant of its own
// called Some (see pkg/prelude).
const SumPrefix = "__"

var sumWords = map[string]bool{"Option": true, "Result": true, "Some": true, "None": true, "Ok": true, "Err": true}

// LabelSep stands between the label of an imported file and a name it declares,
// in the names of a program put together of several files (see pkg/link). No
// program can write it: it is not a letter.
const LabelSep = "·"

// Qualified is name as the file with that label declares it.
func Qualified(label, name string) string { return label + LabelSep + name }

// Unqualified is name as the file that declares it writes it.
func Unqualified(name string) string {
	if i := strings.LastIndex(name, LabelSep); i >= 0 {
		return name[i+len(LabelSep):]
	}
	return name
}

// SharedWord is the shared word for the internal name of a built-in sum type
// or constructor (__Some is Some), a name of an imported file as that file
// writes it, and name itself for any other.
func SharedWord(name string) string {
	name = Unqualified(name)
	if word, ok := strings.CutPrefix(name, SumPrefix); ok && sumWords[word] {
		return word
	}
	return name
}

// SpellSum is how the dialect writes a name the AST holds: the internal name
// of a built-in sum type or constructor in its shared word (Some for __Some),
// any other name as it is. A nil dialect writes the same.
func (d *Dialect) SpellSum(name string) string {
	return SharedWord(name)
}
