package verify

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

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
	// strs says the loop reads the elements of a slice of strings: its
	// quantified assumptions are left out of the model that is evaluated, and
	// the loop is said at every index of the input instead (see evalOne).
	strs bool
	// pc is where the loop is reached.
	pc string
	// fold says the loop is a fold (see goFold), which no quantifier says;
	// mark is where its body's definitions start, and accs and uptos are the
	// symbols of the variables it carries and the functions that say where
	// the loop has left them.
	fold        bool
	mark        int
	accs, uptos []string
	// nested says the loop says nothing with a quantifier: it is inside
	// another, or a search that holds one (see goNest and holdsLoop). Its
	// functions take, after its index, the symbols of the loops it is inside
	// of, params, of the sorts psorts; depth is how many loops it is inside
	// of.
	nested bool
	params []string
	psorts []sort
	depth  int
}

// instance says, of the index k, what the quantifiers of the loop say of
// every index.
func (l goLoop) instance(k int) string {
	K, ok := l.index(k)
	if l.fold || l.nested || !ok {
		return ""
	}
	lt, le := "bvult", "bvule"
	if l.sort.signed {
		lt, le = "bvslt", "bvsle"
	}
	return fmt.Sprintf("(assert (=> (and %s (%s %s %s) (%s %s %s)) (not (%s %s))))\n(assert (=> (and (not %s) (%s %s %s) (%s %s %s)) (not (%s %s))))\n",
		l.found, le, l.lo, K, lt, K, l.first, l.stop, K,
		l.found, le, l.lo, K, lt, K, l.hi, l.stop, K)
}

// instances says what the quantifiers of the loop say, at every index from 0
// up to cover, for a loop whose quantifiers are left out of the model (see
// loopMark): the input is known, so the indexes the loop runs over are known
// too, and the loop is said at each of them. That is all of them only when the
// loop is within them, which is asserted: from 0 up to the one past cover, or
// to the end of the index's type if that comes first. A loop that goes past is
// then unsatisfiable, and the model is not evaluated rather than evaluated
// as though the loop stopped where the instances do.
func (l goLoop) instances(cover int) string {
	if l.fold || l.nested {
		return ""
	}
	// A bound written as a number is the loop's own, whatever the input is.
	if m := bitVecLit.FindStringSubmatch(l.hi); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n <= maxSmallInt {
			cover = max(cover, n)
		}
	}
	var b strings.Builder
	for k := 0; k <= cover; k++ {
		b.WriteString(l.instance(k))
	}
	// found => first is in range and stops: first is then one of the indexes
	// said above, which is said as a choice among them, not as the loop
	// stopping at an index the solver picks.
	lt, le := "bvult", "bvule"
	if l.sort.signed {
		lt, le = "bvslt", "bvsle"
	}
	var at []string
	for k := 0; k <= cover; k++ {
		if K, ok := l.index(k); ok {
			at = append(at, fmt.Sprintf("(and (= %s %s) (%s %s))", l.first, K, l.stop, K))
		}
	}
	fmt.Fprintf(&b, "(assert (=> %s (and (%s %s %s) (%s %s %s) %s)))\n", l.found,
		le, l.lo, l.first, lt, l.first, l.hi, orOf(at))
	// The loop is within the indexes said above: from 0, which is asserted
	// whatever the type of the index, and to the one past cover, if the index's
	// type holds it (else every index of the type is said). It is asserted where
	// the loop is reached only: a loop in a branch the input does not take is
	// not the input's.
	zero, _ := l.index(0)
	within := []string{fmt.Sprintf("(%s %s %s)", le, zero, l.lo)}
	if past, ok := l.index(cover + 1); ok {
		within = append(within, fmt.Sprintf("(%s %s %s)", le, l.hi, past))
	}
	pc := l.pc
	if pc == "" {
		pc = "true"
	}
	fmt.Fprintf(&b, "(assert (=> %s (and %s)))\n", pc, strings.Join(within, " "))
	return b.String()
}

// bitVecLit matches a bit vector literal, (_ bv12 64).
var bitVecLit = regexp.MustCompile(`^\(_ bv(\d+) \d+\)$`)

// orOf is the disjunction of the terms, false for none.
func orOf(ts []string) string {
	if len(ts) == 0 {
		return "false"
	}
	return "(or " + strings.Join(ts, " ") + ")"
}

