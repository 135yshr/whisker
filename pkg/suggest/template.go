package suggest

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/token"
)

// Candidate is one claim about a Go function, written as a Whisker function
// with a contract.
type Candidate struct {
	// Name is the Whisker function's.
	Name string
	// Source is its declaration.
	Source string
	// Stops says the claim is that the call does not stop, so that an input
	// that stops it breaks it.
	Stops bool
	// Helpers are the names of what Source uses, and Imports the lines that
	// import what it calls.
	Helpers []string
	Imports []string
}

// helpers are the functions candidates use, by name: what an input is cut
// down to, and what is compared.
var helpers = map[string]string{
	"lowercaseOf": keeping("lowercaseOf", "c >= 'a' && c <= 'z'"),
	"digitsOf":    keeping("digitsOf", "c >= '0' && c <= '9'"),
	"lettersOf":   keeping("lettersOf", "unicode.isLetter(c)"),
	// What is added to the lowercase letters is the one thing that differs
	// from lowercaseOf, so that a function that changes the case of a letter
	// does not hide what it does to the rest.
	"lowercaseAndMarksOf": keeping("lowercaseAndMarksOf",
		"c >= 'a' && c <= 'z' || unicode.isMark(c)"),
	"lowercaseAndZeroWidthOf": keeping("lowercaseAndZeroWidthOf",
		`c >= 'a' && c <= 'z' || c == '\u{200B}' || c == '\u{200C}' || c == '\u{200D}' || c == '\u{2060}' || c == '\u{FEFF}'`),
	"inkOf": `fn inkOf(s String) List[Rune] {
  filter(toRunes(s), fn(c Rune) { c != ' ' && (c < '\t' || c > '\r') })
}
`,
}

// helperImports are the Go packages a helper calls.
var helperImports = map[string]string{
	"lettersOf": "unicode", "lowercaseAndMarksOf": "unicode",
}

func keeping(name, cond string) string {
	return fmt.Sprintf(`fn %s(s String) String {
  runesToString(filter(toRunes(s), fn(c Rune) { %s }))
}
`, name, cond)
}

// classes are the sorts of text a function with nothing to do on them might
// be expected to give back as they are.
var classes = []struct{ suffix, helper string }{
	{"KeepsLowercase", "lowercaseOf"},
	{"KeepsDigits", "digitsOf"},
	{"KeepsLetters", "lettersOf"},
	{"KeepsLowercaseWithMarks", "lowercaseAndMarksOf"},
	{"KeepsLowercaseWithZeroWidth", "lowercaseAndZeroWidthOf"},
}

// symbols are the characters a conversion may be expected to leave none of.
var symbols = []struct{ suffix, text string }{
	{"LeavesNoHyphen", "-"},
	{"LeavesNoUnderscore", "_"},
	{"LeavesNoSpace", " "},
	{"LeavesNoDot", "."},
}

// maxSize is the largest number a candidate gives a function that also takes
// text or a list, where a number is likely a length, a width or a count, and
// one as large as an Int would have the function make that much.
const maxSize = 64

// Candidates are the claims written for f, a function of the Go package at
// path, called pkg, in the order they are tried and shown: that the call does
// not stop, that text with nothing to do comes back as it is, what the
// characters of the result are, and how long or large it is. A function left
// out has none.
func Candidates(path, pkg string, f Func) []Candidate {
	if f.LeftOut != "" {
		return nil
	}
	s := newShape(path, pkg, f)
	out := []Candidate{s.stops()}
	out = append(out, s.identities()...)
	out = append(out, s.characters()...)
	out = append(out, s.limits()...)
	return out
}

// shape is how the candidates of one function are written.
type shape struct {
	f       Func
	base    string
	call    string // the function, as it is named in a call
	names   []string
	types   []string
	bounds  []string // the requires that keep the numbers in range
	wide    []string // the same, negative numbers included
	imports []string
	// text is the parameter that is a String, the first, and -1 without one.
	text int
	// size is the parameter that is the one number, and -1 when there is none
	// or more than one.
	size int
}

