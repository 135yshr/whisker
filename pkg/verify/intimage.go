package verify

import (
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
)

// The integer image of a script states its question with each bit vector
// read as the integer it stands for, signed: a variable of n bits is a new
// integer variable between -2^(n-1) and 2^(n-1), and each operation on bit
// vectors is the integer it computes, wrapped where it wraps. The time model
// (timelib.go) computes on integers, and a Go function computes on bit
// vectors: where one hands a number to the other, the solver has to relate
// the two, which it does by the bits, and seldom in time. In the image the
// two are one.
//
// The image keeps every line of the script, and adds an integer twin of each
// definition that holds a bit vector, so what cannot be read as integers is
// asked as it was. It is a question that holds whenever the script's does:
// a model of the script, with each integer variable the signed value of its
// bit vector, is a model of the image, as each twin is then the value of what
// it stands for. So the image unsat is the script unsat, and only that answer
// of the image is taken (see askIn); a model of it need not be one of the
// script.

// imageTwin is the suffix of the twin of a symbol.
const imageTwin = "!i"

// intImageWanted reports whether script is one an integer image is asked of:
// one with the time model, or one that takes the length of a string, which is
// an integer to z3 and an Int of 64 bits to the program.
func intImageWanted(script string) bool {
	// readSexps reads a symbol quoted with bars without them, which the
	// image could not write back.
	mixes := hasTimes(script) || strings.Contains(script, "((_ int2bv 64) (str.len ")
	return mixes && !strings.Contains(script, "|")
}

// hasTimes reports whether script has the time model.
func hasTimes(script string) bool {
	return strings.Contains(script, "(declare-datatypes ((GoTime 0))")
}

// lengthShares is in how many parts the steps are split of which the image of
// a script about the length of a string, and not about times, has one. It
// settles few of them late: with all the steps it took a core for minutes, and
// was waited for, where the script itself was not decided. Half is what proofs
// about the trim of strings joined take (TestVerifyProvesTheLengthOfAString).
const lengthShares = 2

// imageLimit is what the image of script is given, of the limit of script. A
// limit that is a share already is small, and is not split again.
func imageLimit(script string, limit Limit) Limit {
	if hasTimes(script) || limit.part > 1 {
		return limit
	}
	return limit.Share(lengthShares)
}

// imageSort is a sort of the script: a bit vector of bits, Int, Bool,
// String, or another, by its text.
type imageSort struct {
	bits int
	text string
}

func (s imageSort) isBV() bool { return s.bits > 0 }

// intImage is the integer image of script, or "" when it has no bit vector
// it could read.
type intImage struct {
	sorts map[string]imageSort // the sort of each constant and definition
	funs  map[string]imageSort // the result of each function, constructor and selector
	twins map[string]string    // the twin of each symbol that has one
	wraps map[int]bool         // the widths wrap! is declared for
	out   strings.Builder
}

func intImageOf(script string) string {
	im := &intImage{sorts: map[string]imageSort{}, funs: map[string]imageSort{}, twins: map[string]string{}, wraps: map[int]bool{}}
	changed := false
	for line := range strings.SplitSeq(script, "\n") {
		body, mark := splitComment(line)
		if strings.TrimSpace(body) == "" {
			im.out.WriteString(line + "\n")
			continue
		}
		tops := readSexps(body)
		if len(tops) != 1 || tops[0].isAtom() || len(tops[0].list) == 0 {
			im.out.WriteString(line + "\n")
			continue
		}
		if im.command(tops[0], line, mark) {
			changed = true
		}
	}
	if !changed {
		return ""
	}
	var decls strings.Builder
	for _, w := range slices.Sorted(maps.Keys(im.wraps)) {
		fmt.Fprintf(&decls, "(declare-fun wrap!%d (Int) Int)\n", w)
	}
	// After the options and the logic, which come first.
	out := im.out.String()
	at := 0
	for {
		i := strings.Index(out[at:], "(set-")
		if i < 0 || strings.TrimSpace(stripComments(out[at:at+i])) != "" {
			break
		}
		at += i + strings.Index(out[at+i:], "\n") + 1
	}
	return out[:at] + decls.String() + out[at:]
}

// splitComment cuts a line at a comment outside a string literal.
func splitComment(line string) (body, mark string) {
	in := false
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"':
			in = !in
		case ';':
			if !in {
				return line[:i], line[i:]
			}
		}
	}
	return line, ""
}