// index is k as an index of the loop, if its type can hold it: one it cannot
// is no index of the loop. The bound is a uint64, since 1<<63 is no int.
func (l goLoop) index(k int) (string, bool) {
	width := l.sort.bits
	if l.sort.signed {
		width--
	}
	if k < 0 || width < 64 && uint64(k) >= uint64(1)<<width {
		return "", false
	}
	return bvLit(int64(k), l.sort), true
}

// goFor runs the loop s from env, and answers where it returns (or panics) and
// what it returns there.
func (t *translator) goFor(fr *goFrame, s *goreader.For, env map[string]val) (done string, results []val, after map[string]val, err error) {
	if t.perElement > 0 {
		// found and first are symbols of their own, and what is assumed of
		// them is said once: in a function given to map, filter or fold, every
		// element would find what one of them finds.
		return "", nil, nil, unsup("a loop of Go (in %s, %s) in a function given to map, filter or fold is not supported: the loop is said once, not for each element", fr.f.Qualified, s.At)
	}
	if t.goWhiles > 0 {
		// Its functions would be of where that loop is, and what it asks at
		// an index of its own would be asked of each count of that loop.
		return "", nil, nil, unsup("%s: a loop (in %s) inside a loop with only a condition is not supported yet", s.At, fr.f.Qualified)
	}
	n := t.nest()
	pc0 := t.pc
	lo, err := t.goExpr(fr, s.From, env)
	if err != nil {
		return "", nil, nil, err
	}
	hi, err := t.goExpr(fr, s.To, env)
	if err != nil {
		return "", nil, nil, err
	}
	is := t.goSort(s.VarType)
	if !is.isInt() || !lo.sort.equal(is) || !hi.sort.equal(is) {
		return "", nil, nil, unsup("%s: the bounds of the loop in %s are not of the type of its index", s.At, fr.f.Qualified)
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
	if len(s.Accs) > 0 {
		// The length of a string of the slice is bounded, as in a search
		// below: true of every string a run is given, and only slow to
		// evaluate the model with, the solver looking for a string at an
		// index it picks.
		if s.Strings {
			t.goStrLoop++
		}
		after, ferr := t.goFold(fr, s, env, lo, hi, is, inRange, n)
		if s.Strings {
			t.goStrLoop--
		}
		return "false", nil, after, ferr
	}
	if n.on || holdsLoop(s.Body) || breaks(s.Body) {
		return t.goNestedSearch(fr, s, env, lo, hi, is, inRange, n)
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
	t.openLoop(defMark, j)
	if s.Strings {
		t.goStrLoop++
	}
	flow, err := t.goBlock(fr, s.Body, body, and(pc0, reached))
	if s.Strings {
		t.goStrLoop--
	}
	t.closeLoop(1)
	t.pc = pc0
	if err != nil {
		return "", nil, nil, err
	}
	param := fmt.Sprintf("((%s %s))", j.term, is.smt())
	stop := t.fresh(goVar(fr.f, "loop.stops"))
	if flow.done == "false" {
		// The body never stops the loop, which then does nothing. What it
		// asks at an index, a divisor that is not zero say, it still asks at
		// every index in range, so the loop is kept for the comparison with
		// Go to ask that of some index (see modelGo).
		t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s Bool false)", stop, param))
		t.goLoops = append(t.goLoops, goLoop{found: found.term, first: first.term, at: j.term, stop: stop, lo: lo.term, hi: hi.term, sort: is, strs: s.Strings, pc: pc0, mark: defMark})
		return "false", nil, env, nil
	}
	t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s Bool %s)", stop, param, t.letIn(defMark, flow.done)))
	for i, r := range flow.results {
		name := t.fresh(goVar(fr.f, fmt.Sprintf("loop.result%d", i+1)))
		t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s %s %s)", name, param, r.sort.smt(), t.letIn(defMark, r.term)))
		out := val{term: fmt.Sprintf("(%s %s)", name, first.term), sort: r.sort}
		if r.isNil != "" {
			flag := t.fresh(goVar(fr.f, fmt.Sprintf("loop.result%d.nil", i+1)))
			t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s Bool %s)", flag, param, t.letIn(defMark, r.isNil)))
			out.isNil = fmt.Sprintf("(%s %s)", flag, first.term)
		}
		results = append(results, out)
	}
	t.goLoops = append(t.goLoops, goLoop{found: found.term, first: first.term, at: j.term, stop: stop, lo: lo.term, hi: hi.term, sort: is, strs: s.Strings, pc: pc0, mark: defMark})
	m := t.fresh("m")
	before := fmt.Sprintf("(=> %s (forall ((%s %s)) (=> (and (%s %s %s) (%s %s %s)) (not (%s %s)))))",
		found.term, m, is.smt(), le, lo.term, m, lt, m, first.term, stop, m)
	none := fmt.Sprintf("(=> (not %s) (forall ((%s %s)) (=> %s (not (%s %s)))))", found.term, m, is.smt(), inRange(m), stop, m)
	stops := fmt.Sprintf("(=> %s (and %s (%s %s)))", found.term, inRange(first.term), stop, first.term)
	t.assumptions = append(t.assumptions, stops, before, none)
	if s.Strings {
		if t.loopForalls == nil {
			t.loopForalls = map[string]bool{}
		}
		t.loopForalls[stops], t.loopForalls[before], t.loopForalls[none] = true, true, true
	}
	if results != nil && !t.inContract && t.lamDepth == 0 {
		sym := t.define("go_ret", val{term: and(pc0, found.term), sort: boolSort}).term
		t.goTraces = append(t.goTraces, goTrace{sym: sym, text: fmt.Sprintf("%s returned in the loop at %s", fr.f.Qualified, s.At), after: len(t.pendings)})
	}
	return found.term, results, env, nil
}