// qualifier is what a program calls the Go package at path, called pkg, by,
// and the line that imports it: the package's own name, but where the path
// does not end in it or it is a keyword, which the import then names.
func qualifier(path, pkg string) (name, line string) {
	if dialect.Whisker.Lookup(pkg) != token.IDENT {
		return pkg + "Package", fmt.Sprintf("import go %sPackage %q", pkg, path)
	}
	if (&ast.FetchStmt{Path: path, Go: true}).Name() != pkg {
		return pkg, fmt.Sprintf("import go %s %q", pkg, path)
	}
	return pkg, importLine(path)
}

func importLine(path string) string { return fmt.Sprintf("import go %q", path) }

func newShape(path, pkg string, f Func) *shape {
	pkg, line := qualifier(path, pkg)
	s := &shape{f: f, base: camel(f.Name), call: pkg + "." + member(f.Name), imports: []string{line}, text: -1, size: -1}
	sized := slices.ContainsFunc(f.Params, func(t Type) bool { return t.Kind == String || t.Kind == List })
	count := map[string]int{}
	numbers := 0
	for i, t := range f.Params {
		base := map[Kind]string{String: "s", Int: "n", UInt: "u", Float: "x", Bool: "b", Rune: "c", List: "xs"}[t.Kind]
		count[base]++
		name := base
		if count[base] > 1 {
			name = fmt.Sprintf("%s%d", base, count[base])
		}
		if name == pkg {
			name += "Value"
		}
		s.names = append(s.names, name)
		s.types = append(s.types, typeName(t.Kind, t.Elem))
		switch t.Kind {
		case String:
			if s.text < 0 {
				s.text = i
			}
		case Int, UInt:
			numbers++
			s.size = i
		}
		s.bound(name, t, sized)
	}
	// A number is taken for a length or a width only where there is text or a
	// list for it to measure.
	if numbers != 1 || !sized {
		s.size = -1
	}
	return s
}

// bound adds what the requires says of the number name of type t: that Go's
// type holds it, and, for a function that also takes text or a list, that it
// is at most maxSize either side of 0, and not negative but where the claim is
// that the call does not stop.
func (s *shape) bound(name string, t Type, sized bool) {
	if t.Kind == UInt && sized {
		clause := fmt.Sprintf("%s <= %du", name, maxSize)
		s.bounds, s.wide = append(s.bounds, clause), append(s.wide, clause)
		return
	}
	if t.Kind != Int || t.Bits == 0 && !sized {
		return
	}
	lo, hi := int64(-maxSize), int64(maxSize)
	if t.Bits > 0 {
		lo, hi = -(int64(1) << (t.Bits - 1)), int64(1)<<(t.Bits-1)-1
		if t.Unsigned {
			lo, hi = 0, int64(1)<<t.Bits-1
		}
		if sized {
			lo, hi = max(lo, -maxSize), min(hi, maxSize)
		}
	}
	narrow := lo
	if sized {
		narrow = max(lo, 0)
	}
	upper := fmt.Sprintf("%s <= %d", name, hi)
	s.bounds = append(s.bounds, fmt.Sprintf("%s >= %d", name, narrow), upper)
	s.wide = append(s.wide, fmt.Sprintf("%s >= %d", name, lo), upper)
}

// args are the arguments of the call, with the first String replaced by text
// when it is not "".
func (s *shape) args(text string) string {
	out := make([]string, len(s.names))
	for i, name := range s.names {
		if i == s.text && text != "" {
			name = text
		}
		out[i] = name
	}
	return strings.Join(out, ", ")
}

func (s *shape) invoke(text string) string { return s.call + "(" + s.args(text) + ")" }

