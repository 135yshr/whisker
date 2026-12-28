package verify

import (
	"fmt"
	"math/big"
	"strings"
)

// A counterexample is made small: the input z3 first finds is any that breaks
// the obligation, such as a price of 4677412220804530177. z3 is asked again
// for one whose integers are smaller. A magnitude is taken from a grid, every
// integer up to a million and the powers of ten from there: first the least
// that all the integers of the input can be within, then for each in turn, the
// first parameter first, the least it can be within, and of the two numbers of
// a magnitude the positive one. Where every question is decided, the answer is
// so the same whichever input z3 found first. What is no integer keeps the
// value it has, and so does how long a list is and which variant a value is.

// exactTo is the magnitude up to which every integer is tried. A multiplication
// that overflows is far from each power of ten above it: near the boundary, z3
// takes seconds to show that none does.
const exactTo = 1_000_000

// shrinkSteps is what z3 is given for each of those questions.
const shrinkSteps = 2_000_000

// shrinkGiveUps is how many of the questions z3 may leave undecided before no
// more are asked, and shrinkLeaves how many integers of an input are made
// small.
const (
	shrinkGiveUps = 4
	shrinkLeaves  = 8
)

// intLeaf is an integer of an input, named sym in the questions.
type intLeaf struct {
	sym    string
	bits   int
	signed bool
	value  *big.Int // what the model first found gives it
}

// shrinker asks z3 for smaller inputs that break one obligation.
type shrinker struct {
	z3, head, goal string
	params         []Param // asked of each model
	bytesArgs      []string
	limit          Limit

	fixed   string // what keeps the rest of the input, and names the leaves
	leaves  []intLeaf
	bounds  []string // asserted of the leaves that are settled
	best    map[string]sexp
	giveUps int
}

// shrink answers an input that breaks the goal asked after head, with smaller
// integers than model has. It answers model when there is none to be had: it
// holds no integer, or z3 did not say of a smaller one.
func (v *Verification) shrink(z3, head, goal string, traces []goTrace, model map[string]sexp, limit Limit) map[string]sexp {
	if readsBytes(finish(head, goal)) || len(v.byteRoots) > 0 {
		return model
	}
	s := &shrinker{z3: z3, head: head, goal: goal, params: withTraces(v.Params, traces), bytesArgs: v.bytesArgs, best: model,
		limit: Limit{Steps: shrinkSteps, Time: limit.Time}}
	var fixed strings.Builder
	for _, p := range v.Params {
		template := s.template(valueOf(model, p), p)
		fmt.Fprintf(&fixed, "(assert (= %s %s))\n", p.Sym, render(template))
	}
	if len(s.leaves) == 0 {
		return model
	}
	var decls strings.Builder
	for _, l := range s.leaves {
		fmt.Fprintf(&decls, "(declare-const %s (_ BitVec %d))\n", l.sym, l.bits)
	}
	s.fixed = decls.String() + fixed.String()

	// First the largest magnitude of all, then each in turn.
	largest := new(big.Int)
	for _, l := range s.leaves {
		if m := new(big.Int).Abs(l.value); m.Cmp(largest) > 0 {
			largest = m
		}
	}
	top := s.least(gridIndex(largest), func(m *big.Int) []string {
		within := make([]string, len(s.leaves))
		for i, l := range s.leaves {
			within[i] = l.within(m)
		}
		return within
	})
	for _, l := range s.leaves {
		s.bounds = append(s.bounds, l.within(gridValue(top)))
	}
	for i := range s.leaves {
		s.settle(i, top)
	}
	// Every bound asserted holds in the model kept.
	return s.best
}

