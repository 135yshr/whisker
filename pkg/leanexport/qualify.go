package leanexport

import (
	"maps"
	"regexp"
	"slices"
	"strings"
)

// A Go function may name a variable as its package is named, or another one it
// calls into: match.matchTrimSuffix has a result named match. Lean reads
// match.f, in a definition that binds match, as the field f of the variable, so
// what such a definition names inside that package is written from the file's
// namespace: Whisker.match.f. A definition that binds no such name is written
// as it is. The variable may have a field of the same name too, lib.Max beside
// the function lib.Max, so what a word refers to is not told from the word:
// each variable is marked where it is written as a term (varRef), and only a
// word no variable starts names something of the file.

// A word the file writes of Lean's on its own, with no namespace ahead, is not
// to be a variable's: a constant, a constructor, a function, a type or a
// tactic. Those of coreNames are written from the root where a variable has
// the name. That is not enough for leanRenamed, as a variable named true or
// some is read in a pattern as the constructor, and a variable of one is
// written with a ' after it, which no name of a program has. A test finds what
// the export writes and fails on a word that is sorted nowhere (see
// TestEveryWordWrittenIsSorted). A keyword is in leanReserved, and written in
// «guillemets».
var leanRenamed = map[string]bool{}

func init() {
	for w := range strings.FieldsSeq(`true false some none True False decide Result Float Char String omega all_goals
		partial_fixpoint rfl`) {
		leanRenamed[w] = true
	}
}

// varName writes the name of a variable.
func varName(n string) string {
	if leanRenamed[n] {
		return n + "'"
	}
	return name(n)
}

// goVar writes the name of a variable of Go.
func goVar(n string) string {
	if leanRenamed[n] {
		return n + "'"
	}
	return goIdent(n)
}

// varMark follows a variable where it is written as a term, until the term is
// put in the file.
const varMark = "\x04"

// varRef writes the variable n as a term.
func varRef(n string) string { return n + varMark }

var (
	// leanName is a name, dotted or not, a part in «guillemets» included.
	leanName = regexp.MustCompile(`(?:«[^»]*»|[\p{L}_][\p{L}\p{N}_']*)(?:\.(?:«[^»]*»|[\p{L}\p{N}_']+))*`)
	// letBinder is what a let of a definition binds: a name or a tuple of
	// them.
	letBinder = regexp.MustCompile(`(?m)^\s*let (\([^)]*\)|«[^»]*»|[^\s:(]+)`)
	// funBinder is a parameter of a lambda, and patternBinders the pattern of
	// an arm, whose names it binds, used or not.
	funBinder      = regexp.MustCompile(`\((«[^»]*»|[\p{L}_][^\s().:]*) : `)
	patternBinders = regexp.MustCompile(`(?m)(?:^|[^|])\| ([^|\n]*?) =>`)
)

// bindings are the names the term of a definition or of a clause binds, with
// params those it takes.
func bindings(term string, params []param) map[string]bool {
	bound := map[string]bool{}
	for _, p := range params {
		bound[varName(p.name)] = true
	}
	for _, re := range []*regexp.Regexp{letBinder, funBinder} {
		for _, m := range re.FindAllStringSubmatch(term, -1) {
			for _, v := range leanName.FindAllString(m[1], -1) {
				bound[v] = true
			}
		}
	}
	for _, at := range patternNames(term) {
		bound[term[at[0]:at[1]]] = true
	}
	// A variable the term reads is bound where it reads it.
	for _, at := range leanName.FindAllStringIndex(term, -1) {
		if strings.HasPrefix(term[at[1]:], varMark) {
			bound[term[at[0]:at[1]]] = true
		}
	}
	return bound
}

// patternNames are where the patterns of the term's arms bind names: not the
// constructors they name, nor the types their literals are said to be of.
func patternNames(term string) [][]int {
	var out [][]int
	for _, m := range patternBinders.FindAllStringSubmatchIndex(term, -1) {
		for _, at := range leanName.FindAllStringIndex(term[m[2]:m[3]], -1) {
			from, to := m[2]+at[0], m[2]+at[1]
			w, before := term[from:to], term[:from]
			// `some x` and `| none` are Option's, where (some, none) binds two
			// variables of those names.
			// true and false are no variable's (see leanRenamed).
			ctor := w == "true" || w == "false" || w == "some" && strings.HasPrefix(term[to:], " ") || w == "none" && strings.HasSuffix(before, "| ")
			if ctor || strings.Contains(w, ".") || strings.HasSuffix(before, ".") || strings.HasSuffix(before, " : ") {
				continue
			}
			out = append(out, []int{from, to})
		}
	}
	return out
}

// qualified is the term of the definition n, with each name of the file that
// one of its variables would hide written from the namespace.
func (e *exporter) qualified(n string, b *body) string {
	return e.fromNamespace(b.term, b.params, n, b.calls)
}

