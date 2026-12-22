package verify

import (
	"fmt"
	"strings"
	"sync"

	"github.com/135yshr/whisker/pkg/goreader"
)

// The model of encoding/json works on the bytes of the JSON as a list, JB, of
// numbers from 0 to 255: the solver goes over a list by induction where over
// a String it times out, and a function defined over a list unfolds only as
// far as the list is known. A Go string or []byte becomes such a list (j_of)
// where it is handed to the model, and the model's output becomes a String
// (j_str) where it is handed back.
//
// What is here is encoding/json's own code, written over such lists, function
// for function:
//
//   - the scanner (scanner.go), state for state, which says whether the bytes
//     are JSON and, when they are not, the message of the SyntaxError: j_scan
//     runs it over the bytes and answers "" or the message, as checkValid
//     does. Its states are numbered as jsonStates says;
//   - appendString (encode.go): j_esc writes the bytes of a string escaped;
//   - unquoteBytes (decode.go): j_uq reads a string literal back;
//   - strconv's ParseInt and ParseUint on a number's literal (j_pint,
//     j_puint), and the decimal digits Go writes of an integer (j_itoa);
//   - foldName (fold.go): j_fold;
//   - appendCompact and appendIndent (indent.go): j_compact and j_indent.
//
// Decoding (see jsondec.go) runs only on bytes the scanner took, as
// Unmarshal does, so what it reads of them it reads of JSON.

var (
	jsonLibOnce sync.Once
	jsonLibDefs []string
)

// jsonLibrary is the model's functions that do not depend on a type, in the
// order they are defined.
func jsonLibrary() []string {
	jsonLibOnce.Do(func() { jsonLibDefs = buildJSONLibrary() })
	return jsonLibDefs
}

// jsonDatatypes are the datatypes of the model.
var jsonDatatypes = []string{
	"(declare-datatypes ((JB 0)) (((jnil) (jcons (jhd Int) (jtl JB)))))",
	// A string read, or a token: whether it was, what, and the bytes after.
	"(declare-datatypes ((JP 0)) (((jp (jp_ok Bool) (jp_v JB) (jp_rest JB)))))",
	// A number parsed: whether it was, and which.
	"(declare-datatypes ((JN 0)) (((jn (jn_ok Bool) (jn_v Int)))))",
	// A value consumed: the bytes after it, and the message of the error, "" when there is none.
	"(declare-datatypes ((JV 0)) (((jv (jv_rest JB) (jv_err String)))))",
	// A value read again by WriteValue: what it is written as, the bytes
	// after it, and the message of the error, "" when there is none.
	"(declare-datatypes ((JW 0)) (((jw (jw_out JB) (jw_rest JB) (jw_err String)))))",
	// A value decoded into: the value, the bytes after it, and the first
	// error, a type error or one a method gives (nil while there is none).
	"(declare-datatypes ((JR 1)) ((par (X) ((jr (jr_v X) (jr_rest JB) (jr_sv GoError))))))",
	// A slice decoded into: its elements, whether it is nil, and the
	// elements its array holds past its length.
	"(declare-datatypes ((JL 1)) ((par (X) ((jl (jl_v X) (jl_nil Bool) (jl_tail X))))))",
}

