package verify

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The solver has no induction, so what a map, a filter or a fold gives of a
// list it does not know is beyond it. Here the induction is made by us, and
// only its cases, which need none, are put to the solver. What a case shows is
// a fact of the functions as the script defines them, for every list; it is
// never assumed on the strength of the contract (see "Induction over a list"
// in docs/design.md).
//
// Of a fold, a claim I(a, k) about the accumulator a after k elements is shown
// to hold of what the fold starts from,
//
//	I(init, 0)
//
// and to be kept by the function given to it, for any accumulator, any element
// and any k short of the length:
//
//	0 <= k < len(xs) and I(a, k)  =>  I(f(a, x), k + 1)
//
// Then I(fold(xs, init, f), len(xs)) holds, and I of the accumulator reached at
// any element. The claims tried are what the function promises or needs, with
// the fold in it read as a, and with len(xs) read as k or left as it is, and
// two of the sort: that a is no less than init, and no more than init + k. Each
// that is not shown to hold of the start is dropped; then those not kept, given
// all that are left, are dropped, until all that are left are. What is left is
// shown by one induction, all of it together.
//
// Of a map or a filter of a list xs, what is asked is itself the claim C(xs),
// with every xs in it read as any list:
//
//	C([])    and    C(t) => C([h, ..t])
//
// A question so shown is proved. One that is not is asked as ever: that an
// induction fails says nothing of the claim, so nothing is refuted here.
//
// The cases are put to the solver with each recursive function left undefined,
// and what its definition says of the lists written in the case beside it.
// That says less than the definition does, so what is shown is still so, and
// leaves the solver nothing to unfold, so each case is decided at once or not
// at all.

// maxClaims is how many claims are tried of a fold, and maxClaimLen the
// length of a term with what it names written into it, past which it is left.
// maxUndecided is how many cases of one induction may be left undecided.
const (
	maxClaims   = 12
	maxClaimLen = 1 << 15
	// inductionShare is the part of a question's steps a case of an induction
	// is given: they are decided in far fewer, or not at all.
	inductionShare = 25
	maxUndecided   = 8
)

// foldOf is a fold of the function's own, not one in a function given to
// another builtin.
type foldOf struct {
	// term is the fold, init what it starts from, length the length of its list.
	term, init, length string
	// step is the function given to it, applied to the constants acc and elem.
	step, acc string
	// accSort is the sort of the accumulator.
	accSort sort
	// at and n are constants: how many elements were folded, and how many the
	// list has.
	at, n string
	// lenFun is the function length calls, "" where the script has none.
	lenFun string
}

// listOf is a list a map or a filter of the function's own is of.
type listOf struct {
	term string
	sort sort
	// filters are the filters of it.
	filters []string
	// head and tail are the constants an induction on it takes.
	head, tail string
}

// inductions are what a function's questions may be shown by.
type inductions struct {
	folds []foldOf
	lists []listOf
	// claims are what its questions ask to be true, with what they name
	// written into them.
	claims []string
	// facts are the claims shown of each fold, by the head they were shown
	// under.
	facts map[string][][]string
	// tried are the obligations no induction showed, with the steps it had.
	tried map[string]bool
}

// inductive is what an obligation has for an induction.
type inductive struct {
	// goal is the obligation's, with what it names written into it.
	goal string
	// fold is one more than the place among the folds of the one whose function
	// the obligation is met in, and bad then the failure at an element, of the
	// constants the fold's function is applied to. It is 0 for an obligation met
	// in none, and notInductive for one an induction is not tried on.
	fold int
	bad  string
}

// notInductive is the inductive.fold of an obligation met at an element of a
// map, a filter or a list written out, which needs no induction.
const notInductive = -1

// noteFold records a fold for an induction.
func (t *translator) noteFold(term string, xs, init val, step string, acc, elem val) {
	t.folds = append(t.folds, foldOf{
		term: term, init: init.term, length: fmt.Sprintf("(len_%s %s)", xs.sort.smt(), xs.term),
		step: fmt.Sprintf("(%s %s %s)", step, acc.term, elem.term), acc: acc.term, accSort: init.sort,
		lenFun: "len_" + xs.sort.smt(),
	})
}

