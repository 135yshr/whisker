package verify

import (
	"fmt"
	"maps"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A loop with only a condition (goreader.While) runs its body while the
// condition holds, each iteration from what the one before left in the
// variables it carries, and nothing bounds how many times. It is said as a
// fold over the count of its iterations, a number of its own:
//
//   - the body is translated once, with the condition worked out first, as an
//     if !cond { break } before it, from a symbol of its own for each variable
//     it carries; halts holds where the iteration returns, panics or breaks,
//     the condition failing among them, and next is what the variables hold
//     after an iteration that does not;
//   - each variable is a function upto(k) of the count, defined by recursion
//     as a fold's is (see goFold): what it held before the loop at 0, and next
//     of upto(k-1) above, until an iteration halted, after which it keeps what
//     that one left;
//   - the loop halts at last, the first count from 0 on where the iteration
//     halts, defined by recursion upwards and bounded by the largest count
//     there is, which it is where no iteration halts; after the loop, each
//     variable is upto(last+1), and the loop returns where the iteration at
//     last returns, what it returns there;
//   - what the body has to satisfy is asked at each count from 0 up to last,
//     with each variable at upto of it, by a search of its own by recursion.
//
// That it ends is an obligation of its own: a measure of the variables it
// carries falls, as a number of its type, at every iteration that runs on to
// another (see measures). Every number of a type has finitely many below it, so
// the iterations cannot go on for ever. Where no measure tried is shown to
// fall, the obligation fails, and what rests on the loop is not proved: the
// answer is unknown, with the loop named. Each obligation met after the loop
// may assume that it ends, at a last below the largest count: an input on
// which it does not end is then on no path, so a counterexample is a run that
// ends.

// whileSort is the sort of the count of a While's iterations: unsigned, and
// wider than any count a measure allows. A measure is a number of at most 64
// bits, which falls at every iteration that runs on to another, so a loop
// shown to end halts at a count of at most 2^64, which 65 bits hold with room
// for the count after it.
var whileSort = sort{bits: 65}

// whileLimit is the largest count of whileSort.
const whileLimit = "(bvnot (_ bv0 65))"

// endsKind is the kind of the obligation that a loop ends: one that fails
// says the loop may not end, not that it does not.
const endsKind = "ends"

// measure is a number a loop's measure may be: term, of the variables the
// loop carries as their symbols, and lt, the order it falls in.
type measure struct {
	term, lt string
	sort     sort
}

// goWhile runs the loop s from env, and answers where it returns (or panics),
// what it returns there and what the variables hold after it.
func (t *translator) goWhile(fr *goFrame, s *goreader.While, env map[string]val) (done string, results []val, after map[string]val, err error) {
	if t.perElement > 0 {
		return "", nil, nil, unsup("a loop of Go (in %s, %s) in a function given to map, filter or fold is not supported: the loop is said once, not for each element", fr.f.Qualified, s.At)
	}
	if len(t.goLoopVars) > 0 {
		return "", nil, nil, unsup("%s: a loop with only a condition inside a loop of %s is not supported", s.At, fr.f.Qualified)
	}
	if holdsLoop(s.Body) {
		return "", nil, nil, unsup("%s: a loop inside a loop with only a condition (in %s) is not supported yet", s.At, fr.f.Qualified)
	}
	pc0 := t.pc
	inits := make([]val, len(s.Accs))
	for i, name := range s.Accs {
		v, ok := env[name]
		if !ok || v.fn != nil || v.sort.isTuple() {
			return "", nil, nil, unsup("%s: the loop in %s assigns %s, which is not supported as what a loop carries from one iteration to the next", s.At, fr.f.Qualified, name)
		}
		if !isAtom(v.term) {
			v = t.define(goVar(fr.f, "loop."+name+".from"), v)
		}
		inits[i] = v
	}
	defMark, pendMark, reachedMark := len(t.defRecs), len(t.pendings), len(t.reached)
	instMark, assumeMark := len(t.instances), len(t.assumptions)
	is := whileSort
	j := t.declare(goVar(fr.f, "loop.at"), is)
	body := maps.Clone(env)
	accs := make([]val, len(s.Accs))
	for i, name := range s.Accs {
		accs[i] = t.declare(goVar(fr.f, "loop."+name), inits[i].sort)
	}
	// From here on, inits and accs hold the nil flags too, after the variables
	// (see carryNil), and names names them all.
	inits, accs, slots := t.carryNil(fr, s.Accs, inits, accs, goNest{})
	names := carriedNames(s.Accs, slots)
	accSyms := make([]string, len(accs))
	for i, a := range accs {
		accSyms[i] = a.term
	}
	for i, name := range s.Accs {
		body[name] = accs[i]
	}
	open := append([]val{j}, accs...)
	// An iteration is reached where none before it halted: the body is
	// translated with a symbol of its own for that, live, which each
	// obligation and fact of the body binds once what halted is defined.
	live := t.declare(goVar(fr.f, "loop.live"), boolSort)
	check := &goreader.If{
		Cond: &goreader.Unary{Op: "!", X: s.Cond, T: s.Cond.Type(), At: s.At},
		Then: []goreader.Stmt{&goreader.Break{At: s.At}},
		At:   s.At,
	}
	stmts := append([]goreader.Stmt{check}, s.Body...)
	t.openLoop(defMark, open...)
	if s.Strings {
		t.goStrLoop++
	}
	t.goWhiles++
	flow, err := t.goBlock(fr, stmts, body, and(pc0, live.term))
	t.goWhiles--
	var ms []measure
	if err == nil {
		ms = t.measures(fr, s, body, accs)
	}
	if s.Strings {
		t.goStrLoop--
	}
	t.closeLoop(len(open))
	t.pc = pc0
	if err != nil {
		return "", nil, nil, err
	}
	end := t.iterationEnd(fr, flow)
	// The functions of the iteration are written in the scope of the body's
	// definitions, those up to here: the ones made below are of the loop.
	bodyEnd := len(t.defRecs)
	// The invariant the program declares of the loop, if it does, of the
	// variables of an iteration (see loopInvariant), and at, what it says of a
	// state of the loop.
	invMark := len(t.defRecs)
	invTerm, inv, err := t.loopInvariant(fr, s, body)
	if err != nil {
		return "", nil, nil, err
	}
	invEnd := len(t.defRecs)
	invAt := func(state []string) string {
		return letState(accSyms, state, t.letSpan(invMark, invEnd, invTerm))
	}

	// The iteration as functions of the count and the variables: whether it
	// halts, what it leaves in each variable, whether it returns and what.
	var params strings.Builder
	fmt.Fprintf(&params, "((%s %s)", j.term, is.smt())
	for _, a := range accs {
		fmt.Fprintf(&params, " (%s %s)", a.term, a.sort.smt())
	}
	params.WriteString(")")
	fun := func(base string, s sort, term string) string {
		name := t.fresh(goVar(fr.f, base))
		t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s %s %s)", name, params.String(), s.smt(), t.letSpan(defMark, bodyEnd, term)))
		return name
	}
	app := func(fn, at string, state []string) string {
		return fmt.Sprintf("(%s %s %s)", fn, at, strings.Join(append([]string{}, state...), " "))
	}
	if len(accs) == 0 {
		app = func(fn, at string, _ []string) string { return fmt.Sprintf("(%s %s)", fn, at) }
	}
	halts := fun("loop.halts", boolSort, or(flow.done, flow.brk))
	nexts := make([]string, len(s.Accs), len(accs))
	left := make([]val, len(s.Accs))
	for i, name := range s.Accs {
		v, ok := end[name]
		if !ok {
			// No path runs on to another iteration: the variables are what
			// they were, and are never read again.
			v = accs[i]
		}
		if !v.sort.equal(inits[i].sort) {
			return "", nil, nil, unsup("%s: the loop in %s leaves in %s something of another sort", s.At, fr.f.Qualified, name)
		}
		nexts[i] = fun("loop."+name+".next", v.sort, v.term)
		left[i] = v
	}
	if t.doubles(defMark, accs[:len(left)], left) {
		return "", nil, nil, unsup("%s: the loop in %s makes a text of more than one copy of itself, which is not supported", s.At, fr.f.Qualified)
	}
	// steady is set on a nil flag no iteration changes (see keptFlag).
	steady := make([]bool, len(accs))
	for _, i := range slots {
		at := len(nexts)
		v := t.nilNext(fr, s.Accs[i], left[i], j, goNest{})
		if steady[at] = t.keptFlag(defMark, v.term, accs[at].term, inits[at].term); steady[at] {
			v = inits[at]
		}
		nexts = append(nexts, fun("loop."+s.Accs[i]+".nil.next", boolSort, v.term))
	}

	zero := bvLit(0, is)
	k := t.fresh("k")
	prev := fmt.Sprintf("(bvsub %s %s)", k, bvLit(1, is))
	broke := t.fresh(goVar(fr.f, "loop.halted"))
	uptos := make([]string, len(accs))
	for i, name := range names {
		uptos[i] = t.fresh(goVar(fr.f, "loop."+name+".upto"))
	}
	stateAt := func(at string) []string {
		out := make([]string, len(uptos))
		for i, u := range uptos {
			out[i] = fmt.Sprintf("(%s %s)", u, at)
		}
		return out
	}
	heads := []string{fmt.Sprintf("(%s ((%s %s)) Bool)", broke, k, is.smt())}
	bodies := []string{fmt.Sprintf("(ite (= %s %s) false (or (%s %s) %s))", k, zero, broke, prev, app(halts, prev, stateAt(prev)))}
	for i := range accs {
		heads = append(heads, fmt.Sprintf("(%s ((%s %s)) %s)", uptos[i], k, is.smt(), inits[i].sort.smt()))
		step := fmt.Sprintf("(ite (= %s %s) %s (ite (%s %s) (%s %s) %s))", k, zero, inits[i].term, broke, prev, uptos[i], prev, app(nexts[i], prev, stateAt(prev)))
		if steady[i] {
			step = inits[i].term
		}
		bodies = append(bodies, step)
	}
	t.defs = append(t.defs, fmt.Sprintf("(define-funs-rec (%s) (%s))", strings.Join(heads, " "), strings.Join(bodies, " ")))
	// first takes, besides the count, a symbol it never reads, from: the
	// solver unfolds a recursive function applied to values alone as far as
	// it goes before anything else, which for first, of an input the loop
	// does not end on, is through every count there is. The comparison with
	// Go evaluates the model on an input, where that is what it is to do,
	// and from is 0 there. It evaluates it where the loop is not reached
	// too, as on an input that returns before it, where the loop may not
	// end: there, first and each search stop at once (stops).
	first := t.fresh(goVar(fr.f, "loop.first"))
	from := zero
	stops := func(k string) string { return app(halts, k, stateAt(k)) }
	if !t.goModel {
		from = t.declare(goVar(fr.f, "loop.from"), is).term
	} else if pc0 != "true" {
		stops = func(k string) string { return fmt.Sprintf("(or (not %s) %s)", pc0, app(halts, k, stateAt(k))) }
	}
	b := t.fresh("b")
	t.defs = append(t.defs, fmt.Sprintf("(define-fun-rec %s ((%s %s) (%s %s)) %s (ite %s %s (ite (= %s %s) %s (%s (bvadd %s %s) %s))))",
		first, k, is.smt(), b, is.smt(), is.smt(), stops(k), k, k, whileLimit, whileLimit, first, k, bvLit(1, is), b))
	last := t.define(goVar(fr.f, "loop.last"), val{term: fmt.Sprintf("(%s %s %s)", first, zero, from), sort: is})
	hi := fmt.Sprintf("(bvadd %s %s)", last.term, bvLit(1, is))

	// The loop halts at the count halt, from the state atHalt. Without an
	// invariant, that is last, from upto(last). With one, it is a count and
	// a state of their own, which the invariant holds of and the iteration
	// halts from, and which are last and upto(last) where the script says
	// the run is exactly what it is (exactSym): the solver, which cannot
	// work last out of an input it does not know, decides what rests on the
	// invariant with them, without unfolding first at all.
	halt, atHalt := last.term, stateAt(last.term)
	if inv != nil {
		halt = t.declare(goVar(fr.f, "loop.halt"), is).term
		atHalt = make([]string, len(accs))
		for i, name := range names {
			atHalt[i] = t.declare(goVar(fr.f, "loop."+name+".halt"), inits[i].sort).term
		}
	}
	done = "false"
	if flow.done != "false" {
		returns := fun("loop.returns", boolSort, flow.done)
		found := and(fmt.Sprintf("(bvult %s %s)", halt, whileLimit), app(returns, halt, atHalt))
		done = t.define(goVar(fr.f, "loop.found"), val{term: found, sort: boolSort}).term
		for i, r := range flow.results {
			name := fun(fmt.Sprintf("loop.result%d", i+1), r.sort, r.term)
			out := val{term: app(name, halt, atHalt), sort: r.sort}
			if r.isNil != "" {
				flag := fun(fmt.Sprintf("loop.result%d.nil", i+1), boolSort, r.isNil)
				out.isNil = app(flag, halt, atHalt)
			}
			results = append(results, out)
		}
	}

	// What is said of the variables as the body reads them, the bounds on
	// the lengths of lists and the lemmas said of the lists it makes, holds of
	// any values: what is asked of states of the loop's own, below, is asked
	// with it said of those.
	var facts []string
	for _, f := range t.instances[instMark:] {
		if t.dependsOn(f, accSyms) {
			facts = append(facts, f)
		}
	}
	for _, a := range t.assumptions[assumeMark:] {
		if t.lenBounds[a] && t.dependsOn(a, accSyms) {
			facts = append(facts, a)
		}
	}
	of := func(state []string) string {
		if len(facts) == 0 {
			return "true"
		}
		binds := []string{fmt.Sprintf("(%s %s)", j.term, zero)}
		for i, a := range accs {
			binds = append(binds, fmt.Sprintf("(%s %s)", a.term, state[i]))
		}
		return fmt.Sprintf("(let (%s) (let ((%s true)) %s))", strings.Join(binds, " "), live.term, t.letSpan(defMark, bodyEnd, and(facts...)))
	}

	// An obligation of the body is broken at some count up to last, with the
	// variables as the loop has left them there: it is asked as a search by
	// recursion from 0 up, each count given, which stops where the iteration
	// halts, as first does. The solver unfolds upto at a count it picks no
	// further than it unfolds first, and could not tell, of a count up to
	// last, that none breaks it; nor, told to stop at last, would it work
	// last out before it unfolded the search further.
	//
	// With an invariant, it is broken too at some state the invariant holds
	// of, every state the loop reaches being one: asked with that as well,
	// the solver shows it is not broken from the invariant alone, where it
	// cannot run the loop through, and a counterexample is still a run.
	isLive := fmt.Sprintf("(not (%s %s))", broke, j.term)
	binds := []string{fmt.Sprintf("(%s %s)", j.term, k)}
	for a := range accs {
		binds = append(binds, fmt.Sprintf("(%s (%s %s))", accs[a].term, uptos[a], k))
	}
	var anyAt string
	var anyState []string
	if inv != nil {
		anyAt = t.declare(goVar(fr.f, "loop.any.at"), is).term
		for i, a := range accs {
			anyState = append(anyState, t.declare(goVar(fr.f, "loop.any."+names[i]), a.sort).term)
		}
	}
	for i := pendMark; i < len(t.pendings); i++ {
		p := &t.pendings[i]
		at := fmt.Sprintf("(let (%s) (let ((%s %s)) %s))", strings.Join(binds, " "), live.term, isLive, t.letSpan(defMark, bodyEnd, p.goal))
		search := t.fresh(goVar(fr.f, "loop.breaks"))
		t.defs = append(t.defs, fmt.Sprintf("(define-fun-rec %s ((%s %s) (%s %s)) Bool (or %s (ite (or %s (= %s %s)) false (%s (bvadd %s %s) %s))))",
			search, k, is.smt(), b, is.smt(), at, stops(k), k, whileLimit, search, k, bvLit(1, is), b))
		goal := fmt.Sprintf("(%s %s %s)", search, zero, from)
		if inv != nil {
			there := letState(append([]string{j.term}, accSyms...), append([]string{anyAt}, anyState...),
				fmt.Sprintf("(let ((%s true)) %s)", live.term, t.letSpan(defMark, bodyEnd, p.goal)))
			goal = and(goal, of(anyState), invAt(anyState), there)
		}
		p.goal = goal
	}
	t.bindSince(live.term, isLive, pendMark, reachedMark)

	ofState := of
	if inv != nil {
		// A measure is asked to fall from a state the invariant holds of.
		ofState = func(state []string) string { return and(of(state), invAt(state)) }
	}
	t.ends(fr, s, names, pc0, params.String(), defMark, bodyEnd, halts, nexts, accs, ms, app, ofState)
	if inv != nil {
		t.invariantObligations(fr, s, names, inv, pc0, inits, accs, halts, nexts, app, invAt, of)
	}
	// Where the loop is reached, it ends: asserted after the obligation that
	// it does, which may not rest on it. With an invariant, the iteration at
	// last is from a state it holds of, and halts there; the variables after
	// the loop are what that iteration leaves.
	ends := fmt.Sprintf("(bvult %s %s)", last.term, whileLimit)
	if !t.inContract || t.expand {
		if inv == nil {
			t.reached = append(t.reached, t.guard(ends))
		} else {
			run := []string{fmt.Sprintf("(= %s %s)", halt, last.term), ends}
			for i := range accs {
				run = append(run, fmt.Sprintf("(= %s (%s %s))", atHalt[i], uptos[i], last.term))
			}
			t.reached = append(t.reached,
				t.guard(and(fmt.Sprintf("(bvult %s %s)", halt, whileLimit), app(halts, halt, atHalt), invAt(atHalt))),
				t.guard(fmt.Sprintf("(=> %s %s)", t.exact(), and(run...))))
		}
	}

	t.goLoops = append(t.goLoops, goLoop{at: j.term, lo: zero, hi: hi, sort: is, strs: s.Strings, pc: pc0, fold: true, mark: defMark, accs: accSyms, uptos: uptos})
	if results != nil && !t.inContract && t.lamDepth == 0 {
		sym := t.define("go_ret", val{term: and(pc0, done), sort: boolSort}).term
		t.goTraces = append(t.goTraces, goTrace{sym: sym, text: fmt.Sprintf("%s returned in the loop at %s", fr.f.Qualified, s.At), after: len(t.pendings)})
	}
	after = maps.Clone(env)
	for i, name := range s.Accs {
		term := fmt.Sprintf("(%s %s)", uptos[i], hi)
		if inv != nil {
			term = app(nexts[i], halt, atHalt)
		}
		after[name] = val{term: term, sort: inits[i].sort}
	}
	for k, i := range slots {
		at := len(s.Accs) + k
		v := after[s.Accs[i]]
		v.isNil = fmt.Sprintf("(%s %s)", uptos[at], hi)
		if inv != nil {
			v.isNil = app(nexts[at], halt, atHalt)
		}
		if steady[at] {
			v.isNil = inits[at].term
		}
		after[s.Accs[i]] = v
	}
	return done, results, after, nil
}

