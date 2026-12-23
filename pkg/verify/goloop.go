package verify

import (
	"fmt"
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
}

// instance says, of the index k, what the quantifiers of the loop say of
// every index.
func (l goLoop) instance(k int) string {
	K, ok := l.index(k)
	if l.fold || !ok {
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
	if l.fold {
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
	if len(t.goLoopVars) > 0 {
		return "", nil, nil, unsup("%s: a loop inside a loop (in %s) is not supported", s.At, fr.f.Qualified)
	}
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
		after, ferr := t.goFold(fr, s, env, lo, hi, is, inRange)
		if s.Strings {
			t.goStrLoop--
		}
		return "false", nil, after, ferr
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
	if s.Strings {
		t.goStrLoop++
	}
	flow, err := t.goBlock(fr, s.Body, body, and(pc0, reached))
	if s.Strings {
		t.goStrLoop--
	}
	t.goLoopVars = t.goLoopVars[:len(t.goLoopVars)-1]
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
		t.goLoops = append(t.goLoops, goLoop{found: found.term, first: first.term, at: j.term, stop: stop, lo: lo.term, hi: hi.term, sort: is, strs: s.Strings, pc: pc0})
		return "false", nil, env, nil
	}
	t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s Bool %s)", stop, param, t.letIn(defMark, flow.done)))
	for i, r := range flow.results {
		name := t.fresh(goVar(fr.f, fmt.Sprintf("loop.result%d", i+1)))
		t.defs = append(t.defs, fmt.Sprintf("(define-fun %s %s %s %s)", name, param, r.sort.smt(), t.letIn(defMark, r.term)))
		results = append(results, val{term: fmt.Sprintf("(%s %s)", name, first.term), sort: r.sort})
	}
	t.goLoops = append(t.goLoops, goLoop{found: found.term, first: first.term, at: j.term, stop: stop, lo: lo.term, hi: hi.term, sort: is, strs: s.Strings, pc: pc0})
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
func (t *translator) goFold(fr *goFrame, s *goreader.For, env map[string]val, lo, hi val, is sort, inRange func(string) string) (map[string]val, error) {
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
	defMark, pendMark := len(t.defRecs), len(t.pendings)
	j := t.declare(goVar(fr.f, "loop.at"), is)
	body := make(map[string]val, len(env)+1)
	for k, v := range env {
		body[k] = v
	}
	if s.Var != "_" {
		body[s.Var] = j
	}
	accs := make([]val, len(s.Accs))
	open := []string{j.term}
	for i, name := range s.Accs {
		accs[i] = t.declare(goVar(fr.f, "loop."+name), inits[i].sort)
		body[name] = accs[i]
		open = append(open, accs[i].term)
	}
	t.goLoopVars = append(t.goLoopVars, open...)
	flow, err := t.goBlock(fr, s.Body, body, and(pc0, inRange(j.term)))
	t.goLoopVars = t.goLoopVars[:len(t.goLoopVars)-len(open)]
	t.pc = pc0
	if err != nil {
		return nil, err
	}
	if flow.done != "false" {
		return nil, unsup("%s: the loop in %s assigns %s, declared outside it, and also returns or panics, which is not supported yet", s.At, fr.f.Qualified, s.Accs[0])
	}

	le := "bvule"
	if is.signed {
		le = "bvsle"
	}
	k := t.fresh("k")
	prev := fmt.Sprintf("(bvsub %s %s)", k, bvLit(1, is))
	uptos := make([]string, len(s.Accs))
	for i, name := range s.Accs {
		uptos[i] = t.fresh(goVar(fr.f, "loop."+name+".upto"))
	}
	// The body at k-1 is the step, with j and each variable bound to where
	// the loop was at k-1.
	binds := []string{fmt.Sprintf("(%s %s)", j.term, prev)}
	for i := range s.Accs {
		binds = append(binds, fmt.Sprintf("(%s (%s %s))", accs[i].term, uptos[i], prev))
	}
	var heads, bodies []string
	for i, name := range s.Accs {
		v, ok := flow.env[name]
		if !ok || !v.sort.equal(inits[i].sort) {
			return nil, unsup("%s: the loop in %s leaves in %s something of another sort", s.At, fr.f.Qualified, name)
		}
		step := fmt.Sprintf("(let (%s) %s)", strings.Join(binds, " "), t.letIn(defMark, v.term))
		heads = append(heads, fmt.Sprintf("(%s ((%s %s)) %s)", uptos[i], k, is.smt(), v.sort.smt()))
		bodies = append(bodies, fmt.Sprintf("(ite (%s %s %s) %s %s)", le, k, lo.term, inits[i].term, step))
	}
	t.defs = append(t.defs, fmt.Sprintf("(define-funs-rec (%s) (%s))", strings.Join(heads, " "), strings.Join(bodies, " ")))
	for i, name := range s.Accs {
		if x, ok := t.constantStep(defMark, flow.env[name].term, accs[i].term, open); ok {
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
		for a := range s.Accs {
			if t.dependsOn(p.goal, []string{accs[a].term}) {
				goal = append(goal, fmt.Sprintf("(= %s (%s %s))", accs[a].term, uptos[a], j.term))
			}
		}
		p.goal = and(goal...)
	}
	accSyms := make([]string, len(accs))
	for i, a := range accs {
		accSyms[i] = a.term
	}
	t.goLoops = append(t.goLoops, goLoop{at: j.term, lo: lo.term, hi: hi.term, sort: is, fold: true, mark: defMark, accs: accSyms, uptos: uptos})

	after := make(map[string]val, len(env))
	for k, v := range env {
		after[k] = v
	}
	for i, name := range s.Accs {
		after[name] = val{term: fmt.Sprintf("(%s %s)", uptos[i], hi.term), sort: inits[i].sort}
	}
	return after, nil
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
