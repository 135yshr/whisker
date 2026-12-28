package verify

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
)

// A function that calls itself is proved by induction on a measure, and the
// measure is a choice: `gcd(b, a % b)` ends because b falls, whatever becomes
// of a. The first one tried is read off the source, the first integer with a
// lower bound that a call changes (see decreasing). Where that one is not
// shown to fall at every call, another is looked for here, among the orders of
// the parameters:
//
//   - a component is one parameter and a direction: an integer that falls, or
//     one that rises, or the length of a list or a string, that falls;
//   - an order is a list of components, compared as the words of a dictionary
//     are: at each call the first component that is not kept falls (or rises).
//
// Every order is well founded, which is what an induction needs. An integer is
// one of the finitely many of its type, so it neither falls nor rises for
// ever, with or without a lower bound; a length is a natural number; and a
// dictionary order of finitely many such orders is one too. That is all that
// is trusted of this file. Which order is taken is a guess, however it was
// come by: the function is translated again on it, and that translation has
// the obligation that the order falls at every call, and takes the function's
// contract of a call only where it does (see orderFalls).

// component is one component of an order: the parameter at a position, which
// falls, or rises where up is set.
type component struct {
	at int
	up bool
}

// recCall is what is asked of one call of the function on itself, or on one of
// its group, to find an order: how each component moves at it.
type recCall struct {
	moves map[component]move
}

// move says, as terms, where a component falls strictly at a call, and where
// it does not rise. kept is set where the call hands the parameter on as it
// is, which needs no solver.
type move struct {
	lt, le string
	kept   bool
}

// moveOf is how the component c moves from the value a to the value b, and
// false when no order is said of its sort.
func (t *translator) moveOf(c component, a, b val) (m move, eq string, ok bool) {
	if a.term == "" || b.term == "" || sortsDiffer(a.sort, b.sort) {
		return move{}, "", false
	}
	x, y, lt, le := a.term, b.term, "", ""
	switch {
	case a.sort.isInt() && a.sort.signed:
		lt, le = "bvslt", "bvsle"
	case a.sort.isInt():
		lt, le = "bvult", "bvule"
	case c.up:
		// A length has no end to rise to.
		return move{}, "", false
	case a.sort.isList():
		x, y = t.lengthOf(a).term, t.lengthOf(b).term
		lt, le = "bvult", "bvule"
	case a.sort.isStr:
		t.usesStrings = true
		x, y = fmt.Sprintf("(str.len %s)", x), fmt.Sprintf("(str.len %s)", y)
		lt, le = "<", "<="
	default:
		return move{}, "", false
	}
	if c.up {
		x, y = y, x
	}
	return move{lt: fmt.Sprintf("(%s %s %s)", lt, y, x), le: fmt.Sprintf("(%s %s %s)", le, y, x), kept: x == y},
		fmt.Sprintf("(= %s %s)", x, y), true
}

// orderFalls is where the order of the translator falls from the values from
// to the values args: where a component falls strictly and each before it is
// kept.
func (t *translator) orderFalls(from, args []val) (string, bool) {
	falls, kept := "false", "true"
	for _, c := range t.order {
		if c.at >= len(from) || c.at >= len(args) {
			return "", false
		}
		m, eq, ok := t.moveOf(c, from[c.at], args[c.at])
		if !ok {
			return "", false
		}
		falls = or(falls, and(kept, m.lt))
		kept = and(kept, eq)
	}
	return falls, falls != "false"
}

// recCallOf is the call from the values from to the values args, with how each
// component moves at it.
func (t *translator) recCallOf(from, args []val) *recCall {
	r := &recCall{moves: map[component]move{}}
	for i := range min(len(from), len(args)) {
		for _, up := range []bool{false, true} {
			c := component{i, up}
			if m, _, ok := t.moveOf(c, from[i], args[i]); ok {
				r.moves[c] = m
			}
		}
	}
	return r
}