// A loop that assigns variables declared outside it (goreader.For's Accs) is
// a fold over its index, and is not unrolled either. Its body returns nothing
// and stops nowhere, so every index in range is run, each from what the one
// before left in the variables:
//
//   - the body is translated once, at an index j and with each variable a
//     symbol of its own, into what it leaves in each;
//   - each variable is a function upto(k) of the index the loop has reached,
//     defined by recursion: the value it had before the loop when k is at
//     From or below, and what the body leaves in it at k-1, from upto(k-1),
//     above. k-1 does not wrap, since k is above From;
//   - after the loop, each variable is upto(To);
//   - what the body has to satisfy is asked at an index j in range, with each
//     variable at upto(j): the goal of each obligation says so.
//
// The variables are functions of one another's past, so they are defined
// together (define-funs-rec).
func (t *translator) goFold(fr *goFrame, s *goreader.For, env map[string]val, lo, hi val, is sort, inRange func(string) string, n goNest) (map[string]val, error) {
	pc0 := t.pc
	inits := make([]val, len(s.Accs))
	for i, name := range s.Accs {
		v, ok := env[name]
		if !ok || v.fn != nil || v.sort.isTuple() {
			return nil, unsup("%s: the loop in %s assigns %s, which is not supported as what a loop carries from one iteration to the next", s.At, fr.f.Qualified, name)
		}
		if !isAtom(v.term) {
			v = t.define(goVar(fr.f, "loop."+name+".from"), v)
		}
		inits[i] = v
	}
	defMark, pendMark, reachedMark := len(t.defRecs), len(t.pendings), len(t.reached)
	j := t.declare(goVar(fr.f, "loop.at"), is)
	body := make(map[string]val, len(env)+1)
	for k, v := range env {
		body[k] = v
	}
	if s.Var != "_" {
		body[s.Var] = j
	}
	accs := make([]val, len(s.Accs))
	for i, name := range s.Accs {
		accs[i] = t.declare(goVar(fr.f, "loop."+name), inits[i].sort)
	}
	// From here on, inits and accs hold the nil flags too, after the variables.
	inits, accs, slots := t.carryNil(fr, s.Accs, inits, accs, n)
	for i, name := range s.Accs {
		body[name] = accs[i]
	}
	open := []string{j.term}
	for _, a := range accs {
		open = append(open, a.term)
	}
	// An iteration after a break is not run: the body is translated with a
	// symbol of its own for being reached, live, which each obligation and
	// fact of the body binds once what broke is defined.
	live := val{term: "true", sort: boolSort}
	if breaks(s.Body) {
		live = t.declare(goVar(fr.f, "loop.live"), boolSort)
	}
	t.openLoop(defMark, append([]val{j}, accs...)...)
	flow, err := t.goBlock(fr, s.Body, body, and(pc0, inRange(j.term), live.term))
	t.closeLoop(len(open))
	t.pc = pc0
	if err != nil {
		return nil, err
	}
	if flow.done != "false" {
		return nil, unsup("%s: the loop in %s %s, and also returns or panics, which is not supported yet", s.At, fr.f.Qualified, goreader.Carries(s.Accs))
	}
	end := t.iterationEnd(fr, flow)

	le := "bvule"
	if is.signed {
		le = "bvsle"
	}
	k := t.fresh("k")
	prev := fmt.Sprintf("(bvsub %s %s)", k, bvLit(1, is))
	nexts := make([]val, len(s.Accs), len(accs))
	for i, name := range s.Accs {
		v, ok := end[name]
		if !ok || !v.sort.equal(inits[i].sort) {
			return nil, unsup("%s: the loop in %s leaves in %s something of another sort", s.At, fr.f.Qualified, name)
		}
		nexts[i] = v
	}
	if t.doubles(defMark, accs[:len(nexts)], nexts) {
		return nil, unsup("%s: the loop in %s makes a text of more than one copy of itself, which is not supported", s.At, fr.f.Qualified)
	}
	// steady is set on a nil flag no iteration changes (see keptFlag).
	steady := make([]bool, len(accs))
	for _, i := range slots {
		at := len(nexts)
		v := t.nilNext(fr, s.Accs[i], nexts[i], j, n)
		if steady[at] = t.keptFlag(defMark, v.term, accs[at].term, inits[at].term); steady[at] {
			v = inits[at]
		}
		nexts = append(nexts, v)
	}
	uptos := make([]string, len(accs))
	for i, name := range carriedNames(s.Accs, slots) {
		uptos[i] = t.fresh(goVar(fr.f, "loop."+name+".upto"))
	}
	// The body at k-1 is the step, with j and each variable bound to where
	// the loop was at k-1.
	binds := []string{fmt.Sprintf("(%s %s)", j.term, prev)}
	for i := range accs {
		binds = append(binds, fmt.Sprintf("(%s (%s %s%s))", accs[i].term, uptos[i], prev, n.args))
	}
	// broke(k) holds where an iteration before k broke, after which each
	// variable stays as that one left it.
	var broke string
	var heads, bodies []string
	if flow.brk != "false" {
		broke = t.fresh(goVar(fr.f, "loop.broke"))
		heads = append(heads, fmt.Sprintf("(%s ((%s %s)%s) Bool)", broke, k, is.smt(), n.params))
		bodies = append(bodies, n.within(t, defMark, fmt.Sprintf("(ite (%s %s %s) false (or (%s %s%s) (let (%s) %s)))", le, k, lo.term, broke, prev, n.args, strings.Join(binds, " "), t.letIn(defMark, flow.brk))))
	}
	for i, v := range nexts {
		step := fmt.Sprintf("(let (%s) %s)", strings.Join(binds, " "), t.letIn(defMark, v.term))
		if broke != "" {
			step = fmt.Sprintf("(ite (%s %s%s) (%s %s%s) %s)", broke, prev, n.args, uptos[i], prev, n.args, step)
		}
		heads = append(heads, fmt.Sprintf("(%s ((%s %s)%s) %s)", uptos[i], k, is.smt(), n.params, v.sort.smt()))
		body := fmt.Sprintf("(ite (%s %s %s) %s %s)", le, k, lo.term, inits[i].term, step)
		if steady[i] {
			body = inits[i].term
		}
		bodies = append(bodies, n.within(t, defMark, body))
	}
	t.defs = append(t.defs, fmt.Sprintf("(define-funs-rec (%s) (%s))", strings.Join(heads, " "), strings.Join(bodies, " ")))
	for i, name := range s.Accs {
		// The lemma is of the loop alone: one inside another is a function of
		// where that one is, which a lemma would have to say for each; and of
		// a body that runs to its end at every index.
		if n.on || flow.stop != "false" {
			break
		}
		if x, ok := t.constantStep(defMark, end[name].term, accs[i].term, open); ok {
			t.lemmas = append(t.lemmas, closedForm(uptos[i], inits[i], t.letIn(defMark, x), lo.term, t.fresh("k"), is))
		}
	}

	// An obligation of the body is asked at j with the variables it reads
	// as the loop has left them. One it does not read is left free,
	// which can only add runs: the solver need not work out the fold, for
	// an index it picks, to show that a divisor read from a slice is not
	// zero.
	for i := pendMark; i < len(t.pendings); i++ {
		p := &t.pendings[i]
		goal := []string{p.goal}
		for a := range accs {
			if t.dependsOn(p.goal, []string{accs[a].term}) {
				goal = append(goal, fmt.Sprintf("(= %s (%s %s%s))", accs[a].term, uptos[a], j.term, n.args))
			}
		}
		p.goal = and(goal...)
	}
	if live.term != "true" {
		reached := "true"
		if broke != "" {
			reached = fmt.Sprintf("(not (%s %s%s))", broke, j.term, n.args)
		}
		t.bindSince(live.term, reached, pendMark, reachedMark)
	}
	accSyms := make([]string, len(accs))
	for i, a := range accs {
		accSyms[i] = a.term
	}
	t.goLoops = append(t.goLoops, goLoop{at: j.term, lo: lo.term, hi: hi.term, sort: is, fold: true, mark: defMark, accs: accSyms, uptos: uptos, nested: n.on, params: n.names, psorts: n.sorts, depth: n.depth})

	after := make(map[string]val, len(env))
	for k, v := range env {
		after[k] = v
	}
	for i, name := range s.Accs {
		after[name] = val{term: fmt.Sprintf("(%s %s%s)", uptos[i], hi.term, n.args), sort: inits[i].sort}
	}
	for k, i := range slots {
		v := after[s.Accs[i]]
		at := len(s.Accs) + k
		v.isNil = fmt.Sprintf("(%s %s%s)", uptos[at], hi.term, n.args)
		if steady[at] {
			v.isNil = inits[at].term
		}
		after[s.Accs[i]] = v
	}
	return after, nil
}

