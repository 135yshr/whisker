package rttesting

import (
	"math"
	"math/rand/v2"
	"strings"

	"github.com/135yshr/whisker/runtime/rt"
)

// A Hint is something the requires of a function says of its inputs, read
// where the program is compiled, that a contract trial generates its inputs
// by: a bound on one parameter (Bound, LenBound) or an order between two
// (Order) narrows their generators, and an input the solver found (Solved) is
// run before the generated ones. A hint that does not fit the parameters is
// left alone: the inputs the requires refuses are dropped all the same.
type Hint struct {
	kind hintKind
	// param is the parameter it is of, by position, and other, for an order,
	// the one param is ordered against.
	param, other int
	// op is the comparison, the parameter (or its length) on the left:
	// ">=", ">", "<=", "<" or "==".
	op    string
	value rt.Value
	// length says that a bound is on the length of a list.
	length bool
	// solved is an input, one value for each parameter.
	solved []rt.Value
}

type hintKind int

const (
	hintBound hintKind = iota + 1
	hintOrder
	hintSolved
)

// Bound is the hint of a clause `p op v` that bounds parameter param by a
// value of its own type: `n >= 0`, `x < 100`, `c == 'a'`.
func Bound(param int, op string, v rt.Value) Hint {
	return Hint{kind: hintBound, param: param, op: op, value: v}
}

// LenBound is the hint of a clause `len(p) op n` on a list parameter param:
// `len(xs) > 5`.
func LenBound(param int, op string, n int64) Hint {
	return Hint{kind: hintBound, param: param, op: op, value: rt.NewInt(n), length: true}
}

// Order is the hint of a clause `p op q` between two parameters of the same
// type, op "<" or "<=": `lo <= hi`. Both are generated, then ordered.
func Order(param int, op string, other int) Hint {
	return Hint{kind: hintOrder, param: param, op: op, other: other}
}

// Solved is an input the solver found to satisfy the requires, one value for
// each parameter. It is run before the generated inputs.
func Solved(args ...rt.Value) Hint {
	return Hint{kind: hintSolved, solved: args}
}

// maxNarrowLen is the longest a list is made to be because a bound on its
// length asks for it; a bound past it narrows nothing.
const maxNarrowLen = 50 * MaxLen

// inputPlan is how a contract trial makes its inputs: a generator for each
// parameter, narrowed where a hint bounds it, the orders to put pairs of them
// in, and the inputs the solver found.
type inputPlan struct {
	types  []string
	gens   []Gen
	orders []planOrder
	solved [][]rt.Value
}

// planOrder is an order between the parameters a and b, both of scale sc:
// a < b when strict, a <= b otherwise; spanA and spanB are their ranges.
type planOrder struct {
	a, b         int
	strict       bool
	sc           *scale
	spanA, spanB span
}

// scale maps the values of one scalar type to int64 keys in the same order,
// so that bounds and orders of every type are handled as integers are.
type scale struct {
	key func(rt.Value) (int64, bool)
	val func(int64) rt.Value
	// min and max are the keys of the least and the greatest value generated,
	// and home the key of the value shrinking heads for.
	min, max, home int64
	// edges are the keys of the type's edge values, as its generator has them.
	edges []int64
	// valid says whether a key is a value at all: a code point that is not a
	// surrogate, for a Rune. Nil when every key is.
	valid func(int64) bool
	// draw makes a key in [lo, hi] at random, c the key nearest home in it.
	draw func(r *rand.Rand, lo, hi, c int64) int64
}

// span is a range of keys, both ends included.
type span struct{ lo, hi int64 }

var intScale = &scale{
	key: func(v rt.Value) (int64, bool) {
		n, ok := v.(*rt.Int)
		if !ok {
			return 0, false
		}
		return n.Val, true
	},
	val:   func(k int64) rt.Value { return rt.NewInt(k) },
	min:   math.MinInt64,
	max:   math.MaxInt64,
	edges: []int64{0, -1, 1, math.MinInt64, math.MaxInt64},
	draw:  drawKey,
}

// The key of a UInt is its value less 2^63.
var uintScale = &scale{
	key: func(v rt.Value) (int64, bool) {
		n, ok := v.(*rt.UInt)
		if !ok {
			return 0, false
		}
		return uintKey(n.Val), true
	},
	val:  func(k int64) rt.Value { return rt.NewUInt(uint64(k) ^ 1<<63) },
	min:  math.MinInt64,
	max:  math.MaxInt64,
	home: math.MinInt64,
	edges: []int64{uintKey(0), uintKey(1), uintKey(math.MaxUint64), uintKey(math.MaxUint64 - 1),
		uintKey(math.MaxInt64 + 1), uintKey(math.MaxInt64)},
	draw: drawKey,
}

func uintKey(n uint64) int64 { return int64(n ^ 1<<63) }