// stepOf is the step of an induction, a call from the values from to the values
// args that shown writes, where the translation is on an order or looks for
// one. It answers where the order falls, and false when the translation is
// neither.
func (t *translator) stepOf(shown string, from, args []val, names []string) (falls string, ok bool, err error) {
	p := pending{kind: decreaseKind, assume: t.assume, reached: len(t.reached)}
	switch {
	case t.probe:
		// What the call returns is taken to be what the contract promises
		// whatever becomes of the measure: it only makes for a better guess.
		p.desc, p.goal, p.rec = shown, t.pc, t.recCallOf(from, args)
		t.pendings = append(t.pendings, p)
		return "true", true, nil
	case len(t.order) > 0:
		falls, ok := t.orderFalls(from, args)
		if !ok {
			return "", true, unsup("%s has no measure (recursion)", shown)
		}
		p.desc = shown + " " + t.orderWords(from, names)
		p.goal = and(t.pc, not(falls))
		t.pendings = append(t.pendings, p)
		return falls, true, nil
	}
	return "", false, nil
}

// componentWords names what moves, as in `n` or `the length of s`.
func componentWords(c component, from []val, names []string) string {
	if from[c.at].sort.isInt() {
		return names[c.at]
	}
	return "the length of " + names[c.at]
}

// orderWords says how the order moves at a call, `decreases b`, or `decreases
// m, or keeps it and increases n`.
func (t *translator) orderWords(from []val, names []string) string {
	var b strings.Builder
	for i, c := range t.order {
		switch i {
		case 0:
		case 1:
			b.WriteString(", or keeps it and ")
		default:
			b.WriteString(", or keeps those and ")
		}
		verb := "decreases "
		if c.up {
			verb = "increases "
		}
		b.WriteString(verb + componentWords(c, from, names))
	}
	return b.String()
}

// orderName names the order an induction is on, as in `m, then n`.
func (t *translator) orderName(from []val, names []string) string {
	var parts []string
	for _, c := range t.order {
		parts = append(parts, componentWords(c, from, names))
	}
	return strings.Join(parts, ", then ")
}

func paramNames(fn *ast.FuncStmt) []string {
	out := make([]string, len(fn.Params))
	for i, p := range fn.Params {
		out[i] = p.Name
	}
	return out
}

// orderShare splits the steps of a question about one component at one call:
// one that takes long is not what a proof is made on.
const orderShare = 5

// findOrder looks for an order that falls at every call the probes vs met, and
// answers nil when it finds none.
//
// It takes one component at a time: one that rises at no call left and falls
// at some of them, which are then done with. Taking one never stands in the
// way of another, so where the components have an order at all, this finds one.
func findOrder(vs []*Verification, z3 string, limit Limit) ([]component, error) {
	type call struct {
		v *Verification
		o Obligation
	}
	var left []call
	for _, v := range vs {
		for _, o := range v.Obligations {
			if o.rec != nil {
				left = append(left, call{v, o})
			}
		}
	}
	if len(left) == 0 {
		return nil, nil
	}
	limit = limit.Share(orderShare)
	holds := func(c call, term string) (bool, error) {
		verdict, _, _, err := solve(z3, finish(c.o.head, and(c.o.goal, not(term))), nil, nil, limit)
		// What moves at a call in a function given to map, filter or fold is
		// said of its element, which the script does not know: a question z3
		// refuses shows nothing.
		return err == nil && verdict == "unsat", interrupted(err)
	}
	// Only a component every call moves in a way that can be said is one.
	var of []component
	for c := range left[0].o.rec.moves {
		if !slices.ContainsFunc(left, func(l call) bool { _, ok := l.o.rec.moves[c]; return !ok }) {
			of = append(of, c)
		}
	}
	slices.SortFunc(of, func(a, b component) int {
		if a.at != b.at {
			return a.at - b.at
		}
		if a.up {
			return 1
		}
		return -1
	})
	// falls says of each call left whether c falls strictly at it; nil when
	// it may rise at one or falls at none.
	falls := func(c component) ([]bool, error) {
		out := make([]bool, len(left))
		some := false
		for i, l := range left {
			m := l.o.rec.moves[c]
			if m.kept {
				continue
			}
			ok, err := holds(l, m.le)
			if err != nil || !ok {
				return nil, err
			}
			if out[i], err = holds(l, m.lt); err != nil {
				return nil, err
			}
			some = some || out[i]
		}
		if !some {
			return nil, nil
		}
		return out, nil
	}
	var order []component
	for len(left) > 0 {
		found := false
		for i, c := range of {
			done, err := falls(c)
			if err != nil {
				return nil, err
			}
			if done == nil {
				continue
			}
			var rest []call
			for j, l := range left {
				if !done[j] {
					rest = append(rest, l)
				}
			}
			left, order, found = rest, append(order, c), true
			of = slices.Delete(slices.Clone(of), i, i+1)
			break
		}
		if !found {
			return nil, nil
		}
	}
	return order, nil
}

