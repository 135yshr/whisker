package verify

import (
	"fmt"
	"strings"
	"time"
)

// confirm asks whether a counterexample that rests on what the callees promise
// is one the function really has. The solver was given the callees' contracts
// and not what they do, so the input it found may make a callee do something it
// never does.
//
// So the same obligation is put again with two changes: every parameter is
// fixed to the value the model gave it, and every call of another function is
// replaced by that function's body. A callee's requires and ensures, and the
// divisors and overflows in it, and the divisors and overflows of the
// function's own met before the obligation, are taken to hold on the path, since a run that broke one would
// have stopped there and never reached the obligation. When that question is
// satisfiable the counterexample is real. When it is not, or the solver does
// not decide, or a callee cannot be expanded (it calls itself, its body is
// outside what is translated, or expanding it comes back to a function being
// expanded), nothing is confirmed.
//
// A clause of the function's own contract, a requires of a callee, and a
// divisor or an overflow of the function's own are confirmed.
func (v *Verification) confirm(z3 string, o Obligation, model map[string]sexp, timeout time.Duration) bool {
	if v.prog == nil || v.fn == nil || (o.Kind != "ensures" && o.Kind != "call" && o.Kind != "divisor" && o.Kind != "index" && o.Kind != "overflow") {
		return false
	}
	x, err := translateFunc(v.prog, v.info, v.fn, true, v.dialect)
	if err != nil || len(x.Params) != len(v.Params) {
		return false
	}
	var fixed strings.Builder
	for i, p := range x.Params {
		if p.Sym != v.Params[i].Sym {
			return false
		}
		fmt.Fprintf(&fixed, "(assert (= %s %s))\n", p.Sym, render(valueOf(model, p)))
	}
	for _, xo := range x.Obligations {
		if xo.Kind != o.Kind || xo.Description != o.Description {
			continue
		}
		verdict, _, err := solve(z3, xo.head+fixed.String()+finish("", xo.goal), nil, timeout)
		if err == nil && verdict == "sat" {
			return true
		}
	}
	return false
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
