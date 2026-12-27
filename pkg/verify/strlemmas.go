package verify

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// The functions of strings are defined by recursion over the bytes of a
// string, so the solver unfolds them on a string it knows and finds nothing
// by itself of one it does not: that trimming twice is trimming once takes
// induction. What a proof needs of them is said as lemmas (see lemmaMark),
// facts of every string, which the solver instantiates for the terms of the
// script. They hold of Go's own functions, not only of the models, and are
// checked so (see TestTheStringLemmasHold): on strings of every kind, valid
// UTF-8 or not, and, where a lemma rests on what a function of runes does to
// each rune, on every rune.
//
// A lemma is about a function the solver does not expand where it is written:
// TrimFunc is the function w_trim_F, defined as s_trim_F where the lemmas are
// left out, and said by a lemma to be it where they are in (see opaqueMark).

// caseMaps are the case mappings of the unicode package that give back what
// they are given again, a second time: ToLower(ToLower(r)) is ToLower(r).
// Each is a mapping of runes that keeps a space a space and anything else not
// one, and keeps U+FFFD, which a byte that is not UTF-8 is read as.
var caseMaps = map[string]bool{"u_ToLower": true, "u_ToUpper": true, "u_ToTitle": true}

// trimTerm is TrimFunc(x, f): x without the runes at either end that f holds
// of.
func (t *translator) trimTerm(f, x string) string {
	t.byF(f, false)
	t.stringLemmas = true
	name := "w_trim_" + f
	if !t.declared[name] {
		t.declared[name] = true
		t.funs = append(t.funs,
			fmt.Sprintf("(define-fun %s ((s String)) String (s_trim_%s s))%s", name, f, definitionMark),
			fmt.Sprintf("(declare-fun %s (String) String)%s", name, opaqueMark))
		t.lemmas = append(t.lemmas,
			// It is s_trim_F.
			fmt.Sprintf("(forall ((s String)) (! (= (%s s) (s_trim_%s s)) :pattern ((%s s))))", name, f, name),
			// Trimming twice is trimming once.
			fmt.Sprintf("(forall ((s String)) (! (= (%s (%s s)) (%s s)) :pattern ((%s (%s s)))))", name, name, name, name, name))
		for _, g := range slices.Sorted(maps.Keys(caseMaps)) {
			if t.declared["strings_by "+g] {
				t.mapTrimLemma(g, f)
			}
		}
	}
	// A string is trimmed exactly when it is empty or the first rune Go
	// decodes of it, and the last it decodes from its end, are not what is
	// trimmed: said of x, which the solver takes at once, where as a lemma it
	// would search for it.
	term := fmt.Sprintf("(%s %s)", name, x)
	// What is trimmed is a part of x, so it has no more bytes: what a bound on
	// a length needs, said of x so that no version or build of the solver has
	// to find it by unfolding the function. It is said only where the program
	// asks the length of a string (see lenFacts): elsewhere it only changes,
	// and can lengthen, the solver's search.
	short := fmt.Sprintf("(<= (str.len %s) (str.len %s))", term, x)
	if t.lenFacts == nil {
		t.lenFacts = map[string]bool{}
	}
	t.lenFacts[short] = true
	t.instances = append(t.instances, short)
	t.instances = append(t.instances, fmt.Sprintf("(= (= %s %s) (or (= (str.len %s) 0) (and (not (%s (u8_r %s (_ bv0 64)))) (not (%s (u8_dl_r %s (s_n %s)))))))", term, x, x, f, x, f, x, x))
	return term
}

// mapTerm is Map(g, x): x with each rune mapped by g, a byte that is not
// UTF-8 as U+FFFD.
func (t *translator) mapTerm(g, x string) string {
	first := !t.declared["strings_by "+g]
	t.byF(g, true)
	if first && caseMaps[g] {
		t.stringLemmas = true
		// Mapping twice is mapping once.
		t.lemmas = append(t.lemmas, fmt.Sprintf("(forall ((s String)) (! (= (s_map_%s (s_map_%s s (_ bv0 64)) (_ bv0 64)) (s_map_%s s (_ bv0 64))) :pattern ((s_map_%s (s_map_%s s (_ bv0 64)) (_ bv0 64)))))", g, g, g, g, g))
		for _, f := range t.trimmed() {
			t.mapTrimLemma(g, f)
		}
	}
	return fmt.Sprintf("(s_map_%s %s (_ bv0 64))", g, x)
}

// trimmed are the functions of runes a string is trimmed by in the script,
// sorted: the steps the solver takes depend on the order of the lemmas.
func (t *translator) trimmed() []string {
	var fs []string
	for name := range t.declared {
		if f, ok := strings.CutPrefix(name, "w_trim_"); ok && f != "" {
			fs = append(fs, f)
		}
	}
	slices.Sort(fs)
	return fs
}