var runeScale = &scale{
	key: func(v rt.Value) (int64, bool) {
		c, ok := v.(*rt.Rune)
		if !ok {
			return 0, false
		}
		return int64(c.Val), true
	},
	val:   func(k int64) rt.Value { return rt.NewRune(rune(k)) },
	min:   0,
	max:   0x10FFFF,
	home:  'a',
	edges: []int64{0, 'a', 0x7F, 0x80, 0xD7FF, 0xE000, 0xFFFF, 0x10000, 0x10FFFF},
	valid: rt.ValidRune,
	draw:  drawKey,
}

// The key of a Float is its bits, read so that keys are in the order of the
// floats: one key up is the next float up. Only finite floats are generated.
var floatScale = &scale{
	key: func(v rt.Value) (int64, bool) {
		f, ok := v.(*rt.Float)
		if !ok || math.IsNaN(f.Val) {
			return 0, false
		}
		return floatKey(f.Val), true
	},
	val:   func(k int64) rt.Value { return rt.NewFloat(keyFloat(k)) },
	min:   floatKey(-math.MaxFloat64),
	max:   floatKey(math.MaxFloat64),
	edges: []int64{floatKey(0), floatKey(1), floatKey(-1)},
	draw:  drawFloat,
}

func floatKey(f float64) int64 {
	k := int64(math.Float64bits(f))
	if k < 0 {
		k = math.MinInt64 - k
	}
	return k
}

func keyFloat(k int64) float64 {
	if k < 0 {
		k = math.MinInt64 - k
	}
	return math.Float64frombits(uint64(k))
}

// lengthScale is the scale of the length of a list.
var lengthScale = &scale{
	key: func(v rt.Value) (int64, bool) {
		n, ok := v.(*rt.Int)
		if !ok {
			return 0, false
		}
		return n.Val, true
	},
	min: 0,
	max: math.MaxInt64,
}

// scaleOf is the scale of a type a bound or an order can narrow, by its
// generator's name.
func scaleOf(typeName string) (*scale, bool) {
	switch typeName {
	case "int":
		return intScale, true
	case "uint":
		return uintScale, true
	case "rune":
		return runeScale, true
	case "float":
		return floatScale, true
	}
	return nil, false
}

// listElem is the generator's name of the elements of a list type, and
// whether typeName is a list.
func listElem(typeName string) (string, bool) {
	if typeName == "list" {
		return "int", true
	}
	if inner, ok := strings.CutPrefix(typeName, "list["); ok {
		if elem, ok := strings.CutSuffix(inner, "]"); ok {
			return elem, true
		}
	}
	return "", false
}

// narrow narrows sp by `key op k`, and reports whether anything is left.
func (sp *span) narrow(op string, k int64) bool {
	switch op {
	case ">=":
		sp.lo = max(sp.lo, k)
	case ">":
		if k == math.MaxInt64 {
			return false
		}
		sp.lo = max(sp.lo, k+1)
	case "<=":
		sp.hi = min(sp.hi, k)
	case "<":
		if k == math.MinInt64 {
			return false
		}
		sp.hi = min(sp.hi, k-1)
	case "==":
		sp.lo, sp.hi = max(sp.lo, k), min(sp.hi, k)
	default:
		return false
	}
	return sp.lo <= sp.hi
}