// noteList records a list a map or a filter is of, and term when it is that
// filter.
func (t *translator) noteList(xs val, kind, term string) {
	at := slices.IndexFunc(t.lists, func(l listOf) bool { return l.term == xs.term })
	if at < 0 {
		at = len(t.lists)
		t.lists = append(t.lists, listOf{term: xs.term, sort: xs.sort})
	}
	if kind == "filter" {
		t.lists[at].filters = append(t.lists[at].filters, term)
	}
}

// smtBinders are what binds a name in a term. A claim that has one is not
// tried: a list or a fold in it might be of the name bound.
var smtBinders = []string{"forall", "exists", "let", "match", "lambda"}

// noteInductions writes into v what its obligations may be shown by, where the
// function has a map, a filter or a fold.
func (t *translator) noteInductions(v *Verification) {
	if len(t.folds) == 0 && len(t.lists) == 0 || t.expand || t.requiresOnly {
		return
	}
	defs := map[string]string{}
	for _, d := range t.defRecs {
		defs[d.name] = d.term
	}
	in := &inductions{facts: map[string][][]string{}, tried: map[string]bool{}}
	for _, f := range t.folds {
		f.term, f.init, f.length = inlined(f.term, defs), inlined(f.init, defs), inlined(f.length, defs)
		f.at, f.n = t.fresh("fold_at"), t.fresh("fold_len")
		if !t.declared[f.lenFun] {
			f.lenFun = ""
		}
		in.folds = append(in.folds, f)
	}
	for _, l := range t.lists {
		l.term = inlined(l.term, defs)
		l.filters = slices.Clone(l.filters)
		for i, f := range l.filters {
			l.filters[i] = inlined(f, defs)
		}
		l.head, l.tail = t.fresh("list_head"), t.fresh("list_tail")
		in.lists = append(in.lists, l)
	}
	for i := range v.Obligations {
		o := &v.Obligations[i]
		if o.ind == nil {
			o.ind = &inductive{}
		}
		if o.ind.fold != 0 {
			continue
		}
		goal := inlined(o.goal, defs)
		if slices.ContainsFunc(smtToken.FindAllString(goal, -1), func(tok string) bool { return slices.Contains(smtBinders, tok) }) {
			continue
		}
		o.ind.goal = goal
		in.claims = append(in.claims, "(not "+goal+")")
	}
	v.inductions = in
}

// inlined is term with each name of defs in it written as what it stands for,
// but for those that would make it longer than maxClaimLen.
func inlined(term string, defs map[string]string) string {
	done := map[string]string{}
	var in func(term string) string
	in = func(term string) string {
		toks := smtToken.FindAllString(term, -1)
		size := len(term)
		for i, tok := range toks {
			def, ok := defs[tok]
			if !ok {
				continue
			}
			full, seen := done[tok]
			if !seen {
				full = in(def)
				done[tok] = full
			}
			if size += len(full); size <= maxClaimLen {
				toks[i] = full
			}
		}
		return strings.Join(toks, "")
	}
	return in(term)
}

// rewritten is term with each of the terms in from written as the one after it.
// All are replaced at once, the first of from that fits at a place.
func rewritten(term string, fromTo ...string) string {
	toks := smtToken.FindAllString(term, -1)
	from := make([][]string, 0, len(fromTo)/2)
	for i := 0; i < len(fromTo); i += 2 {
		from = append(from, smtToken.FindAllString(fromTo[i], -1))
	}
	var b strings.Builder
next:
	for i := 0; i < len(toks); {
		for j, f := range from {
			if i+len(f) <= len(toks) && slices.Equal(toks[i:i+len(f)], f) {
				b.WriteString(fromTo[2*j+1])
				i += len(f)
				continue next
			}
		}
		b.WriteString(toks[i])
		i++
	}
	return b.String()
}

// names reports whether the term what is in term.
func names(term, what string) bool {
	return rewritten(term, what, "") != rewritten(term)
}