// A loop carries, of each slice among its variables, whether it is nil too
// (val.isNil), a Bool beside the list and carried the same way: as it was
// before the loop, then as each iteration leaves it. carryNil adds those to
// inits and accs, after the variables names, gives each slice in accs its
// flag's symbol as isNil, and answers in slots the variables that have one.
// Where the flag is not known, before the loop or after an iteration, it is
// left unconstrained (see unknownNil), never guessed.
func (t *translator) carryNil(fr *goFrame, names []string, inits, accs []val, n goNest) (allInits, allAccs []val, slots []int) {
	for i, name := range names {
		if !inits[i].sort.isList() {
			continue
		}
		before := inits[i].isNil
		if before == "" {
			before = t.unknownNil(fr, name, n.names, n.sorts)
		}
		flag := t.declare(goVar(fr.f, "loop."+name+".nil"), boolSort)
		accs[i].isNil = flag.term
		inits = append(inits, val{term: before, sort: boolSort})
		accs = append(accs, flag)
		slots = append(slots, i)
	}
	return inits, accs, slots
}

// carriedNames are the names of what a loop carries: its variables, then the
// nil flags of those of slots.
func carriedNames(names []string, slots []int) []string {
	out := slices.Clone(names)
	for _, i := range slots {
		out = append(out, names[i]+".nil")
	}
	return out
}