// ends records the obligation that the loop s ends: for some measure of ms,
// no iteration that runs on to another, which runs on in turn, leaves it where
// it does not fall. Each measure is asked of a state of its own, the variables
// symbols of their own, so the goal holds only where every measure fails: where
// the solver shows it cannot, one of them falls at every such iteration. With
// no measure, the goal is that two iterations run on, one after the other: a
// loop whose body halts at its first or second iteration ends.
//
// What of says of a state, which holds of any, is said of each state and the
// state after it.
func (t *translator) ends(fr *goFrame, s *goreader.While, names []string, pc0, params string, defMark, bodyEnd int, halts string, nexts []string, accs []val, ms []measure, app func(fn, at string, state []string) string, of func(state []string) string) {
	if t.inContract {
		return
	}
	zero := bvLit(0, whileSort)
	tried := []*measure{nil}
	if len(ms) > 0 {
		tried = tried[:0]
		for i := range ms {
			tried = append(tried, &ms[i])
		}
	}
	var goals []string
	for _, m := range tried {
		state := make([]string, len(accs))
		for i, a := range accs {
			state[i] = t.declare(goVar(fr.f, "loop.state."+names[i]), a.sort).term
		}
		next := make([]string, len(accs))
		for i := range accs {
			next[i] = app(nexts[i], zero, state)
		}
		goal := []string{of(state), of(next), not(app(halts, zero, state)), not(app(halts, zero, next))}
		if m != nil {
			name := t.fresh(goVar(fr.f, "loop.measure"))
			t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s %s %s)", name, params, m.sort.smt(), t.letSpan(defMark, bodyEnd, m.term)))
			goal = append(goal, not(fmt.Sprintf("(%s %s %s)", m.lt, app(name, zero, next), app(name, zero, state))))
		}
		goals = append(goals, and(goal...))
	}
	t.pendings = append(t.pendings, pending{
		kind: endsKind, desc: fmt.Sprintf("the loop of %s at %s ends", fr.f.Qualified, s.At),
		goal:   and(pc0, and(goals...)),
		assume: t.assume, reached: len(t.reached),
	})
}

