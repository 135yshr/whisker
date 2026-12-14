package verify

import (
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/runtime/rt"
)

// UTF-8 is taken apart and put together by functions of the solver's, defined
// as Go's []rune(s) and string(rs) are, which toRunes and runesToString are
// too (see rt.ToRunes):
//
//   - utf8_from_L s i is the runes of the string s from its byte i on, a list
//     of the sort L: the rune that starts at i, of the bytes it takes (u8_w,
//     1 to 4), then the runes after it. A byte that does not start a valid
//     encoding, an encoding cut short, an overlong one, or one of a surrogate
//     or of a number above U+10FFFF, is U+FFFD and takes one byte, as in Go.
//     The runes of s are utf8_from_L s 0.
//   - utf8_enc_L l is the UTF-8 of the runes of l, one after another: a rune
//     that is no code point (negative, a surrogate, above U+10FFFF) is
//     U+FFFD's three bytes.
//
// A byte is read with byte_at, as s[i] is (see gotypes.go): the solver does
// not see past str.at quickly enough to take a string apart rune by rune, and
// a model is read back as the bytes it gives (see bytemodel.go). u8_b is the
// byte at i as 9 bits, and 256 past the end, which no test of a byte here
// takes for one. The runes of a literal are written out.

// utf8Helpers are the functions that read one rune of a string and write one
// rune, defined once.
const utf8Helpers = `(define-fun u8_b ((s String) (i (_ BitVec 64))) (_ BitVec 9) (ite (bvult i ((_ int2bv 64) (str.len s))) ((_ zero_extend 1) (byte_at s i)) (_ bv256 9)))
(define-fun u8_in ((c (_ BitVec 9)) (lo (_ BitVec 9)) (hi (_ BitVec 9))) Bool (and (bvule lo c) (bvule c hi)))
(define-fun u8_cont ((c (_ BitVec 9))) Bool (u8_in c (_ bv128 9) (_ bv191 9)))
(define-fun u8_w ((s String) (i (_ BitVec 64))) (_ BitVec 64) (let ((b0 (u8_b s i)) (b1 (u8_b s (bvadd i (_ bv1 64)))) (b2 (u8_b s (bvadd i (_ bv2 64)))) (b3 (u8_b s (bvadd i (_ bv3 64))))) (ite (bvult b0 (_ bv128 9)) (_ bv1 64) (ite (and (u8_in b0 (_ bv194 9) (_ bv223 9)) (u8_cont b1)) (_ bv2 64) (ite (and (or (and (= b0 (_ bv224 9)) (u8_in b1 (_ bv160 9) (_ bv191 9))) (and (or (u8_in b0 (_ bv225 9) (_ bv236 9)) (u8_in b0 (_ bv238 9) (_ bv239 9))) (u8_cont b1)) (and (= b0 (_ bv237 9)) (u8_in b1 (_ bv128 9) (_ bv159 9)))) (u8_cont b2)) (_ bv3 64) (ite (and (or (and (= b0 (_ bv240 9)) (u8_in b1 (_ bv144 9) (_ bv191 9))) (and (u8_in b0 (_ bv241 9) (_ bv243 9)) (u8_cont b1)) (and (= b0 (_ bv244 9)) (u8_in b1 (_ bv128 9) (_ bv143 9)))) (u8_cont b2) (u8_cont b3)) (_ bv4 64) (_ bv1 64)))))))
(define-fun u8_r ((s String) (i (_ BitVec 64))) (_ BitVec 32) (let ((b0 ((_ zero_extend 23) (u8_b s i))) (b1 ((_ zero_extend 23) (u8_b s (bvadd i (_ bv1 64))))) (b2 ((_ zero_extend 23) (u8_b s (bvadd i (_ bv2 64))))) (b3 ((_ zero_extend 23) (u8_b s (bvadd i (_ bv3 64))))) (w (u8_w s i))) (ite (= w (_ bv1 64)) (ite (bvult b0 (_ bv128 32)) b0 (_ bv65533 32)) (ite (= w (_ bv2 64)) (bvor (bvshl (bvand b0 (_ bv31 32)) (_ bv6 32)) (bvand b1 (_ bv63 32))) (ite (= w (_ bv3 64)) (bvor (bvshl (bvand b0 (_ bv15 32)) (_ bv12 32)) (bvshl (bvand b1 (_ bv63 32)) (_ bv6 32)) (bvand b2 (_ bv63 32))) (bvor (bvshl (bvand b0 (_ bv7 32)) (_ bv18 32)) (bvshl (bvand b1 (_ bv63 32)) (_ bv12 32)) (bvshl (bvand b2 (_ bv63 32)) (_ bv6 32)) (bvand b3 (_ bv63 32))))))))
(define-fun u8_one ((r (_ BitVec 32))) String (let ((n (bv2nat r))) (ite (or (bvslt r #x00000000) (bvsgt r #x0010ffff) (and (bvsge r #x0000d800) (bvsle r #x0000dfff))) (str.++ (str.from_code 239) (str.from_code 191) (str.from_code 189)) (ite (< n 128) (str.from_code n) (ite (< n 2048) (str.++ (str.from_code (+ 192 (div n 64))) (str.from_code (+ 128 (mod n 64)))) (ite (< n 65536) (str.++ (str.from_code (+ 224 (div n 4096))) (str.from_code (+ 128 (mod (div n 64) 64))) (str.from_code (+ 128 (mod n 64)))) (str.++ (str.from_code (+ 240 (div n 262144))) (str.from_code (+ 128 (mod (div n 4096) 64))) (str.from_code (+ 128 (mod (div n 64) 64))) (str.from_code (+ 128 (mod n 64))))))))))`