// keptFlag reports whether a nil flag is what it was before the loop, init,
// after any number of iterations: whatever the iteration leaves, next, is the
// flag as it found it (flag) or init, on every branch of the body's
// definitions (from mark on). The solver is then told so, as it cannot show
// it by induction over a count it does not know.
func (t *translator) keptFlag(mark int, next, flag, init string) bool {
	defs := make(map[string]string, len(t.defRecs)-mark)
	for _, d := range t.defRecs[mark:] {
		defs[d.name] = d.term
	}
	seen := map[string]bool{}
	var kept func(term string) bool
	kept = func(term string) bool {
		if term == flag || term == init || seen[term] {
			return true
		}
		seen[term] = true
		if d, ok := defs[term]; ok {
			return kept(d)
		}
		args, ok := topArgs(term, "ite")
		return ok && len(args) == 3 && kept(args[1]) && kept(args[2])
	}
	return kept(next)
}

// nilNext is what the iteration at j leaves in the nil flag of the slice name,
// which it leaves as v.
func (t *translator) nilNext(fr *goFrame, name string, v, j val, n goNest) val {
	flag := v.isNil
	if flag == "" {
		flag = t.unknownNil(fr, name, append([]string{j.term}, n.names...), append([]sort{j.sort}, n.sorts...))
	}
	return val{term: flag, sort: boolSort}
}

