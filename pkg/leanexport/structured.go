package leanexport

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/types"
)

// boundVar is a name a pattern binds and its Lean type, "" when unknown.
type boundVar struct {
	name, typ string
}

// typeOf answers the Lean type the checker gave an expression, or "".
func (t *fnTranslator) typeOf(e ast.Expr) string {
	ty, ok := t.e.info.ExprTypes[e]
	if !ok {
		return ""
	}
	lt, why := t.e.leanType(ty)
	if why != "" {
		return ""
	}
	return lt
}

// bind puts the names a pattern binds in scope, and answers how to take them
// out again.
func (t *fnTranslator) bind(vars []boundVar) (restore func()) {
	type saved struct {
		typ string
		had bool
	}
	prev := make([]saved, len(vars))
	for i, v := range vars {
		typ, had := t.vars[v.name]
		prev[i] = saved{typ, had}
	}
	for _, v := range vars {
		t.vars[v.name] = v.typ
	}
	return func() {
		for i := len(vars) - 1; i >= 0; i-- {
			if prev[i].had {
				t.vars[vars[i].name] = prev[i].typ
			} else {
				delete(t.vars, vars[i].name)
			}
		}
	}
}

// leanPattern writes a pattern that takes a list, a tuple or a value of a
// declared type apart as a Lean pattern, and answers the names it binds. ty is the type of what is matched,
// nil when unknown. consHead says whether the pattern is the left operand of
// ::, where a pattern that is itself a :: needs parentheses.
func (t *fnTranslator) leanPattern(p ast.Pattern, ty types.Type, consHead bool) (string, []boundVar, *unsupported) {
	switch p := p.(type) {
	case *ast.WildcardPattern:
		return "_", nil, nil
	case *ast.BindPattern:
		lt := ""
		if ty != nil {
			lt, _ = t.e.leanType(ty)
		}
		written := varName(p.Name)
		if p.Name == "true" || p.Name == "false" {
			written = p.Name // the Bool, not a variable
		}
		return written, []boundVar{{p.Name, lt}}, nil
	case *ast.ConstructorPattern:
		return t.constructorPattern(p, ty)
	case *ast.LiteralPattern:
		// A variant with no fields is its constructor.
		if _, ctor, ok := t.variantPattern(p); ok {
			return ctor, nil, nil
		}
		// A name in a pattern is compared with the value in Whisker, where Lean
		// would bind it; only a literal is a Lean pattern.
		if !isLeanLiteral(p.Value) {
			return "", nil, unsup("a value compared in a match that takes a list or a tuple apart (%s) is not supported", shown(p.Value))
		}
		if t.dicts && (ty == nil || types.IsAny(types.Unwrap(ty))) {
			return "", nil, unsup("a pattern %s of a value whose type is not known", shown(p.Value))
		}
		if types.IsHeldError(ty) {
			return "", nil, unsup("a pattern %s of a Go error compares it with a string, which the program does with its message and the file's GoError cannot", shown(p.Value))
		}
		if ty != nil {
			lt, why := t.e.leanType(ty)
			if why == "" && neverMatches(p.Value, lt) {
				return "", nil, otherInt(p.Value, lt)
			}
			if why == "" && !fitsLean(p.Value, lt) {
				return "", nil, unsup("a pattern %s does not fit the type %s of what is matched", shown(p.Value), lt)
			}
		}
		s, _, err := t.expr(p.Value, 0)
		return s, nil, err
	case *ast.RangePattern:
		return "", nil, unsup("a range inside a list or tuple pattern (%s..%s) is not supported", shown(p.Low), shown(p.High))
	case *ast.TuplePattern:
		var elemTypes []types.Type
		if tt, ok := types.Unwrap(ty).(types.TupleType); ok && len(tt.Elems) == len(p.Elems) {
			elemTypes = tt.Elems
		}
		parts := make([]string, len(p.Elems))
		var binds []boundVar
		for i, el := range p.Elems {
			var et types.Type
			if elemTypes != nil {
				et = elemTypes[i]
			}
			s, bs, err := t.leanPattern(el, et, false)
			if err != nil {
				return "", nil, err
			}
			parts[i] = s
			binds = append(binds, bs...)
		}
		return "(" + strings.Join(parts, ", ") + ")", binds, nil
	case *ast.ListPattern:
		var elem types.Type
		if lt, ok := types.Unwrap(ty).(types.ListType); ok {
			elem = lt.Elem
		}
		parts := make([]string, len(p.Elems))
		var binds []boundVar
		for i, el := range p.Elems {
			s, bs, err := t.leanPattern(el, elem, p.Rest != nil)
			if err != nil {
				return "", nil, err
			}
			parts[i] = s
			binds = append(binds, bs...)
		}
		if p.Rest == nil {
			return "[" + strings.Join(parts, ", ") + "]", binds, nil
		}
		rest, bs, err := t.leanPattern(p.Rest, ty, false)
		if err != nil {
			return "", nil, err
		}
		binds = append(binds, bs...)
		s := strings.Join(append(parts, rest), " :: ")
		if consHead && len(parts) > 0 {
			s = "(" + s + ")"
		}
		return s, binds, nil
	}
	return "", nil, unsup("a pattern (%T) inside a list or tuple pattern is not supported", p)
}