// mapTrimLemma says that trimming the spaces of a string mapped by the case
// mapping g is mapping the string trimmed: g keeps a space a space and
// anything else not one. It is said only of unicode.IsSpace.
func (t *translator) mapTrimLemma(g, f string) {
	if f != "u_IsSpace" || !caseMaps[g] {
		return
	}
	w := "w_trim_" + f
	m := func(x string) string { return fmt.Sprintf("(s_map_%s %s (_ bv0 64))", g, x) }
	t.lemmas = append(t.lemmas, fmt.Sprintf("(forall ((s String)) (! (= (%s %s) %s) :pattern ((%s %s))))", w, m("s"), m("("+w+" s)"), w, m("s")))
}

// splitTerm is SplitN(s, sep, n), with save the bytes of sep each piece but
// the last keeps (SplitAfterN). Joining what Split gives by its separator
// gives back the string.
func (t *translator) splitTerm(s, sep, save, n string) string {
	t.stringsFun()
	t.stringLemmas = true
	if !t.declared["w_splitn"] {
		t.declared["w_splitn"] = true
		t.funs = append(t.funs,
			"(define-fun w_splitn ((s String) (sep String) (save Int) (n Int)) List_String (s_splitn s sep save n))"+definitionMark,
			"(declare-fun w_splitn (String String Int Int) List_String)"+opaqueMark)
		t.lemmas = append(t.lemmas,
			"(forall ((s String) (sep String) (save Int) (n Int)) (! (= (w_splitn s sep save n) (s_splitn s sep save n)) :pattern ((w_splitn s sep save n))))",
			"(forall ((s String) (sep String)) (! (= (s_join (w_splitn s sep 0 (- 1)) sep) s) :pattern ((s_join (w_splitn s sep 0 (- 1)) sep))))")
	}
	return fmt.Sprintf("(w_splitn %s %s %s %s)", s, sep, save, n)
}

// opaqueStrings leaves the recursive functions of the models of strings and
// of UTF-8 in d undefined where the lemmas are said (see definitionMark): a
// proof the lemmas make is found without them, and the solver, given them,
// unfolds them on a string it does not know, which only slows it down, or
// stops it (z3 4.13 answers unknown, having reached the most it unfolds).
// Where the lemmas are left out, they are defined as they were.
func opaqueStrings(d string) string {
	if !strings.Contains(d, "(define-fun-rec ") {
		return d
	}
	lines := strings.Split(d, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		name, ok := recName(l)
		if !ok || strings.HasSuffix(l, definitionMark) || !stringModel(name) {
			out = append(out, l)
			continue
		}
		out = append(out, l+definitionMark, recDecl(l, name)+opaqueMark)
	}
	return strings.Join(out, "\n")
}

// stringModel reports whether the function name is one of the models of
// strings or of UTF-8.
func stringModel(name string) bool {
	for _, p := range []string{"s_", "u8_", "utf8_", "valid_from"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// recName is the name of the function the line l defines by recursion.
func recName(l string) (string, bool) {
	rest, ok := strings.CutPrefix(l, "(define-fun-rec ")
	if !ok {
		return "", false
	}
	name, _, ok := strings.Cut(rest, " ")
	return name, ok
}

// recDecl declares the function name the line l defines by recursion, with
// its sorts.
func recDecl(l, name string) string {
	rest := strings.TrimPrefix(l, "(define-fun-rec "+name+" ")
	params, after := balanced(rest)
	result, _ := balancedOrAtom(strings.TrimSpace(after))
	var sorts []string
	inner := strings.TrimSpace(params[1 : len(params)-1])
	for inner != "" {
		p, more := balanced(inner)
		// (x Sort): the sort is what follows the name.
		_, srt, _ := strings.Cut(p[1:len(p)-1], " ")
		sorts = append(sorts, strings.TrimSpace(srt))
		inner = strings.TrimSpace(more)
	}
	return fmt.Sprintf("(declare-fun %s (%s) %s)", name, strings.Join(sorts, " "), result)
}

// balanced is the parenthesized expression s starts with, and what follows.
func balanced(s string) (expr, rest string) {
	depth := 0
	for i, c := range s {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return s[:i+1], s[i+1:]
			}
		}
	}
	return s, ""
}

// balancedOrAtom is the expression s starts with, a parenthesized one or a
// symbol, and what follows.
func balancedOrAtom(s string) (expr, rest string) {
	if strings.HasPrefix(s, "(") {
		return balanced(s)
	}
	atom, rest, _ := strings.Cut(s, " ")
	return atom, rest
}

// boundNow are the symbols bound where a term is being made, which a constant
// of the script cannot be defined by: the indexes of the Go loops open and the
// runes of the functions given to a function of strings.
func (t *translator) boundNow() []string {
	return append(append([]string(nil), t.goLoopVars...), t.boundRunes...)
}