// command writes one command of the script and what it adds, and reports
// whether it added anything.
func (im *intImage) command(c sexp, line, mark string) bool {
	head := c.list[0].atom
	switch head {
	case "declare-const":
		if len(c.list) != 3 {
			break
		}
		s := sortOfText(c.list[2])
		im.sorts[c.list[1].atom] = s
		im.out.WriteString(line + "\n")
		if !s.isBV() {
			return false
		}
		twin := c.list[1].atom + imageTwin
		im.twins[c.list[1].atom] = twin
		lo, hi := new(big.Int).Lsh(big.NewInt(1), uint(s.bits-1)), new(big.Int).Lsh(big.NewInt(1), uint(s.bits-1))
		fmt.Fprintf(&im.out, "(declare-const %s Int)\n(assert (and (<= (- %s) %s) (< %s %s)))\n", twin, lo, twin, twin, hi)
		return true
	case "define-fun":
		if len(c.list) != 5 {
			break
		}
		name, params, s := c.list[1].atom, c.list[2], sortOfText(c.list[3])
		im.out.WriteString(line + "\n")
		if len(params.list) > 0 {
			im.funs[name] = s
			return false
		}
		im.sorts[name] = s
		var body string
		if s.isBV() {
			body = im.toInt(c.list[4], s.bits, nil)
		} else {
			body = im.keep(c.list[4], nil)
		}
		if !s.isBV() && body == sexpText(c.list[4]) {
			return false
		}
		twin := name + imageTwin
		im.twins[name] = twin
		ts := sexpText(c.list[3])
		if s.isBV() {
			ts = "Int"
		}
		fmt.Fprintf(&im.out, "(define-fun %s () %s %s)\n", twin, ts, body)
		return true
	case "declare-fun":
		if len(c.list) == 4 {
			im.funs[c.list[1].atom] = sortOfText(c.list[3])
		}
	case "define-fun-rec":
		if len(c.list) == 5 {
			im.funs[c.list[1].atom] = sortOfText(c.list[3])
		}
	case "declare-datatypes":
		im.datatypes(c)
	case "assert":
		if len(c.list) != 2 {
			break
		}
		a := im.keep(c.list[1], nil)
		if a == sexpText(c.list[1]) {
			break
		}
		// The reading takes the place of the assertion: it says as much,
		// and without the bits the solver is slow to relate to integers.
		if mark != "" {
			mark = " " + mark
		}
		fmt.Fprintf(&im.out, "(assert %s)%s\n", a, mark)
		return true
	case "get-value", "get-model":
		return false
	}
	im.out.WriteString(line + "\n")
	return false
}

// datatypes notes the constructors and selectors of a declaration.
func (im *intImage) datatypes(c sexp) {
	if len(c.list) != 3 {
		return
	}
	for i, d := range c.list[1].list {
		if d.isAtom() || len(d.list) == 0 || i >= len(c.list[2].list) {
			continue
		}
		dt := imageSort{text: d.list[0].atom}
		ctors := c.list[2].list[i]
		if len(ctors.list) == 3 && ctors.list[0].atom == "par" {
			// A datatype with parameters: its sort is not a symbol, and
			// is left unknown.
			dt, ctors = imageSort{}, ctors.list[2]
		}
		for _, ctor := range ctors.list {
			if ctor.isAtom() {
				im.funs[ctor.atom] = dt
				continue
			}
			if len(ctor.list) == 0 {
				continue
			}
			im.funs[ctor.list[0].atom] = dt
			for _, f := range ctor.list[1:] {
				if !f.isAtom() && len(f.list) == 2 {
					im.funs[f.list[0].atom] = sortOfText(f.list[1])
				}
			}
		}
	}
}

// sortOfText reads a sort.
func sortOfText(s sexp) imageSort {
	if !s.isAtom() && len(s.list) == 3 && s.list[0].atom == "_" && s.list[1].atom == "BitVec" {
		if n, err := strconv.Atoi(s.list[2].atom); err == nil {
			return imageSort{bits: n}
		}
	}
	return imageSort{text: sexpText(s)}
}

// sexpText writes an S-expression back.
func sexpText(e sexp) string {
	if e.isAtom() {
		return e.atom
	}
	parts := make([]string, len(e.list))
	for i, el := range e.list {
		parts[i] = sexpText(el)
	}
	return "(" + strings.Join(parts, " ") + ")"
}

// scope is what let binds: the sort of each name, and the twin of each that
// has one.
type scope2 struct {
	sorts map[string]imageSort
	twins map[string]string
	up    *scope2
}