// unknownNil is a nil flag of name that nothing is said of: a symbol, or,
// where it may differ from one iteration to another, a function of syms, the
// indexes and variables of the loops it is read in.
func (t *translator) unknownNil(fr *goFrame, name string, syms []string, sorts []sort) string {
	if len(syms) == 0 {
		return t.declare(goVar(fr.f, "loop."+name+".anynil"), boolSort).term
	}
	fn := t.fresh(goVar(fr.f, "loop."+name+".anynil"))
	of := make([]string, len(sorts))
	for i, s := range sorts {
		of[i] = s.smt()
	}
	t.decls = append(t.decls, fmt.Sprintf("(declare-fun %s (%s) Bool)", fn, strings.Join(of, " ")))
	return fmt.Sprintf("(%s %s)", fn, strings.Join(syms, " "))
}

// A loop inside a loop is said as one is, but of where the loops it is inside
// of are: its index and the variables they carry, the symbols open there. Its
// functions take those as parameters after its own index, under the names
// they have as symbols, so that a term of the body naming them names the
// parameter; and a definition of the outer bodies that it reads, which names
// them too, is written in its scope as a let, as the outer loop's own are.
// It is called with the symbols themselves, which the outer loop binds as it
// binds its own.
//
// A search inside a loop is not said with quantifiers, as found and first
// would be functions of where the outer loops are: first is defined by
// recursion, the first index from k on where the body stops, or the bound
// where none does, and found holds where first is below the bound. Where an
// iteration of the body is reached, no iteration before it having stopped,
// rests on first, which rests on the body: the body is translated with a
// symbol of its own for it, before, which each obligation and fact of the
// body binds once first is defined. A search inside a fold returns from the
// fold, which is not read (see goFold).

// goNest is what a loop is inside of: on where it is inside a loop, the
// symbols open there with their sorts, as the parameters of a function
// (params) and as its arguments (args), each written with a space before it,
// mark where the definitions of the outermost loop's body start, and depth
// how many loops it is inside of.
type goNest struct {
	on           bool
	names        []string
	sorts        []sort
	depth        int
	params, args string
	mark         int
}

// nest is the loop the next loop is inside of, if any.
func (t *translator) nest() goNest {
	if len(t.goLoopVars) == 0 {
		return goNest{}
	}
	n := goNest{on: true, names: slices.Clone(t.goLoopVars), sorts: slices.Clone(t.goLoopSorts), mark: t.goLoopMarks[0], depth: len(t.goLoopMarks)}
	var params, args strings.Builder
	for i, v := range t.goLoopVars {
		fmt.Fprintf(&params, " (%s %s)", v, t.goLoopSorts[i].smt())
		fmt.Fprintf(&args, " %s", v)
	}
	n.params, n.args = params.String(), args.String()
	return n
}

// within writes term, of a function of a loop whose body's definitions start
// at mark, in the scope of the definitions of the outer bodies before it.
func (n goNest) within(t *translator, mark int, term string) string {
	if !n.on {
		return term
	}
	for i := mark - 1; i >= n.mark; i-- {
		d := t.defRecs[i]
		term = fmt.Sprintf("(let ((%s %s)) %s)", d.name, d.term, term)
	}
	return term
}

// openLoop opens a loop whose body's definitions start at mark, with syms,
// its index and the variables it carries.
func (t *translator) openLoop(mark int, syms ...val) {
	for _, v := range syms {
		t.goLoopVars = append(t.goLoopVars, v.term)
		t.goLoopSorts = append(t.goLoopSorts, v.sort)
	}
	t.goLoopMarks = append(t.goLoopMarks, mark)
}

// closeLoop closes the loop last opened, which opened n symbols.
func (t *translator) closeLoop(n int) {
	t.goLoopVars = t.goLoopVars[:len(t.goLoopVars)-n]
	t.goLoopSorts = t.goLoopSorts[:len(t.goLoopSorts)-n]
	t.goLoopMarks = t.goLoopMarks[:len(t.goLoopMarks)-1]
}

