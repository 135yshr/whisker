package verify

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// A map, a filter or a fold of a list that append made is what it is of the
// list added to, and then of the element added: the solver does not find that
// by itself, which takes an induction. It is said as a lemma of every list,
// true by induction on the list:
//
//	map(append(l, v), f)     = append(map(l, f), f(v))
//	filter(append(l, v), p)  = append(filter(l, p), v) if p(v), else filter(l, p)
//	fold(append(l, v), a, f) = f(fold(l, a, f), v)
//
// Each use of a builtin is a function of its own, and the contract a function
// keeps of what it built by calling itself is of another function than its
// own contract is, though both are written alike. That the two are one takes
// an induction too, so those written alike are said to be one.
//
// Both are said only where the script adds to a list: a script that does not
// is as it was.

// listFun is a recursive function made for a map, a filter or a fold.
type listFun struct {
	kind, fun, step string
	list, out       sort
	// def is the index in translator.defs of the function's definition.
	def int
	// same is the function and its step written without the names that are its
	// own, which two functions that are the same share; "" for one of a
	// function given to another, which takes what is around it.
	same string
}

// smtToken is a string literal, a parenthesis, a space or a symbol.
var smtToken = regexp.MustCompile(`"(?:[^"]|"")*"|[()]|\s+|[^()\s"]+`)

// sameAs writes the step of a function with the names that are its own, its
// parameters and what it binds, named by the order they come in. A name of
// aliases that is not one of those is written as what it is another name of,
// as the parameter of a function called with one that was passed on is.
func sameAs(kind string, list, out sort, term string, params []lamParam, aliases map[string]string) string {
	tokens := smtToken.FindAllString(term, -1)
	names := map[string]string{}
	name := func(n string) {
		if _, ok := names[n]; !ok {
			names[n] = fmt.Sprintf("%%%d", len(names))
		}
	}
	for _, p := range params {
		name(p.name)
	}
	for i := 0; i+5 < len(tokens); i++ {
		// (let ((name term)) body)
		if tokens[i] == "let" && tokens[i+2] == "(" && tokens[i+3] == "(" {
			name(tokens[i+4])
		}
	}
	for i, tok := range tokens {
		if _, ok := names[tok]; !ok {
			// A name is defined after what it names, so this ends.
			for to, ok := aliases[tok]; ok; to, ok = aliases[tok] {
				tok, tokens[i] = to, to
			}
		}
		if n, ok := names[tok]; ok {
			tokens[i] = n
		}
	}
	return kind + " " + list.smt() + " " + out.smt() + " " + strings.Join(tokens, "")
}

// addsTo records that the program's append adds to a list of the sort.
func (t *translator) addsTo(s sort) {
	if t.appended == nil {
		t.appended = map[string]string{}
	}
	t.appended[s.smt()] = s.elem.smt()
}

// opaqueAppend writes the definition of snoc_ of a sort that the program's
// append adds to so that it is left out where the lemmas are (see askLemmas):
// with it, the solver unfolds it along a list it does not know, and takes far
// longer over what the lemmas say at once. Without the lemmas it is defined,
// as ever.
func (t *translator) opaqueAppend(def string) string {
	for list, elem := range t.appended {
		if name := "snoc_" + list; strings.HasPrefix(def, "(define-fun-rec "+name+" ") {
			return def + definitionMark + "\n" + fmt.Sprintf("(declare-fun %s (%s %s) %s)%s", name, list, elem, list, opaqueMark)
		}
	}
	return def
}

// aliases are the names of the script that are only another name of a symbol.
func (t *translator) aliases() map[string]string {
	out := map[string]string{}
	for _, d := range t.defRecs {
		if isAtom(d.term) {
			out[d.name] = d.term
		}
	}
	return out
}

// appendLemmas are the lemmas of the maps, filters and folds of the lists
// that the script adds to, and makes each function that is written as one
// before it a name of that one. It is called before the script is written.
func (t *translator) appendLemmas() []string {
	var lines []string
	first := map[string]string{}
	for _, f := range slices.Clone(t.listFuns) {
		if _, added := t.appended[f.list.smt()]; !added || f.same == "" {
			continue
		}
		list := f.list.smt()
		snoc := "snoc_" + list
		of, ok := first[f.same]
		if ok {
			// The definition is the first one's, under this name.
			if f.kind == "fold" {
				t.defs[f.def] = fmt.Sprintf("(define-fun %s ((l %s) (a %s)) %s (%s l a))", f.fun, list, f.out.smt(), f.out.smt(), of)
			} else {
				res := list
				if f.kind == "map" {
					res = sort{elem: &f.out}.smt()
				}
				t.defs[f.def] = fmt.Sprintf("(define-fun %s ((l %s)) %s (%s l))", f.fun, list, res, of)
			}
			continue
		}
		first[f.same] = f.fun
		vars := fmt.Sprintf("(l %s) (v %s)", list, f.list.elem.smt())
		added := fmt.Sprintf("(%s l v)", snoc)
		var left, right string
		switch f.kind {
		case "map":
			out := sort{elem: &f.out}
			snocOut := t.snocFun(out)
			t.addsTo(out)
			left = fmt.Sprintf("(%s %s)", f.fun, added)
			right = fmt.Sprintf("(%s (%s l) (%s v))", snocOut, f.fun, f.step)
		case "filter":
			left = fmt.Sprintf("(%s %s)", f.fun, added)
			right = fmt.Sprintf("(ite (%s v) (%s (%s l) v) (%s l))", f.step, snoc, f.fun, f.fun)
		default:
			vars += fmt.Sprintf(" (a %s)", f.out.smt())
			left = fmt.Sprintf("(%s %s a)", f.fun, added)
			right = fmt.Sprintf("(%s (%s l a) v)", f.step, f.fun)
		}
		lines = append(lines, fmt.Sprintf("(forall (%s) (! (= %s %s) :pattern (%s)))", vars, left, right, left))
	}
	return lines
}