func (sc *scope2) lookup(name string) (imageSort, string, bool) {
	for s := sc; s != nil; s = s.up {
		if srt, ok := s.sorts[name]; ok {
			return srt, s.twins[name], true
		}
	}
	return imageSort{}, "", false
}

// sortOf is the sort of e, or the zero sort where it is not known.
func (im *intImage) sortOf(e sexp, sc *scope2) imageSort {
	if e.isAtom() {
		a := e.atom
		switch {
		case a == "true" || a == "false":
			return imageSort{text: "Bool"}
		case strings.HasPrefix(a, `"`):
			return imageSort{text: "String"}
		case isDigits(a):
			return imageSort{text: "Int"}
		}
		if s, _, ok := sc.lookup(a); ok {
			return s
		}
		if s, ok := im.sorts[a]; ok {
			return s
		}
		if s, ok := im.funs[a]; ok {
			return s
		}
		return imageSort{}
	}
	if len(e.list) == 0 {
		return imageSort{}
	}
	h := e.list[0]
	if !h.isAtom() {
		// (_ bvN w), and indexed functions applied.
		if len(h.list) >= 2 && h.list[0].atom == "_" {
			switch h.list[1].atom {
			case "extract":
				hi, _ := strconv.Atoi(h.list[2].atom)
				lo, _ := strconv.Atoi(h.list[3].atom)
				return imageSort{bits: hi - lo + 1}
			case "zero_extend", "sign_extend":
				k, _ := strconv.Atoi(h.list[2].atom)
				if a := im.sortOf(e.list[1], sc); a.isBV() {
					return imageSort{bits: a.bits + k}
				}
			case "int2bv":
				k, _ := strconv.Atoi(h.list[2].atom)
				return imageSort{bits: k}
			case "is":
				return imageSort{text: "Bool"}
			}
		}
		return imageSort{}
	}
	switch h.atom {
	case "_":
		if len(e.list) == 3 && strings.HasPrefix(e.list[1].atom, "bv") {
			n, _ := strconv.Atoi(e.list[2].atom)
			return imageSort{bits: n}
		}
		return imageSort{}
	case "bvadd", "bvsub", "bvmul", "bvneg", "bvsdiv", "bvsrem", "bvsmod", "bvudiv", "bvurem",
		"bvand", "bvor", "bvxor", "bvnot", "bvshl", "bvlshr", "bvashr":
		return im.sortOf(e.list[1], sc)
	case "concat":
		a, b := im.sortOf(e.list[1], sc), im.sortOf(e.list[2], sc)
		if a.isBV() && b.isBV() {
			return imageSort{bits: a.bits + b.bits}
		}
		return imageSort{}
	case "bvslt", "bvsle", "bvsgt", "bvsge", "bvult", "bvule", "bvugt", "bvuge", "=", "distinct",
		"and", "or", "not", "=>", "xor", "<", "<=", ">", ">=", "str.contains", "str.prefixof",
		"str.suffixof", "str.<", "str.<=", "str.in_re", "forall", "exists", "bvsdivo", "bvsaddo", "bvssubo", "bvsmulo", "bvumulo", "bvuaddo":
		return imageSort{text: "Bool"}
	case "+", "-", "*", "div", "mod", "abs", "bv2nat", "str.len", "str.to_code", "str.to_int", "str.indexof":
		return imageSort{text: "Int"}
	case "str.++", "str.at", "str.substr", "str.replace", "str.replace_all", "str.from_int", "str.from_code":
		return imageSort{text: "String"}
	case "ite":
		if s := im.sortOf(e.list[2], sc); s.isBV() || s.text != "" {
			return s
		}
		return im.sortOf(e.list[3], sc)
	case "let":
		return im.sortOf(e.list[2], im.letScope(e.list[1], sc))
	}
	if s, ok := im.funs[h.atom]; ok {
		return s
	}
	return imageSort{}
}

// letScope is the scope of the bindings of a let, with no twins: for sorts.
func (im *intImage) letScope(binds sexp, sc *scope2) *scope2 {
	in := &scope2{sorts: map[string]imageSort{}, twins: map[string]string{}, up: sc}
	for _, b := range binds.list {
		if !b.isAtom() && len(b.list) == 2 {
			in.sorts[b.list[0].atom] = im.sortOf(b.list[1], sc)
		}
	}
	return in
}

