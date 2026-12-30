package suggest

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/token"
)

// operand is one value a call is given: a parameter of the candidate as it
// is, or a value of the package's type, made from parameters of its own.
type operand struct {
	t Type
	// expr is how the operand is written in the call: a parameter's name, or
	// the name a made value is bound to.
	expr string
	// made is the call that makes the value from args, "" for a parameter,
	// and fails says that it gives a Result.
	args  []string
	made  string
	fails bool
}

// shape is how the candidates of one function are written.
type shape struct {
	pkg       Package
	f         Func
	qualifier string
	base      string
	// names and types are the parameters of a candidate.
	names, types []string
	operands     []operand
	bounds       []string // the requires that keep the numbers in range
	wide         []string // the same, negative numbers included
	imports      []string
	// helpers are those the values of the call use.
	helpers []string
	// text is the parameter that is a String, the first, and -1 without one.
	text int
	// size is the parameter that is the one number, and -1 when there is none
	// or more than one.
	size   int
	count  map[string]int
	sized  bool
	object bool
}

// boundNames are the names a written claim or a helper binds: a package of one
// of these names would be hidden by it.
var boundNames = regexp.MustCompile(`^((v|s|n|u|x|b|c|xs|how)[0-9]*|a|k|w|line|rest|last|sep|parts|part|before|result)$`)

// isTaken reports whether a written claim means something else by name than the
// package at path.
func isTaken(path, name string) bool {
	if boundNames.MatchString(name) || slices.Contains(builtins.Names(), name) || helpers[name] != "" {
		return true
	}
	for _, imported := range helperImports {
		if name == imported && path != imported {
			return true
		}
	}
	return false
}

// qualifierOf is what a program calls the Go package at path, called pkg, by,
// and the line that imports it: the package's own name, but where the path
// does not end in it, or a claim means something else by it, which the import
// then names.
func qualifierOf(path, pkg string) (name, line string) {
	if dialect.Whisker.Lookup(pkg) != token.IDENT || isTaken(path, pkg) {
		return pkg + "Package", fmt.Sprintf("import go %sPackage %q", pkg, path)
	}
	if (&ast.FetchStmt{Path: path, Go: true}).Name() != pkg {
		return pkg, fmt.Sprintf("import go %s %q", pkg, path)
	}
	return pkg, importLine(path)
}

func importLine(path string) string { return fmt.Sprintf("import go %q", path) }

// takes are the types of what a call of f is given: a method's value first.
func (f Func) takes() []Type {
	if f.Recv == "" {
		return f.Params
	}
	return append([]Type{{Kind: Object, Object: f.Recv}}, f.Params...)
}

// claimBase is base as the start of a claim's name: one that starts as the
// name of a test, a property or an example does is read as one of those, which
// carries no contract.
func claimBase(base string) string {
	p := dialect.Whisker.Prefixes
	for _, prefix := range []string{p.Test, p.Prop, p.Fuzz, p.Output} {
		if strings.HasPrefix(base, prefix) {
			return "claim" + strings.ToUpper(base[:1]) + base[1:]
		}
	}
	return base
}

// emptyShape is a shape of f with no operand yet. sized says that f takes
// text or a list, itself or to make what it takes.
func emptyShape(pkg Package, f Func, takes []Type) *shape {
	q, line := qualifierOf(pkg.Path, pkg.Name)
	s := &shape{pkg: pkg, f: f, qualifier: q, imports: []string{line}, base: camel(f.Name), text: -1, size: -1, count: map[string]int{}}
	if f.Recv != "" {
		s.base = camel(f.Recv) + f.Name
	}
	s.base = claimBase(s.base)
	for _, t := range takes {
		params := []Type{t}
		if t.Kind == Object {
			params = pkg.Makers[t.Object].Params
			s.object = true
		}
		if slices.ContainsFunc(params, func(t Type) bool { return t.Kind == String || t.Kind == List }) {
			s.sized = true
		}
	}
	return s
}

