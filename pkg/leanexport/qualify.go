package leanexport

import (
	"maps"
	"regexp"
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
	patternBinders = regexp.MustCompile(`\| ([^|\n]*?) =>`)
)

// bindings are the names the term of a definition or of a clause binds, with
// params those it takes.
func bindings(term string, params []param) map[string]bool {
	bound := map[string]bool{}
	for _, p := range params {
		bound[name(p.name)] = true
	}
	for _, re := range []*regexp.Regexp{letBinder, funBinder, patternBinders} {
		for _, m := range re.FindAllStringSubmatch(term, -1) {
			for _, v := range leanName.FindAllString(m[1], -1) {
				bound[v] = true
			}
		}
	}
	// A variable the term reads is bound where it reads it.
	for _, at := range leanName.FindAllStringIndex(term, -1) {
		if strings.HasPrefix(term[at[1]:], varMark) {
			bound[term[at[0]:at[1]]] = true
		}
	}
	return bound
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
	return strings.ReplaceAll(out.String(), varMark, "")
}

// sumType is Lean's type Sum, or a constructor of it, where a definition names
// it: no part of a longer name.
var sumType = regexp.MustCompile(`(^|[^.\p{L}\p{N}_'«])Sum($|\.inl\b|\.inr\b|[^.\p{L}\p{N}_'»])`)

// unshadowedSum is the text of the definition n with Lean's Sum written from
// the root where a Go function named Sum hides it: in the definitions of its
// package from its own on, declared being those written so far.
func unshadowedSum(n string, declared map[string]bool, text string) string {
	for d := range declared {
		pkg, found := strings.CutSuffix(d, ".Sum")
		if found && (n == d || strings.HasPrefix(n, pkg+".")) {
			// Twice, as two of them can share the character between.
			for range 2 {
				text = sumType.ReplaceAllString(text, "${1}_root_.Sum${2}")
			}
			return text
		}
	}
	return text
}