// keep writes e, of a sort that is not a bit vector, with what in it is
// read as integers where it can be: the same value.
func (im *intImage) keep(e sexp, sc *scope2) string {
	if e.isAtom() {
		if _, twin, ok := sc.lookup(e.atom); ok {
			if twin != "" && !im.sortOf(e, sc).isBV() {
				return twin
			}
			return e.atom
		}
		if twin, ok := im.twins[e.atom]; ok && !im.sorts[e.atom].isBV() {
			return twin
		}
		return e.atom
	}
	if len(e.list) == 0 || !e.list[0].isAtom() {
		return im.apply(e, sc)
	}
	switch h := e.list[0].atom; h {
	case "forall", "exists", "_", "as":
		return sexpText(e)
	case "let":
		return im.let(e, sc, func(body sexp, in *scope2) string { return im.keep(body, in) })
	case "bvslt", "bvsle", "bvsgt", "bvsge", "bvult", "bvule", "bvugt", "bvuge":
		w := im.sortOf(e.list[1], sc).bits
		if w == 0 || len(e.list) != 3 {
			return sexpText(e)
		}
		a, b := im.toInt(e.list[1], w, sc), im.toInt(e.list[2], w, sc)
		if h[2] == 'u' {
			a, b = unsignedOf(a, w), unsignedOf(b, w)
		}
		op := map[string]string{"lt": "<", "le": "<=", "gt": ">", "ge": ">="}[h[3:]]
		return fmt.Sprintf("(%s %s %s)", op, a, b)
	case "=", "distinct":
		if w := im.sortOf(e.list[1], sc).bits; w > 0 {
			parts := []string{h}
			for _, a := range e.list[1:] {
				parts = append(parts, im.toInt(a, w, sc))
			}
			return "(" + strings.Join(parts, " ") + ")"
		}
	case "bvsaddo", "bvssubo", "bvsmulo", "bvuaddo", "bvusubo", "bvumulo", "bvsdivo", "bvnego":
		if r, ok := im.overflow(e, sc); ok {
			return r
		}
		return sexpText(e)
	case "bv2nat":
		if w := im.sortOf(e.list[1], sc).bits; w > 0 && len(e.list) == 2 {
			return unsignedOf(im.toInt(e.list[1], w, sc), w)
		}
		return sexpText(e)
	}
	return im.apply(e, sc)
}

// apply writes an application whose arguments are kept, a bit vector as it
// was.
func (im *intImage) apply(e sexp, sc *scope2) string {
	parts := make([]string, len(e.list))
	for i, a := range e.list {
		if i == 0 || im.sortOf(a, sc).isBV() {
			parts[i] = sexpText(a)
			continue
		}
		parts[i] = im.keep(a, sc)
	}
	return "(" + strings.Join(parts, " ") + ")"
}

// let writes a let, binding the twin of each bit vector beside it.
func (im *intImage) let(e sexp, sc *scope2, body func(sexp, *scope2) string) string {
	if len(e.list) != 3 {
		return sexpText(e)
	}
	in := &scope2{sorts: map[string]imageSort{}, twins: map[string]string{}, up: sc}
	var binds []string
	for _, b := range e.list[1].list {
		if b.isAtom() || len(b.list) != 2 {
			return sexpText(e)
		}
		name := b.list[0].atom
		s := im.sortOf(b.list[1], sc)
		in.sorts[name] = s
		if s.isBV() {
			binds = append(binds, fmt.Sprintf("(%s %s)", name, sexpText(b.list[1])))
			twin := name + imageTwin
			in.twins[name] = twin
			binds = append(binds, fmt.Sprintf("(%s %s)", twin, im.toInt(b.list[1], s.bits, sc)))
			continue
		}
		binds = append(binds, fmt.Sprintf("(%s %s)", name, im.keep(b.list[1], sc)))
	}
	return fmt.Sprintf("(let (%s) %s)", strings.Join(binds, " "), body(e.list[2], in))
}

// pow2 is 2^n.
func pow2(n int) *big.Int { return new(big.Int).Lsh(big.NewInt(1), uint(n)) }

// wrapped is x, an integer, as the signed value of its low w bits: itself
// where it is in range, and else what wrap!w, undefined, says. The image
// then holds of fewer integers than the script, but of every one the script
// does, as wrap!w may be the wrapping: the solver, which weighs a remainder
// in each such term, seldom answers in time where one is, and a theorem
// that rests on how a number wraps is left to the script itself.
func (im *intImage) wrapped(x string, w int) string {
	im.wraps[w] = true
	h := pow2(w - 1)
	return fmt.Sprintf("(let ((x!w %s)) (ite (and (<= (- %s) x!w) (< x!w %s)) x!w (wrap!%d x!w)))", x, h, h, w)
}

