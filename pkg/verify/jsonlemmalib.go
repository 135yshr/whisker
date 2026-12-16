package verify

import "fmt"

// The lemmas of the model of encoding/json that a proof about JSON written
// and read again rests on. Each is a fact of every list of bytes, string or
// number, which the solver would find only by induction: they are proved,
// each by one unfolding of the functions it is of or by induction from the
// others, in TestTheJSONLemmasHold, and only said here.
//
// Their patterns are applications to constructors, or of one function to
// another: a pattern that is one function of a variable alone would match
// what each instance makes, with no end.

// jsonLemma is a lemma: its name, and what it says, a quantified formula.
type jsonLemma struct{ name, text string }

func jsonForall(binders, body, pattern string) string {
	return fmt.Sprintf("(forall (%s) (! %s :pattern (%s)))", binders, body, pattern)
}

const (
	jsonPlainByte = "(and (<= 32 c) (< c 128) (not (= c 34)) (not (= c 92)))"
	jsonEscLetter = "(or (= d 34) (= d 92) (= d 47) (= d 98) (= d 102) (= d 110) (= d 114) (= d 116))"
	jsonUnescape  = "(ite (= d 98) 8 (ite (= d 102) 12 (ite (= d 110) 10 (ite (= d 114) 13 (ite (= d 116) 9 d)))))"
	jsonHex4      = "(and (j_ishex a) (j_ishex b) (j_ishex c) (j_ishex e))"
	jsonU4        = "(+ (* 4096 (j_hexv a)) (* 256 (j_hexv b)) (* 16 (j_hexv c)) (j_hexv e))"
	jsonUEsc      = "(jcons 92 (jcons 117 (jcons a (jcons b (jcons c (jcons e t))))))"
	jsonCont1     = "(and (<= 128 b1) (<= b1 191))"
	jsonCont2     = "(and (<= 128 b2) (<= b2 191))"
	jsonCont3     = "(and (<= 128 b3) (<= b3 191))"
	jsonSeq2      = "(jcons b0 (jcons b1 t))"
	jsonSeq3      = "(jcons b0 (jcons b1 (jcons b2 t)))"
	jsonSeq4      = "(jcons b0 (jcons b1 (jcons b2 (jcons b3 t))))"
	// jsonStop says the bytes k may follow a value: nothing, a comma, or the
	// end of an array or an object.
	jsonStop = "(define-fun j_stop ((k JB)) Bool (or ((_ is jnil) k) (= (jhd k) 44) (= (jhd k) 93) (= (jhd k) 125)))"
)

var (
	// The valid encodings of two, three and four bytes, as utf8.DecodeRune
	// takes them.
	jsonValid2 = "(and (<= 194 b0) (<= b0 223) " + jsonCont1 + ")"
	jsonValid3 = "(and (<= 224 b0) (<= b0 239) (ite (= b0 224) (and (<= 160 b1) (<= b1 191)) (ite (= b0 237) (and (<= 128 b1) (<= b1 159)) " + jsonCont1 + ")) " + jsonCont2 + ")"
	jsonValid4 = "(and (<= 240 b0) (<= b0 244) (ite (= b0 240) (and (<= 144 b1) (<= b1 191)) (ite (= b0 244) (and (<= 128 b1) (<= b1 143)) " + jsonCont1 + ")) " + jsonCont2 + " " + jsonCont3 + ")"
)

// jsonFacts are facts of the empty list, proved as the lemmas are.
var jsonFacts = []string{"(j_bytes jnil)", `(= (j_str jnil) "")`}