// settle makes the leaf i as small as it can be, with the leaves before it as
// they are settled, and no larger than the grid's top.
func (s *shrinker) settle(i, top int) {
	l := s.leaves[i]
	within := func(m *big.Int) []string { return []string{l.within(m)} }
	// One that has to be as large as the largest is mostly told so by one
	// question, so it is asked first.
	at := top
	if top > 0 && s.ask(within(gridValue(top-1))...) {
		at = s.least(top-1, within)
	}
	magnitude := gridValue(at)
	s.bounds = append(s.bounds, l.within(magnitude))
	if magnitude.Sign() == 0 {
		return
	}
	// The number itself, and the positive one where there are two.
	if s.pin(l, magnitude) || s.pin(l, new(big.Int).Neg(magnitude)) || at <= exactTo {
		return
	}
	// Between two powers of ten, the least magnitude is looked for.
	below, above := gridValue(at-1), magnitude
	for new(big.Int).Sub(above, below).Cmp(big.NewInt(1)) > 0 && s.giveUps < shrinkGiveUps {
		mid := new(big.Int).Rsh(new(big.Int).Add(below, above), 1)
		if s.ask(within(mid)...) {
			above = mid
		} else {
			below = mid
		}
	}
	s.bounds = append(s.bounds, l.within(above))
	if !s.pin(l, above) {
		s.pin(l, new(big.Int).Neg(above))
	}
}

// pin holds the leaf l at n when an input with it breaks the goal.
func (s *shrinker) pin(l intLeaf, n *big.Int) bool {
	if !l.holds(n) {
		return false
	}
	is := fmt.Sprintf("(= %s %s)", l.sym, l.literal(n))
	if !s.ask(is) {
		return false
	}
	s.bounds = append(s.bounds, is)
	return true
}

// gridValue is the magnitude at i of the grid: i itself up to exactTo, and the
// powers of ten above it from there.
func gridValue(i int) *big.Int {
	if i <= exactTo {
		return big.NewInt(int64(i))
	}
	return new(big.Int).Mul(big.NewInt(exactTo), new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(i-exactTo)), nil))
}

// gridIndex is where the first magnitude of the grid that is at least m is.
func gridIndex(m *big.Int) int {
	if m.Cmp(big.NewInt(exactTo)) <= 0 {
		return int(m.Int64())
	}
	i := exactTo + 1
	for gridValue(i).Cmp(m) < 0 {
		i++
	}
	return i
}

// template is value with a name in place of each integer, which it adds to the
// leaves. A dict is kept whole.
func (s *shrinker) template(value sexp, p Param) sexp {
	if p.Dict != nil || p.Float || p.Rune {
		return value
	}
	// A constructor given its sort, as (as nil_L L), stays as it is.
	if !value.isAtom() && len(value.list) == 3 && value.list[0].atom == "as" {
		return value
	}
	switch {
	case p.Data != nil:
		if value.isAtom() || len(value.list) == 0 {
			return value
		}
		for _, vp := range p.Data.Variants {
			if vp.Ctor == value.list[0].atom && len(vp.Fields) == len(value.list)-1 {
				return s.templates(value, vp.Fields)
			}
		}
	case p.Fields != nil:
		if !value.isAtom() && len(value.list) == len(p.Fields)+1 {
			return s.templates(value, p.Fields)
		}
	case p.Elem != nil:
		if !value.isAtom() && len(value.list) == 3 && strings.HasPrefix(value.list[0].atom, "cons_") {
			head := s.template(value.list[1], *p.Elem)
			return sexp{list: []sexp{value.list[0], head, s.template(value.list[2], p)}}
		}
	case p.Bits > 0 && value.isAtom() && strings.HasPrefix(value.atom, "#") && len(s.leaves) < shrinkLeaves:
		l := intLeaf{sym: fmt.Sprintf("wsk_shrink%d", len(s.leaves)), bits: p.Bits, signed: p.Signed, value: number(value.atom, p)}
		s.leaves = append(s.leaves, l)
		return sexp{atom: l.sym}
	}
	return value
}

// templates is template of the arguments of a constructor, one for each field.
func (s *shrinker) templates(value sexp, fields []Param) sexp {
	out := sexp{list: []sexp{value.list[0]}}
	for i, f := range fields {
		out.list = append(out.list, s.template(value.list[i+1], f))
	}
	return out
}