// wrappedOnce is wrapped for an x within 2^w of the range, as a sum or a
// difference is: one step either way, which the solver weighs as it does not
// a remainder.
func wrappedOnce(x string, w int) string {
	h, f := pow2(w-1), pow2(w)
	return fmt.Sprintf("(let ((x!w %s)) (ite (< x!w (- %s)) (+ x!w %s) (ite (>= x!w %s) (- x!w %s) x!w)))", x, h, f, h, f)
}

// unsignedOf is the unsigned value of the w bits whose signed value is x.
func unsignedOf(x string, w int) string {
	return fmt.Sprintf("(let ((x!u %s)) (ite (< x!u 0) (+ x!u %s) x!u))", x, pow2(w))
}

// signedOf is the signed value of the w bits whose unsigned value is x.
func signedOf(x string, w int) string {
	return fmt.Sprintf("(let ((x!s %s)) (ite (>= x!s %s) (- x!s %s) x!s))", x, pow2(w-1), pow2(w))
}

// signedLeaf is the signed value of the bit vector e, of w bits, read by
// its bits: what cannot be read otherwise.
func signedLeaf(e string, w int) string {
	return signedOf("(bv2nat "+e+")", w)
}

// constOf is the signed value of e, a bit-vector constant of w bits, if it
// is one.
func constOf(e sexp, w int) (*big.Int, bool) {
	if e.isAtom() || len(e.list) != 3 || e.list[0].atom != "_" || !strings.HasPrefix(e.list[1].atom, "bv") {
		return nil, false
	}
	n, ok := new(big.Int).SetString(strings.TrimPrefix(e.list[1].atom, "bv"), 10)
	if !ok {
		return nil, false
	}
	if n.Cmp(pow2(w-1)) >= 0 {
		n.Sub(n, pow2(w))
	}
	return n, true
}

func intLit(n *big.Int) string {
	if n.Sign() < 0 {
		return "(- " + new(big.Int).Neg(n).String() + ")"
	}
	return n.String()
}

// toInt is the signed value of e, a bit vector of w bits, as an integer.
func (im *intImage) toInt(e sexp, w int, sc *scope2) string {
	if n, ok := constOf(e, w); ok {
		return intLit(n)
	}
	if e.isAtom() {
		if s, twin, ok := sc.lookup(e.atom); ok {
			if twin != "" && s.bits == w {
				return twin
			}
			return signedLeaf(e.atom, w)
		}
		if twin, ok := im.twins[e.atom]; ok && im.sorts[e.atom].bits == w {
			return twin
		}
		return signedLeaf(e.atom, w)
	}
	leaf := func() string { return signedLeaf(sexpText(e), w) }
	if len(e.list) == 0 {
		return leaf()
	}
	if h := e.list[0]; !h.isAtom() {
		if len(h.list) < 3 || h.list[0].atom != "_" || len(e.list) != 2 {
			return leaf()
		}
		k, _ := strconv.Atoi(h.list[2].atom)
		switch h.list[1].atom {
		case "int2bv":
			if k != w {
				return leaf()
			}
			return im.wrapped(im.keep(e.list[1], sc), w)
		case "sign_extend":
			if v := im.sortOf(e.list[1], sc).bits; v > 0 && v+k == w {
				return im.toInt(e.list[1], v, sc)
			}
		case "zero_extend":
			if v := im.sortOf(e.list[1], sc).bits; v > 0 && v+k == w && k > 0 {
				return unsignedOf(im.toInt(e.list[1], v, sc), v)
			}
		case "extract":
			lo, _ := strconv.Atoi(h.list[3].atom)
			if v := im.sortOf(e.list[1], sc).bits; v > 0 && k-lo+1 == w {
				u := unsignedOf(im.toInt(e.list[1], v, sc), v)
				return signedOf(fmt.Sprintf("(mod (div %s %s) %s)", u, pow2(lo), pow2(w)), w)
			}
		}
		return leaf()
	}
	args := e.list[1:]
	arg := func(i int) string { return im.toInt(args[i], w, sc) }
	switch e.list[0].atom {
	case "bvadd", "bvmul":
		if len(args) < 2 {
			return leaf()
		}
		op, wrap := "+", wrappedOnce
		if e.list[0].atom == "bvmul" {
			op, wrap = "*", im.wrapped
		}
		acc := arg(0)
		for i := 1; i < len(args); i++ {
			acc = wrap(fmt.Sprintf("(%s %s %s)", op, acc, arg(i)), w)
		}
		return acc
	case "bvsub":
		if len(args) != 2 {
			return leaf()
		}
		return wrappedOnce(fmt.Sprintf("(- %s %s)", arg(0), arg(1)), w)
	case "bvneg":
		if len(args) != 1 {
			return leaf()
		}
		return wrappedOnce(fmt.Sprintf("(- %s)", arg(0)), w)
	case "bvsdiv", "bvsrem":
		if len(args) != 2 {
			return leaf()
		}
		c, ok := constOf(args[1], w)
		if !ok || c.Sign() == 0 {
			return leaf()
		}
		a := arg(0)
		abs := new(big.Int).Abs(c).String()
		// Truncation, by the magnitude of the divisor: floor, and one
		// more where a negative a is not a multiple of it.
		frac := fmt.Sprintf("(and (< x!d 0) (distinct (mod x!d %s) 0))", abs)
		if e.list[0].atom == "bvsrem" {
			// The remainder has the sign of a, whatever the divisor's.
			return fmt.Sprintf("(let ((x!d %s)) (- (mod x!d %s) (ite %s %s 0)))", a, abs, frac, abs)
		}
		q := fmt.Sprintf("(+ (div x!d %s) (ite %s 1 0))", abs, frac)
		if c.Sign() < 0 {
			q = "(- " + q + ")"
		}
		return im.wrapped(fmt.Sprintf("(let ((x!d %s)) %s)", a, q), w)
	case "bvudiv", "bvurem":
		if len(args) != 2 {
			return leaf()
		}
		c, ok := constOf(args[1], w)
		if !ok || c.Sign() == 0 {
			return leaf()
		}
		cu := new(big.Int).Set(c)
		if cu.Sign() < 0 {
			cu.Add(cu, pow2(w))
		}
		op := map[string]string{"bvudiv": "div", "bvurem": "mod"}[e.list[0].atom]
		return signedOf(fmt.Sprintf("(%s %s %s)", op, unsignedOf(arg(0), w), cu), w)
	case "ite":
		if len(args) != 3 {
			return leaf()
		}
		return fmt.Sprintf("(ite %s %s %s)", im.keep(args[0], sc), arg(1), arg(2))
	case "let":
		return im.let(e, sc, func(body sexp, in *scope2) string { return im.toInt(body, w, in) })
	}
	return leaf()
}