// reorder translates vs, one function or the members of a group, again on an
// order that falls at every call, and answers nil when none is found.
func reorder(vs []*Verification, z3 string, limit Limit) ([]*Verification, error) {
	all := func(order []component) []*Verification {
		out := make([]*Verification, len(vs))
		for i, v := range vs {
			x, err := v.again(order)
			if err != nil {
				return nil
			}
			out[i] = x
		}
		return out
	}
	for _, v := range vs {
		if v.again == nil {
			return nil, nil
		}
	}
	probes := all(nil)
	if probes == nil {
		return nil, nil
	}
	order, err := findOrder(probes, z3, limit)
	if err != nil || len(order) == 0 {
		return nil, err
	}
	return all(order), nil
}

// fell reports whether the measure was shown to fall at every call: a run of v
// that answered before it had asked them all did not show it.
func (v *Verification) fell() bool {
	n := 0
	for _, o := range v.Obligations {
		if o.Kind == decreaseKind {
			n++
		}
	}
	return v.falls == n
}

// offMeasure reports whether rep, what became of v, may be for want of a
// measure that falls: v is not proved, nor broken by an input for another
// reason, and its measure was not shown to fall.
func (v *Verification) offMeasure(rep Report) bool {
	return (rep.Status == Unknown || rep.Status == Counterexample && !v.brokeElsewhere(rep)) && !v.fell()
}

// brokeElsewhere reports whether rep is an input that breaks something other
// than that the measure of v falls: it does so whatever the measure is, and
// was found perhaps before every call had been asked about.
func (v *Verification) brokeElsewhere(rep Report) bool {
	return rep.Status == Counterexample && !slices.ContainsFunc(v.Obligations, func(o Obligation) bool {
		return o.Kind == decreaseKind && o.Description == rep.Violates
	})
}

// runOrdered is run, on another measure where the one v is on is not shown to
// fall and another is. What was found on the first stands where none is.
func runOrdered(v *Verification, z3 string, limit Limit) (Report, error) {
	var rep Report
	if v.unordered == "" {
		var err error
		if rep, err = run(v, z3, limit); err != nil || v.member || !v.offMeasure(rep) {
			return rep, err
		}
	} else {
		rep = Report{Func: v.Func, Status: Skipped, Detail: v.unordered}
	}
	other, err := reorder([]*Verification{v}, z3, limit)
	if err != nil || other == nil {
		return rep, err
	}
	next, err := run(other[0], z3, limit)
	if err != nil || !other[0].fell() && !other[0].brokeElsewhere(next) {
		return rep, err
	}
	*v = *other[0]
	return next, nil
}

// RunGroup is Run of each of vs, the members of a group (see TranslateGroup),
// with one measure for them all: another is looked for where the one they are
// on is not shown to fall.
func RunGroup(vs []*Verification, z3 string, limit Limit) ([]Report, error) {
	reps, err := runGroupWhole(vs, z3, limit)
	for i := range reps {
		reps[i] = reps[i].madeSmall()
	}
	return reps, err
}