// least is the first place in the grid, from 0 to known, whose magnitude the
// goal is still broken within, with what within asserts. It looks near 0
// first, where it mostly is, and at exactTo before the numbers near it.
func (s *shrinker) least(known int, within func(*big.Int) []string) int {
	below, at := -1, known // below is not enough, at is
	if at > exactTo {
		if s.ask(within(gridValue(exactTo))...) {
			at = exactTo
		} else {
			below = exactTo
		}
	}
	for at-below > 1 && s.giveUps < shrinkGiveUps {
		mid := min((below+at)/2, 2*below+2)
		if below >= exactTo {
			mid = (below + at) / 2
		}
		if s.ask(within(gridValue(mid))...) {
			at = mid
		} else {
			below = mid
		}
	}
	return at
}

// ask asks for an input that breaks the goal within the bounds and also, and
// keeps it when there is one.
func (s *shrinker) ask(also ...string) bool {
	if s.giveUps >= shrinkGiveUps {
		return false
	}
	var sb strings.Builder
	sb.WriteString(s.head)
	sb.WriteString(s.fixed)
	for _, term := range append(append([]string{}, s.bounds...), also...) {
		fmt.Fprintf(&sb, "(assert %s)\n", term)
	}
	sb.WriteString(finish("", s.goal))
	verdict, model, agree, err := solve(s.z3, sb.String(), s.params, s.bytesArgs, s.limit)
	switch {
	case err != nil:
		s.giveUps = shrinkGiveUps
		return false
	case verdict == "sat" && agree:
		for _, p := range s.params {
			if _, ok := model[p.Sym]; !ok {
				return false
			}
		}
		s.best = model
		return true
	case verdict != "unsat":
		s.giveUps++
	}
	return false
}

// holds reports whether n is a number of the leaf's type.
func (l intLeaf) holds(n *big.Int) bool {
	if !l.signed {
		return n.Sign() >= 0 && n.BitLen() <= l.bits
	}
	// The least of the type is one bit longer than its negation.
	if n.Sign() < 0 {
		n = new(big.Int).Sub(new(big.Int).Neg(n), big.NewInt(1))
	}
	return n.BitLen() < l.bits
}

// within asserts that the magnitude of the leaf is at most m.
func (l intLeaf) within(m *big.Int) string {
	if !l.signed {
		if m.BitLen() > l.bits {
			return "true"
		}
		return fmt.Sprintf("(bvule %s %s)", l.sym, l.literal(m))
	}
	if m.BitLen() >= l.bits {
		return "true"
	}
	return fmt.Sprintf("(and (bvsle %s %s) (bvsle %s %s))", l.literal(new(big.Int).Neg(m)), l.sym, l.sym, l.literal(m))
}

// literal writes n as a bit vector of the leaf's width.
func (l intLeaf) literal(n *big.Int) string {
	if n.Sign() < 0 {
		n = new(big.Int).Add(n, new(big.Int).Lsh(big.NewInt(1), uint(l.bits)))
	}
	return fmt.Sprintf("(_ bv%s %d)", n, l.bits)
}

// smallInput is the counterexample of o, the input of model and where Go returned
// on it, with smaller integers when an input with them passes what model did.
// broken is what the input was last found to break: o, or o with what it calls
// opened (opened).
func (v *Verification) smallInput(z3 string, o, broken Obligation, model map[string]sexp, inGo []string, limit Limit, checked, opened bool) (smaller map[string]sexp, returns []string, err error) {
	small := v.shrink(z3, broken.head, broken.goal, broken.traces, model, limit)
	if sameInput(v.Params, small, model) {
		return model, inGo, nil
	}
	if isFinite, ok := finite(v.Params, small); !ok || !isFinite {
		return model, inGo, nil
	}
	switch {
	case checked:
		answer, found, at, checkErr := v.checkInput(z3, o, small, limit)
		if checkErr != nil || answer != inputReal {
			return model, inGo, checkErr
		}
		return found, at, nil
	case opened:
		return small, traced(broken.traces, small), nil
	}
	return small, traced(o.traces, small), nil
}

// sameInput reports whether two models give every parameter the same value.
func sameInput(params []Param, a, b map[string]sexp) bool {
	for _, p := range params {
		if render(valueOf(a, p)) != render(valueOf(b, p)) {
			return false
		}
	}
	return true
}