func newShape(pkg Package, f Func) *shape {
	s := emptyShape(pkg, f, f.takes())
	numbers := 0
	for _, t := range f.takes() {
		at := len(s.names)
		s.add(t)
		switch t.Kind {
		case String:
			if s.text < 0 {
				s.text = at
			}
		case Int, UInt:
			numbers++
			s.size = at
		}
	}
	// A number is taken for a length or a width only where there is text or a
	// list for it to measure.
	if numbers != 1 || !s.sized {
		s.size = -1
	}
	return s
}

// param adds a parameter of type t to the candidates, and gives its name.
func (s *shape) param(t Type) string {
	base := map[Kind]string{String: "s", Int: "n", UInt: "u", Float: "x", Bool: "b", Rune: "c", List: "xs"}[t.Kind]
	s.count[base]++
	name := base
	if s.count[base] > 1 {
		name = fmt.Sprintf("%s%d", base, s.count[base])
	}
	if name == s.qualifier {
		name += "Value"
	}
	s.names = append(s.names, name)
	s.types = append(s.types, typeName(t.Kind, t.Elem))
	s.bound(name, t)
	return name
}

// add gives the call one more value of type t.
func (s *shape) add(t Type) {
	if t.Kind != Object {
		s.operands = append(s.operands, operand{t: t, expr: s.param(t)})
		return
	}
	maker := s.pkg.Makers[t.Object]
	args := make([]string, len(maker.Params))
	for i, p := range maker.Params {
		args[i] = s.param(p)
	}
	s.addMade(t, args)
}

// text is the first parameter of an operand that is a String, the operand
// itself or one of what makes it, and -1 when it has none.
func (s *shape) textOf(t Type) int {
	params := []Type{t}
	if t.Kind == Object {
		params = s.pkg.Makers[t.Object].Params
	}
	return slices.IndexFunc(params, func(p Type) bool { return p.Kind == String && !p.Named })
}

// vary gives the call one more value of type t, made as the first one was but
// for its text, which is that of the first changed by one part. It says false,
// and adds nothing, where the value is made from no text.
func (s *shape) vary(t Type) bool {
	at := s.textOf(t)
	if at < 0 || len(s.operands) == 0 {
		return false
	}
	first := s.operands[0]
	// Which change is made is a number of its own, with its own range.
	s.count["how"]++
	how := "how"
	if s.count["how"] > 1 {
		how = fmt.Sprintf("how%d", s.count["how"])
	}
	s.names, s.types = append(s.names, how), append(s.types, "Int")
	part := s.param(Type{Kind: String})
	s.bounds = append(s.bounds, how+" >= 0", how+" <= 7")
	changed := func(text string) string { return fmt.Sprintf("changed(%s, %s, %s)", text, how, part) }
	s.helpers = append(s.helpers, "changed")
	if t.Kind != Object {
		s.operands = append(s.operands, operand{t: t, expr: changed(first.expr)})
		return true
	}
	args := slices.Clone(first.args)
	args[at] = changed(args[at])
	s.addMade(t, args)
	return true
}

// addMade gives the call one more value of the package's type t, made from
// args.
func (s *shape) addMade(t Type, args []string) {
	maker := s.pkg.Makers[t.Object]
	s.count["v"]++
	name := "v"
	if s.count["v"] > 1 {
		name = fmt.Sprintf("v%d", s.count["v"])
	}
	s.operands = append(s.operands, operand{t: t, expr: name, args: args, fails: maker.Fails,
		made: s.qualifier + "." + member(maker.Name) + "(" + strings.Join(args, ", ") + ")"})
}

// bound adds what the requires says of the number name of type t: that Go's
// type holds it, and, for a function that also takes text or a list, that it
// is at most maxSize either side of 0, and not negative but where the claim is
// that the call does not stop.
func (s *shape) bound(name string, t Type) {
	if t.Kind == UInt && s.sized {
		clause := fmt.Sprintf("%s <= %du", name, maxSize)
		s.bounds, s.wide = append(s.bounds, clause), append(s.wide, clause)
		return
	}
	if t.Kind != Int || t.Bits == 0 && !s.sized {
		return
	}
	lo, hi := int64(-maxSize), int64(maxSize)
	if t.Bits > 0 {
		lo, hi = -(int64(1) << (t.Bits - 1)), int64(1)<<(t.Bits-1)-1
		if t.Unsigned {
			lo, hi = 0, int64(1)<<t.Bits-1
		}
		if s.sized {
			lo, hi = max(lo, -maxSize), min(hi, maxSize)
		}
	}
	narrow := lo
	if s.sized {
		narrow = max(lo, 0)
	}
	upper := fmt.Sprintf("%s <= %d", name, hi)
	s.bounds = append(s.bounds, fmt.Sprintf("%s >= %d", name, narrow), upper)
	s.wide = append(s.wide, fmt.Sprintf("%s >= %d", name, lo), upper)
}