// otherInt says why a match with the pattern e is not written: see
// neverMatches.
func otherInt(e ast.Expr, typ string) *unsupported {
	return unsup("a pattern %s never matches a value of the type %s: an Int and a UInt are not mixed", shown(e), typ)
}

// neverMatches reports whether e is an integer literal of the other signedness
// than the Lean type. A run compares the two as different, where Lean would
// read the literal in the type it stands at.
func neverMatches(e ast.Expr, typ string) bool {
	if u, ok := e.(*ast.UnaryExpr); ok {
		e = u.Right
	}
	switch e.(type) {
	case *ast.IntLit:
		return typ == "Nat"
	case *ast.UIntLit:
		return typ == "Int"
	}
	return false
}

// takesApart reports whether a match takes a list, a tuple or a value of a
// declared type apart, or names a variant, which is written as a Lean match on
// the structure.
func (t *fnTranslator) takesApart(e *ast.MatchExpr) bool {
	for _, a := range e.Arms {
		switch p := a.Pattern.(type) {
		case *ast.ListPattern, *ast.TuplePattern, *ast.ConstructorPattern:
			return true
		case *ast.LiteralPattern:
			if _, _, ok := t.variantPattern(p); ok {
				return true
			}
		}
	}
	return false
}

// structuredArm is one arm of a match that takes its subject apart, written.
type structuredArm struct {
	pat   string
	shape shape
	guard string
	body  string
}

// structuredMatch writes a match that takes a list or a tuple apart as a Lean
// match. A guard is not a Lean pattern: the arm tests it, and when it fails the
// arms that could still match are tried in a match of their own. An arm that
// an earlier one already covers is left out, as Lean refuses it as redundant;
// one that only a guarded arm covers is still tried after that arm's guard.
//
// A parameter or a local is matched by name, so that recursion on what the
// pattern takes off it is structural and Lean sees it end.
func (t *fnTranslator) structuredMatch(e *ast.MatchExpr, parent int) (term, typ string, bad *unsupported) {
	subjType := t.e.info.ExprTypes[e.Subject]
	subj, _, err := t.expr(e.Subject, 0)
	if err != nil {
		return "", "", err
	}
	prefix := ""
	if !t.matchedByName(e) {
		binder := "__s"
		for t.nameTaken(binder) {
			binder += "_"
		}
		prefix = t.st.letIn(binder, t.withType(e.Subject, subj))
		subj = binder
	}

	arms := make([]structuredArm, len(e.Arms))
	var bodies armBodies
	for i, a := range e.Arms {
		pat, binds, perr := t.leanPattern(a.Pattern, subjType, false)
		if perr != nil {
			return "", "", perr
		}
		if t.dicts && slices.ContainsFunc(binds, func(b boundVar) bool { return b.typ == "" }) {
			return "", "", unsup("the match %s takes apart a value whose type is not known in full", shown(e))
		}
		restore := t.bind(binds)
		var guard string
		var aerr *unsupported
		if a.Guard != nil {
			guard, aerr = t.guard(a.Guard, 0)
		}
		var bt string
		if aerr == nil {
			bt, aerr = bodies.add(t, a.Body)
		}
		restore()
		if aerr != nil {
			return "", "", aerr
		}
		if typ == "" {
			typ = bt
		}
		arms[i] = structuredArm{pat: pat, shape: t.shapeOf(a.Pattern), guard: guard}
	}
	if serr := t.armsAgree(e, &bodies); serr != nil {
		return "", "", serr
	}
	for i, body := range bodies.written(t) {
		arms[i].body = body
	}

	all := make([]int, len(arms))
	for i := range all {
		all[i] = i
	}
	s, err := renderArms(subj, arms, all, t.st.oneLine)
	if err != nil {
		return "", "", err
	}
	return bodies.result(t, e, prefix+s, typ, parent)
}