// decl is the declaration of the candidate suffix, giving result.
func (s *shape) decl(suffix, result string, requires []string, ensures, body string) string {
	var b strings.Builder
	params := make([]string, len(s.names))
	for i := range s.names {
		params[i] = s.names[i] + " " + s.types[i]
	}
	fmt.Fprintf(&b, "fn %s%s(%s) %s\n", s.base, suffix, strings.Join(params, ", "), result)
	for _, r := range requires {
		fmt.Fprintf(&b, "  requires %s\n", r)
	}
	fmt.Fprintf(&b, "  ensures %s\n{\n%s}\n", ensures, body)
	return b.String()
}

func (s *shape) candidate(suffix, result string, requires []string, ensures, body string, helpers ...string) Candidate {
	c := Candidate{Name: s.base + suffix, Source: s.decl(suffix, result, requires, ensures, body), Helpers: helpers, Imports: slices.Clone(s.imports)}
	for _, h := range helpers {
		if path := helperImports[h]; path != "" && !slices.Contains(c.Imports, importLine(path)) {
			c.Imports = append(c.Imports, importLine(path))
		}
	}
	return c
}

func (s *shape) stops() Candidate {
	c := s.candidate("DoesNotStop", "Bool", s.wide, "result", "  _ := "+s.invoke("")+"\n  true\n")
	c.Stops = true
	return c
}

// resultName is the Whisker type a call gives, and false when no claim is
// written of the result.
func (s *shape) resultName() (string, bool) {
	r := s.f.Result
	if r == nil {
		return "", false
	}
	name := typeName(r.Kind, r.Elem)
	if s.f.Fails {
		name = "Result[" + name + ", String]"
	}
	return name, true
}

func (s *shape) identities() []Candidate {
	result, ok := s.resultName()
	if !ok || s.text < 0 || s.f.Result.Kind != String {
		return nil
	}
	requires := slices.Clone(s.bounds)
	if s.size >= 0 {
		// Only what fits in the length or width asked for is to come back.
		requires = append(requires, s.atMost("len(toRunes("+s.names[s.text]+"))"))
	}
	var out []Candidate
	for _, class := range classes {
		given := class.helper + "(" + s.names[s.text] + ")"
		want := given
		if s.f.Fails {
			want = "Ok(" + given + ")"
		}
		out = append(out, s.candidate(class.suffix, result, requires, "result == "+want, "  "+s.invoke(given)+"\n", class.helper))
	}
	return out
}

// atMost says that the Int expr is no more than the size parameter.
func (s *shape) atMost(expr string) string {
	name := s.names[s.size]
	if s.f.Params[s.size].Kind == UInt {
		return fmt.Sprintf("match toUInt(%s) { Some(k) => k <= %s, None => false }", expr, name)
	}
	return expr + " <= " + name
}

// onResult writes the candidate that claim holds of the result, which is of
// the value v. A call that fails claims nothing, and an input it fails on is
// not one of those the claim was tried on.
func (s *shape) onResult(suffix string, claim func(v string) string, helpers ...string) Candidate {
	result, _ := s.resultName()
	requires := slices.Clone(s.bounds)
	ensures := claim("result")
	if s.f.Fails {
		requires = append(requires, "match "+s.invoke("")+" { Ok(_) => true, Err(_) => false }")
		ensures = "match result { Ok(v) => " + claim("v") + ", Err(_) => true }"
	}
	return s.candidate(suffix, result, requires, ensures, "  "+s.invoke("")+"\n", helpers...)
}

func (s *shape) characters() []Candidate {
	if _, ok := s.resultName(); !ok || s.text < 0 || s.f.Result.Kind != String {
		return nil
	}
	text := s.names[s.text]
	var texts []string
	for i, t := range s.f.Params {
		if t.Kind == String {
			texts = append(texts, s.names[i])
		}
	}
	given := strings.Join(texts, " + ")
	out := []Candidate{
		s.onResult("KeepsInk", func(v string) string { return "inkOf(" + v + ") == inkOf(" + text + ")" }, "inkOf"),
		s.onResult("AddsNoCharacter", func(v string) string {
			return "len(filter(toRunes(" + v + "), fn(c Rune) { !contains(" + given + ", runesToString([c])) })) == 0"
		}),
	}
	for _, sym := range symbols {
		out = append(out, s.onResult(sym.suffix, func(v string) string { return fmt.Sprintf("!contains(%s, %q)", v, sym.text) }))
	}
	return out
}