// runGroupWhole is RunGroup with the counterexamples as z3 first found them.
func runGroupWhole(vs []*Verification, z3 string, limit Limit) ([]Report, error) {
	runAll := func(vs []*Verification) (reps []Report, off bool, err error) {
		for _, v := range vs {
			rep, err := runWhole(v, z3, limit)
			if err != nil {
				return nil, false, err
			}
			reps = append(reps, rep)
			off = off || v.offMeasure(rep)
		}
		return reps, off, nil
	}
	reps, off, err := runAll(vs)
	if err != nil || !off {
		return reps, err
	}
	other, err := reorder(vs, z3, limit)
	if i, ok := errors.AsType[*Interrupted](err); ok {
		// Whether there is another measure is not known.
		for n, v := range vs {
			if v.offMeasure(reps[n]) {
				reps[n].Status, reps[n].Detail = Undecided, i.Detail()
			}
		}
		return reps, nil
	}
	if err != nil || other == nil {
		return reps, err
	}
	next, _, err := runAll(other)
	if err != nil {
		return nil, err
	}
	fell, settled := true, false
	for i, v := range other {
		fell = fell && v.fell()
		settled = settled || v.brokeElsewhere(next[i]) || next[i].Status == Undecided
	}
	if !fell && !settled {
		return reps, nil
	}
	for i, v := range vs {
		// An input that breaks v whatever the measure stands, though z3 did not
		// find one again.
		if next[i].Status != Counterexample && v.brokeElsewhere(reps[i]) {
			next[i] = reps[i]
			continue
		}
		*v = *other[i]
	}
	return next, nil
}

// noMeasure notes that no measure was read off the source for a call of the
// function on itself, for the reason why, and answers whether one is to be
// looked for. It is where the function has a contract, and reaches itself
// through no other function: one that says nothing is skipped, and so are its
// callers, as before. A call that hands every parameter an order is of on as
// it is has none.
func (t *translator) noMeasure(why error, args []val, shown string) bool {
	u, ok := why.(*unsupported)
	if !ok || t.probe || len(t.order) > 0 || t.expand || t.standalone || t.inContract || t.group != nil || len(t.fn.Requires)+len(t.fn.Ensures) == 0 || t.reachedBack() {
		return false
	}
	moves := false
	for i, a := range t.params[:min(len(t.params), len(args))] {
		moves = moves || (a.sort.isInt() || a.sort.isList() || a.sort.isStr) && a.term != args[i].term
	}
	if !moves {
		return false
	}
	if t.unordered == "" {
		t.unordered = u.reason
	}
	t.pendings = append(t.pendings, pending{
		kind: decreaseKind, desc: shown + " falls", goal: t.pc,
		assume: t.assume, reached: len(t.reached),
	})
	return true
}

// reachedBack reports whether the function calls another that comes back to it.
func (t *translator) reachedBack() bool {
	seen := map[string]bool{t.fn.Name: true}
	var back func(from string) bool
	back = func(from string) bool {
		return slices.ContainsFunc(t.named(from), func(c string) bool {
			if c == t.fn.Name {
				return from != t.fn.Name
			}
			if seen[c] {
				return false
			}
			seen[c] = true
			return back(c)
		})
	}
	return back(t.fn.Name)
}

// dividedFacts says how a quotient and a remainder of the numbers x and y, of
// the sort s, compare with them, where neither is negative: a remainder is
// below the divisor and no more than x, and a quotient is no more than x, and
// below it where the divisor is not 1. That a call falls often rests on it
// (`gcd(b, a % b)`), and the solver, which divides bit by bit, does not find it
// in the steps it has. It is said on an order alone: a proof on the measure
// read off the source asks what it always did.
func (t *translator) dividedFacts(s sort, x, y string) {
	if len(t.order) == 0 && !t.probe || len(t.goLoopVars) > 0 {
		return
	}
	t.assumptions = append(t.assumptions, dividedFact(s, x, y))
}

func dividedFact(s sort, x, y string) string {
	zero, one := bvLit(0, s), bvLit(1, s)
	lt, le, div, rem := "bvult", "bvule", "bvudiv", "bvurem"
	if s.signed {
		lt, le, div, rem = "bvslt", "bvsle", "bvsdiv", "bvsrem"
	}
	q, r := fmt.Sprintf("(%s %s %s)", div, x, y), fmt.Sprintf("(%s %s %s)", rem, x, y)
	return fmt.Sprintf("(=> (and (%[1]s %[3]s %[4]s) (%[2]s %[3]s %[5]s)) (and (%[1]s %[3]s %[7]s) (%[2]s %[7]s %[5]s) (%[1]s %[7]s %[4]s) (%[1]s %[3]s %[6]s) (%[1]s %[6]s %[4]s) (or (= %[4]s %[3]s) (= %[5]s %[8]s) (%[2]s %[6]s %[4]s))))",
		le, lt, zero, x, y, q, r, one)
}