// matchedByName reports whether the match's subject is a name the match can
// test directly: a parameter or a local that no guarded arm hides, since the
// arms tried after a failed guard test it again.
func (t *fnTranslator) matchedByName(e *ast.MatchExpr) bool {
	id, ok := e.Subject.(*ast.Ident)
	if !ok {
		return false
	}
	if _, bound := t.vars[id.Name]; !bound {
		return false
	}
	for _, a := range e.Arms {
		if a.Guard == nil {
			continue
		}
		for _, b := range ast.PatternBindings(a.Pattern) {
			if b.Name == id.Name {
				return false
			}
		}
	}
	return true
}

// renderArms writes the arms in order as a Lean match on subj; oneLine says
// that the match ends up on one line.
func renderArms(subj string, arms []structuredArm, order []int, oneLine bool) (string, *unsupported) {
	head := fmt.Sprintf("match %s with", subj)
	var pats, bodies []string
	var seen [][]shape
	for k, i := range order {
		a := arms[i]
		if !useful(seen, []shape{a.shape}) {
			continue
		}
		seen = append(seen, []shape{a.shape})
		body := a.body
		if a.guard != "" {
			// The arms before this one that have no guard did not match, so
			// trying them again changes nothing; they are there so that Lean
			// sees the inner match cover every value.
			var rest []int
			for _, j := range order[:k] {
				if arms[j].guard == "" {
					rest = append(rest, j)
				}
			}
			rest = append(rest, order[k+1:]...)
			inner, err := renderArms(subj, arms, rest, oneLine)
			if err != nil {
				return "", err
			}
			if strings.Contains(body, "\n") {
				// A body over several lines is a `do` that can stop. In a
				// `do`, an `else` left of its `if` closes the `if` before it:
				// so the `if` starts a line of its own, and its `else` is
				// below it.
				body = fmt.Sprintf("if %s then\n%s\nelse\n%s", a.guard, indent(body), indent("("+inner+")"))
				pats, bodies = append(pats, a.pat), append(bodies, "\n"+indent(body))
				continue
			}
			body = fmt.Sprintf("if %s then %s else (%s)", a.guard, body, inner)
		}
		pats, bodies = append(pats, a.pat), append(bodies, indentAfterFirst(body))
	}
	if useful(seen, []shape{wild}) {
		return "", unsup("its match does not cover every value without its guards")
	}
	if oneLine {
		closeArms(bodies)
	}
	var b strings.Builder
	b.WriteString(head)
	for i, body := range bodies {
		sep := " "
		if strings.HasPrefix(body, "\n") {
			sep = ""
		}
		fmt.Fprintf(&b, "\n| %s =>%s%s", pats[i], sep, body)
	}
	return b.String(), nil
}

// armOpen and armClose stand around the body of an arm that ends inside a match
// of its own, which on the same line would take the arm that follows as one
// of its arms: flat makes them parentheses. A statement left on its lines needs
// none, and unmarked takes them out.
const (
	armOpen  = "\x02"
	armClose = "\x03"
)

// unmarked takes the marks of closeArms out of a term, and asParens makes them
// parentheses.
var (
	unmarked = strings.NewReplacer(armOpen, "", armClose, "")
	asParens = strings.NewReplacer(armOpen, "(", armClose, ")")
)

// closeArms marks those of the bodies of a match's arms, but for the last, that
// need it.
func closeArms(bodies []string) {
	for i := range len(bodies) - 1 {
		if endsInMatch(bodies[i]) {
			bodies[i] = armOpen + bodies[i] + armClose
		}
	}
}

// endsInMatch reports whether an arm after the term body, on the same line,
// would be one of a match in it.
func endsInMatch(body string) bool {
	// open are the words that something at the end of what is read is still
	// inside of. An else closes its if, and a ; its let, with all in them.
	var open []string
	closes := func(word string) {
		if i := lastIndex(open, word); i >= 0 {
			open = open[:i]
		}
	}
	for _, w := range strings.Fields(outsideBrackets(body)) {
		switch w {
		case "match", "then", "let":
			open = append(open, w)
		case "else":
			closes("then")
		case ";":
			closes("let")
		}
	}
	return slices.Contains(open, "match")
}

// lastIndex is the place of the last x of xs, or -1.
func lastIndex(xs []string, x string) int {
	for i := len(xs) - 1; i >= 0; i-- {
		if xs[i] == x {
			return i
		}
	}
	return -1
}

// outsideBrackets is the Lean term s without what is in brackets or in a string
// or character literal, each ; on its own.
func outsideBrackets(s string) string {
	var b strings.Builder
	depth := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\'' && i > 0 && identRune(lastRune(s[:i])):
			if depth == 0 {
				b.WriteByte(c) // of a name
			}
		case c == '"':
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' {
					i++
				}
			}
		case c == '\'' && i+2 < len(s) && s[i+2] == '\'':
			i += 2
		case strings.IndexByte("([{"+armOpen, c) >= 0:
			depth++
		case strings.IndexByte(")]}"+armClose, c) >= 0:
			depth--
		case depth > 0:
		case c == ';':
			b.WriteString(" ; ")
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