// overflow reads a predicate that says an operation overflows: that what it
// computes on integers is out of the range of its bits.
func (im *intImage) overflow(e sexp, sc *scope2) (string, bool) {
	h := e.list[0].atom
	want := 3
	if h == "bvnego" {
		want = 2
	}
	if len(e.list) != want {
		return "", false
	}
	w := im.sortOf(e.list[1], sc).bits
	if w == 0 {
		return "", false
	}
	a := im.toInt(e.list[1], w, sc)
	if h == "bvnego" {
		return fmt.Sprintf("(= %s (- %s))", a, pow2(w-1)), true
	}
	b := im.toInt(e.list[2], w, sc)
	out := func(x string) string {
		return fmt.Sprintf("(let ((x!o %s)) (or (< x!o (- %s)) (>= x!o %s)))", x, pow2(w-1), pow2(w-1))
	}
	switch h {
	case "bvsaddo":
		return out(fmt.Sprintf("(+ %s %s)", a, b)), true
	case "bvssubo":
		return out(fmt.Sprintf("(- %s %s)", a, b)), true
	case "bvsmulo":
		return out(fmt.Sprintf("(* %s %s)", a, b)), true
	case "bvsdivo":
		return fmt.Sprintf("(and (= %s (- %s)) (= %s (- 1)))", a, pow2(w-1), b), true
	case "bvuaddo":
		return fmt.Sprintf("(>= (+ %s %s) %s)", unsignedOf(a, w), unsignedOf(b, w), pow2(w)), true
	case "bvusubo":
		return fmt.Sprintf("(< %s %s)", unsignedOf(a, w), unsignedOf(b, w)), true
	case "bvumulo":
		return fmt.Sprintf("(>= (* %s %s) %s)", unsignedOf(a, w), unsignedOf(b, w), pow2(w)), true
	}
	return "", false
}

// stripComments is text without its comment lines.
func stripComments(text string) string {
	var b strings.Builder
	for line := range strings.SplitSeq(text, "\n") {
		body, _ := splitComment(line)
		b.WriteString(body)
	}
	return b.String()
}