func buildJSONLibrary() []string {
	var out []string
	def := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	// Bytes and strings.
	def("(define-fun-rec j_of ((s String)) JB (ite (= (str.len s) 0) jnil (jcons (str.to_code (str.at s 0)) (j_of (str.substr s 1 (- (str.len s) 1))))))")
	def("(define-fun-rec j_str ((l JB)) String (ite ((_ is jnil) l) \"\" (str.++ (str.from_code (jhd l)) (j_str (jtl l)))))")
	def("(define-fun-rec j_app ((a JB) (b JB)) JB (ite ((_ is jnil) a) b (jcons (jhd a) (j_app (jtl a) b))))")
	def("(define-fun-rec j_len ((l JB)) Int (ite ((_ is jnil) l) 0 (+ 1 (j_len (jtl l)))))")
	// The byte at k of l, -1 past its end.
	def("(define-fun j_b1 ((l JB)) Int (ite ((_ is jcons) l) (ite ((_ is jcons) (jtl l)) (jhd (jtl l)) (- 1)) (- 1)))")
	def("(define-fun j_b2 ((l JB)) Int (ite ((_ is jcons) l) (j_b1 (jtl l)) (- 1)))")
	def("(define-fun j_b3 ((l JB)) Int (ite ((_ is jcons) l) (j_b2 (jtl l)) (- 1)))")
	def("(define-fun j_drop ((l JB) (n Int)) JB (ite (= n 1) (jtl l) (ite (= n 2) (jtl (jtl l)) (ite (= n 3) (jtl (jtl (jtl l))) (jtl (jtl (jtl (jtl l))))))))")
	def("(define-fun j_isspace ((c Int)) Bool (or (= c 32) (= c 9) (= c 13) (= c 10)))")
	def("(define-fun j_isdigit ((c Int)) Bool (and (<= 48 c) (<= c 57)))")
	def("(define-fun j_ishex ((c Int)) Bool (or (j_isdigit c) (and (<= 97 c) (<= c 102)) (and (<= 65 c) (<= c 70))))")
	def("(define-fun j_hexv ((c Int)) Int (ite (j_isdigit c) (- c 48) (ite (<= 97 c) (- c 87) (- c 55))))")
	def("(define-fun j_hexd ((n Int)) Int (ite (< n 10) (+ 48 n) (+ 87 n)))")
	def("(define-fun j_cont ((c Int)) Bool (and (<= 128 c) (<= c 191)))")
	// utf8.DecodeRune: the rune of the bytes at the head of l, and how many
	// it takes; a byte that starts no valid encoding is U+FFFD of one.
	def(`(define-fun j_dsize ((l JB)) Int (let ((b0 (jhd l)) (b1 (j_b1 l)) (b2 (j_b2 l)) (b3 (j_b3 l)))
 (ite (< b0 128) 1
 (ite (and (<= 194 b0) (<= b0 223)) (ite (j_cont b1) 2 1)
 (ite (and (<= 224 b0) (<= b0 239))
  (ite (and (ite (= b0 224) (and (<= 160 b1) (<= b1 191)) (ite (= b0 237) (and (<= 128 b1) (<= b1 159)) (j_cont b1))) (j_cont b2)) 3 1)
 (ite (and (<= 240 b0) (<= b0 244))
  (ite (and (ite (= b0 240) (and (<= 144 b1) (<= b1 191)) (ite (= b0 244) (and (<= 128 b1) (<= b1 143)) (j_cont b1))) (j_cont b2) (j_cont b3)) 4 1)
 1))))))`)
	def(`(define-fun j_drune ((l JB)) Int (let ((b0 (jhd l)) (b1 (j_b1 l)) (b2 (j_b2 l)) (b3 (j_b3 l)) (n (j_dsize l)))
 (ite (< b0 128) b0 (ite (= n 1) 65533
 (ite (= n 2) (+ (* 64 (- b0 192)) (- b1 128))
 (ite (= n 3) (+ (* 4096 (- b0 224)) (* 64 (- b1 128)) (- b2 128))
 (+ (* 262144 (- b0 240)) (* 4096 (- b1 128)) (* 64 (- b2 128)) (- b3 128))))))))`)
	// utf8.EncodeRune of r, which is a code point that is no surrogate,
	// before k.
	def(`(define-fun j_enc ((r Int) (k JB)) JB
 (ite (< r 128) (jcons r k)
 (ite (< r 2048) (jcons (+ 192 (div r 64)) (jcons (+ 128 (mod r 64)) k))
 (ite (< r 65536) (jcons (+ 224 (div r 4096)) (jcons (+ 128 (mod (div r 64) 64)) (jcons (+ 128 (mod r 64)) k)))
 (jcons (+ 240 (div r 262144)) (jcons (+ 128 (mod (div r 4096) 64)) (jcons (+ 128 (mod (div r 64) 64)) (jcons (+ 128 (mod r 64)) k))))))))`)
	// Whether the bytes are valid UTF-8.
	def("(define-fun-rec j_utf8 ((l JB)) Bool (ite ((_ is jnil) l) true (and (not (and (= (j_dsize l) 1) (>= (jhd l) 128))) (j_utf8 (j_drop l (j_dsize l))))))")
	// Whether every element is a byte.
	def("(define-fun-rec j_bytes ((l JB)) Bool (ite ((_ is jnil) l) true (and (<= 0 (jhd l)) (<= (jhd l) 255) (j_bytes (jtl l)))))")
	// appendString: the bytes of l escaped, then k. Of ASCII, " and \ are
	// escaped, \b \f \n \r \t too, and the other controls, and with html
	// < > &, as \u00XX; a byte that starts no valid encoding is �, and
	// U+2028 and U+2029 are   and  .
	def(`(define-fun j_u00 ((b Int) (k JB)) JB (jcons 92 (jcons 117 (jcons 48 (jcons 48 (jcons (j_hexd (div b 16)) (jcons (j_hexd (mod b 16)) k)))))))`)
	def(`(define-fun-rec j_esc ((l JB) (html Bool) (k JB)) JB
 (ite ((_ is jnil) l) k
 (let ((b (jhd l)) (t (jtl l)))
 (ite (< b 128)
  (ite (or (= b 34) (= b 92)) (jcons 92 (jcons b (j_esc t html k)))
  (ite (= b 8) (jcons 92 (jcons 98 (j_esc t html k)))
  (ite (= b 12) (jcons 92 (jcons 102 (j_esc t html k)))
  (ite (= b 10) (jcons 92 (jcons 110 (j_esc t html k)))
  (ite (= b 13) (jcons 92 (jcons 114 (j_esc t html k)))
  (ite (= b 9) (jcons 92 (jcons 116 (j_esc t html k)))
  (ite (or (< b 32) (and html (or (= b 60) (= b 62) (= b 38)))) (j_u00 b (j_esc t html k))
  (jcons b (j_esc t html k)))))))))
 (let ((n (j_dsize l)) (r (j_drune l)))
 (ite (= n 1) (jcons 239 (jcons 191 (jcons 189 (j_esc t html k))))
 (ite (or (= r 8232) (= r 8233)) (jcons 92 (jcons 117 (jcons 50 (jcons 48 (jcons 50 (jcons (j_hexd (- r 8224)) (j_esc (j_drop l 3) html k)))))))
 (ite (= n 2) (jcons b (jcons (jhd t) (j_esc (jtl t) html k)))
 (ite (= n 3) (jcons b (jcons (jhd t) (jcons (jhd (jtl t)) (j_esc (jtl (jtl t)) html k))))
 (jcons b (jcons (jhd t) (jcons (jhd (jtl t)) (jcons (jhd (jtl (jtl t))) (j_esc (jtl (jtl (jtl t))) html k))))))))))))))`)
	// The decimal digits of n, which is not negative, then k; and of any
	// integer, with a minus sign.
	def("(define-fun-rec j_utoa ((n Int) (k JB)) JB (ite (< n 10) (jcons (+ 48 n) k) (j_utoa (div n 10) (jcons (+ 48 (mod n 10)) k))))")
	def("(define-fun-rec j_itoa ((n Int) (k JB)) JB (ite (< n 0) (jcons 45 (j_utoa (- n) k)) (j_utoa n k)))")
	// Skipping JSON's white space.
	def("(define-fun-rec j_ws ((l JB)) JB (ite (and ((_ is jcons) l) (j_isspace (jhd l))) (j_ws (jtl l)) l))")
	// getu4 of the four bytes after \u at the head of l (l is past the u),
	// -1 when they are not four hex digits.
	def(`(define-fun j_u4 ((l JB)) Int (let ((a (ite ((_ is jcons) l) (jhd l) (- 1))) (b (j_b1 l)) (c (j_b2 l)) (d (j_b3 l)))
 (ite (and (j_ishex a) (j_ishex b) (j_ishex c) (j_ishex d)) (+ (* 4096 (j_hexv a)) (* 256 (j_hexv b)) (* 16 (j_hexv c)) (j_hexv d)) (- 1))))`)
	def("(define-fun j_tl4 ((l JB)) JB (jtl (jtl (jtl (jtl l)))))")
	def("(define-fun j_has4 ((l JB)) Bool (and ((_ is jcons) l) ((_ is jcons) (jtl l)) ((_ is jcons) (jtl (jtl l))) ((_ is jcons) (j_tl4 (jcons 0 l)))))")
	// unquoteBytes: the string literal whose opening quote is just before l,
	// read: its bytes and what follows its closing quote, or not ok.
	def(`(define-fun jp_cons ((b Int) (r JP)) JP (jp (jp_ok r) (jcons b (jp_v r)) (jp_rest r)))`)
	def(`(define-fun jp_enc ((x Int) (r JP)) JP (jp (jp_ok r) (j_enc x (jp_v r)) (jp_rest r)))`)
	def(`(define-fun-rec j_uq ((l JB)) JP
 (ite ((_ is jnil) l) (jp false jnil jnil)
 (let ((c (jhd l)) (t (jtl l)))
 (ite (= c 34) (jp true jnil t)
 (ite (= c 92)
  (ite ((_ is jnil) t) (jp false jnil jnil)
  (let ((d (jhd t)) (u (jtl t)))
  (ite (or (= d 34) (= d 92) (= d 47)) (jp_cons d (j_uq u))
  (ite (= d 98) (jp_cons 8 (j_uq u))
  (ite (= d 102) (jp_cons 12 (j_uq u))
  (ite (= d 110) (jp_cons 10 (j_uq u))
  (ite (= d 114) (jp_cons 13 (j_uq u))
  (ite (= d 116) (jp_cons 9 (j_uq u))
  (ite (= d 117)
   (let ((rr (ite (j_has4 u) (j_u4 u) (- 1))))
   (ite (< rr 0) (jp false jnil jnil)
   (let ((v (j_tl4 u)))
   (ite (and (<= 55296 rr) (<= rr 57343))
    (let ((rr1 (ite (and ((_ is jcons) v) (= (jhd v) 92) ((_ is jcons) (jtl v)) (= (jhd (jtl v)) 117) (j_has4 (jtl (jtl v)))) (j_u4 (jtl (jtl v))) (- 1))))
    (ite (and (<= 55296 rr) (< rr 56320) (<= 56320 rr1) (< rr1 57344))
     (jp_enc (+ 65536 (* 1024 (- rr 55296)) (- rr1 56320)) (j_uq (j_tl4 (jtl (jtl v)))))
     (jp_enc 65533 (j_uq v))))
    (jp_enc rr (j_uq v))))))
  (jp false jnil jnil))))))))))
 (ite (< c 32) (jp false jnil jnil)
 (ite (< c 128) (jp_cons c (j_uq t))
 (let ((n (j_dsize l)))
 (jp_enc (j_drune l) (j_uq (j_drop l n)))))))))))`)
	// The literal of a number, or true, false or null, at the head of l, and
	// what follows it.
	def("(define-fun j_litc ((c Int)) Bool (or (j_isdigit c) (and (<= 97 c) (<= c 122)) (and (<= 65 c) (<= c 90)) (= c 43) (= c 45) (= c 46)))")
	def("(define-fun-rec j_tok ((l JB)) JP (ite (and ((_ is jcons) l) (j_litc (jhd l))) (jp_cons (jhd l) (j_tok (jtl l))) (jp true jnil l)))")
	// strconv's ParseUint and ParseInt, base 10, 64 bits, of the bytes: the
	// number, unbounded, and whether they are a number (the range is the
	// caller's).
	def("(define-fun-rec j_digits ((l JB) (acc Int)) JN (ite ((_ is jnil) l) (jn true acc) (ite (j_isdigit (jhd l)) (j_digits (jtl l) (+ (* 10 acc) (- (jhd l) 48))) (jn false 0))))")
	def("(define-fun j_puint ((l JB)) JN (ite ((_ is jnil) l) (jn false 0) (let ((r (j_digits l 0))) (jn (and (jn_ok r) (< (jn_v r) 18446744073709551616)) (jn_v r)))))")
	def(`(define-fun j_pint ((l JB)) JN (ite ((_ is jnil) l) (jn false 0)
 (let ((neg (= (jhd l) 45)) (sign (or (= (jhd l) 45) (= (jhd l) 43))))
 (let ((r (j_puint (ite sign (jtl l) l))))
 (ite (not (jn_ok r)) (jn false 0)
 (ite neg (jn (<= (jn_v r) 9223372036854775808) (- (jn_v r))) (jn (< (jn_v r) 9223372036854775808) (jn_v r))))))))`)
	// Skipping a value, which is JSON, at the head of l.
	def(`(define-fun-rec j_skn ((l JB) (d Int)) JB (ite ((_ is jnil) l) jnil
 (let ((c (jhd l)))
 (ite (= c 34) (j_skn (jp_rest (j_uq (jtl l))) d)
 (ite (or (= c 123) (= c 91)) (j_skn (jtl l) (+ d 1))
 (ite (or (= c 125) (= c 93)) (ite (= d 1) (jtl l) (j_skn (jtl l) (- d 1)))
 (j_skn (jtl l) d)))))))`)
	def(`(define-fun j_skip ((l JB)) JB (ite ((_ is jnil) l) jnil (let ((c (jhd l)))
 (ite (= c 34) (jp_rest (j_uq (jtl l))) (ite (or (= c 123) (= c 91)) (j_skn (jtl l) 1) (jp_rest (j_tok l)))))))`)
	// The values of an array from l, at one, skipped up to its ], and what
	// follows that.
	def(`(define-fun-rec j_skel ((l JB)) JB (ite ((_ is jnil) l) jnil (let ((nx (j_ws (j_skip l))))
 (ite (and ((_ is jcons) nx) (= (jhd nx) 44)) (j_skel (j_ws (jtl nx))) (ite ((_ is jcons) nx) (jtl nx) jnil)))))`)
	// foldName.
	def("(define-fun-rec j_foldr ((r Int)) Int %s)", foldRuneTerm()) // recursive: see jsonSyntaxDefs
	def(`(define-fun-rec j_fold ((l JB)) JB (ite ((_ is jnil) l) jnil
 (let ((c (jhd l)))
 (ite (< c 128) (jcons (ite (and (<= 97 c) (<= c 122)) (- c 32) c) (j_fold (jtl l)))
 (j_enc (j_foldr (j_drune l)) (j_fold (j_drop l (j_dsize l))))))))`)
	out = append(out, jsonSyntaxDefs()...)
	out = append(out, jsonDecodeDefs()...)
	return out
}