// indentAfterFirst indents every line of s but the first.
func indentAfterFirst(s string) string {
	first, rest, ok := strings.Cut(s, "\n")
	if !ok {
		return s
	}
	return first + "\n" + indent(rest)
}

// --- Coverage ---
//
// Lean refuses a match that leaves a value out and an arm that can never be
// taken, so the arms written have to be exactly those that can be. A pattern is
// reduced to its shape — which constructors it names, and where it takes
// anything — and the question asked of a run of shapes is the usual one: is
// there a value this pattern matches that none of the earlier ones does?

// shape is a pattern reduced to the constructors it names. A list is built
// from nil and cons, a tuple from one constructor per size, a bool from true
// and false, a declared type from its variants (fam); a number or a string
// literal is a constructor of a type no list of them covers.
type shape struct {
	wild bool
	ctor string
	args []shape
	fam  map[string]int
}

var wild = shape{wild: true}

func (t *fnTranslator) shapeOf(p ast.Pattern) shape {
	switch p := p.(type) {
	case *ast.LiteralPattern:
		if b, ok := p.Value.(*ast.BoolLit); ok {
			return shape{ctor: fmt.Sprintf("%t", b.Value)}
		}
		if d, ctor, ok := t.variantPattern(p); ok {
			return shape{ctor: ctor, fam: t.e.ctorFamily(d)}
		}
		return shape{ctor: "lit " + ast.ExprString(p.Value)}
	case *ast.ConstructorPattern:
		d, _, ok := t.e.ctorOf(p.Name)
		if !ok {
			return wild
		}
		args := make([]shape, len(p.Args))
		for i, a := range p.Args {
			args[i] = t.shapeOf(a)
		}
		return shape{ctor: t.e.ctorName(d, p.Name), args: args, fam: t.e.ctorFamily(d)}
	case *ast.TuplePattern:
		args := make([]shape, len(p.Elems))
		for i, el := range p.Elems {
			args[i] = t.shapeOf(el)
		}
		return shape{ctor: fmt.Sprintf("tuple %d", len(p.Elems)), args: args}
	case *ast.ListPattern:
		tail := shape{ctor: "nil"}
		if p.Rest != nil {
			tail = wild
		}
		for i := len(p.Elems) - 1; i >= 0; i-- {
			tail = shape{ctor: "cons", args: []shape{t.shapeOf(p.Elems[i]), tail}}
		}
		return tail
	}
	return wild
}

// family answers every constructor of the type the shape's constructor
// builds, with how many fields each has, and nil when no list of constructors
// covers the type.
func family(s shape) map[string]int {
	switch {
	case s.fam != nil:
		return s.fam
	case s.ctor == "nil" || s.ctor == "cons":
		return map[string]int{"nil": 0, "cons": 2}
	case s.ctor == "true" || s.ctor == "false":
		return map[string]int{"true": 0, "false": 0}
	case strings.HasPrefix(s.ctor, "tuple "):
		return map[string]int{s.ctor: len(s.args)}
	}
	return nil
}

// useful reports whether some value matches q and no row of rows.
func useful(rows [][]shape, q []shape) bool {
	if len(q) == 0 {
		return len(rows) == 0
	}
	head := q[0]
	if !head.wild {
		return useful(specialize(rows, head.ctor, len(head.args)), append(append([]shape{}, head.args...), q[1:]...))
	}
	named := map[string]bool{}
	var fam map[string]int
	for _, r := range rows {
		if !r[0].wild {
			named[r[0].ctor] = true
			fam = family(r[0])
		}
	}
	if fam != nil && len(named) == len(fam) {
		for c, n := range fam {
			wilds := make([]shape, n)
			for i := range wilds {
				wilds[i] = wild
			}
			if useful(specialize(rows, c, n), append(wilds, q[1:]...)) {
				return true
			}
		}
		return false
	}
	var rest [][]shape
	for _, r := range rows {
		if r[0].wild {
			rest = append(rest, r[1:])
		}
	}
	return useful(rest, q[1:])
}

// specialize keeps the rows that can match a value built by ctor, with that
// value's fields in place of it.
func specialize(rows [][]shape, ctor string, arity int) [][]shape {
	var out [][]shape
	for _, r := range rows {
		switch {
		case r[0].wild:
			row := make([]shape, arity, arity+len(r)-1)
			for i := range row {
				row[i] = wild
			}
			out = append(out, append(row, r[1:]...))
		case r[0].ctor == ctor:
			out = append(out, append(append([]shape{}, r[0].args...), r[1:]...))
		}
	}
	return out
}
