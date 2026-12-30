package leanexport

import (
	"regexp"
	"strings"
)

// A Go function may name a variable as its package is named, or another one it
// calls into: match.matchTrimSuffix has a result named match. Lean reads
// match.f, in a definition that binds match, as the field f of the variable, so
// what such a definition names inside that package is written from the file's
// namespace: Whisker.match.f. A definition that binds no such name is written
// as it is.

var (
	// leanName is a name, dotted or not, a part in «guillemets» included.
	leanName = regexp.MustCompile(`(?:«[^»]*»|[\p{L}_][\p{L}\p{N}_']*)(?:\.(?:«[^»]*»|[\p{L}\p{N}_']+))*`)
	// letBinder is what a let of a definition binds: a name or a tuple of
	// them.
	letBinder = regexp.MustCompile(`(?m)^\s*let (\([^)]*\)|«[^»]*»|[^\s:(]+)`)
)

// qualified is the term of the definition n, with each name of the file that
// one of its variables would hide written from the namespace.
func (e *exporter) qualified(n string, b *body) string {
	bound := map[string]bool{}
	for _, p := range b.params {
		bound[name(p.name)] = true
	}
	for _, m := range letBinder.FindAllStringSubmatch(b.term, -1) {
		for _, v := range leanName.FindAllString(m[1], -1) {
			bound[v] = true
		}
	}
	// The names of the file the term may hold: itself, what it calls, and
	// the types and tables of the Go packages.
	globals := map[string]bool{n: true}
	for c := range b.calls {
		globals[c] = true
	}
	for _, s := range e.goStructOrder {
		globals[s.name] = true
	}
	for _, t := range e.goTables {
		globals[t.name] = true
	}
	hidden := false
	for g := range globals {
		head, _, dotted := strings.Cut(g, ".")
		hidden = hidden || dotted && bound[head]
	}
	if !hidden {
		return b.term
	}
	return leanName.ReplaceAllStringFunc(b.term, func(w string) string {
		// A constructor or a field of one of them goes on with a dot.
		for p := w; strings.Contains(p, "."); p = p[:strings.LastIndex(p, ".")] {
			if head, _, _ := strings.Cut(p, "."); globals[p] && bound[head] {
				return e.lang + "." + w
			}
		}
		return w
	})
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