// call is a call of f on the values written args: a method is called on the
// first.
func (s *shape) call(f Func, args []string) string {
	on := s.qualifier
	if f.Recv != "" {
		on, args = args[0], args[1:]
	}
	return on + "." + member(f.Name) + "(" + strings.Join(args, ", ") + ")"
}

// args are the operands as they are written, with the first String replaced
// by text when it is not "".
func (s *shape) args(text string) []string {
	out := make([]string, len(s.operands))
	for i, o := range s.operands {
		out[i] = o.expr
		if text != "" && s.text >= 0 && o.expr == s.names[s.text] {
			out[i] = text
		}
	}
	return out
}

// invoke is the call of the function, on text in place of its first String
// when it is not "".
func (s *shape) invoke(text string) string { return s.call(s.f, s.args(text)) }

// made are the requires that each value of the package is made.
func (s *shape) madeRequires() []string {
	var out []string
	for _, o := range s.operands {
		if o.made != "" && o.fails {
			out = append(out, "match "+o.made+" { Ok(_) => true, Err(_) => false }")
		}
	}
	return out
}

// binding is inner with the values of the package made and bound, fallback
// being what it gives where one is not.
func (s *shape) binding(inner, fallback string) string {
	for i := len(s.operands) - 1; i >= 0; i-- {
		o := s.operands[i]
		switch {
		case o.made == "":
		case o.fails:
			inner = fmt.Sprintf("match %s {\nOk(%s) => {\n%s\n}\nErr(_) => %s\n}", o.made, o.expr, inner, fallback)
		default:
			inner = fmt.Sprintf("%s := %s\n%s", o.expr, o.made, inner)
		}
	}
	return inner
}

// decl is the declaration of the candidate called name, giving result.
func (s *shape) decl(name, result string, requires []string, ensures, body string) string {
	var b strings.Builder
	params := make([]string, len(s.names))
	for i := range s.names {
		params[i] = s.names[i] + " " + s.types[i]
	}
	fmt.Fprintf(&b, "fn %s(%s) %s\n", name, strings.Join(params, ", "), result)
	for _, r := range requires {
		fmt.Fprintf(&b, "  requires %s\n", r)
	}
	fmt.Fprintf(&b, "  ensures %s\n{\n%s\n}\n", ensures, body)
	return b.String()
}

func (s *shape) candidate(typ int, name, says, result string, requires []string, ensures, body string, used ...string) Candidate {
	c := Candidate{Name: name, Says: says, Type: typ, Source: s.decl(name, result, requires, ensures, body), Imports: slices.Clone(s.imports)}
	for i := 0; i < len(used); i++ {
		used = append(used, helperNeeds[used[i]]...)
	}
	for _, h := range used {
		if h == "" || slices.Contains(c.Helpers, h) {
			continue
		}
		c.Helpers = append(c.Helpers, h)
		if path := helperImports[h]; path != "" && !slices.Contains(c.Imports, importLine(path)) {
			c.Imports = append(c.Imports, importLine(path))
		}
	}
	return c
}

// holds is the candidate that claim, an expression of the values, is true.
func (s *shape) holds(typ int, name, says string, requires []string, claim string, used ...string) Candidate {
	requires = slices.Concat(s.bounds, s.madeRequires(), requires)
	return s.candidate(typ, name, says, "Bool", requires, "result", s.binding(claim, "true"), used...)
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

// capital is name with its first letter up, to stand inside another name.
func capital(name string) string {
	rs := []rune(camel(name))
	if len(rs) > 0 {
		rs[0] = unicode.ToUpper(rs[0])
	}
	return string(rs)
}