// fromNamespace is term, which takes params and names itself n and calls
// calls, with each name of the file that one of its variables would hide
// written from the namespace, and the marks of its variables taken out.
func (e *exporter) fromNamespace(term string, params []param, n string, calls map[string]bool) string {
	bound := bindings(term, params)
	// The names of the file the term may hold: itself, what it calls, the
	// types and tables of the Go packages, and the models of the library.
	globals := map[string]bool{n: true}
	for c := range calls {
		globals[c] = true
	}
	for _, s := range e.goStructOrder {
		globals[s.name] = true
	}
	for _, t := range e.goTables {
		globals[t.name] = true
	}
	maps.Copy(globals, e.modelsUsed)
	hidden := e.hiddenIn(n)
	for v := range bound {
		if e.fromRoot(v) != "" {
			hidden[v] = true
		}
	}
	var out strings.Builder
	done := 0
	for _, at := range leanName.FindAllStringIndex(term, -1) {
		before := term[:at[0]]
		// A field or a method read off a term, and a variable itself.
		if strings.HasSuffix(before, ".") || strings.HasPrefix(term[at[1]:], varMark) {
			continue
		}
		// A constructor or a field of one of them goes on with a dot.
		for p := term[at[0]:at[1]]; strings.Contains(p, "."); p = p[:strings.LastIndex(p, ".")] {
			if head, _, _ := strings.Cut(p, "."); globals[p] && bound[head] {
				out.WriteString(term[done:at[0]])
				out.WriteString(e.lang + ".")
				done = at[0]
				break
			}
		}
	}
	out.WriteString(term[done:])
	return strings.ReplaceAll(e.rooted(out.String(), hidden), varMark, "")
}

// typeAfter is the type typ as it is written after the variables bound, in the
// head of a definition or a theorem, or in a structure: a struct of a package
// whose name one of them has is written from the file's namespace.
func (e *exporter) typeAfter(typ string, bound map[string]bool) string {
	var out strings.Builder
	done := 0
	for _, at := range leanName.FindAllStringIndex(typ, -1) {
		w := typ[at[0]:at[1]]
		head, _, dotted := strings.Cut(w, ".")
		if strings.HasSuffix(typ[:at[0]], ".") || !dotted || !bound[head] ||
			!slices.ContainsFunc(e.goStructOrder, func(s *goStruct) bool { return s.name == w }) {
			continue
		}
		out.WriteString(typ[done:at[0]])
		out.WriteString(e.lang + ".")
		done = at[0]
	}
	out.WriteString(typ[done:])
	return out.String()
}

// The file writes names of Lean's own too: types, the constructors of Option
// and Sum, pure, and the file's namespace. A declaration of a Go package, a
// function, a struct or a field of one named as one of them, hides it in what
// is written inside that package, and so does a variable named as one of them.
// Where one does, Lean's is written from the root, _root_.Sum; where none
// does, as it is.

// coreNames are those names, each with how it is written from the root.
var coreNames = map[string]string{"some": "_root_.Option.some", "none": "_root_.Option.none", "pure": "_root_.Pure.pure",
	"true": "_root_.Bool.true", "false": "_root_.Bool.false"}

func init() {
	for n := range strings.FieldsSeq(`Sum Option Except List Bool Int Nat Unit Prod Pure Int8 Int16 Int32 Int64
		UInt8 UInt16 UInt32 UInt64`) {
		coreNames[n] = "_root_." + n
	}
}

// fromRoot is how the name w of Lean's is written from the root, "" when it
// is not one.
func (e *exporter) fromRoot(w string) string {
	if w == e.lang {
		return "_root_." + w
	}
	return coreNames[w]
}

// hiddenIn are the names of Lean's that a declaration written so far hides in
// the declaration n: one inside a namespace n is in, or n itself.
func (e *exporter) hiddenIn(n string) map[string]bool {
	hidden := map[string]bool{}
	for d := range e.declared {
		at := strings.LastIndex(d, ".")
		if at < 0 {
			// What the program declares is in no package.
			continue
		}
		if last := d[at+1:]; e.fromRoot(last) != "" && (n == d || strings.HasPrefix(n, d[:at+1])) {
			hidden[last] = true
		}
	}
	return hidden
}

// funHead is the parameters of a lambda, up to its arrow.
var funHead = regexp.MustCompile(`\bfun \([^\n]*?=>`)

// rooted is the term with each name of Lean's that hidden has written from
// the root. A variable, which is marked, a field, and what the term binds are
// left as they are.
func (e *exporter) rooted(term string, hidden map[string]bool) string {
	if len(hidden) == 0 {
		return term
	}
	heads := funHead.FindAllStringIndex(term, -1)
	lets := letBinder.FindAllStringSubmatchIndex(term, -1)
	patterns := patternNames(term)
	binds := func(at []int) bool {
		if slices.ContainsFunc(patterns, func(p []int) bool { return p[0] == at[0] }) {
			return true
		}
		rest := term[at[1]:]
		before := term[:at[0]]
		if strings.HasPrefix(rest, " := ") && (strings.HasSuffix(before, "{ ") || strings.HasSuffix(before, ", ") || strings.HasSuffix(before, " with ")) {
			return true // a field of a structure written out
		}
		if slices.ContainsFunc(lets, func(l []int) bool { return l[2] <= at[0] && at[1] <= l[3] }) {
			return true
		}
		return strings.HasPrefix(rest, " : ") && slices.ContainsFunc(heads, func(h []int) bool { return h[0] <= at[0] && at[1] <= h[1] })
	}
	var out strings.Builder
	done := 0
	for _, at := range leanName.FindAllStringIndex(term, -1) {
		if strings.HasSuffix(term[:at[0]], ".") || strings.HasPrefix(term[at[1]:], varMark) {
			continue
		}
		head, _, dotted := strings.Cut(term[at[0]:at[1]], ".")
		if !hidden[head] || !dotted && binds(at) {
			continue
		}
		out.WriteString(term[done:at[0]])
		out.WriteString(e.fromRoot(head))
		done = at[0] + len(head)
	}
	out.WriteString(term[done:])
	return out.String()
}