// Lemmas of one step of a function: what it does with the bytes at the head
// of a list, which its definition says.
var (
	lemBytesCons = jsonLemma{"bytes of a cons", jsonForall("(c Int) (k JB)", "(= (j_bytes (jcons c k)) (and (<= 0 c) (<= c 255) (j_bytes k)))", "(j_bytes (jcons c k))")}
	lemStrCons   = jsonLemma{"string of a cons", jsonForall("(c Int) (k JB)", "(= (j_str (jcons c k)) (str.++ (str.from_code c) (j_str k)))", "(j_str (jcons c k))")}
	lemWsKeep    = jsonLemma{"no white space", jsonForall("(l JB)", "(=> (or ((_ is jnil) l) (not (j_isspace (jhd l)))) (= (j_ws l) l))", "(j_ws l)")}
	lemWsSkip    = jsonLemma{"white space", jsonForall("(c Int) (k JB)", "(=> (j_isspace c) (= (j_ws (jcons c k)) (j_ws k)))", "(j_ws (jcons c k))")}
	lemTokStep   = jsonLemma{"a byte of a token", jsonForall("(c Int) (t JB)", "(=> (j_litc c) (= (j_tok (jcons c t)) (jp_cons c (j_tok t))))", "(j_tok (jcons c t))")}
	lemTokEnd    = jsonLemma{"the end of a token", jsonForall("(t JB)", "(=> (or ((_ is jnil) t) (not (j_litc (jhd t)))) (= (j_tok t) (jp true jnil t)))", "(j_tok t)")}
	lemDigsStep  = jsonLemma{"a digit skipped", jsonForall("(c Int) (t JB)", "(=> (j_isdigit c) (= (j_digs (jcons c t)) (j_digs t)))", "(j_digs (jcons c t))")}
	lemDigsEnd   = jsonLemma{"the end of digits", jsonForall("(t JB)", "(=> (or ((_ is jnil) t) (not (j_isdigit (jhd t)))) (= (j_digs t) t))", "(j_digs t)")}
	lemDigitStep = jsonLemma{"a digit read", jsonForall("(c Int) (t JB) (acc Int)", "(=> (j_isdigit c) (= (j_digits (jcons c t) acc) (j_digits t (+ (* 10 acc) (- c 48)))))", "(j_digits (jcons c t) acc)")}
	lemDigitEnd  = jsonLemma{"the end of a number", jsonForall("(acc Int)", "(= (j_digits jnil acc) (jn true acc))", "(j_digits jnil acc)")}

	// The steps of scanning a string literal (j_cs) and of reading one
	// (j_uq): a byte that stands for itself, the closing quote, an escape,
	// \u and four hex digits, and a valid encoding of two, three or four
	// bytes.
	lemScanSteps = []jsonLemma{
		{"scan: a plain byte", jsonForall("(c Int) (t JB)", "(=> "+jsonPlainByte+" (= (j_cs (jcons c t)) (j_cs t)))", "(j_cs (jcons c t))")},
		{"scan: the closing quote", jsonForall("(k JB)", `(= (j_cs (jcons 34 k)) (jv k ""))`, "(j_cs (jcons 34 k))")},
		{"scan: an escape", jsonForall("(d Int) (t JB)", "(=> "+jsonEscLetter+" (= (j_cs (jcons 92 (jcons d t))) (j_cs t)))", "(j_cs (jcons 92 (jcons d t)))")},
		{`scan: \u`, jsonForall("(a Int) (b Int) (c Int) (e Int) (t JB)", "(=> "+jsonHex4+" (= (j_cs "+jsonUEsc+") (j_cs t)))", "(j_cs "+jsonUEsc+")")},
		{"scan: two bytes", jsonForall("(b0 Int) (b1 Int) (t JB)", "(=> "+jsonValid2+" (= (j_cs "+jsonSeq2+") (j_cs t)))", "(j_cs "+jsonSeq2+")")},
		{"scan: three bytes", jsonForall("(b0 Int) (b1 Int) (b2 Int) (t JB)", "(=> "+jsonValid3+" (= (j_cs "+jsonSeq3+") (j_cs t)))", "(j_cs "+jsonSeq3+")")},
		{"scan: four bytes", jsonForall("(b0 Int) (b1 Int) (b2 Int) (b3 Int) (t JB)", "(=> "+jsonValid4+" (= (j_cs "+jsonSeq4+") (j_cs t)))", "(j_cs "+jsonSeq4+")")},
	}
	lemReadSteps = []jsonLemma{
		{"read: a plain byte", jsonForall("(c Int) (t JB)", "(=> "+jsonPlainByte+" (= (j_uq (jcons c t)) (jp_cons c (j_uq t))))", "(j_uq (jcons c t))")},
		{"read: the closing quote", jsonForall("(k JB)", "(= (j_uq (jcons 34 k)) (jp true jnil k))", "(j_uq (jcons 34 k))")},
		{"read: an escape", jsonForall("(d Int) (t JB)", "(=> "+jsonEscLetter+" (= (j_uq (jcons 92 (jcons d t))) (jp_cons "+jsonUnescape+" (j_uq t))))", "(j_uq (jcons 92 (jcons d t)))")},
		{`read: \u`, jsonForall("(a Int) (b Int) (c Int) (e Int) (t JB)", "(=> (and "+jsonHex4+" (not (and (<= 55296 "+jsonU4+") (<= "+jsonU4+" 57343)))) (= (j_uq "+jsonUEsc+") (jp_enc "+jsonU4+" (j_uq t))))", "(j_uq "+jsonUEsc+")")},
		{"read: two bytes", jsonForall("(b0 Int) (b1 Int) (t JB)", "(=> "+jsonValid2+" (= (j_uq "+jsonSeq2+") (jp_cons b0 (jp_cons b1 (j_uq t)))))", "(j_uq "+jsonSeq2+")")},
		{"read: three bytes", jsonForall("(b0 Int) (b1 Int) (b2 Int) (t JB)", "(=> "+jsonValid3+" (= (j_uq "+jsonSeq3+") (jp_cons b0 (jp_cons b1 (jp_cons b2 (j_uq t))))))", "(j_uq "+jsonSeq3+")")},
		{"read: four bytes", jsonForall("(b0 Int) (b1 Int) (b2 Int) (b3 Int) (t JB)", "(=> "+jsonValid4+" (= (j_uq "+jsonSeq4+") (jp_cons b0 (jp_cons b1 (jp_cons b2 (jp_cons b3 (j_uq t)))))))", "(j_uq "+jsonSeq4+")")},
	}
)