// planInputs is how a trial of a function whose parameters are of typeNames
// makes its inputs, given what hints its requires says. The error is a type
// with no generator.
func planInputs(typeNames []string, hints []Hint) (plan *inputPlan, whyNot string) {
	plan = &inputPlan{types: typeNames, gens: make([]Gen, len(typeNames))}
	for i, tn := range typeNames {
		g, ok := GenFor(tn)
		if !ok {
			return nil, "error: cannot generate a value of type " + tn
		}
		plan.gens[i] = g
	}
	scales := make([]*scale, len(typeNames))
	for i, tn := range typeNames {
		if sc, ok := scaleOf(tn); ok {
			scales[i] = sc
		} else if _, isList := listElem(tn); isList {
			scales[i] = lengthScale
		}
	}
	spans := make([]*span, len(typeNames))
	spanOf := func(i int) *span {
		if spans[i] == nil {
			spans[i] = &span{scales[i].min, scales[i].max}
		}
		return spans[i]
	}
	// broken are the parameters whose hints leave nothing: they are not
	// narrowed, and every input is dropped as before.
	broken := map[int]bool{}
	var orders []Hint
	for _, h := range hints {
		switch h.kind {
		case hintSolved:
			if len(h.solved) == len(typeNames) {
				plan.solved = append(plan.solved, h.solved)
			}
		case hintBound:
			if h.param < 0 || h.param >= len(typeNames) || scales[h.param] == nil || h.length != (scales[h.param] == lengthScale) {
				continue
			}
			k, ok := scales[h.param].key(h.value)
			if !ok {
				continue
			}
			if !spanOf(h.param).narrow(h.op, k) {
				broken[h.param] = true
			}
		case hintOrder:
			a, b := h.param, h.other
			if a < 0 || b < 0 || a >= len(typeNames) || b >= len(typeNames) || a == b ||
				typeNames[a] != typeNames[b] || scales[a] == nil || scales[a] == lengthScale || h.op != "<" && h.op != "<=" {
				continue
			}
			spanOf(a)
			spanOf(b)
			orders = append(orders, h)
		}
	}
	// What an order says of the ends of one range it says of the other: from
	// a < b, a is below the top of b's range and b above the bottom of a's.
	for range len(orders) + 1 {
		for _, o := range orders {
			step := int64(0)
			if o.op == "<" {
				step = 1
			}
			sa, sb := spans[o.param], spans[o.other]
			if sb.hi-step > sb.hi || sa.lo+step < sa.lo || !sa.narrow("<=", sb.hi-step) || !sb.narrow(">=", sa.lo+step) {
				broken[o.param], broken[o.other] = true, true
			}
		}
	}
	for _, o := range orders {
		if !broken[o.param] && !broken[o.other] {
			plan.orders = append(plan.orders, planOrder{a: o.param, b: o.other, strict: o.op == "<",
				sc: scales[o.param], spanA: *spans[o.param], spanB: *spans[o.other]})
		}
	}
	for i, sp := range spans {
		if sp == nil || broken[i] {
			continue
		}
		if scales[i] == lengthScale {
			if g, ok := narrowList(typeNames[i], plan.gens[i], *sp); ok {
				plan.gens[i] = g
			}
			continue
		}
		if g, ok := scales[i].narrowGen(plan.gens[i], *sp); ok {
			plan.gens[i] = g
		}
	}
	return plan, ""
}

// generate makes the i-th generated input, in the orders the plan puts its
// parameters in.
func (p *inputPlan) generate(r *rand.Rand, i int) []rt.Value {
	args := make([]rt.Value, len(p.gens))
	for j, g := range p.gens {
		// Each argument starts at its own edge, so the edge phase pairs
		// different edge values rather than the same one with itself.
		args[j] = g.Generate(r, i+j)
		if named != nil && j > 0 && p.types[j-1] == p.types[j] && r.IntN(4) == 0 {
			args[j] = like(r, args[j-1], args[j])
		}
	}
	// Swapping one pair can put another out of order: the pairs are gone over
	// until none is.
	for range len(p.orders) + 1 {
		swapped := false
		for _, o := range p.orders {
			ka, _ := o.sc.key(args[o.a])
			kb, _ := o.sc.key(args[o.b])
			if ka > kb {
				args[o.a], args[o.b] = args[o.b], args[o.a]
				ka, kb, swapped = kb, ka, true
			}
			if o.strict && ka == kb {
				// Two equal values are moved apart, one step, within their
				// ranges; when neither can move, the input is dropped. A
				// value moved can put an order gone over before out of
				// place, so it is a change as a swap is.
				switch {
				case kb < o.spanB.hi && o.sc.ok(kb+1):
					args[o.b] = o.sc.val(kb + 1)
					swapped = true
				case ka > o.spanA.lo && o.sc.ok(ka-1):
					args[o.a] = o.sc.val(ka - 1)
					swapped = true
				}
			}
		}
		if !swapped {
			break
		}
	}
	return args
}

// ok reports whether k is a value of the scale.
func (sc *scale) ok(k int64) bool { return sc.valid == nil || sc.valid(k) }

// validIn is k if it is a value, or else the value in sp nearest above it, or
// else the nearest below it; false when sp holds no value near it. Only a Rune
// has keys that are no values, the surrogates, which are one run of keys.
func (sc *scale) validIn(k int64, sp span) (int64, bool) {
	if sc.ok(k) {
		return k, true
	}
	for up := k; up <= sp.hi && up-k <= 0x800; up++ {
		if sc.ok(up) {
			return up, true
		}
	}
	for down := k; down >= sp.lo && k-down <= 0x800; down-- {
		if sc.ok(down) {
			return down, true
		}
	}
	return 0, false
}