// claimsOf are the claims tried of f, of the constants f.acc and f.at.
func (in *inductions) claimsOf(f foldOf) []string {
	var out []string
	add := func(c string) {
		if len(out) < maxClaims && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	if f.accSort.isInt() && f.accSort.bits == 64 {
		ge, le := "bvuge", "bvule"
		if f.accSort.signed {
			ge, le = "bvsge", "bvsle"
		}
		add(fmt.Sprintf("(%s %s %s)", ge, f.acc, f.init))
		add(fmt.Sprintf("(%s %s (bvadd %s %s))", le, f.acc, f.init, f.at))
	}
	for _, c := range in.claims {
		if !names(c, f.term) {
			continue
		}
		if names(c, f.length) {
			add(rewritten(c, f.term, f.acc, f.length, f.at))
		}
		add(rewritten(c, f.term, f.acc))
	}
	return out
}

// onceSuffix names, of a recursive function, what its definition says it is,
// with each call it makes of itself left as the function's.
const onceSuffix = ".once"

// secondName is a function defined as another of the same parameters, as
// appendLemmas writes one.
var secondName = regexp.MustCompile(`^\(define-fun (\S+) \(\(l .* \((\S+) l(?: a)?\)\)\s*$`)

// unfoldless is the head of an obligation with each recursive function
// declared and not defined, and those functions, each with its own name, and
// with the name of the one it is where it is another by a second name (see
// appendLemmas); "" for one it does not read.
// What it says is said by head too.
func unfoldless(head string) (text string, recs map[string]string) {
	var b strings.Builder
	recs = map[string]string{}
	for _, form := range topForms(stripMarked(head, lemmaMark, opaqueMark)) {
		switch {
		case strings.HasPrefix(form, "(define-funs-rec"):
			return "", nil
		case strings.HasPrefix(form, "(define-fun-rec"):
			defs := splitDefs(form)
			if len(defs) != 1 {
				defs = nil
				for _, top := range smtTops(form) {
					defs = append(defs, splitDefs(top)...)
				}
			}
			if len(defs) != 1 {
				return "", nil
			}
			d := defs[0]
			recs[d.name] = d.name
			b.WriteString(declOf(d) + "\n" + copyDef(d, d.name+onceSuffix, nil) + "\n")
		case strings.HasPrefix(form, "(assert") && (strings.Contains(form, "(forall ") || strings.Contains(form, "(exists ")):
		default:
			if m := secondName.FindStringSubmatch(form); len(m) > 0 && recs[m[2]] != "" {
				recs[m[1]] = recs[m[2]]
			}
			b.WriteString(form)
		}
	}
	return b.String(), recs
}

// unfolded says, of each call in terms of one of the functions recs, what the
// definition of the function says it is.
func unfolded(recs map[string]string, terms ...string) string {
	var b strings.Builder
	said := map[string]bool{}
	for _, term := range terms {
		for i := 0; i < len(term); i++ {
			if term[i] == '"' {
				n := strings.IndexByte(term[i+1:], '"')
				if n < 0 {
					break
				}
				i += n + 1
				continue
			}
			if term[i] != '(' {
				continue
			}
			toks := smtToken.FindAllString(term[i:], 2)
			if len(toks) < 2 || recs[toks[1]] == "" {
				continue
			}
			call := smtTops(term[i:])[0]
			if said[call] {
				continue
			}
			said[call] = true
			fmt.Fprintf(&b, "(assert (= %s (%s%s%s))\n", call, recs[toks[1]], onceSuffix, call[1+len(toks[1]):])
		}
	}
	return b.String()
}

// byInduction reports whether o is shown by an induction over a list. False
// says nothing of o, and neither does an error.
func (v *Verification) byInduction(z3 string, o Obligation, limit Limit) (bool, error) {
	if !v.inductive(o) {
		return false, nil
	}
	// That a case is not decided says nothing of the steps o needs.
	limit = limit.whole().Share(inductionShare)
	limit.short = nil
	key := fmt.Sprint(limit.steps(o.head)) + "\n" + o.key()
	if v.inductions.tried[key] {
		return false, nil
	}
	shown, err := v.induct(z3, o, limit)
	if !shown && err == nil {
		v.inductions.tried[key] = true
	}
	return shown, err
}

// inductive reports whether an induction may be made for o.
func (v *Verification) inductive(o Obligation) bool {
	in := v.inductions
	if in == nil || o.ind == nil || o.ind.fold == notInductive {
		return false
	}
	return in.ofFold(o) || slices.ContainsFunc(in.lists, func(l listOf) bool { return names(o.ind.goal, l.term) })
}

// ofFold reports whether o is of a fold, or met in the function given to one.
func (in *inductions) ofFold(o Obligation) bool {
	return o.ind.fold > 0 || slices.ContainsFunc(in.folds, func(f foldOf) bool { return names(o.ind.goal, f.term) })
}

// induct makes the induction of byInduction, for an inductive o.
func (v *Verification) induct(z3 string, o Obligation, limit Limit) (bool, error) {
	if v.inductions.ofFold(o) {
		return v.byFolds(z3, o, limit)
	}
	for _, l := range v.inductions.lists {
		if !names(o.ind.goal, l.term) {
			continue
		}
		if ok, err := v.byList(z3, o, l, limit); ok || err != nil {
			return ok, err
		}
	}
	return false, nil
}

// asker puts the cases of one induction to the solver.
type asker struct {
	z3    string
	limit Limit
	// undecided is how many it did not decide. It is of one induction alone, so
	// that what is shown does not depend on what was asked before, some of which
	// may have been interrupted.
	undecided int
}

// shows reports whether the solver finds script to have no model. Past
// maxUndecided questions it did not decide, it is not asked: the arithmetic is
// then beyond it, and each more would take as long for nothing.
func (a *asker) shows(script string) (bool, error) {
	if a.undecided >= maxUndecided {
		return false, nil
	}
	verdict, _, _, err := solve(a.z3, script, nil, nil, a.limit)
	if err == nil && verdict != "unsat" && verdict != "sat" {
		a.undecided++
	}
	return verdict == "unsat", err
}

// claimsOn are the claims tried of l: that no filter of it is longer than it,
// and what the function's questions ask of it.
func (in *inductions) claimsOn(l listOf, recs map[string]string) []string {
	var out []string
	lenFun := "len_" + l.sort.smt()
	if recs[lenFun] != "" {
		for _, f := range l.filters {
			length := fmt.Sprintf("(%s %s)", lenFun, f)
			out = append(out, fmt.Sprintf("(and (bvsle (_ bv0 64) %s) (bvsle %s (%s %s)))", length, length, lenFun, l.term))
		}
	}
	for _, c := range in.claims {
		if len(out) < maxClaims && names(c, l.term) && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

// byList is byInduction by what is shown of the list l.
func (v *Verification) byList(z3 string, o Obligation, l listOf, limit Limit) (bool, error) {
	in := v.inductions
	head, recs := unfoldless(o.head)
	if head == "" {
		return false, nil
	}
	list := l.sort.smt()
	n := sort{bits: 64, signed: true}
	head += fmt.Sprintf("(declare-const %s %s)\n(declare-const %s %s)\n", l.head, l.sort.elem.smt(), l.tail, list)
	if lenFun := "len_" + list; recs[lenFun] != "" {
		// The lists the induction goes through are the ends of l, whose
		// lengths are as every list's (see lengthOf).
		head += fmt.Sprintf("(assert (and (bvsle %s (%s %s)) (bvslt (%s %s) %s)))\n", bvLit(0, n), lenFun, l.tail, lenFun, l.tail, bvLit(maxLen, n))
	}
	key := factsKey(head, limit)
	facts, known := in.facts[key]
	if !known {
		a := &asker{z3: z3, limit: limit}
		held, err := a.kept(head, in.claimsOn(l, recs), recs, func(c string) string {
			return rewritten(c, l.term, nilOf(l.sort))
		})
		if err != nil {
			return false, err
		}
		held, err = steady(held, func(held []string) ([]string, error) {
			return a.kept(head+saidOf(held, l.term, l.tail), held, recs, func(c string) string {
				return rewritten(c, l.term, fmt.Sprintf("(cons_%s %s %s)", list, l.head, l.tail))
			})
		})
		if err != nil {
			return false, err
		}
		facts = [][]string{held}
		in.facts[key] = facts
	}
	if len(facts[0]) == 0 {
		return false, nil
	}
	return (&asker{z3: z3, limit: limit}).shows(finish(head+saidOf(facts[0]), o.ind.goal))
}

// factsKey is what tells the facts shown under head from those under another:
// all of it but the first line, which names the obligation, and the steps.
func factsKey(head string, limit Limit) string {
	_, rest, _ := strings.Cut(head, "\n")
	return fmt.Sprint(limit.steps(head)) + "\n" + rest
}

// steady is held without what keep, given what is left, does not keep, until
// it keeps all of it.
func steady(held []string, keep func([]string) ([]string, error)) ([]string, error) {
	for len(held) > 0 {
		left, err := keep(held)
		if err != nil {
			return nil, err
		}
		if len(left) == len(held) {
			break
		}
		held = left
	}
	return held, nil
}

// byFolds is byInduction by what is shown of the folds.
func (v *Verification) byFolds(z3 string, o Obligation, limit Limit) (bool, error) {
	in := v.inductions
	head, _ := unfoldless(o.head)
	if head == "" {
		return false, nil
	}
	n := sort{bits: 64, signed: true}
	for _, f := range in.folds {
		head += fmt.Sprintf("(declare-const %s (_ BitVec 64))\n(declare-const %s (_ BitVec 64))\n", f.at, f.n)
		head += fmt.Sprintf("(assert (and (bvsle %s %s) (bvsle %s %s)))\n", bvLit(0, n), f.n, f.n, bvLit(maxLen, n))
		if f.lenFun != "" {
			head += fmt.Sprintf("(assert (= %s %s))\n", f.n, f.length)
		}
	}
	key := factsKey(head, limit)
	facts, known := in.facts[key]
	if !known {
		var said string
		for _, f := range in.folds {
			held, err := in.shownOf(z3, head+said, f, limit)
			if err != nil {
				return false, err
			}
			facts = append(facts, held)
			said += saidOf(held, f.acc, f.term, f.at, f.n)
		}
		in.facts[key] = facts
	}
	for i, f := range in.folds {
		head += saidOf(facts[i], f.acc, f.term, f.at, f.n)
	}
	if o.ind.fold == 0 {
		return (&asker{z3: z3, limit: limit}).shows(finish(head, o.ind.goal))
	}
	f := in.folds[o.ind.fold-1]
	head += saidOf(facts[o.ind.fold-1])
	return (&asker{z3: z3, limit: limit}).shows(finish(head+inRange(f), o.ind.bad))
}

// inRange says that f.at elements were folded and one is left.
func inRange(f foldOf) string {
	n := sort{bits: 64, signed: true}
	return fmt.Sprintf("(assert (and (bvsle %s %s) (bvslt %s %s)))\n", bvLit(0, n), f.at, f.at, f.n)
}

// saidOf asserts each of claims, with the terms of fromTo written so.
func saidOf(claims []string, fromTo ...string) string {
	var b strings.Builder
	for _, c := range claims {
		fmt.Fprintf(&b, "(assert %s)\n", rewritten(c, fromTo...))
	}
	return b.String()
}

// shownOf are the claims of f that an induction over its list shows, all
// together, given head.
func (in *inductions) shownOf(z3, head string, f foldOf, limit Limit) ([]string, error) {
	n := sort{bits: 64, signed: true}
	a := &asker{z3: z3, limit: limit}
	held, err := a.kept(head, in.claimsOf(f), nil, func(c string) string {
		return rewritten(c, f.acc, f.init, f.at, bvLit(0, n))
	})
	if err != nil {
		return nil, err
	}
	return steady(held, func(held []string) ([]string, error) {
		return a.kept(head+inRange(f)+saidOf(held), held, nil, func(c string) string {
			return rewritten(c, f.acc, f.step, f.at, fmt.Sprintf("(bvadd %s %s)", f.at, bvLit(1, n)))
		})
	})
}

// kept are those of claims that head shows to hold, each as at writes it, with
// what the calls in them of the functions recs are.
func (a *asker) kept(head string, claims []string, recs map[string]string, at func(string) string) ([]string, error) {
	if len(claims) == 0 {
		return nil, nil
	}
	all := make([]string, len(claims))
	for i, c := range claims {
		all[i] = at(c)
	}
	if ok, err := a.shows(finish(head+unfolded(recs, all...), "(not "+and(all...)+")")); ok || err != nil {
		return claims, err
	}
	var out []string
	for i, c := range claims {
		ok, err := a.shows(finish(head+unfolded(recs, all[i]), "(not "+all[i]+")"))
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, c)
		}
	}
	return out, nil
}