// measures are the numbers tried as the measure of the loop s, of the
// variables it carries (accs, as they are in env): for each comparison the
// condition makes, alone or in a conjunction, the difference of its sides that
// is positive where it holds (b - a for a < b or a <= b, a - b for a > b or a
// >= b, both for a != b), then each integer the loop carries, and the length of
// each slice or string it carries. The comparisons of the conditions of the
// body's ifs, in a conjunction or a disjunction, give both differences too: `if
// i >= n { break }` ends a loop where n - i is not positive, and it is how `for
// { ... }`, with no condition of its own, says where it ends. Each is read with
// the variables as the iteration starts, which a candidate may be read with
// whatever it says: the solver shows one falls, or none does. One that reads
// none of the variables cannot fall, and is not tried. What working them out
// asks is not an obligation: the condition asks it again, where it is one.
func (t *translator) measures(fr *goFrame, s *goreader.While, env map[string]val, accs []val) []measure {
	pendings, reached := len(t.pendings), len(t.reached)
	defer func() { t.pendings, t.reached = t.pendings[:pendings], t.reached[:reached] }()
	syms := make([]string, len(accs))
	for i, a := range accs {
		syms[i] = a.term
	}
	var out []measure
	seen := map[string]bool{}
	add := func(term, lt string, so sort) {
		if seen[term] || !t.dependsOn(term, syms) {
			return
		}
		seen[term] = true
		out = append(out, measure{term: term, lt: lt, sort: so})
	}
	// both is set for the conditions of the body's ifs, of which either side
	// may be the one that ends the loop.
	var conjuncts func(e goreader.Expr, both bool)
	conjuncts = func(e goreader.Expr, both bool) {
		b, ok := e.(*goreader.Binary)
		if !ok {
			return
		}
		if b.Op == "&&" || both && b.Op == "||" {
			conjuncts(b.X, both)
			conjuncts(b.Y, both)
			return
		}
		switch b.Op {
		case "<", "<=", ">", ">=", "!=":
		default:
			return
		}
		x, err := t.goExpr(fr, b.X, env)
		if err != nil || !x.sort.isInt() {
			return
		}
		y, err := t.goExpr(fr, b.Y, env)
		if err != nil || !y.sort.equal(x.sort) {
			return
		}
		up := fmt.Sprintf("(bvsub %s %s)", y.term, x.term)
		down := fmt.Sprintf("(bvsub %s %s)", x.term, y.term)
		unsigned := sort{bits: x.sort.bits}
		switch {
		case both || b.Op == "!=":
			add(up, "bvult", unsigned)
			add(down, "bvult", unsigned)
		case b.Op == "<", b.Op == "<=":
			add(up, "bvult", unsigned)
		default:
			add(down, "bvult", unsigned)
		}
	}
	conjuncts(s.Cond, false)
	var guards func(stmts []goreader.Stmt)
	guards = func(stmts []goreader.Stmt) {
		for _, st := range stmts {
			if i, ok := st.(*goreader.If); ok {
				conjuncts(i.Cond, true)
				guards(i.Then)
				guards(i.Else)
			}
		}
	}
	guards(s.Body)
	for _, a := range accs {
		switch {
		case a.sort.isInt() && a.sort.signed:
			add(a.term, "bvslt", a.sort)
		case a.sort.isInt():
			add(a.term, "bvult", a.sort)
		case a.sort.isList():
			n := t.lengthOf(a)
			add(n.term, "bvslt", n.sort)
		case a.sort.isStr:
			n := t.stringLength(a)
			if n.sort.isInt() {
				lt := "bvult"
				if n.sort.signed {
					lt = "bvslt"
				}
				add(n.term, lt, n.sort)
			}
		}
	}
	return out
}