// goNestedSearch runs the search s inside the loops n, or one that holds a
// loop (see goNest and holdsLoop).
func (t *translator) goNestedSearch(fr *goFrame, s *goreader.For, env map[string]val, lo, hi val, is sort, inRange func(string) string, n goNest) (done string, results []val, after map[string]val, err error) {
	pc0 := t.pc
	defMark, pendMark, reachedMark := len(t.defRecs), len(t.pendings), len(t.reached)
	top := n.mark
	if !n.on {
		top = defMark
	}
	before := t.declare(goVar(fr.f, "loop.before"), boolSort)
	j := t.declare(goVar(fr.f, "loop.at"), is)
	body := maps.Clone(env)
	if s.Var != "_" {
		body[s.Var] = j
	}
	t.openLoop(defMark, j)
	if s.Strings {
		t.goStrLoop++
	}
	flow, err := t.goBlock(fr, s.Body, body, and(pc0, inRange(j.term), before.term))
	if s.Strings {
		t.goStrLoop--
	}
	t.closeLoop(1)
	t.pc = pc0
	if err != nil {
		return "", nil, nil, err
	}
	lt, le := "bvult", "bvule"
	if is.signed {
		lt, le = "bvslt", "bvsle"
	}
	done, reached := "false", "true"
	// The loop stops at the first index where its body returns or breaks,
	// and has found what it returns where that one returns.
	if halts := or(flow.done, flow.brk); halts != "false" {
		param := fmt.Sprintf("((%s %s)%s)", j.term, is.smt(), n.params)
		stop := t.fresh(goVar(fr.f, "loop.stops"))
		t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s Bool %s)", stop, param, t.letIn(top, halts)))
		first := t.fresh(goVar(fr.f, "loop.first"))
		k := t.fresh("k")
		next := fmt.Sprintf("(bvadd %s %s)", k, bvLit(1, is))
		rec := fmt.Sprintf("(ite (%s %s %s) (ite (%s %s%s) %s (%s %s%s)) %s)", lt, k, hi.term, stop, k, n.args, k, first, next, n.args, hi.term)
		t.defs = append(t.defs, fmt.Sprintf("(define-fun-rec %s ((%s %s)%s) %s %s)", first, k, is.smt(), n.params, is.smt(), n.within(t, defMark, rec)))
		at := t.define(goVar(fr.f, "loop.first"), val{term: fmt.Sprintf("(%s %s%s)", first, lo.term, n.args), sort: is})
		found := fmt.Sprintf("(%s %s %s)", lt, at.term, hi.term)
		switch {
		case flow.done == "false":
			found = "false"
		case flow.brk != "false":
			returns := t.fresh(goVar(fr.f, "loop.returns"))
			t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s Bool %s)", returns, param, t.letIn(top, flow.done)))
			found = and(found, fmt.Sprintf("(%s %s%s)", returns, at.term, n.args))
		}
		if found != "false" {
			done = t.define(goVar(fr.f, "loop.found"), val{term: found, sort: boolSort}).term
		}
		for i, r := range flow.results {
			name := t.fresh(goVar(fr.f, fmt.Sprintf("loop.result%d", i+1)))
			t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s %s %s)", name, param, r.sort.smt(), t.letIn(top, r.term)))
			out := val{term: fmt.Sprintf("(%s %s%s)", name, at.term, n.args), sort: r.sort}
			if r.isNil != "" {
				flag := t.fresh(goVar(fr.f, fmt.Sprintf("loop.result%d.nil", i+1)))
				t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s Bool %s)", flag, param, t.letIn(top, r.isNil)))
				out.isNil = fmt.Sprintf("(%s %s%s)", flag, at.term, n.args)
			}
			results = append(results, out)
		}
		reached = fmt.Sprintf("(%s %s %s)", le, j.term, at.term)
	}
	t.bindSince(before.term, reached, pendMark, reachedMark)
	t.goLoops = append(t.goLoops, goLoop{at: j.term, lo: lo.term, hi: hi.term, sort: is, strs: s.Strings, pc: pc0, mark: defMark, nested: true, params: n.names, psorts: n.sorts, depth: n.depth})
	if results != nil && !n.on && !t.inContract && t.lamDepth == 0 {
		sym := t.define("go_ret", val{term: and(pc0, done), sort: boolSort}).term
		t.goTraces = append(t.goTraces, goTrace{sym: sym, text: fmt.Sprintf("%s returned in the loop at %s", fr.f.Qualified, s.At), after: len(t.pendings)})
	}
	return done, results, env, nil
}

// bindSince binds sym to term in each obligation (its goal and its path) and
// each fact of a loop's body, those from pendMark and reachedMark on.
func (t *translator) bindSince(sym, term string, pendMark, reachedMark int) {
	bind := func(x string) string {
		return fmt.Sprintf("(let ((%s %s)) %s)", sym, term, x)
	}
	for i := pendMark; i < len(t.pendings); i++ {
		t.pendings[i].goal = bind(t.pendings[i].goal)
		if t.pendings[i].path != "" {
			t.pendings[i].path = bind(t.pendings[i].path)
		}
	}
	for i := reachedMark; i < len(t.reached); i++ {
		t.reached[i] = bind(t.reached[i])
	}
}