// foldRuneTerm is foldRune as a term of r: a search on r, by halves, among
// the runes it changes. Written as one rune after another, as a chain of
// 1486, the table took z3 three quarters of the time of an evaluation of a
// model to read, a third of a second each time, which a search eleven deep
// takes a few milliseconds of.
func foldRuneTerm() string {
	var pairs [][2]rune
	for r := rune(0x80); r <= 0x10FFFF; r++ {
		if f := goreader.FoldRune(r); f != r {
			pairs = append(pairs, [2]rune{r, f})
		}
	}
	var b strings.Builder
	foldSearch(&b, pairs)
	return b.String()
}

// foldSearch writes the term of r that is the rune pairs, in order, say r is
// folded to, and r for any other: the first half of them under r below the
// first rune of the rest, and the rest otherwise, down to a few compared one
// by one.
func foldSearch(b *strings.Builder, pairs [][2]rune) {
	if len(pairs) <= 4 {
		for _, p := range pairs {
			fmt.Fprintf(b, "(ite (= r %d) %d ", p[0], p[1])
		}
		b.WriteString("r")
		b.WriteString(strings.Repeat(")", len(pairs)))
		return
	}
	half := len(pairs) / 2
	fmt.Fprintf(b, "(ite (< r %d) ", pairs[half][0])
	foldSearch(b, pairs[:half])
	b.WriteByte(' ')
	foldSearch(b, pairs[half:])
	b.WriteByte(')')
}