// Lemmas by induction.
var (
	// A string is bytes, and its bytes are it again; bytes are a string
	// whose bytes are them.
	lemOf  = jsonLemma{"the bytes of a string", jsonForall("(s String)", "(and (j_bytes (j_of s)) (= (j_str (j_of s)) s))", "(j_of s)")}
	lemStr = jsonLemma{"the string of bytes", jsonForall("(l JB)", "(=> (j_bytes l) (= (j_of (j_str l)) l))", "(j_str l)")}
	// appendString writes bytes, a string scanned to its end, and read
	// back as the bytes it was of, when they are valid UTF-8.
	lemEscBytes = jsonLemma{"escaped bytes", jsonForall("(l JB) (h Bool) (k JB)", "(=> (and (j_bytes l) (j_bytes k)) (j_bytes (j_esc l h k)))", "(j_esc l h k)")}
	lemEscScan  = jsonLemma{"an escaped string scanned", jsonForall("(l JB) (k JB)", `(=> (j_bytes l) (= (j_cs (j_esc l true (jcons 34 k))) (jv k "")))`, "(j_esc l true (jcons 34 k))")}
	lemEscRead  = jsonLemma{"an escaped string read", jsonForall("(l JB) (k JB)", "(=> (and (j_bytes l) (j_utf8 l)) (= (j_uq (j_esc l true (jcons 34 k))) (jp true l k)))", "(j_esc l true (jcons 34 k))")}

	// The digits of a number that is not negative, before k. j_p10 n is 10
	// to the number of its digits, which only their proofs declare.
	lemUtoaHead   = jsonLemma{"the first digit", jsonForall("(n Int) (k JB)", "(=> (>= n 0) (and ((_ is jcons) (j_utoa n k)) (j_isdigit (jhd (j_utoa n k))) (= (= (jhd (j_utoa n k)) 48) (= n 0))))", "(j_utoa n k)")}
	lemUtoaZero   = jsonLemma{"the digits of zero", jsonForall("(k JB)", "(= (j_utoa 0 k) (jcons 48 k))", "(j_utoa 0 k)")}
	lemUtoaBytes  = jsonLemma{"digits are bytes", jsonForall("(n Int) (k JB)", "(=> (and (>= n 0) (j_bytes k)) (j_bytes (j_utoa n k)))", "(j_utoa n k)")}
	lemUtoaDigs   = jsonLemma{"the digits after the first skipped", jsonForall("(n Int) (k JB)", "(=> (>= n 0) (= (j_digs (jtl (j_utoa n k))) (j_digs k)))", "(j_digs (jtl (j_utoa n k)))")}
	lemUtoaTok    = jsonLemma{"digits as a token", jsonForall("(n Int) (k JB)", "(=> (>= n 0) (= (j_tok (j_utoa n k)) (jp (jp_ok (j_tok k)) (j_utoa n (jp_v (j_tok k))) (jp_rest (j_tok k)))))", "(j_tok (j_utoa n k))")}
	lemUtoaValue  = jsonLemma{"the value of digits", jsonForall("(n Int) (k JB) (acc Int)", "(=> (>= n 0) (= (j_digits (j_utoa n k) acc) (j_digits k (+ (* acc (j_p10 n)) n))))", "(j_digits (j_utoa n k) acc)")}
	lemUtoaValue0 = jsonLemma{"the value of digits from zero", jsonForall("(n Int) (k JB)", "(=> (>= n 0) (= (j_digits (j_utoa n k) 0) (j_digits k n)))", "(j_digits (j_utoa n k) 0)")}

	// strconv.AppendInt's digits: where they start, that they are bytes,
	// that they are a number scanned to its end, a token, and the number.
	lemItoaHead  = jsonLemma{"a number's first byte", jsonForall("(n Int) (k JB)", "(and ((_ is jcons) (j_itoa n k)) (or (= (jhd (j_itoa n k)) 45) (j_isdigit (jhd (j_itoa n k)))))", "(j_itoa n k)")}
	lemItoaBytes = jsonLemma{"a number's bytes", jsonForall("(n Int) (k JB)", "(=> (j_bytes k) (j_bytes (j_itoa n k)))", "(j_itoa n k)")}
	lemItoaScan  = jsonLemma{"a number scanned", jsonForall("(n Int) (k JB) (dd Int)", `(=> (j_stop k) (= (j_cv (j_itoa n k) dd) (jv k "")))`, "(j_cv (j_itoa n k) dd)")}
	lemItoaTok   = jsonLemma{"a number as a token", jsonForall("(n Int) (k JB)", "(=> (j_stop k) (= (j_tok (j_itoa n k)) (jp true (j_itoa n jnil) k)))", "(j_tok (j_itoa n k))")}
	lemItoaInt   = jsonLemma{"a number parsed", jsonForall("(n Int) (lo Int) (hi Int)", "(= (j_pis (j_itoa n jnil) lo hi) (jn (and (<= lo n) (<= n hi)) n))", "(j_pis (j_itoa n jnil) lo hi)")}
	lemItoaUint  = jsonLemma{"a number parsed unsigned", jsonForall("(n Int) (hi Int)", "(=> (>= n 0) (= (j_pus (j_itoa n jnil) hi) (jn (<= n hi) n)))", "(j_pus (j_itoa n jnil) hi)")}

	// utf8.ValidString of a string is j_utf8 of its bytes: tested against
	// Go for both (see TestTheUTF8ModelsAgree), not proved.
	lemValidUTF8 = jsonLemma{"valid UTF-8", jsonForall("(s String)", "(= (valid_from s (_ bv0 64)) (j_utf8 (j_of s)))", "(j_of s)) :pattern ((valid_from s (_ bv0 64))")}
)

// jsonTypeLibLemmas are the lemmas the proofs of each type's lemmas rest on.
func jsonTypeLibLemmas() []jsonLemma {
	out := []jsonLemma{lemOf, lemStr, lemBytesCons, lemStrCons, lemWsKeep, lemWsSkip, lemTokStep, lemTokEnd,
		lemEscBytes, lemEscScan, lemEscRead, lemItoaHead, lemItoaBytes, lemItoaScan, lemItoaTok, lemItoaInt, lemItoaUint}
	out = append(out, lemScanSteps[:2]...)
	return append(out, lemReadSteps[:2]...)
}