func (s *shape) limits() []Candidate {
	if _, ok := s.resultName(); !ok {
		return nil
	}
	var out []Candidate
	switch r := s.f.Result; r.Kind {
	case String, List:
		if s.size < 0 {
			return nil
		}
		length := "len(toRunes(%s))"
		if r.Kind == List {
			length = "len(%s)"
		}
		out = append(out, s.onResult("FitsTheLimit", func(v string) string { return s.atMost(fmt.Sprintf(length, v)) }))
		if r.Kind == String {
			out = append(out, s.onResult("LinesFitTheLimit", func(v string) string {
				return fmt.Sprintf("len(filter(split(%s, \"\\n\"), fn(line String) { !(%s) })) == 0", v, s.atMost("len(toRunes(line))"))
			}))
		}
	case Int, UInt:
		if r.Kind == Int {
			out = append(out, s.onResult("IsNotNegative", func(v string) string { return v + " >= 0" }))
		}
		var most, suffix string
		switch {
		case s.text >= 0:
			most, suffix = "2 * len(toRunes("+s.names[s.text]+"))", "IsAtMostTwiceTheLength"
		case len(s.f.Params) == 1 && s.f.Params[0].Kind == Rune:
			most, suffix = "2", "IsAtMostTwo"
		default:
			return out
		}
		out = append(out, s.onResult(suffix, func(v string) string {
			if r.Kind == UInt {
				return fmt.Sprintf("match toInt(%s) { Some(k) => k <= %s, None => false }", v, most)
			}
			return v + " <= " + most
		}))
	}
	return out
}

func typeName(k, elem Kind) string {
	switch k {
	case String:
		return "String"
	case Int:
		return "Int"
	case UInt:
		return "UInt"
	case Float:
		return "Float"
	case Bool:
		return "Bool"
	case Rune:
		return "Rune"
	case List:
		return "List[" + typeName(elem, None) + "]"
	}
	return ""
}

// member is how a candidate writes the name of a Go function: with its first
// letter down, as Whisker writes a function, unless Go's name starts with
// two capitals.
func member(name string) string {
	rs := []rune(name)
	if len(rs) > 1 && unicode.IsUpper(rs[1]) {
		return name
	}
	rs[0] = unicode.ToLower(rs[0])
	return string(rs)
}

// camel is name as the start of a Whisker function's name: no underscore, the
// first letter down. A name that is a builtin's is told apart by the suffix a
// candidate always adds.
func camel(name string) string {
	parts := strings.Split(name, "_")
	for i := 1; i < len(parts); i++ {
		if rs := []rune(parts[i]); len(rs) > 0 {
			rs[0] = unicode.ToUpper(rs[0])
			parts[i] = string(rs)
		}
	}
	rs := []rune(strings.Join(parts, ""))
	for i := 0; i < len(rs) && unicode.IsUpper(rs[i]) && (i == 0 || i+1 == len(rs) || unicode.IsUpper(rs[i+1])); i++ {
		rs[i] = unicode.ToLower(rs[i])
	}
	return string(rs)
}

// Unique renames the candidates of all whose names are taken, by another or
// by a builtin or a helper, so that one program can hold them.
func Unique(all [][]Candidate) {
	taken := map[string]bool{}
	for _, name := range builtins.Names() {
		taken[name] = true
	}
	for name := range helpers {
		taken[name] = true
	}
	for _, group := range all {
		for i := range group {
			c := &group[i]
			name := c.Name
			for n := 2; taken[name]; n++ {
				name = fmt.Sprintf("%s%d", c.Name, n)
			}
			if name != c.Name {
				c.Source = strings.Replace(c.Source, "fn "+c.Name+"(", "fn "+name+"(", 1)
				c.Name = name
			}
			taken[name] = true
		}
	}
}
