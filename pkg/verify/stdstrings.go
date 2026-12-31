package verify

import (
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// The functions of strings are written as Go writes them, so that what a
// proof takes apart of one is what Go does: a rune is read forwards with u8_r
// and u8_w where Go ranges over the string, and backwards with u8_dl (see
// utf8.go) where Go calls utf8.DecodeLastRuneInString, as TrimRightFunc and
// LastIndexFunc do. Where Go takes a shortcut for ASCII, the shortcut gives
// what the general way does, and only the general way is written; each model
// is compared with the function itself (see TestTheStringsModelsAreGos).
//
// A search for a string within a string is the solver's own (str.indexof):
// a string of the solver's is a string of bytes here, so it finds what
// strings.Index finds.

// stringsStd are the functions on strings, in the solver, defined once.
// s_int is an int of the solver as one of 64 bits; -1, which an index not
// found is, is said apart, which is the same value, as the solver otherwise
// cannot tell that an index found is not negative.
// equalFold is EqualFold's, over SimpleFold, whose table is large: defined
// only where EqualFold is called (see equalFoldFun).
const equalFold = `(define-fun s_foldeq ((a (_ BitVec 32)) (b (_ BitVec 32))) Bool (let ((lo (ite (bvslt b a) b a)) (hi (ite (bvslt b a) a b))) (or (= a b) (ite (bvslt hi #x00000080) (and (bvsle #x00000041 lo) (bvsle lo #x0000005a) (= hi (bvadd lo #x00000020))) (let ((r1 (u_SimpleFold lo))) (let ((r2 (ite (and (distinct r1 lo) (bvslt r1 hi)) (u_SimpleFold r1) r1))) (let ((r3 (ite (and (distinct r2 lo) (bvslt r2 hi)) (u_SimpleFold r2) r2))) (let ((r4 (ite (and (distinct r3 lo) (bvslt r3 hi)) (u_SimpleFold r3) r3))) (let ((r5 (ite (and (distinct r4 lo) (bvslt r4 hi)) (u_SimpleFold r4) r4))) (= r5 hi))))))))))
(define-fun-rec s_equalfold ((s String) (i (_ BitVec 64)) (t String) (j (_ BitVec 64))) Bool (ite (bvuge i (s_n s)) (bvuge j (s_n t)) (ite (bvuge j (s_n t)) false (and (s_foldeq (u8_r s i) (u8_r t j)) (s_equalfold s (bvadd i (u8_w s i)) t (bvadd j (u8_w t j)))))))`

const stringsStd = `(define-fun s_n ((s String)) (_ BitVec 64) ((_ int2bv 64) (str.len s)))
(define-fun s_from ((s String) (i (_ BitVec 64))) String (str.substr s (bv2nat i) (- (str.len s) (bv2nat i))))
(define-fun s_sub ((s String) (i (_ BitVec 64)) (j (_ BitVec 64))) String (str.substr s (bv2nat i) (- (bv2nat j) (bv2nat i))))
(define-fun s_int ((n Int)) (_ BitVec 64) (ite (= n (- 1)) #xffffffffffffffff ((_ int2bv 64) n)))
(define-fun s_byte ((c (_ BitVec 32))) String (str.from_code (bv2nat c)))
(define-fun-rec s_runeerr ((s String) (i (_ BitVec 64))) (_ BitVec 64) (ite (bvuge i (s_n s)) #xffffffffffffffff (ite (= (u8_r s i) #x0000fffd) i (s_runeerr s (bvadd i (u8_w s i))))))
(define-fun s_rightend ((s String) (j (_ BitVec 64))) (_ BitVec 64) (ite (bvslt j (_ bv0 64)) (_ bv0 64) (bvadd j (ite (bvult (byte_at s j) #x80) (_ bv1 64) (u8_w s j)))))
(define-fun s_indexrune ((s String) (r (_ BitVec 32))) (_ BitVec 64) (ite (and (bvsge r #x00000000) (bvslt r #x00000080)) (s_int (str.indexof s (s_byte r) 0)) (ite (= r #x0000fffd) (s_runeerr s (_ bv0 64)) (ite (not (u8_validrune r)) #xffffffffffffffff (s_int (str.indexof s (u8_one r) 0))))))
(define-fun s_err ((cs String)) Bool (bvsge (s_runeerr cs (_ bv0 64)) (_ bv0 64)))
(define-fun s_inset ((cs String) (err Bool) (r (_ BitVec 32))) Bool (ite (and (bvsge r #x00000000) (bvslt r #x00000080)) (str.contains cs (s_byte r)) (ite (= r #x0000fffd) err (and (u8_validrune r) (str.contains cs (u8_one r))))))
(define-fun-rec s_anyfrom ((s String) (cs String) (err Bool) (i (_ BitVec 64))) (_ BitVec 64) (ite (bvuge i (s_n s)) #xffffffffffffffff (ite (s_inset cs err (u8_r s i)) i (s_anyfrom s cs err (bvadd i (u8_w s i))))))
(define-fun-rec s_anyback ((s String) (cs String) (err Bool) (e (_ BitVec 64))) (_ BitVec 64) (ite (= e (_ bv0 64)) #xffffffffffffffff (let ((st (bvsub e (u8_dl_w s e)))) (ite (s_inset cs err (u8_dl_r s e)) st (s_anyback s cs err st)))))
(define-fun-rec s_notinfrom ((s String) (cs String) (err Bool) (i (_ BitVec 64))) (_ BitVec 64) (ite (bvuge i (s_n s)) #xffffffffffffffff (ite (s_inset cs err (u8_r s i)) (s_notinfrom s cs err (bvadd i (u8_w s i))) i)))
(define-fun-rec s_notinback ((s String) (cs String) (err Bool) (e (_ BitVec 64))) (_ BitVec 64) (ite (= e (_ bv0 64)) #xffffffffffffffff (let ((st (bvsub e (u8_dl_w s e)))) (ite (s_inset cs err (u8_dl_r s e)) (s_notinback s cs err st) st))))
(define-fun s_trimset ((s String) (cs String)) String (ite (or (= s "") (= cs "")) s (let ((err (s_err cs))) (let ((a (s_notinfrom s cs err (_ bv0 64)))) (ite (bvslt a (_ bv0 64)) "" (s_sub s a (s_rightend s (s_notinback s cs err (s_n s)))))))))
(define-fun s_trimleftset ((s String) (cs String)) String (ite (or (= s "") (= cs "")) s (let ((a (s_notinfrom s cs (s_err cs) (_ bv0 64)))) (ite (bvslt a (_ bv0 64)) "" (s_from s a)))))
(define-fun s_trimrightset ((s String) (cs String)) String (ite (or (= s "") (= cs "")) s (s_sub s (_ bv0 64) (s_rightend s (s_notinback s cs (s_err cs) (s_n s))))))
(define-fun-rec s_count ((s String) (sub String) (i Int)) Int (let ((j (str.indexof s sub i))) (ite (< j 0) 0 (+ 1 (s_count s sub (+ j (str.len sub)))))))
(define-fun-rec s_lastat ((s String) (sub String) (i Int)) Int (ite (< i 0) (- 1) (ite (= (str.substr s i (str.len sub)) sub) i (s_lastat s sub (- i 1)))))
(define-fun s_lastindex ((s String) (sub String)) (_ BitVec 64) (ite (= sub "") (s_n s) (s_int (s_lastat s sub (- (str.len s) (str.len sub))))))
(define-fun-rec s_runecount ((s String) (i (_ BitVec 64))) Int (ite (bvuge i (s_n s)) 0 (+ 1 (s_runecount s (bvadd i (u8_w s i))))))
(define-fun s_countall ((s String) (sub String)) Int (ite (= sub "") (+ 1 (s_runecount s (_ bv0 64))) (s_count s sub 0)))
(define-fun-rec s_rep ((s String) (o String) (w String) (start Int) (k Int) (first Bool)) String (ite (<= k 0) (str.substr s start (- (str.len s) start)) (let ((j (ite (= o "") (ite first start (+ start (bv2nat (u8_w s (s_int start))))) (str.indexof s o start)))) (str.++ (str.substr s start (- j start)) w (s_rep s o w (+ j (str.len o)) (- k 1) false)))))
(define-fun s_replace ((s String) (o String) (w String) (n Int)) String (let ((m (s_countall s o))) (let ((k (ite (or (= o w) (= n 0) (= m 0)) 0 (ite (or (< n 0) (< m n)) m n)))) (ite (= k 0) s (s_rep s o w 0 k true)))))
(define-fun-rec s_repeat ((s String) (k Int)) String (ite (<= k 0) "" (str.++ s (s_repeat s (- k 1)))))
(define-fun-rec s_valid ((s String) (rep String) (i (_ BitVec 64)) (inv Bool)) String (ite (bvuge i (s_n s)) "" (let ((w (u8_w s i))) (ite (and (= w (_ bv1 64)) (= (u8_r s i) #x0000fffd)) (str.++ (ite inv "" rep) (s_valid s rep (bvadd i w) true)) (str.++ (s_sub s i (bvadd i w)) (s_valid s rep (bvadd i w) false))))))
(define-fun-rec s_explode ((s String) (i (_ BitVec 64)) (k Int)) List_String (ite (bvuge i (s_n s)) nil_List_String (ite (= k 1) (cons_List_String (s_from s i) nil_List_String) (cons_List_String (s_sub s i (bvadd i (u8_w s i))) (s_explode s (bvadd i (u8_w s i)) (- k 1))))))
(define-fun-rec s_split ((s String) (sep String) (save Int) (i Int) (k Int)) List_String (let ((rest (str.substr s i (- (str.len s) i))) (m (str.indexof s sep i))) (ite (or (= k 1) (< m 0)) (cons_List_String rest nil_List_String) (cons_List_String (str.substr s i (- (+ m save) i)) (s_split s sep save (+ m (str.len sep)) (- k 1))))))
(define-fun s_splitn ((s String) (sep String) (save Int) (n Int)) List_String (ite (= n 0) nil_List_String (ite (= sep "") (s_explode s (_ bv0 64) n) (s_split s sep save 0 n))))
(define-fun-rec s_join ((l List_String) (sep String)) String (ite ((_ is nil_List_String) l) "" (ite ((_ is nil_List_String) (tl_List_String l)) (hd_List_String l) (str.++ (hd_List_String l) sep (s_join (tl_List_String l) sep)))))`

// stringsByF are the functions of strings over a function of runes F, defined
// once for each F: the first rune at i or after that F holds of, or does
// not (the "n" forms); the last before the end e that it holds of, or does
// not; and, of a function of runes to runes, the string of what F maps each
// rune to, a rune mapped to a negative number dropped.
const stringsByF = `(define-fun-rec s_idx_F ((s String) (i (_ BitVec 64))) (_ BitVec 64) (ite (bvuge i (s_n s)) #xffffffffffffffff (ite (F (u8_r s i)) i (s_idx_F s (bvadd i (u8_w s i))))))
(define-fun-rec s_idxn_F ((s String) (i (_ BitVec 64))) (_ BitVec 64) (ite (bvuge i (s_n s)) #xffffffffffffffff (ite (F (u8_r s i)) (s_idxn_F s (bvadd i (u8_w s i))) i)))
(define-fun-rec s_last_F ((s String) (e (_ BitVec 64))) (_ BitVec 64) (ite (= e (_ bv0 64)) #xffffffffffffffff (let ((st (bvsub e (u8_dl_w s e)))) (ite (F (u8_dl_r s e)) st (s_last_F s st)))))
(define-fun-rec s_lastn_F ((s String) (e (_ BitVec 64))) (_ BitVec 64) (ite (= e (_ bv0 64)) #xffffffffffffffff (let ((st (bvsub e (u8_dl_w s e)))) (ite (F (u8_dl_r s e)) (s_lastn_F s st) st))))
(define-fun s_trim_F ((s String)) String (let ((a (s_idxn_F s (_ bv0 64)))) (ite (bvslt a (_ bv0 64)) "" (s_sub s a (s_rightend s (s_lastn_F s (s_n s)))))))
(define-fun s_trimleft_F ((s String)) String (let ((a (s_idxn_F s (_ bv0 64)))) (ite (bvslt a (_ bv0 64)) "" (s_from s a))))
(define-fun s_trimright_F ((s String)) String (s_sub s (_ bv0 64) (s_rightend s (s_lastn_F s (s_n s)))))
(define-fun-rec s_fields_F ((s String) (i (_ BitVec 64)) (a (_ BitVec 64)) (in Bool)) List_String (ite (bvuge i (s_n s)) (ite in (cons_List_String (s_sub s a (s_n s)) nil_List_String) nil_List_String) (let ((j (bvadd i (u8_w s i)))) (ite (F (u8_r s i)) (ite in (cons_List_String (s_sub s a i) (s_fields_F s j i false)) (s_fields_F s j a false)) (ite in (s_fields_F s j a true) (s_fields_F s j i true))))))`

const stringsMapF = `(define-fun-rec s_map_F ((s String) (i (_ BitVec 64))) String (ite (bvuge i (s_n s)) "" (str.++ (let ((r (F (u8_r s i)))) (ite (bvslt r #x00000000) "" (u8_one r))) (s_map_F s (bvadd i (u8_w s i))))))`

var stringList = sort{elem: &stringSort}

// stringsFun defines stringsStd, once.
func (t *translator) stringsFun() {
	t.utf8StdFun()
	t.need(stringList)
	if !t.declared["strings_std"] {
		t.declared["strings_std"] = true
		t.funs = append(t.funs, stringsStd)
	}
}

// equalFoldFun defines EqualFold's functions and SimpleFold's table, once.
// The table is large, and z3 takes seconds to read it, so it is defined only
// in a script that calls EqualFold.
func (t *translator) equalFoldFun() {
	t.stringsFun()
	if !t.declared["strings_equalfold"] {
		if _, err := t.unicodeCaseFun("SimpleFold"); err != nil {
			panic(err)
		}
		t.declared["strings_equalfold"] = true
		t.funs = append(t.funs, equalFold)
	}
}

// byF defines the functions of strings over the function of runes f, once,
// and answers the suffix of their names.
func (t *translator) byF(f string, mapping bool) string {
	t.stringsFun()
	key := "strings_by " + f
	if !t.declared[key] {
		t.declared[key] = true
		text := stringsByF
		if mapping {
			text = stringsMapF
		}
		text = strings.ReplaceAll(text, "_F ", "_"+f+" ")
		text = strings.ReplaceAll(text, "(F ", "("+f+" ")
		t.funs = append(t.funs, text)
	}
	return f
}

// stdStrings translates a function of strings.
func (t *translator) stdStrings(fr *goFrame, e *goreader.Std, args []val, res []sort) ([]string, error) {
	t.stringsFun()
	for _, a := range args {
		// Where a model is run against Go, the quoted text is known.
		if !t.goModel && !nativeOfStrings[e.Name] && t.restsOnQuote(a.term) {
			return nil, unsup("%s: strings.%s of a text with a quoted part is not supported: nothing is said of the quoted text of what is not plain, and the solver does not end on what is made of it", e.At, e.Name)
		}
		if a.sort.isStr {
			t.tieBytes(a.term)
		}
	}
	str := func(i int) string { return args[i].term }
	nat := func(i int) string { return fmt.Sprintf("(bv2nat %s)", args[i].term) }
	// An int is a signed 64-bit vector, read as a number of the solver's.
	sint := func(i int) string {
		return fmt.Sprintf("(ite (bvslt %s (_ bv0 64)) (- (bv2nat %s) %s) (bv2nat %s))", args[i].term, args[i].term, "18446744073709551616", args[i].term)
	}
	_ = nat
	idx := func(term string) string { return fmt.Sprintf("(s_int %s)", term) }
	need := func(want ...sort) error { return stdArgs(e, args, want...) }
	ss := []sort{stringSort, stringSort}
	switch e.Name {
	case "Contains":
		if err := need(ss...); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(str.contains %s %s)", str(0), str(1))}, nil
	case "HasPrefix":
		if err := need(ss...); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(str.prefixof %s %s)", str(1), str(0))}, nil
	case "HasSuffix":
		if err := need(ss...); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(str.suffixof %s %s)", str(1), str(0))}, nil
	case "Index":
		if err := need(ss...); err != nil {
			return nil, err
		}
		return []string{idx(fmt.Sprintf("(str.indexof %s %s 0)", str(0), str(1)))}, nil
	case "IndexByte":
		if err := need(stringSort, goByte); err != nil {
			return nil, err
		}
		return []string{idx(fmt.Sprintf("(str.indexof %s (str.from_code (bv2nat %s)) 0)", str(0), str(1)))}, nil
	case "IndexRune", "ContainsRune":
		if err := need(stringSort, goRune); err != nil {
			return nil, err
		}
		i := fmt.Sprintf("(s_indexrune %s %s)", str(0), str(1))
		if e.Name == "ContainsRune" {
			return []string{fmt.Sprintf("(bvsge %s (_ bv0 64))", i)}, nil
		}
		return []string{i}, nil
	case "IndexAny", "ContainsAny":
		if err := need(ss...); err != nil {
			return nil, err
		}
		i := fmt.Sprintf("(s_anyfrom %s %s (s_err %s) (_ bv0 64))", str(0), str(1), str(1))
		if e.Name == "ContainsAny" {
			return []string{fmt.Sprintf("(bvsge %s (_ bv0 64))", i)}, nil
		}
		return []string{i}, nil
	case "LastIndex":
		if err := need(ss...); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(s_lastindex %s %s)", str(0), str(1))}, nil
	case "LastIndexByte":
		if err := need(stringSort, goByte); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(s_lastindex %s (str.from_code (bv2nat %s)))", str(0), str(1))}, nil
	case "LastIndexAny":
		if err := need(ss...); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(s_anyback %s %s (s_err %s) (s_n %s))", str(0), str(1), str(1), str(0))}, nil
	case "Count":
		if err := need(ss...); err != nil {
			return nil, err
		}
		return []string{idx(fmt.Sprintf("(s_countall %s %s)", str(0), str(1)))}, nil
	case "Compare":
		if err := need(ss...); err != nil {
			return nil, err
		}
		// An empty string is told apart by its length: the solver's
		// evaluator leaves "" = "a" as it is.
		a, b := str(0), str(1)
		return []string{fmt.Sprintf("(ite (= (str.len %s) 0) (ite (= (str.len %s) 0) (_ bv0 64) #xffffffffffffffff) (ite (= (str.len %s) 0) (_ bv1 64) (ite (= %s %s) (_ bv0 64) (ite (str.< %s %s) #xffffffffffffffff (_ bv1 64)))))", a, b, b, a, b, a, b)}, nil
	case "EqualFold":
		if err := need(ss...); err != nil {
			return nil, err
		}
		t.equalFoldFun()
		return []string{fmt.Sprintf("(s_equalfold %s (_ bv0 64) %s (_ bv0 64))", str(0), str(1))}, nil
	case "Cut":
		if err := need(ss...); err != nil {
			return nil, err
		}
		i := fmt.Sprintf("(str.indexof %s %s 0)", str(0), str(1))
		if t.lamDepth == 0 && !t.dependsOn(str(0), t.boundNow()) && !t.dependsOn(str(1), t.boundNow()) {
			// What comes before the first sep and what after it, named: the
			// solver puts the string back together from them at once, where
			// from substrings at an index it may not.
			before, after := t.declare("Cut.before", stringSort).term, t.declare("Cut.after", stringSort).term
			found := fmt.Sprintf("(str.contains %s %s)", str(0), str(1))
			t.assumptions = append(t.assumptions, fmt.Sprintf("(ite %s (and (= %s (str.++ %s %s %s)) (= %s (str.len %s))) (and (= %s %s) (= %s \"\")))",
				found, str(0), before, str(1), after, i, before, before, str(0), after))
			return []string{before, after, found}, nil
		}
		return []string{
			fmt.Sprintf("(ite (>= %s 0) (str.substr %s 0 %s) %s)", i, str(0), i, str(0)),
			fmt.Sprintf("(ite (>= %s 0) (str.substr %s (+ %s (str.len %s)) (str.len %s)) \"\")", i, str(0), i, str(1), str(0)),
			fmt.Sprintf("(>= %s 0)", i),
		}, nil
	case "CutPrefix", "TrimPrefix":
		if err := need(ss...); err != nil {
			return nil, err
		}
		has := fmt.Sprintf("(str.prefixof %s %s)", str(1), str(0))
		cut := fmt.Sprintf("(ite %s (str.substr %s (str.len %s) (str.len %s)) %s)", has, str(0), str(1), str(0), str(0))
		if e.Name == "TrimPrefix" {
			return []string{cut}, nil
		}
		return []string{cut, has}, nil
	case "CutSuffix", "TrimSuffix":
		if err := need(ss...); err != nil {
			return nil, err
		}
		has := fmt.Sprintf("(str.suffixof %s %s)", str(1), str(0))
		cut := fmt.Sprintf("(ite %s (str.substr %s 0 (- (str.len %s) (str.len %s))) %s)", has, str(0), str(0), str(1), str(0))
		if e.Name == "TrimSuffix" {
			return []string{cut}, nil
		}
		return []string{cut, has}, nil
	case "Trim", "TrimLeft", "TrimRight":
		if err := need(ss...); err != nil {
			return nil, err
		}
		f := map[string]string{"Trim": "s_trimset", "TrimLeft": "s_trimleftset", "TrimRight": "s_trimrightset"}[e.Name]
		return []string{fmt.Sprintf("(%s %s %s)", f, str(0), str(1))}, nil
	case "TrimSpace":
		if err := need(stringSort); err != nil {
			return nil, err
		}
		return []string{t.trimTerm(t.unicodePred("IsSpace"), str(0))}, nil
	case "Fields":
		if err := need(stringSort); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(s_fields_%s %s (_ bv0 64) (_ bv0 64) false)", t.byF(t.unicodePred("IsSpace"), false), str(0))}, nil
	case "Split", "SplitAfter", "SplitN", "SplitAfterN":
		n := "(- 1)"
		if strings.HasSuffix(e.Name, "N") {
			if err := need(stringSort, stringSort, goInt); err != nil {
				return nil, err
			}
			n = sint(2)
		} else if err := need(ss...); err != nil {
			return nil, err
		}
		save := "0"
		if strings.HasPrefix(e.Name, "SplitAfter") {
			save = fmt.Sprintf("(str.len %s)", str(1))
		}
		return []string{t.splitTerm(str(0), str(1), save, n)}, nil
	case "Join":
		if err := need(stringList, stringSort); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(s_join %s %s)", str(0), str(1))}, nil
	case "Repeat":
		if err := need(stringSort, goInt); err != nil {
			return nil, err
		}
		n := t.stringLength(args[0]).term
		k := args[1].term
		t.goObligation("panic", fmt.Sprintf("the count given to strings.Repeat at %s is not negative (in %s)", e.At, fr.f.Qualified),
			fmt.Sprintf("(bvslt %s (_ bv0 64))", k))
		product := fmt.Sprintf("(bvmul ((_ zero_extend 64) %s) ((_ zero_extend 64) %s))", n, k)
		t.goObligation("panic", fmt.Sprintf("the length strings.Repeat makes at %s fits in an int (in %s)", e.At, fr.f.Qualified),
			fmt.Sprintf("(bvugt %s ((_ zero_extend 64) #x7fffffffffffffff))", product))
		asked := len(t.pendings)
		// Go panics on a result longer than it can allocate, which takes no
		// memory to ask for: the limit is that of make.
		t.goObligation("allocation", fmt.Sprintf("the length strings.Repeat makes at %s is at most %d (in %s)", e.At, maxMake, fr.f.Qualified),
			fmt.Sprintf("(bvugt %s (_ bv%d 128))", product, maxMake))
		if len(t.pendings) > asked {
			t.pendings[asked].repeat = &repeated{of: args[0].term, count: k, path: t.pc, fits: t.reached[len(t.reached)-2]}
		}
		return []string{fmt.Sprintf("(s_repeat %s (bv2nat %s))", str(0), k)}, nil
	case "Replace", "ReplaceAll":
		n := "(- 1)"
		if e.Name == "Replace" {
			if err := need(stringSort, stringSort, stringSort, goInt); err != nil {
				return nil, err
			}
			n = sint(3)
		} else if err := need(stringSort, stringSort, stringSort); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(s_replace %s %s %s %s)", str(0), str(1), str(2), n)}, nil
	case "ToUpper", "ToLower", "ToTitle":
		if err := need(stringSort); err != nil {
			return nil, err
		}
		f, err := t.unicodeCaseFun(e.Name)
		if err != nil {
			return nil, err
		}
		return []string{t.mapTerm(f, str(0))}, nil
	case "ToValidUTF8":
		if err := need(ss...); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(s_valid %s %s (_ bv0 64) false)", str(0), str(1))}, nil
	case "Clone":
		if err := need(stringSort); err != nil {
			return nil, err
		}
		return []string{str(0)}, nil
	case "ContainsFunc", "IndexFunc", "LastIndexFunc", "TrimFunc", "TrimLeftFunc", "TrimRightFunc", "FieldsFunc", "Map":
		if err := need(stringSort); err != nil {
			return nil, err
		}
		if len(e.Funcs) != 1 {
			return nil, unsup("%s: strings.%s is given one function", e.At, e.Name)
		}
		f, err := t.stdFuncArg(fr, e, e.Funcs[0], e.Name == "Map")
		if err != nil {
			return nil, err
		}
		s := str(0)
		switch e.Name {
		case "Map":
			return []string{t.mapTerm(f, s)}, nil
		case "ContainsFunc":
			return []string{fmt.Sprintf("(bvsge (s_idx_%s %s (_ bv0 64)) (_ bv0 64))", t.byF(f, false), s)}, nil
		case "IndexFunc":
			return []string{fmt.Sprintf("(s_idx_%s %s (_ bv0 64))", t.byF(f, false), s)}, nil
		case "LastIndexFunc":
			return []string{fmt.Sprintf("(s_last_%s %s (s_n %s))", t.byF(f, false), s, s)}, nil
		case "TrimFunc":
			return []string{t.trimTerm(f, s)}, nil
		case "TrimLeftFunc":
			return []string{fmt.Sprintf("(s_trimleft_%s %s)", t.byF(f, false), s)}, nil
		case "TrimRightFunc":
			return []string{fmt.Sprintf("(s_trimright_%s %s)", t.byF(f, false), s)}, nil
		case "FieldsFunc":
			return []string{fmt.Sprintf("(s_fields_%s %s (_ bv0 64) (_ bv0 64) false)", t.byF(f, false), s)}, nil
		}
	}
	return nil, unsup("%s: strings.%s is not modeled", e.At, e.Name)
}

// unicodePred defines the classification name of the unicode package, and
// answers its function.
func (t *translator) unicodePred(name string) string {
	f, err := t.unicodeClassFun(name)
	if err != nil {
		panic(err)
	}
	return f
}

// stdFuncArg defines the function given to a function of strings as a
// function of the solver's of a rune, and answers its name: a function of
// the unicode package, or one of the module, which is expanded once, for a
// rune that may be any.
func (t *translator) stdFuncArg(fr *goFrame, e *goreader.Std, sf goreader.StdFunc, mapping bool) (string, error) {
	if sf.Unicode != "" {
		if _, ok := unicodeCases[sf.Unicode]; ok {
			if !mapping {
				return "", unsup("%s: unicode.%s given to strings.%s does not say whether a rune is one", e.At, sf.Unicode, e.Name)
			}
			return t.unicodeCaseFun(sf.Unicode)
		}
		if mapping {
			return "", unsup("%s: unicode.%s given to strings.Map does not map a rune", e.At, sf.Unicode)
		}
		return t.unicodeClassFun(sf.Unicode)
	}
	f := sf.Func
	if len(f.Params) != 1 || len(f.Results) != 1 {
		return "", unsup("%s: the function given to strings.%s does not take one rune", e.At, e.Name)
	}
	// Two packages of the module may have the same name: the function is
	// known by its import path.
	key := "std_func " + f.Pkg + " " + f.Qualified
	if name, ok := t.stdFuncs[key]; ok {
		return name, nil
	}
	name := t.fresh("fn_" + symbolPart(f.Qualified))
	// The rune is declared, as the element of a function given to map is:
	// what the function defines on the way, a branch's condition say, is
	// defined of it in the script too, where it is read in no obligation,
	// and in the function as lets.
	r := t.standIn("r", goRune).term
	t.boundRunes = append(t.boundRunes, r)
	defer func() { t.boundRunes = t.boundRunes[:len(t.boundRunes)-1] }()
	pendings, defs := len(t.pendings), len(t.defRecs)
	savedPC, savedReached, savedContract := t.pc, len(t.reached), t.inContract
	// What may go wrong in it is looked for even where it is first met in a
	// contract, which notes nothing of the kind: the function is kept for
	// every later call.
	t.pc, t.inContract = "true", false
	out, err := t.inlineGo(f, []val{{term: r, sort: goRune}})
	t.pc, t.inContract = savedPC, savedContract
	t.reached = t.reached[:savedReached]
	if err != nil {
		return "", err
	}
	if len(t.pendings) != pendings {
		// What it does wrong would be done at some rune of the string, which
		// is not asked: it is refused.
		t.pendings = t.pendings[:pendings]
		return "", unsup("%s: the function %s given to strings.%s may panic, which is not supported", e.At, f.Qualified, e.Name)
	}
	result := out[0]
	want := boolSort
	if mapping {
		want = goRune
	}
	if !result.sort.equal(want) && (!mapping || result.sort.bits != 32) {
		return "", unsup("%s: the function %s given to strings.%s does not give what it is given for", e.At, f.Qualified, e.Name)
	}
	t.funs = append(t.funs, fmt.Sprintf("(define-fun %s ((%s (_ BitVec 32))) %s %s)", name, r, want.smt(), t.letIn(defs, result.term)))
	if t.stdFuncs == nil {
		t.stdFuncs = map[string]string{}
	}
	t.stdFuncs[key] = name
	return name, nil
}

// repeated is what a call to strings.Repeat is given, for the question whether
// what it makes is short enough: the string and the count, the condition of the
// path to it, and the fact that the length fits in an int, asked just before.
type repeated struct{ of, count, path, fits string }

// unbounded reports whether the string is a parameter of the contract, one of
// params, that the script up to the goal, head, says nothing of but what holds
// of every string (bounds, and the bytes tied to its characters) and that its
// length times the count fits in an int. A name defined from the string stands
// for it, so anything else said of either, or a count or a path that reads one,
// is taken to bound it. So is any definition, one of defs, that takes arguments:
// a loop is one, and reads strings that the lines about it do not name.
func (r *repeated) unbounded(head string, defs []string, bounds map[string]bool, params []Param) bool {
	if !slices.ContainsFunc(params, func(p Param) bool { return p.Sym == r.of && p.Path == nil }) {
		return false
	}
	names := map[string]bool{r.of: true}
	reads := func(term string) bool {
		return slices.ContainsFunc(strings.FieldsFunc(term, func(c rune) bool { return strings.ContainsRune("() \n", c) }),
			func(w string) bool { return names[w] })
	}
	for _, d := range defs {
		name, value, ok := strings.Cut(d, " () ")
		name, plain := strings.CutPrefix(name, "(define-fun ")
		if !ok || !plain || strings.Contains(name, " ") {
			return false
		}
		if reads(value) {
			names[name] = true
		}
	}
	for line := range strings.Lines(head) {
		line = strings.TrimSuffix(line, "\n")
		said, ok := strings.CutPrefix(line, "(assert ")
		if !ok || strings.HasSuffix(line, boundMark) {
			continue
		}
		said = strings.TrimSuffix(said, ")")
		tie := strings.HasPrefix(said, "(=> (> (str.len "+r.of+") ") && strings.Contains(said, ") (= (byte_at "+r.of+" ")
		if !tie && !bounds[said] && said != r.fits && reads(said) {
			return false
		}
	}
	return !reads(r.count) && !reads(r.path)
}