// breaks reports whether the statements, the body of a loop, break it: a
// break in a loop inside it breaks that one. A search that breaks is said by
// recursion (see goNestedSearch), where it stops at a break as at a return.
func breaks(stmts []goreader.Stmt) bool {
	for _, s := range stmts {
		switch s := s.(type) {
		case *goreader.Break:
			return true
		case *goreader.If:
			if breaks(s.Then) || breaks(s.Else) {
				return true
			}
		}
	}
	return false
}

// holdsLoop reports whether the statements hold a loop. A search that holds
// one is said by recursion, as a search inside a loop is (see goNest): with
// quantifiers, the solver would instantiate them with the inner loop's
// recursive functions at indexes of its own, unfolding them without end.
func holdsLoop(stmts []goreader.Stmt) bool {
	for _, s := range stmts {
		switch s := s.(type) {
		case *goreader.For, *goreader.While:
			return true
		case *goreader.If:
			if holdsLoop(s.Then) || holdsLoop(s.Else) {
				return true
			}
		}
	}
	return false
}

// constantStep reports whether the body leaves in the variable acc what acc
// was plus x, the same at every index: term, what the body leaves, is
// (bvadd acc x) or (bvadd x acc), through the definitions of the body (from
// mark on), and x names neither the index nor any variable the loop carries
// (open). x is a term of the body, its definitions not let.
func (t *translator) constantStep(mark int, term, acc string, open []string) (string, bool) {
	for range len(t.defRecs) {
		i := slices.IndexFunc(t.defRecs[mark:], func(d defRec) bool { return d.name == term })
		if i < 0 {
			break
		}
		term = t.defRecs[mark+i].term
	}
	args, ok := topArgs(term, "bvadd")
	if !ok || len(args) != 2 {
		return "", false
	}
	var x string
	switch acc {
	case args[0]:
		x = args[1]
	case args[1]:
		x = args[0]
	default:
		return "", false
	}
	if t.dependsOn(x, open) {
		return "", false
	}
	return x, true
}

// closedForm is the lemma of a fold whose step adds x to the variable upto
// says (see goFold): from lo on, upto(k) is init plus x times k-lo, k a
// symbol of its own. It holds by
// induction on k, in the arithmetic of bit vectors, which wraps as Go does:
// upto(lo) is init, and upto(k), for k above lo, is upto(k-1) plus x. k-lo is
// not negative, so it is the number of steps however wide the variable is:
// zero-extended to a wider one, and taken modulo a narrower one, which is
// what adding x that many times is.
func closedForm(upto string, init val, x, lo, k string, is sort) string {
	le := "bvule"
	if is.signed {
		le = "bvsle"
	}
	steps := "(bvsub " + k + " " + lo + ")"
	switch w := init.sort.bits; {
	case is.bits < w:
		steps = fmt.Sprintf("((_ zero_extend %d) %s)", w-is.bits, steps)
	case is.bits > w:
		steps = fmt.Sprintf("((_ extract %d 0) %s)", w-1, steps)
	}
	return fmt.Sprintf("(forall ((%s %s)) (! (=> (%s %s %s) (= (%s %s) (bvadd %s (bvmul %s %s)))) :pattern ((%s %s))))",
		k, is.smt(), le, lo, k, upto, k, init.term, x, steps, upto, k)
}

// topArgs is the arguments of term when it is an application of op, each as
// written.
func topArgs(term, op string) ([]string, bool) {
	if !strings.HasPrefix(term, "("+op+" ") || !strings.HasSuffix(term, ")") {
		return nil, false
	}
	inner := term[len(op)+2 : len(term)-1]
	var args []string
	depth, start, quoted := 0, 0, false
	for i := 0; i < len(inner); i++ {
		switch c := inner[i]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth < 0 {
				return nil, false
			}
		case c == ' ' && depth == 0:
			if i > start {
				args = append(args, inner[start:i])
			}
			start = i + 1
		}
	}
	if depth != 0 || quoted {
		return nil, false
	}
	if start < len(inner) {
		args = append(args, inner[start:])
	}
	return args, true
}