// narrowGen is base narrowed to the values in sp: its edges are the type's
// edges that are in sp and the ends of sp, a random value is drawn from sp,
// and shrinking heads for the value of sp nearest home. false when sp is the
// whole of the type, which needs no narrowing, or holds no value.
func (sc *scale) narrowGen(base Gen, sp span) (Gen, bool) {
	if sp.lo <= sc.min && sp.hi >= sc.max {
		return Gen{}, false
	}
	sp.lo, sp.hi = max(sp.lo, sc.min), min(sp.hi, sc.max)
	if sp.lo > sp.hi {
		return Gen{}, false
	}
	c, ok := sc.validIn(min(max(sc.home, sp.lo), sp.hi), sp)
	if !ok {
		return Gen{}, false
	}
	in := func(k int64) bool { return k >= sp.lo && k <= sp.hi && sc.ok(k) }
	var edges []int64
	seen := map[int64]bool{}
	add := func(k int64) {
		if in(k) && !seen[k] {
			seen[k] = true
			edges = append(edges, k)
		}
	}
	for _, k := range sc.edges {
		add(k)
	}
	add(sp.lo)
	add(sp.hi)
	if sp.lo < sp.hi {
		add(sp.lo + 1)
		add(sp.hi - 1)
	}
	return Gen{
		Name: base.Name,
		Generate: func(r *rand.Rand, i int) rt.Value {
			if k, ok := pick(edges, i); ok {
				return sc.val(k)
			}
			if named != nil && r.IntN(2) == 0 {
				// The generator of the whole type knows the values of the run.
				v := base.Generate(r, edgeSkip)
				if k, ok := sc.key(v); ok && in(k) {
					return v
				}
			}
			k := min(max(sc.draw(r, sp.lo, sp.hi, c), sp.lo), sp.hi)
			if v, ok := sc.validIn(k, sp); ok {
				k = v
			} else {
				k = c
			}
			return sc.val(k)
		},
		Shrink: func(v rt.Value) []rt.Value {
			k, ok := sc.key(v)
			if !ok || k == c {
				return nil
			}
			out := []rt.Value{sc.val(c)}
			for _, cand := range base.Shrink(v) {
				if ck, ok := sc.key(cand); ok && ck != c && in(ck) {
					out = append(out, cand)
				}
			}
			return out
		},
	}, true
}

// drawKey draws a key in [lo, hi]: half the time one within 100 of c, as the
// generators draw small numbers, and half the time anywhere in the range.
func drawKey(r *rand.Rand, lo, hi, c int64) int64 {
	if r.IntN(2) == 0 {
		a, b := lo, hi
		if uint64(c)-uint64(lo) > 100 {
			a = c - 100
		}
		if uint64(hi)-uint64(c) > 100 {
			b = c + 100
		}
		return int64(uint64(a) + r.Uint64N(uint64(b)-uint64(a)+1))
	}
	width := uint64(hi) - uint64(lo)
	if width == math.MaxUint64 {
		return int64(r.Uint64())
	}
	return int64(uint64(lo) + r.Uint64N(width+1))
}

// drawFloat draws the key of a float in [lo, hi], as FloatGen draws floats:
// half the time one within 100 of c, a tenth apart, and half the time one
// within 1e9 of it; in a range narrower than 200, anywhere in it.
func drawFloat(r *rand.Rand, lo, hi, c int64) int64 {
	lf, hf, cf := keyFloat(lo), keyFloat(hi), keyFloat(c)
	var f float64
	switch {
	case hf-lf <= 200:
		f = lf + r.Float64()*(hf-lf)
	case r.IntN(2) == 0:
		f = cf + float64(r.IntN(2001)-1000)/10
	default:
		a, b := max(lf, cf-1e9), min(hf, cf+1e9)
		f = a + r.Float64()*(b-a)
	}
	return floatKey(f)
}

// narrowList is the generator of a list type whose length is bounded to sp:
// the length is drawn from sp, up to MaxLen past its bottom, the first two
// are its shortest, and shrinking keeps the length in sp. false when sp needs
// no narrowing, or asks for a list longer than maxNarrowLen.
func narrowList(typeName string, base Gen, sp span) (Gen, bool) {
	if sp.lo <= 0 && sp.hi >= MaxLen || sp.lo > maxNarrowLen {
		return Gen{}, false
	}
	elemName, _ := listElem(typeName)
	elem, ok := GenFor(elemName)
	if !ok {
		return Gen{}, false
	}
	lo := max(sp.lo, 0)
	hi := min(sp.hi, lo+MaxLen)
	return Gen{
		Name: base.Name,
		Generate: func(r *rand.Rand, i int) rt.Value {
			n := lo + r.Int64N(hi-lo+1)
			switch i {
			case 0:
				n = lo
			case 1:
				n = min(lo+1, hi)
			}
			items := make([]rt.Value, n)
			for j := range items {
				idx := edgeSkip
				if i >= 2 && i < 2+edgeListWindow {
					idx = i - 2 + j
				}
				items[j] = elem.Generate(r, idx)
			}
			return rt.NewList(items...)
		},
		Shrink: func(v rt.Value) []rt.Value {
			var out []rt.Value
			for _, cand := range base.Shrink(v) {
				if l, ok := cand.(*rt.List); ok && int64(len(l.Items)) >= sp.lo && int64(len(l.Items)) <= sp.hi {
					out = append(out, cand)
				}
			}
			return out
		},
	}, true
}
