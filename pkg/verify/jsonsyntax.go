package verify

import (
	"fmt"
	"strings"
)

// What Valid says of bytes, and what Unmarshal says of them before it writes
// anything, is what Go's jsontext says, which reads a value by descent:
// consumeValue, consumeObject, consumeArray and the functions of jsonwire they
// call, with duplicate names and invalid UTF-8 allowed, as encoding/json
// allows them. Each function here is one of them over the bytes from where
// it starts: it answers the bytes after what it read, and the message of the
// error it stops on, "" when there is none.
//
// The message is the one encoding/json gives, which is jsontext's turned into
// the words of the encoding/json before Go 1.25 (transformSyntacticError):
// what is in parentheses after "expecting" is dropped, unless it is of a
// literal, and some words are replaced. Every message is written here as it
// ends up.

// jsonEOF is the message when the bytes end too soon.
const jsonEOF = "unexpected end of JSON input"

func jsonSyntaxDefs() []string {
	q := stringLit
	var out []string
	def := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	eof := fmt.Sprintf("(jv jnil %s)", q(jsonEOF))
	// unicode.IsPrint and unicode.IsSpace of a rune. These, the folding table
	// and the functions that write an error's text are defined as recursive,
	// though none calls itself: z3 expands a function that is not into every
	// body that calls it, and these tables, copied into each branch of the
	// scanner, made a check with no assertion at all take minutes. A
	// recursive function is unfolded only where it is evaluated; each has an
	// ite on its argument at the top, which is what z3's evaluator unfolds.
	def("(define-fun-rec j_print ((r Int)) Bool %s)", rangeTerm("r", unicodeClasses["IsPrint"]))
	def("(define-fun-rec j_space ((r Int)) Bool %s)", rangeTerm("r", unicodeClasses["IsSpace"]))
	def("(define-fun j_hx ((n Int)) String (str.from_code (j_hexd n)))")
	// strconv's appendEscapedRune of r, a valid rune, within quotes q.
	def(`(define-fun-rec j_esr ((r Int) (q Int)) String
 (ite (or (= r q) (= r 92)) (str.++ %s (str.from_code r))
 (ite (j_print r) (j_str (j_enc r jnil))
 (ite (= r 7) %s (ite (= r 8) %s (ite (= r 12) %s (ite (= r 10) %s (ite (= r 13) %s (ite (= r 9) %s (ite (= r 11) %s
 (ite (or (< r 32) (= r 127)) (str.++ %s (j_hx (div r 16)) (j_hx (mod r 16)))
 (ite (< r 65536) (str.++ %s (j_hx (div r 4096)) (j_hx (mod (div r 256) 16)) (j_hx (mod (div r 16) 16)) (j_hx (mod r 16)))
 (str.++ %s (j_hx (div r 268435456)) (j_hx (mod (div r 16777216) 16)) (j_hx (mod (div r 1048576) 16)) (j_hx (mod (div r 65536) 16))
  (j_hx (mod (div r 4096) 16)) (j_hx (mod (div r 256) 16)) (j_hx (mod (div r 16) 16)) (j_hx (mod r 16)))))))))))))))`,
		q(`\`), q(`\a`), q(`\b`), q(`\f`), q(`\n`), q(`\r`), q(`\t`), q(`\v`), q(`\x`), q(`\u`), q(`\U`))
	// jsonwire.QuoteRune of the first rune of l.
	def(`(define-fun-rec j_qr ((l JB)) String
 (ite (and (= (j_dsize l) 1) (>= (jhd l) 128)) (str.++ %s (j_hx (div (jhd l) 16)) (j_hx (mod (jhd l) 16)) "'")
 (str.++ "'" (j_esr (j_drune l) 39) "'")))`, q(`'\x`))
	// strconv.Quote of l, without the quotes.
	def(`(define-fun-rec j_quote ((l JB)) String
 (ite ((_ is jnil) l) ""
 (ite (< (jhd l) 128) (str.++ (j_esr (jhd l) 34) (j_quote (jtl l)))
 (ite (= (j_dsize l) 1) (str.++ %s (j_hx (div (jhd l) 16)) (j_hx (mod (jhd l) 16)) (j_quote (jtl l)))
 (str.++ (j_esr (j_drune l) 34) (j_quote (j_drop l (j_dsize l))))))))`, q(`\x`))
	// Whether InvalidTextError quotes l rather than put it in backquotes.
	def(`(define-fun-rec j_needq ((l JB)) Bool
 (ite ((_ is jnil) l) false
 (let ((r (ite (and (= (j_dsize l) 1) (>= (jhd l) 128)) 65533 (j_drune l))))
 (or (= r 96) (= r 65533) (j_space r) (not (j_print r)) (j_needq (j_drop l (j_dsize l)))))))`)
	def("(define-fun-rec j_take ((l JB) (n Int)) JB (ite (or (<= n 0) ((_ is jnil) l)) jnil (jcons (jhd l) (j_take (jtl l) (- n 1)))))")
	// The errors: of the character at the head of l, and of the escape
	// sequence l.
	ec := fmt.Sprintf(`(str.++ %s (j_qr l) " " where)`, q("invalid character "))
	def(`(define-fun-rec j_ec ((l JB) (where String)) String (ite ((_ is jnil) l) %s %s))`, ec, ec)
	// The sequence is quoted with backquotes, but where it holds one.
	ee := fmt.Sprintf("(str.++ %s (ite (j_needq l) (str.++ \"\"\"\" (j_quote l) \"\"\"\") (str.++ \"`\" (j_str l) \"`\")) \" in string\")",
		q("invalid escape sequence "))
	def(`(define-fun-rec j_ee ((l JB)) String (ite ((_ is jnil) l) %s %s))`, ee, ee)
	def("(define-fun-rec j_err ((l JB) (where String)) JV (ite ((_ is jnil) l) (jv jnil (j_ec l where)) (jv jnil (j_ec l where))))")
	// utf8.FullRune of l, whose first byte starts no valid encoding.
	def(`(define-fun j_full ((l JB)) Bool (let ((b0 (jhd l)) (b1 (j_b1 l)) (b2 (j_b2 l)) (b3 (j_b3 l)))
 (let ((acc (ite (= b0 224) (and (<= 160 b1) (<= b1 191)) (ite (= b0 237) (and (<= 128 b1) (<= b1 159))
   (ite (= b0 240) (and (<= 144 b1) (<= b1 191)) (ite (= b0 244) (and (<= 128 b1) (<= b1 143)) (j_cont b1)))))))
 (ite (and (<= 194 b0) (<= b0 223)) (not (= b1 (- 1)))
 (ite (and (<= 224 b0) (<= b0 239)) (or (not (= b2 (- 1))) (and (not (= b1 (- 1))) (not acc)))
 (ite (and (<= 240 b0) (<= b0 244)) (or (not (= b3 (- 1))) (and (not (= b1 (- 1))) (not acc)) (and (not (= b2 (- 1))) (not (j_cont b2))))
 true))))))`)
	// Whether fewer than n bytes are left.
	def("(define-fun-rec j_short ((l JB) (n Int)) Bool (ite (<= n 0) false (ite ((_ is jnil) l) true (j_short (jtl l) (- n 1)))))")
	// hasEscapedUTF16Prefix(l, false), l starting with \u.
	def(`(define-fun j_u16p ((l JB)) Bool (let ((c (j_b2 l)) (d (j_b3 l)) (e (j_b3 (jtl l))))
 (and (or (= c (- 1)) (j_ishex c)) (or (= d (- 1)) (j_ishex d)) (or (= e (- 1)) (j_ishex e)))))`)
	def("(define-fun j_hex4 ((l JB)) Bool (and (j_ishex (jhd l)) (j_ishex (j_b1 l)) (j_ishex (j_b2 l)) (j_ishex (j_b3 l))))")
	// ConsumeString, after the opening quote.
	def(`(define-fun-rec j_cs ((l JB)) JV
 (ite ((_ is jnil) l) %[1]s
 (let ((c (jhd l)))
 (ite (= c 34) (jv (jtl l) "")
 (ite (= c 92)
  (let ((t (jtl l)))
  (ite ((_ is jnil) t) %[1]s
  (let ((d (jhd t)))
  (ite (or (= d 47) (= d 34) (= d 92) (= d 98) (= d 102) (= d 110) (= d 114) (= d 116)) (j_cs (jtl t))
  (ite (= d 117)
   (ite (j_short l 6) (ite (j_u16p l) %[1]s (jv jnil (j_ee l)))
   (ite (j_hex4 (jtl t)) (j_cs (j_tl4 (jtl t))) (jv jnil (j_ee (j_take l 6)))))
  (jv jnil (j_ee (j_take l 2))))))))
 (ite (< c 32) (j_err l %[2]s)
 (ite (< c 128) (j_cs (jtl l))
 (ite (> (j_dsize l) 1) (j_cs (j_drop l (j_dsize l)))
 (ite (j_full l) (j_cs (jtl l)) %[1]s)))))))))`, eof, q("in string"))
	// AppendUnquote of the string whose opening quote is just before l, as
	// the tag option string reads one inside a string: the message of its
	// error, "" when there is none. An error of a surrogate is kept in e and
	// the reading goes on; a later one replaces it.
	def(`(define-fun j_u16pl ((l JB)) Bool (or ((_ is jnil) l)
 (let ((a (jhd l)) (b (j_b1 l)) (c (j_b2 l)) (d (j_b3 l)) (e (j_b3 (jtl l))))
 (and (= a 92) (or (= b (- 1)) (= b 117)) (or (= c (- 1)) (= c 100) (= c 68))
  (or (= d (- 1)) (and (<= 99 d) (<= d 102)) (and (<= 67 d) (<= d 70))) (or (= e (- 1)) (j_ishex e))))))`)
	def(`(define-fun-rec j_esp ((l JB)) String (ite ((_ is jnil) l) "" (str.++ %s (ite (j_needq l) (str.++ """" (j_quote l) """") (str.++ "`+"`"+`" (j_str l) "`+"`"+`")) " in string")))`, q("invalid surrogate pair "))
	def(`(define-fun-rec j_auq ((l JB) (e String)) String
 (ite ((_ is jnil) l) %[1]s
 (let ((c (jhd l)))
 (ite (= c 34) (ite ((_ is jnil) (jtl l)) e (j_ec (jtl l) %[2]s))
 (ite (= c 92)
  (let ((t (jtl l)))
  (ite ((_ is jnil) t) %[1]s
  (let ((d (jhd t)))
  (ite (or (= d 47) (= d 34) (= d 92) (= d 98) (= d 102) (= d 110) (= d 114) (= d 116)) (j_auq (jtl t) e)
  (ite (= d 117)
   (ite (j_short l 6) (ite (j_u16p l) %[1]s (j_ee l))
   (ite (not (j_hex4 (jtl t))) (j_ee (j_take l 6))
   (let ((v (j_u4 (jtl t))) (m (j_tl4 (jtl t))))
   (ite (or (< v 55296) (> v 57343)) (j_auq m e)
   (ite (j_short m 6) (ite (j_u16pl m) %[1]s (j_auq m (j_esp l)))
   (let ((w (ite (and (= (jhd m) 92) (= (j_b1 m) 117)) (j_u4 (jtl (jtl m))) (- 1))))
   (ite (and (< v 56320) (<= 56320 w) (< w 57344)) (j_auq (j_tl4 (jtl (jtl m))) e)
   (j_auq m (j_esp (j_take l 12))))))))))
  (j_ee (j_take l 2)))))))
 (ite (< c 32) (j_ec l %[3]s)
 (ite (< c 128) (j_auq (jtl l) e)
 (ite (> (j_dsize l) 1) (j_auq (j_drop l (j_dsize l)) e)
 (ite (j_full l) (j_auq (jtl l) %[4]s) %[1]s)))))))))`, q(jsonEOF), q("after string value"), q("in string"), q("invalid UTF-8"))
	// ConsumeNumber.
	def("(define-fun-rec j_digs ((l JB)) JB (ite (and ((_ is jcons) l) (j_isdigit (jhd l))) (j_digs (jtl l)) l))")
	num := q("in numeric literal")
	def(`(define-fun j_nexp ((l JB)) JV
 (ite (and ((_ is jcons) l) (or (= (jhd l) 101) (= (jhd l) 69)))
  (let ((t (jtl l)))
  (let ((u (ite (and ((_ is jcons) t) (or (= (jhd t) 43) (= (jhd t) 45))) (jtl t) t)))
  (ite ((_ is jnil) u) %[1]s (ite (j_isdigit (jhd u)) (jv (j_digs (jtl u)) "") (j_err u %[2]s)))))
 (jv l "")))`, eof, num)
	def(`(define-fun j_nfrac ((l JB)) JV
 (ite (and ((_ is jcons) l) (= (jhd l) 46))
  (let ((t (jtl l)))
  (ite ((_ is jnil) t) %[1]s (ite (j_isdigit (jhd t)) (j_nexp (j_digs (jtl t))) (j_err t %[2]s))))
 (j_nexp l)))`, eof, num)
	def(`(define-fun j_cn ((l JB)) JV
 (let ((m (ite (= (jhd l) 45) (jtl l) l)))
 (ite ((_ is jnil) m) %[1]s
 (ite (= (jhd m) 48) (j_nfrac (jtl m))
 (ite (j_isdigit (jhd m)) (j_nfrac (j_digs (jtl m)))
 (j_err m %[2]s))))))`, eof, num)
	// ConsumeLiteral: l against the bytes k of the literal named name.
	def(`(define-fun-rec j_lit ((l JB) (k JB) (name String)) JV
 (ite ((_ is jnil) k) (jv l "")
 (ite ((_ is jnil) l) %s
 (ite (= (jhd l) (jhd k)) (j_lit (jtl l) (jtl k) name)
 (j_err l (str.++ "in literal " name " (expecting '" (str.from_code (jhd k)) "')"))))))`, eof)
	// consumeValue, consumeObject and consumeArray. d is the depth of what
	// is read: the top-level value's is 1.
	cv := fmt.Sprintf(`(ite ((_ is jnil) l) %[1]s (let ((c (jhd l)))
 (ite (= c 110) (j_lit l %[2]s "null")
 (ite (= c 116) (j_lit l %[3]s "true")
 (ite (= c 102) (j_lit l %[4]s "false")
 (ite (= c 34) (j_cs (jtl l))
 (ite (or (= c 45) (j_isdigit c)) (j_cn l)
 (ite (= c 123) (ite (= d %[5]d) (jv jnil %[6]s) (j_co (j_ws (jtl l)) (+ d 1)))
 (ite (= c 91) (ite (= d %[5]d) (jv jnil %[6]s) (j_ca (j_ws (jtl l)) (+ d 1)))
 (j_err l %[7]s))))))))))`, eof, jbConst("null"), jbConst("true"), jbConst("false"), jsonMaxDepth+1, q("exceeded max depth"), q("looking for beginning of value"))
	co := fmt.Sprintf(`(ite ((_ is jnil) l) %[1]s (ite (= (jhd l) 125) (jv (jtl l) "") (j_com l d)))`, eof)
	com := fmt.Sprintf(`(ite ((_ is jnil) l) %[1]s
 (ite (not (= (jhd l) 34)) (j_err l %[2]s)
 (let ((s (j_cs (jtl l))))
 (ite (not (= (jv_err s) "")) s
 (let ((a (j_ws (jv_rest s))))
 (ite ((_ is jnil) a) %[1]s
 (ite (not (= (jhd a) 58)) (j_err a %[3]s)
 (let ((b (j_ws (jtl a))))
 (ite ((_ is jnil) b) %[1]s
 (let ((v (j_cv b d)))
 (ite (not (= (jv_err v) "")) v
 (let ((e (j_ws (jv_rest v))))
 (ite ((_ is jnil) e) %[1]s
 (ite (= (jhd e) 44) (j_com (j_ws (jtl e)) d)
 (ite (= (jhd e) 125) (jv (jtl e) "")
 (j_err e %[4]s))))))))))))))))`, eof, q("looking for beginning of object key string"), q("after object key"), q("after object key:value pair"))
	ca := fmt.Sprintf(`(ite ((_ is jnil) l) %[1]s (ite (= (jhd l) 93) (jv (jtl l) "") (j_cae l d)))`, eof)
	cae := fmt.Sprintf(`(ite ((_ is jnil) l) %[1]s
 (let ((v (j_cv l d)))
 (ite (not (= (jv_err v) "")) v
 (let ((e (j_ws (jv_rest v))))
 (ite ((_ is jnil) e) %[1]s
 (ite (= (jhd e) 44) (j_cae (j_ws (jtl e)) d)
 (ite (= (jhd e) 93) (jv (jtl e) "")
 (j_err e %[2]s))))))))`, eof, q("after array element"))
	def(`(define-funs-rec ((j_cv ((l JB) (d Int)) JV) (j_co ((l JB) (d Int)) JV) (j_com ((l JB) (d Int)) JV) (j_ca ((l JB) (d Int)) JV) (j_cae ((l JB) (d Int)) JV))
 (%s
 %s
 %s
 %s
 %s))`, cv, co, com, ca, cae)
	// checkValid: "" when l is one value, with white space around it.
	def(`(define-fun j_checkd ((l JB) (d Int)) String (let ((a (j_ws l)))
 (ite ((_ is jnil) a) %[1]s
 (let ((v (j_cv a d)))
 (ite (not (= (jv_err v) "")) (jv_err v)
 (let ((e (j_ws (jv_rest v))))
 (ite ((_ is jnil) e) "" (j_ec e %[2]s))))))))`, q(jsonEOF), q("after top-level value"))
	def("(define-fun j_check ((l JB)) String (j_checkd l 1))")
	out = append(out, jsonReformatDefs()...)
	return out
}

// jsonMaxDepth is jsontext's maxNestingDepth.
const jsonMaxDepth = 10000

// jbConst is the bytes of s as a JB.
func jbConst(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		fmt.Fprintf(&b, "(jcons %d ", s[i])
	}
	b.WriteString("jnil")
	b.WriteString(strings.Repeat(")", len(s)))
	return b.String()
}

// rangeTerm says of the Int v that it is in one of the runs, given as the
// first and the last of each: a search over them, as a tree of ites.
func rangeTerm(v string, runs []uint32) string {
	if len(runs) == 0 {
		return "false"
	}
	if len(runs) == 2 {
		if runs[0] == runs[1] {
			return fmt.Sprintf("(= %s %d)", v, runs[0])
		}
		return fmt.Sprintf("(and (<= %d %s) (<= %s %d))", runs[0], v, v, runs[1])
	}
	mid := len(runs) / 4 * 2
	return fmt.Sprintf("(ite (< %s %d) %s %s)", v, runs[mid], rangeTerm(v, runs[:mid]), rangeTerm(v, runs[mid:]))
}

// What WriteValue does with what a MarshalJSON method gives: reformatValue,
// reformatObject and reformatArray of jsontext, with the options of
// encoding/json, which read a value as consumeValue does, leave out white
// space, and escape <, > and & and U+2028 and U+2029 in strings
// (ReformatString with PreserveRawStrings); the rest of a string, and a
// number, is kept as it is. Each answers what it writes, the bytes after what
// it read, and the message of the error, as the functions above do; the
// messages differ only after an element of an array.
func jsonReformatDefs() []string {
	q := stringLit
	var out []string
	def := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	eof := fmt.Sprintf("(jw jnil jnil %s)", q(jsonEOF))
	def("(define-fun j_werr ((v JV)) JW (jw jnil jnil (jv_err v)))")
	def("(define-fun j_wec ((l JB) (where String)) JW (jw jnil jnil (j_ec l where)))")
	// The bytes of l before its tail r, which l ends with.
	def("(define-fun-rec j_upto ((l JB) (r JB)) JB (ite (or ((_ is jnil) l) (= l r)) jnil (jcons (jhd l) (j_upto (jtl l) r))))")
	// A string as ReformatString writes it, from its opening quote to its
	// closing one.
	def(`(define-fun-rec j_hraw ((l JB)) JB
 (ite ((_ is jnil) l) jnil
 (let ((b (jhd l)))
 (ite (or (= b 60) (= b 62) (= b 38)) (j_u00 b (j_hraw (jtl l)))
 (ite (and (= b 226) (= (j_b1 l) 128) (or (= (j_b2 l) 168) (= (j_b2 l) 169)))
  (jcons 92 (jcons 117 (jcons 50 (jcons 48 (jcons 50 (jcons (j_hexd (- (j_b2 l) 160)) (j_hraw (jtl (jtl (jtl l))))))))))
 (jcons b (j_hraw (jtl l))))))))`)
	// A value read and written as it is, or for a string escaped.
	def("(define-fun j_wkeep ((l JB) (v JV)) JW (ite (= (jv_err v) \"\") (jw (j_upto l (jv_rest v)) (jv_rest v) \"\") (j_werr v)))")
	def("(define-fun j_wstr ((l JB) (v JV)) JW (ite (= (jv_err v) \"\") (jw (j_hraw (j_upto l (jv_rest v))) (jv_rest v) \"\") (j_werr v)))")
	rv := fmt.Sprintf(`(ite ((_ is jnil) l) %[1]s (let ((c (jhd l)))
 (ite (= c 110) (j_wkeep l (j_lit l %[2]s "null"))
 (ite (= c 116) (j_wkeep l (j_lit l %[3]s "true"))
 (ite (= c 102) (j_wkeep l (j_lit l %[4]s "false"))
 (ite (= c 34) (j_wstr l (j_cs (jtl l)))
 (ite (or (= c 45) (j_isdigit c)) (j_wkeep l (j_cn l))
 (ite (= c 123) (ite (= d %[5]d) (jw jnil jnil %[6]s) (j_wo (j_ws (jtl l)) (+ d 1)))
 (ite (= c 91) (ite (= d %[5]d) (jw jnil jnil %[6]s) (j_wa (j_ws (jtl l)) (+ d 1)))
 (j_wec l %[7]s))))))))))`, eof, jbConst("null"), jbConst("true"), jbConst("false"), jsonMaxDepth+1, q("exceeded max depth"), q("looking for beginning of value"))
	wo := fmt.Sprintf(`(ite ((_ is jnil) l) %[1]s (ite (= (jhd l) 125) (jw (jcons 123 (jcons 125 jnil)) (jtl l) "") (let ((m (j_wom l d))) (jw (jcons 123 (jw_out m)) (jw_rest m) (jw_err m)))))`, eof)
	wom := fmt.Sprintf(`(ite ((_ is jnil) l) %[1]s
 (ite (not (= (jhd l) 34)) (j_wec l %[2]s)
 (let ((s (j_wstr l (j_cs (jtl l)))))
 (ite (not (= (jw_err s) "")) s
 (let ((a (j_ws (jw_rest s))))
 (ite ((_ is jnil) a) %[1]s
 (ite (not (= (jhd a) 58)) (j_wec a %[3]s)
 (let ((b (j_ws (jtl a))))
 (ite ((_ is jnil) b) %[1]s
 (let ((v (j_rv b d)))
 (ite (not (= (jw_err v) "")) v
 (let ((e (j_ws (jw_rest v))))
 (ite ((_ is jnil) e) %[1]s
 (ite (= (jhd e) 44) (let ((r (j_wom (j_ws (jtl e)) d))) (jw (j_app (jw_out s) (jcons 58 (j_app (jw_out v) (jcons 44 (jw_out r))))) (jw_rest r) (jw_err r)))
 (ite (= (jhd e) 125) (jw (j_app (jw_out s) (jcons 58 (j_app (jw_out v) (jcons 125 jnil)))) (jtl e) "")
 (j_wec e %[4]s))))))))))))))))`, eof, q("looking for beginning of object key string"), q("after object key"), q("after object key:value pair"))
	wa := fmt.Sprintf(`(ite ((_ is jnil) l) %[1]s (ite (= (jhd l) 93) (jw (jcons 91 (jcons 93 jnil)) (jtl l) "") (let ((m (j_wae l d))) (jw (jcons 91 (jw_out m)) (jw_rest m) (jw_err m)))))`, eof)
	wae := fmt.Sprintf(`(ite ((_ is jnil) l) %[1]s
 (let ((v (j_rv l d)))
 (ite (not (= (jw_err v) "")) v
 (let ((e (j_ws (jw_rest v))))
 (ite ((_ is jnil) e) %[1]s
 (ite (= (jhd e) 44) (let ((r (j_wae (j_ws (jtl e)) d))) (jw (j_app (jw_out v) (jcons 44 (jw_out r))) (jw_rest r) (jw_err r)))
 (ite (= (jhd e) 93) (jw (j_app (jw_out v) (jcons 93 jnil)) (jtl e) "")
 (j_wec e %[2]s))))))))`, eof, q("after array value"))
	def(`(define-funs-rec ((j_rv ((l JB) (d Int)) JW) (j_wo ((l JB) (d Int)) JW) (j_wom ((l JB) (d Int)) JW) (j_wa ((l JB) (d Int)) JW) (j_wae ((l JB) (d Int)) JW))
 (%s
 %s
 %s
 %s
 %s))`, rv, wo, wom, wa, wae)
	// WriteValue of l at the depth d.
	out = append(out, jsonIndentDefs()...)
	def(`(define-fun j_wv ((l JB) (d Int)) JW (let ((v (j_rv (j_ws l) d)))
 (ite (not (= (jw_err v) "")) v
 (let ((e (j_ws (jw_rest v))))
 (ite ((_ is jnil) e) v (j_wec e %s))))))`, q("after top-level value"))
	return out
}

// What MarshalIndent does with what Marshal writes: appendIndent, which is
// jsontext's AppendFormat with Multiline, reformatValue as above writing a
// new line, the prefix and the indent as many times as the depth less one
// before each member and element, and before the closing brace or bracket
// of what is not empty, and a space after each colon. Strings are kept as
// they are. (appendIndent writes a prefix or indent that is not spaces and
// tabs as spaces and puts it back after; what it gives is the same.) Marshal
// writes JSON, so nothing here meets an error, and none is said.
func jsonIndentDefs() []string {
	var out []string
	def := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	def("(define-fun-rec j_rep ((n Int) (x JB) (k JB)) JB (ite (<= n 0) k (j_app x (j_rep (- n 1) x k))))")
	// AppendIndent(n): a new line, the prefix, and the indent n-1 times.
	def("(define-fun j_nli ((p JB) (i JB) (n Int) (k JB)) JB (jcons 10 (j_app p (j_rep (- n 1) i k))))")
	iv := `(ite ((_ is jnil) l) (jw jnil jnil "") (let ((c (jhd l)))
 (ite (= c 34) (j_wkeep l (j_cs (jtl l)))
 (ite (= c 123) (j_io (j_ws (jtl l)) (+ d 1) p i)
 (ite (= c 91) (j_ia (j_ws (jtl l)) (+ d 1) p i)
 (ite (= c 110) (j_wkeep l (j_lit l ` + jbConst("null") + ` "null"))
 (ite (= c 116) (j_wkeep l (j_lit l ` + jbConst("true") + ` "true"))
 (ite (= c 102) (j_wkeep l (j_lit l ` + jbConst("false") + ` "false"))
 (j_wkeep l (j_cn l))))))))))`
	io := `(ite (and ((_ is jcons) l) (= (jhd l) 125)) (jw (jcons 123 (jcons 125 jnil)) (jtl l) "") (let ((m (j_iom l d p i))) (jw (jcons 123 (jw_out m)) (jw_rest m) "")))`
	iom := `(ite ((_ is jnil) l) (jw jnil jnil "") (let ((s (j_wkeep l (j_cs (jtl l)))))
 (let ((v (j_iv (j_ws (jtl (j_ws (jw_rest s)))) d p i)))
 (let ((e (j_ws (jw_rest v))))
 (let ((head (j_nli p i d (j_app (jw_out s) (jcons 58 (jcons 32 (jw_out v)))))))
 (ite (and ((_ is jcons) e) (= (jhd e) 44))
  (let ((r (j_iom (j_ws (jtl e)) d p i))) (jw (j_app head (jcons 44 (jw_out r))) (jw_rest r) ""))
  (jw (j_app head (j_nli p i (- d 1) (jcons 125 jnil))) (ite ((_ is jcons) e) (jtl e) jnil) "")))))))`
	ia := `(ite (and ((_ is jcons) l) (= (jhd l) 93)) (jw (jcons 91 (jcons 93 jnil)) (jtl l) "") (let ((m (j_iae l d p i))) (jw (jcons 91 (jw_out m)) (jw_rest m) "")))`
	iae := `(ite ((_ is jnil) l) (jw jnil jnil "") (let ((v (j_iv l d p i)))
 (let ((e (j_ws (jw_rest v))))
 (let ((head (j_nli p i d (jw_out v))))
 (ite (and ((_ is jcons) e) (= (jhd e) 44))
  (let ((r (j_iae (j_ws (jtl e)) d p i))) (jw (j_app head (jcons 44 (jw_out r))) (jw_rest r) ""))
  (jw (j_app head (j_nli p i (- d 1) (jcons 93 jnil))) (ite ((_ is jcons) e) (jtl e) jnil) ""))))))`
	sig := "((l JB) (d Int) (p JB) (i JB))"
	def(`(define-funs-rec ((j_iv %[1]s JW) (j_io %[1]s JW) (j_iom %[1]s JW) (j_ia %[1]s JW) (j_iae %[1]s JW))
 (%[2]s
 %[3]s
 %[4]s
 %[5]s
 %[6]s))`, sig, iv, io, iom, ia, iae)
	def("(define-fun j_indent ((l JB) (p JB) (i JB)) JB (jw_out (j_iv (j_ws l) 1 p i)))")
	return out
}
