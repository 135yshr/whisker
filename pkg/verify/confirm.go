package verify

import (
	"strings"
)

// confirm asks whether a counterexample that rests on what the callees promise
// is one the function really has. The solver was given the callees' contracts
// and not what they do, so the input it found may make a callee do something it
// never does.
//
// So the same obligation is put again with two changes: every parameter is
// fixed to the value the model gave it, and every call of another function, or
// of itself, is replaced by that function's body. A callee's requires and ensures, and the
// divisors and overflows in it, and the divisors and overflows of the
// function's own met before the obligation, are taken to hold on the path, since a run that broke one would
// have stopped there and never reached the obligation. When that question is
// satisfiable the counterexample is real. When it is not, or the solver does
// not decide, or a callee cannot be expanded (it calls itself more often than
// the input is long, its body is outside what is translated, or expanding it
// comes back to a function being expanded), nothing is confirmed.
//
// A clause of the function's own contract, a requires of a callee, and a
// panic of the function's own (a divisor, an overflow, an index, a make, a
// slice, ...) are confirmed. A confirmed
// counterexample comes with the Go returns its run goes through. The error is
// that z3 was interrupted, so that whether it is confirmed is not known.
func (v *Verification) confirm(z3 string, o Obligation, model map[string]sexp, limit Limit, inputs []inputValue) (inGo []string, ok bool, err error) {
	inGo, _, ok, err = v.confirmAsked(z3, o, model, limit, inputs)
	return inGo, ok, err
}

// confirmAsked is confirm, and answers the obligation that was broken too, of
// the function with what it calls opened.
func (v *Verification) confirmAsked(z3 string, o Obligation, model map[string]sexp, limit Limit, inputs []inputValue) (inGo []string, broken Obligation, ok bool, err error) {
	if v.prog == nil || v.fn == nil || (o.Kind != "ensures" && o.Kind != "call" && o.Kind != "divisor" && o.Kind != "index" && o.Kind != "overflow" &&
		o.Kind != "shift" && o.Kind != "panic" && o.Kind != "argument" && o.Kind != "make" && o.Kind != "slice" && o.Kind != "defect" && o.Kind != assertKind && o.Kind != clauseKind) {
		return nil, Obligation{}, false, nil
	}
	unfolds := []int{unfoldFor(model, v.Params)}
	if v.selfCalls || len(v.Group) > 0 {
		// How often a recursion on an integer calls itself is not read off
		// the input. One that calls itself at two places runs into maxOpened
		// down the first of them, so a few calls of each are opened first,
		// then as many as the input is long or deep.
		unfolds = []int{fewCalls}
		if long := unfoldFor(model, v.Params); long > fewCalls && long < maxUnfold {
			unfolds = append(unfolds, long)
		}
		unfolds = append(unfolds, maxUnfold)
	}
	for _, unfold := range unfolds {
		if inGo, broken, ok, err = v.confirmOpen(z3, o, model, limit, inputs, unfold); ok || err != nil {
			return inGo, broken, ok, err
		}
	}
	return nil, Obligation{}, false, nil
}

// fewCalls is how many calls of a function on itself are opened at first.
const fewCalls = 6

// confirmOpen is confirm with a callee that calls itself opened unfold times.
func (v *Verification) confirmOpen(z3 string, o Obligation, model map[string]sexp, limit Limit, inputs []inputValue, unfold int) (inGo []string, broken Obligation, ok bool, err error) {
	t := newTranslator(v.prog, v.info, v.fn, true, unfold, nil, -1, false)
	t.openSelf = true
	t.property = v.property
	t.clauseOf, t.inputs = v.clauseOf, inputs
	x, err := t.run()
	if err != nil || len(x.Params) != len(v.Params) || x.bytesLoose || x.byteLoopRead {
		return nil, Obligation{}, false, nil
	}
	for i, p := range x.Params {
		if p.Sym != v.Params[i].Sym {
			return nil, Obligation{}, false, nil
		}
	}
	fixed := fixParams(x.Params, model)
	for _, xo := range x.Obligations {
		if xo.Kind != o.Kind || xo.Description != o.Description {
			continue
		}
		// The callees' bodies may take the bytes of strings the function did
		// not, so the bytes are checked in this model too.
		verdict, run, agree, err := solve(z3, xo.head+fixed+groundStrings(x.Params, model, xo.Script, x.byteRoots)+finish("", xo.goal), withTraces(nil, xo.traces), x.bytesArgs, limit)
		if stopped := interrupted(err); stopped != nil {
			return nil, Obligation{}, false, stopped
		}
		if err == nil && verdict == "sat" && agree {
			return traced(xo.traces, run), xo, true, nil
		}
	}
	return nil, Obligation{}, false, nil
}

// maxUnfold caps how many times a recursive callee is opened inside itself.
const maxUnfold = 64

// unfoldFor is how many times a recursive callee is opened inside itself for
// the input the model gave: the most elements any parameter holds, and one more
// for the call that meets the end; for a struct or a sum type, how deep it is
// nested too. A callee that recurses deeper than that on the input is cut, and
// the answer stays unknown.
func unfoldFor(model map[string]sexp, params []Param) int {
	n := 0
	for _, p := range params {
		value := valueOf(model, p)
		n = max(n, elements(value))
		if holdsData(p) {
			n = max(n, depth(value))
		}
	}
	return min(n+1, maxUnfold)
}

// elements is the number of list constructors in a value, an upper bound of
// the length of any list in it.
func elements(e sexp) int {
	if e.isAtom() {
		return 0
	}
	n := 0
	if len(e.list) == 3 && e.list[0].isAtom() && strings.HasPrefix(e.list[0].atom, "cons_") {
		n = 1
	}
	for _, el := range e.list {
		n += elements(el)
	}
	return n
}

// holdsData reports whether a parameter is a struct or a sum type, or a list
// of them.
func holdsData(p Param) bool {
	for p.Elem != nil {
		p = *p.Elem
	}
	return p.Data != nil
}

// depth is how many constructors of a value are nested in one another, an
// upper bound of how deep a recursion on its parts goes.
func depth(e sexp) int {
	if e.isAtom() || len(e.list) == 0 {
		return 0
	}
	n := 0
	for _, el := range e.list[1:] {
		n = max(n, depth(el))
	}
	return n + 1
}

// render writes an S-expression of the solver's as a term of a script.
func render(e sexp) string {
	if e.isAtom() {
		return e.atom
	}
	parts := make([]string, len(e.list))
	for i, el := range e.list {
		parts[i] = render(el)
	}
	return "(" + strings.Join(parts, " ") + ")"
}