// utf8Fun defines the helpers, and the decoder or the encoder of the list sort
// l, once, and answers its name.
func (t *translator) utf8Fun(l sort, decode bool) string {
	t.need(l)
	t.usesStrings = true
	if decode {
		t.declareByteAt()
	}
	if !t.declared["u8_helpers"] {
		t.declared["u8_helpers"] = true
		t.declareByteAt()
		t.funs = append(t.funs, utf8Helpers)
	}
	if decode {
		name := "utf8_from_" + l.smt()
		if !t.declared[name] {
			t.declared[name] = true
			t.funs = append(t.funs, fmt.Sprintf(
				"(define-fun-rec %s ((s String) (i (_ BitVec 64))) %s (ite (bvuge i ((_ int2bv 64) (str.len s))) %s (cons_%s (u8_r s i) (%s s (bvadd i (u8_w s i))))))",
				name, l.smt(), nilOf(l), l.smt(), name))
		}
		return name
	}
	name := "utf8_enc_" + l.smt()
	if !t.declared[name] {
		t.declared[name] = true
		t.funs = append(t.funs, fmt.Sprintf(
			"(define-fun-rec %s ((l %s)) String (ite %s \"\" (str.++ (u8_one %s) (%s %s))))",
			name, l.smt(), isNil(l, "l"), hd(l, "l"), name, tl(l, "l")))
	}
	return name
}

// runeRoot is a string str whose runes are term, a list of the sort list.
type runeRoot struct {
	str, term, fun string
	list           sort
}

// opaqueDecoding is the head of a model with the decoding of UTF-8 declared
// and not defined, when every string decoded is a parameter, x one of params,
// whose runes groundRunes states as Go decodes them: the solver unfolds its
// own decoding slowly, and over several inputs not at all (z3 5.5 gives up on
// its strings). That the decoding is Go's is checked on its own (see
// TestTheSolversUTF8IsGos); the comparison with Go checks the rest.
func opaqueDecoding(head string, roots []runeRoot, params []string) string {
	if len(roots) == 0 {
		return head
	}
	for _, r := range roots {
		if !slices.Contains(params, r.str) {
			return head
		}
	}
	lines := strings.SplitAfter(head, "\n")
	for i, l := range lines {
		for _, r := range roots {
			if strings.HasPrefix(l, "(define-fun-rec "+r.fun+" ") {
				lines[i] = fmt.Sprintf("(declare-fun %s (String (_ BitVec 64)) %s)\n", r.fun, r.list.smt())
			}
		}
	}
	return strings.Join(lines, "")
}

