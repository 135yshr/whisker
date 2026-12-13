package verify

import (
	"fmt"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A search loop (goreader.For) runs its body at From, From+1, ... up to To,
// To left out, and stops at the first iteration that returns or panics. The
// body assigns nothing that outlives an iteration, so an iteration's outcome
// depends on its index alone, and the loop is the first index at which the
// body stops, or none. It is not unrolled:
//
//   - the body is translated once, at an index j of its own, into stop(j),
//     which holds where the iteration at j returns or panics, and into what
//     it returns there;
//   - found and first are new symbols, and what is assumed of them is what
//     "the first index where the body stops" means:
//     found => (first is in range and stop(first)),
//     found => no j from From up to first stops, and
//     not found => no j in range stops;
//   - the loop returns where found holds, what the body returns at first.
//
// What the body has to satisfy, an index in range say, is an obligation at
// every iteration the run reaches: at j in range, and before first when the
// loop stops. The quantifiers are over the index, and a fact about the
// iteration at j names j once, so the solver instantiates them with the
// indexes the goal names, without counting.

// goLoop is a loop as translated: its symbols, for the comparison with Go to
// instantiate what is said of them at an index (see goModelOf.eval).
type goLoop struct {
	found, first, at, stop, lo, hi string
	sort                           sort
}

// instance says, of the index k, what the quantifiers of the loop say of
// every index.
func (l goLoop) instance(k int) string {
	lt, le := "bvult", "bvule"
	if l.sort.signed {
		lt, le = "bvslt", "bvsle"
	}
	// An index the type cannot hold is no index of the loop. The bound is a
	// uint64, since 1<<63 is no int.
	width := l.sort.bits
	if l.sort.signed {
		width--
	}
	if k < 0 || width < 64 && uint64(k) >= uint64(1)<<width {
		return ""
	}
	K := bvLit(int64(k), l.sort)
	return fmt.Sprintf("(assert (=> (and %s (%s %s %s) (%s %s %s)) (not (%s %s))))\n(assert (=> (and (not %s) (%s %s %s) (%s %s %s)) (not (%s %s))))\n",
		l.found, le, l.lo, K, lt, K, l.first, l.stop, K,
		l.found, le, l.lo, K, lt, K, l.hi, l.stop, K)
}

// goFor runs the loop s from env, and answers where it returns (or panics) and
// what it returns there.
func (t *translator) goFor(fr *goFrame, s *goreader.For, env map[string]val) (done string, results []val, err error) {
	if t.perElement > 0 {
		// found and first are symbols of their own, and what is assumed of
		// them is said once: in a function given to map, filter or fold, every
		// element would find what one of them finds.
		return "", nil, unsup("a loop of Go (in %s, %s) in a function given to map, filter or fold is not supported: the loop is said once, not for each element", fr.f.Qualified, s.At)
	}
	pc0 := t.pc
	lo, err := t.goExpr(fr, s.From, env)
	if err != nil {
		return "", nil, err
	}
	hi, err := t.goExpr(fr, s.To, env)
	if err != nil {
		return "", nil, err
	}
	is := t.goSort(s.VarType)
	if !is.isInt() || !lo.sort.equal(is) || !hi.sort.equal(is) {
		return "", nil, unsup("%s: the bounds of the loop in %s are not of the type of its index", s.At, fr.f.Qualified)
	}
	if !isAtom(lo.term) {
		lo = t.define(goVar(fr.f, "loop.from"), lo)
	}
	if !isAtom(hi.term) {
		hi = t.define(goVar(fr.f, "loop.to"), hi)
	}
	lt, le := "bvult", "bvule"
	if is.signed {
		lt, le = "bvslt", "bvsle"
	}
	inRange := func(x string) string {
		return fmt.Sprintf("(and (%s %s %s) (%s %s %s))", le, lo.term, x, lt, x, hi.term)
	}

	found := t.declare(goVar(fr.f, "loop.found"), boolSort)
	first := t.declare(goVar(fr.f, "loop.first"), is)
	defMark := len(t.defRecs)
	j := t.declare(goVar(fr.f, "loop.at"), is)
	body := make(map[string]val, len(env)+1)
	for k, v := range env {
		body[k] = v
	}
	if s.Var != "_" {
		body[s.Var] = j
	}
	// The iteration at j is reached when j is in range and no iteration
	// before it stopped.
	reached := and(inRange(j.term), or(not(found.term), fmt.Sprintf("(%s %s %s)", le, j.term, first.term)))
	t.goLoopVars = append(t.goLoopVars, j.term)
	flow, err := t.goBlock(fr, s.Body, body, and(pc0, reached))
	t.goLoopVars = t.goLoopVars[:len(t.goLoopVars)-1]
	t.pc = pc0
	if err != nil {
		return "", nil, err
	}
	param := fmt.Sprintf("((%s %s))", j.term, is.smt())
	stop := t.fresh(goVar(fr.f, "loop.stops"))
	if flow.done == "false" {
		// The body never stops the loop, which then does nothing. What it
		// asks at an index, a divisor that is not zero say, it still asks at
		// every index in range, so the loop is kept for the comparison with
		// Go to ask that of some index (see modelGo).
		t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s Bool false)", stop, param))
		t.goLoops = append(t.goLoops, goLoop{found: found.term, first: first.term, at: j.term, stop: stop, lo: lo.term, hi: hi.term, sort: is})
		return "false", nil, nil
	}
	t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s Bool %s)", stop, param, t.letIn(defMark, flow.done)))
	for i, r := range flow.results {
		name := t.fresh(goVar(fr.f, fmt.Sprintf("loop.result%d", i+1)))
		t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s %s %s)", name, param, r.sort.smt(), t.letIn(defMark, r.term)))
		results = append(results, val{term: fmt.Sprintf("(%s %s)", name, first.term), sort: r.sort})
	}
	t.goLoops = append(t.goLoops, goLoop{found: found.term, first: first.term, at: j.term, stop: stop, lo: lo.term, hi: hi.term, sort: is})
	m := t.fresh("m")
	t.assumptions = append(t.assumptions,
		fmt.Sprintf("(=> %s (and %s (%s %s)))", found.term, inRange(first.term), stop, first.term),
		fmt.Sprintf("(=> %s (forall ((%s %s)) (=> (and (%s %s %s) (%s %s %s)) (not (%s %s)))))",
			found.term, m, is.smt(), le, lo.term, m, lt, m, first.term, stop, m),
		fmt.Sprintf("(=> (not %s) (forall ((%s %s)) (=> %s (not (%s %s)))))", found.term, m, is.smt(), inRange(m), stop, m))
	if results != nil && !t.inContract && t.lamDepth == 0 {
		sym := t.define("go_ret", val{term: and(pc0, found.term), sort: boolSort}).term
		t.goTraces = append(t.goTraces, goTrace{sym: sym, text: fmt.Sprintf("%s returned in the loop at %s", fr.f.Qualified, s.At), after: len(t.pendings)})
	}
	return found.term, results, nil
}