// groundRunes states the runes of each root that is x, a parameter of a
// comparison with Go whose value is v, as Go decodes them: the solver would
// otherwise decode them itself, which it does slowly once it is asked several
// inputs. Where the decoding is still defined, one of the solver's that is not
// Go's makes the input unsatisfiable, which is reported, never taken to agree;
// where it is opaque (see opaqueDecoding), that it is Go's rests on
// TestTheSolversUTF8IsGos.
func groundRunes(roots []runeRoot, x string, v rt.Value) string {
	str, ok := v.(*rt.String)
	if !ok {
		return ""
	}
	var b strings.Builder
	for _, r := range roots {
		if r.str != x {
			continue
		}
		rs := []rune(str.Val)
		term := nilOf(r.list)
		for i := len(rs) - 1; i >= 0; i-- {
			term = fmt.Sprintf("(cons_%s %s %s)", r.list.smt(), bvLit(int64(rs[i]), *r.list.elem), term)
		}
		fmt.Fprintf(&b, "(assert (= %s %s))\n", r.term, term)
	}
	return b.String()
}

// utf8Decode is the runes of the string x, a list of elem.
func (t *translator) utf8Decode(x val, elem sort) val {
	l := sort{elem: &elem}
	t.need(l)
	if lit, ok := readString(x.term); ok {
		rs := []rune(lit)
		term := nilOf(l)
		for i := len(rs) - 1; i >= 0; i-- {
			term = fmt.Sprintf("(cons_%s %s %s)", l.smt(), bvLit(int64(rs[i]), elem), term)
		}
		return val{term: term, sort: l}
	}
	name := t.utf8Fun(l, true)
	t.tieBytes(x.term)
	term := fmt.Sprintf("(%s %s %s)", name, x.term, bvLit(0, sort{bits: 64}))
	t.runeRoots = append(t.runeRoots, runeRoot{str: x.term, term: term, fun: name, list: l})
	// The bytes are tied to the string where the function is translated, as
	// toBytes's are: in a function given to map, filter or fold, that is not
	// each element it is applied to, so a model there is not checked
	// (bytesLoose).
	t.bytesTaken++
	// A rune takes at least one byte, so there are no more runes than bytes:
	// true of every string, by induction, which the solver does not do. It
	// bounds a length, and holds of the strings a run is given (boundMark).
	bound := fmt.Sprintf("(bvule (%s %s) ((_ int2bv 64) (str.len %s)))", t.lenFun(l), term, x.term)
	t.assumptions = append(t.assumptions, bound)
	if t.lenBounds == nil {
		t.lenBounds = map[string]bool{}
	}
	t.lenBounds[bound] = true
	return val{term: term, sort: l}
}

// utf8Encode is the UTF-8 of the runes of the list x.
func (t *translator) utf8Encode(x val) val {
	return val{term: fmt.Sprintf("(%s %s)", t.utf8Fun(x.sort, false), x.term), sort: stringSort}
}

// toRunes translates toRunes(s): the runes of s, as Go's []rune(s) has them.
// Of a literal, they are written out.
func (t *translator) toRunes(e *ast.CallExpr, shown ast.Expr, env scope) (val, error) {
	if len(e.Args) != 1 {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	a, err := t.expr(e.Args[0], env, nil)
	if err != nil {
		return val{}, err
	}
	if !a.sort.isStr {
		return val{}, unsup("toRunes of something that is not a string (%s) is not supported", ast.ExprString(shown))
	}
	return t.utf8Decode(a, runeSort), nil
}

// runesToString translates runesToString(cs): the UTF-8 of the runes, as Go's
// string(cs) writes it.
func (t *translator) runesToString(e *ast.CallExpr, shown ast.Expr, env scope) (val, error) {
	if len(e.Args) != 1 {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	a, err := t.expr(e.Args[0], env, nil)
	if err != nil {
		return val{}, err
	}
	if !a.sort.isList() || !a.sort.elem.isRune {
		return val{}, unsup("runesToString of something that is not a list of runes (%s) is not supported", ast.ExprString(shown))
	}
	return t.utf8Encode(a), nil
}
