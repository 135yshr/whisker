package verify

import (
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/goreader"
)

// Unmarshal, as encoding/json/v2 does it under encoding/json's options. The
// input is first checked whole as JSON (j_check): a syntax error is the error
// Unmarshal gives, and nothing is written. Valid JSON is then decoded into the
// variable, by a function of the solver's for each type the reader planned:
//
//	(jd_T l x p rt sv)
//
// l is the input at the value, x the value decoded into, p where the value is
// (the JSON pointer jsontext keeps, written as encoding/json's errors write
// it), rt the name of the root type, and sv the first error so far, a type
// error or one a method gives, nil while there is none (a GoError: what a
// method gives is given as it is). It gives (jr v rest sv): the value
// written, the input after the value, and the first error. Of a slice, x and
// v are (jl list nil tail).
//
// What decoding does, with encoding/json's legacy flags:
//
//   - null leaves a bool, an integer, a string or a struct as it is
//     (MergeWithLegacySemantics), and makes a slice nil;
//   - a value of another kind than the type's is an error, which is kept if
//     it is the first, and decoding goes on past the value: the variable may
//     be partly written when Unmarshal gives an error;
//   - an integer is the number's digits, an error (number <literal>) when
//     it has a fraction or an exponent or is out of range; with the tag
//     option string, a string strconv.ParseInt reads, "null" leaving it;
//   - a bool with the tag option string is "true", "false" or "null";
//   - a struct's members are matched to its fields by name, then by the
//     first field whose name it equals under case folding; members of no
//     field are skipped, and a field named twice is decoded into twice;
//   - a map decoded from an object has each member's value, decoded into a
//     zero value, put under its key, in the map it held or in a new one
//     where it was nil; null makes it nil;
//   - a slice decoded from an array of n values is the n values, each
//     decoded into the element its array held at that index, which may be
//     past the slice's length (the tail the model keeps), or else into a
//     zero value; [] is an empty slice with no array, and so no tail.
//
// The message of a type error is UnmarshalTypeError's: json: cannot
// unmarshal V into Go struct field Root.path of type T, where the path is the
// keys and indexes from the root, each after a dot; "Go struct field " is
// left out when the path ends in an index, and with no path it is into Go
// value of type T.

// jsonDecodeDefs are the library's functions for decoding.
func jsonDecodeDefs() []string {
	return []string{
		// A key as a JSON pointer has it: ~ and / escaped, an invalid byte
		// U+FFFD.
		`(define-fun-rec j_pesc ((l JB)) JB (ite ((_ is jnil) l) jnil
 (let ((c (jhd l)))
 (ite (= c 126) (jcons 126 (jcons 48 (j_pesc (jtl l))))
 (ite (= c 47) (jcons 126 (jcons 49 (j_pesc (jtl l))))
 (ite (< c 128) (jcons c (j_pesc (jtl l)))
 (j_enc (ite (= (j_dsize l) 1) 65533 (j_drune l)) (j_pesc (j_drop l (j_dsize l))))))))))`,
		// Whether what follows the last dot of a path is digits, and some:
		// s is 0 past a dot, 1 past digits only, 2 past anything else.
		`(define-fun-rec j_ld ((l JB) (s Int)) Bool (ite ((_ is jnil) l) (= s 1)
 (let ((c (jhd l))) (j_ld (jtl l) (ite (= c 46) 0 (ite (and (j_isdigit c) (not (= s 2))) 1 2))))))`,
		// The kind of the value that starts with c, as the error names it.
		`(define-fun j_kind ((c Int)) String (ite (= c 34) "string" (ite (or (= c 116) (= c 102)) "bool"
 (ite (= c 110) "null" (ite (= c 91) "array" (ite (= c 123) "object" "number"))))))`,
		// The first error: sv, or the type error of the value v at p.
		`(define-fun j_terr ((sv GoError) (v String) (p JB) (rt String) (ty String) (e String)) GoError
 (ite ` + isNilError("sv") + ` (goerr ` + bvLit(errorMade, sort{bits: 32}) + ` (str.++ "json: cannot unmarshal " v
  (ite ((_ is jnil) p) (str.++ " into Go value of type " ty e)
  (str.++ " into " (ite (j_ld p 0) "" "Go struct field ") rt (j_str p) " of type " ty e)))) sv))`,
		// The bytes of l before rest, which is what follows them in l.
		`(define-fun j_raw ((l JB) (rest JB)) JB (j_take l (- (j_len l) (j_len rest))))`,
		// strconv.ParseInt and ParseUint, base 10, in [lo, hi].
		`(define-fun j_sdig ((l JB)) JN (ite ((_ is jnil) l) (jn false 0) (j_digits l 0)))`,
		`(define-fun-rec j_pis ((s JB) (lo Int) (hi Int)) JN
 (let ((sg (and ((_ is jcons) s) (or (= (jhd s) 45) (= (jhd s) 43)))))
 (let ((r (j_sdig (ite sg (jtl s) s))))
 (let ((v (ite (and sg (= (jhd s) 45)) (- (jn_v r)) (jn_v r))))
 (jn (and (jn_ok r) (<= lo v) (<= v hi)) v)))))`,
		`(define-fun-rec j_pus ((s JB) (hi Int)) JN (let ((r (j_sdig s))) (jn (and (jn_ok r) (<= (jn_v r) hi)) (jn_v r))))`,
	}
}

// jbLitOf is the bytes of s as a JB.
func jbLitOf(s string) string { return jbBefore(s, "jnil") }

// jsonFold is what j_fold makes of the name s, which is valid UTF-8.
func jsonFold(s string) string {
	var b []byte
	for _, r := range s {
		if r < utf8.RuneSelf {
			if 'a' <= r && r <= 'z' {
				r -= 'a' - 'A'
			}
			b = append(b, byte(r))
			continue
		}
		b = utf8.AppendRune(b, goreader.FoldRune(r))
	}
	return string(b)
}

// jsonValSort is the sort a decoder of the plan jt takes and gives.
func (t *translator) jsonValSort(jt *goreader.JSONType) string {
	s := t.goSort(jt.T)
	if jt.Kind == goreader.JSONSlice {
		return fmt.Sprintf("(JL %s)", s.smt())
	}
	return s.smt()
}

// jsonDecoder defines the function that decodes into a value of the plan jt,
// with the tag option string if quoted, as Go 1.27.0 reads it of a string if
// go1270 (see goreader.JSONField), and answers its name.
func (t *translator) jsonDecoder(at string, jt *goreader.JSONType, quoted, go1270 bool) (string, error) {
	st := t.useJSON()
	key := jsonKey(jt, quoted)
	if go1270 && quoted && jt.Kind == goreader.JSONString {
		key += "0"
	}
	if fns, ok := st.dec[key]; ok {
		return fns.write, nil
	}
	s := t.goSort(jt.T)
	v := t.jsonValSort(jt)
	base := symbolPart(key)
	name := t.fresh("jd_" + base)
	ty := stringLit(jt.Reflect)
	skip := "(j_skip l)"
	keep := fmt.Sprintf("(jr x %s sv)", skip)
	fail := func(value, rest, suffix string) string {
		return fmt.Sprintf("(jr x %s (j_terr sv %s p rt %s %s))", rest, value, ty, suffix)
	}
	other := fail("(j_kind c)", skip, `""`)
	null := jbLitOf("null")
	var body string
	var app, rem, elems, members string
	switch {
	case jt.UnmarshalJSON != nil:
		// The method is given the bytes of the value, null included, and
		// what it gives is what x becomes; its error is the first one, if
		// there is none before it, given as it is.
		fns, err := t.jsonUnmethod(at, jt.UnmarshalJSON, s)
		if err != nil {
			return "", err
		}
		body = fmt.Sprintf("(let ((r %s)) (let ((b (j_str (j_raw l r)))) (jr (%s x b) r (ite %s (%s x b) sv))))",
			skip, fns.write, isNilError("sv"), fns.err)
	case jt.UnmarshalText != nil:
		// null leaves x as it is; a string is given to the method, as the
		// bytes it says; anything else is an error.
		fns, err := t.jsonUnmethod(at, jt.UnmarshalText, s)
		if err != nil {
			return "", err
		}
		body = fmt.Sprintf(`(ite (= c 110) %s (ite (= c 34) (let ((u (j_uq (jtl l)))) (let ((b (j_str (jp_v u))))
 (jr (%s x b) (jp_rest u) (ite %s (%s x b) sv)))) %s))`,
			keep, fns.write, isNilError("sv"), fns.err, fail("(j_kind c)", skip, stringLit(": JSON value must be string type")))
	}
	switch kind := jt.Kind; {
	case body != "":
	case kind == goreader.JSONBool:
		lit := fmt.Sprintf("(jr (= c 116) %s sv)", skip)
		str := fail(`"string"`, skip, `""`)
		if quoted {
			lit = fail(`"bool"`, skip, `""`)
			str = fmt.Sprintf(`(let ((u (j_uq (jtl l)))) (let ((w (jp_v u)) (r (jp_rest u)))
 (ite (= w %s) (jr true r sv) (ite (= w %s) (jr false r sv) (ite (= w %s) (jr x r sv)
 %s)))))`, jbLitOf("true"), jbLitOf("false"), null, fail(`(str.++ "string " (j_str (j_raw l r)))`, "r", `": invalid syntax"`))
		}
		body = fmt.Sprintf("(ite (= c 110) %s (ite (or (= c 116) (= c 102)) %s (ite (= c 34) %s %s)))", keep, lit, str, other)
	case kind == goreader.JSONInt, kind == goreader.JSONUint:
		parse := fmt.Sprintf("(j_pus w %s)", new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(s.bits)), big.NewInt(1)))
		if s.signed {
			half := new(big.Int).Lsh(big.NewInt(1), uint(s.bits-1))
			parse = fmt.Sprintf("(j_pis w (- %s) %s)", half, new(big.Int).Sub(half, big.NewInt(1)))
		}
		// A negative number's bits are those of it plus 2^bits: int2bv
		// gives the same either way, but the solver sees the bits of a value
		// written and read again only in that form.
		bits := "(jn_v n)"
		if s.signed {
			bits = fmt.Sprintf("(ite (< (jn_v n) 0) (+ (jn_v n) %s) (jn_v n))", new(big.Int).Lsh(big.NewInt(1), uint(s.bits)))
		}
		set := fmt.Sprintf("(ite (jn_ok n) (jr ((_ int2bv %d) %s) r sv) %s)", s.bits, bits, fail(`(str.++ "number " (j_str w))`, "r", `""`))
		num := fmt.Sprintf("(let ((tk (j_tok l))) (let ((w (jp_v tk)) (r (jp_rest tk))) (let ((n %s)) %s)))", parse, set)
		str := fail(`"string"`, skip, `""`)
		if quoted {
			num = fail(`"number"`, skip, `""`)
			str = fmt.Sprintf("(let ((u (j_uq (jtl l)))) (let ((w (jp_v u)) (r (jp_rest u))) (ite (= w %s) (jr x r sv) (let ((n %s)) %s))))", null, parse, set)
		}
		body = fmt.Sprintf("(ite (= c 110) %s (ite (or (= c 45) (j_isdigit c)) %s (ite (= c 34) %s %s)))", keep, num, str, other)
	case kind == goreader.JSONString:
		str := "(let ((u (j_uq (jtl l)))) (jr (j_str (jp_v u)) (jp_rest u) sv))"
		switch {
		case quoted && go1270:
			// The string's bytes, read again as a string: with Go
			// 1.27.0, what they say is null leaves x as it is.
			str = fmt.Sprintf(`(let ((u (j_uq (jtl l)))) (let ((w (jp_v u)) (r (jp_rest u)))
 (let ((e (ite ((_ is jnil) w) %s (ite (= (jhd w) 34) (j_auq (jtl w) "") (j_ec w %s)))))
 (ite (= e "") (let ((v (jp_v (j_uq (jtl w))))) (jr (ite (= v %s) x (j_str v)) r sv))
 %s))))`, stringLit(jsonEOF), stringLit("looking for beginning of object key string"), null, fail(`"string"`, "r", `(str.++ ": " e)`))
		case quoted:
			// From Go 1.27.1, the bytes null leave x as it is, and
			// otherwise they are read again as a string.
			str = fmt.Sprintf(`(let ((u (j_uq (jtl l)))) (let ((w (jp_v u)) (r (jp_rest u)))
 (ite (= w %s) (jr x r sv)
 (let ((e (ite ((_ is jnil) w) %s (ite (= (jhd w) 34) (j_auq (jtl w) "") (j_ec w %s)))))
 (ite (= e "") (jr (j_str (jp_v (j_uq (jtl w)))) r sv)
 %s)))))`, null, stringLit(jsonEOF), stringLit("looking for beginning of object key string"), fail(`"string"`, "r", `(str.++ ": " e)`))
		}
		body = fmt.Sprintf("(ite (= c 110) %s (ite (= c 34) %s %s))", keep, str, other)
	case kind == goreader.JSONSlice:
		if jt.Elem.Kind == goreader.JSONSlice {
			return "", unsup("%s: encoding/json of a slice of slices is not modeled", at)
		}
		ed, err := t.jsonDecoder(at, jt.Elem, false, false)
		if err != nil {
			return "", err
		}
		ls := s.smt()
		nilL := nilOf(s)
		cons := func(h, tl string) string { return fmt.Sprintf("(cons_%s %s %s)", ls, h, tl) }
		app, rem, elems = t.fresh("jd_app_"+base), t.fresh("jd_rem_"+base), t.fresh("jd_elems_"+base)
		zero := t.goZero(jt.Elem.T).term
		t.funs = append(t.funs,
			fmt.Sprintf("(define-fun-rec %s ((a %s) (b %s)) %s (ite %s b %s))", app, ls, ls, ls, isNil(s, "a"), cons(hd(s, "a"), fmt.Sprintf("(%s %s b)", app, tl(s, "a")))),
			fmt.Sprintf("(define-fun-rec %s ((d %s) (b %s)) %s (ite %s b (ite %s %s (%s %s %s))))", rem, ls, ls, ls, isNil(s, "d"), isNil(s, "b"), nilL, rem, tl(s, "d"), tl(s, "b")),
			fmt.Sprintf(`(define-fun-rec %s ((l JB) (b %s) (i Int) (p JB) (rt String) (sv GoError)) (JR %s)
 (ite ((_ is jnil) l) (jr %s jnil sv)
 (let ((r (%s l (ite %s %s %s) (j_app p (jcons 46 (j_itoa i jnil))) rt sv)))
 (let ((nx (j_ws (jr_rest r))))
 (ite (and ((_ is jcons) nx) (= (jhd nx) 44))
  (let ((rs (%s (j_ws (jtl nx)) (ite %s %s %s) (+ i 1) p rt (jr_sv r)))) (jr %s (jr_rest rs) (jr_sv rs)))
  (jr %s (ite ((_ is jcons) nx) (jtl nx) jnil) (jr_sv r)))))))`,
				elems, ls, ls, nilL, ed, isNil(s, "b"), zero, hd(s, "b"),
				elems, isNil(s, "b"), nilL, tl(s, "b"), cons("(jr_v r)", "(jr_v rs)"),
				cons("(jr_v r)", nilL)))
		body = fmt.Sprintf(`(ite (= c 110) (jr (jl %s true %s) %s sv)
 (ite (= c 91) (let ((a (j_ws (jtl l))))
  (ite (and ((_ is jcons) a) (= (jhd a) 93)) (jr (jl %s false %s) (jtl a) sv)
  (let ((b (%s (jl_v x) (jl_tail x)))) (let ((r (%s a b 0 p rt sv))) (jr (jl (jr_v r) false (%s (jr_v r) b)) (jr_rest r) (jr_sv r))))))
 %s))`, nilL, nilL, skip, nilL, nilL, app, elems, rem, other)
	case kind == goreader.JSONArray:
		// Each element is decoded into the one it holds, as Go merges; a
		// JSON array shorter leaves the rest zero, and one longer has the
		// values past the last element skipped.
		ed, err := t.jsonDecoder(at, jt.Elem, false, false)
		if err != nil {
			return "", err
		}
		ls := s.smt()
		nilL := nilOf(s)
		cons := func(h, tl string) string { return fmt.Sprintf("(cons_%s %s %s)", ls, h, tl) }
		zr, elemsA := t.fresh("jd_zr_"+base), t.fresh("jd_elems_"+base)
		zero := t.goZero(jt.Elem.T).term
		t.funs = append(t.funs,
			fmt.Sprintf("(define-fun-rec %s ((b %s)) %s (ite %s %s %s))", zr, ls, ls, isNil(s, "b"), nilL, cons(zero, fmt.Sprintf("(%s %s)", zr, tl(s, "b")))),
			fmt.Sprintf(`(define-fun-rec %s ((l JB) (b %s) (i Int) (p JB) (rt String) (sv GoError)) (JR %s)
 (ite %s (jr %s (j_skel l) sv)
 (let ((r (%s l %s (j_app p (jcons 46 (j_itoa i jnil))) rt sv)))
 (let ((nx (j_ws (jr_rest r))))
 (ite (and ((_ is jcons) nx) (= (jhd nx) 44))
  (let ((rs (%s (j_ws (jtl nx)) %s (+ i 1) p rt (jr_sv r)))) (jr %s (jr_rest rs) (jr_sv rs)))
  (jr %s (ite ((_ is jcons) nx) (jtl nx) jnil) (jr_sv r)))))))`,
				elemsA, ls, ls, isNil(s, "b"), nilL, ed, hd(s, "b"),
				elemsA, tl(s, "b"), cons("(jr_v r)", "(jr_v rs)"),
				cons("(jr_v r)", fmt.Sprintf("(%s %s)", zr, tl(s, "b")))))
		body = fmt.Sprintf(`(ite (= c 110) %s
 (ite (= c 91) (let ((a (j_ws (jtl l))))
  (ite (and ((_ is jcons) a) (= (jhd a) 93)) (jr (%s x) (jtl a) sv) (%s a x 0 p rt sv)))
 %s))`, keep, zr, elemsA, other)
	case kind == goreader.JSONPointer:
		// null makes it nil; anything else is decoded into what it
		// points at, a zero value made where it is nil.
		ed, err := t.jsonDecoder(at, jt.Elem, false, false)
		if err != nil {
			return "", err
		}
		into := fmt.Sprintf("(ite %s %s %s)", isNilPtr(s, "x"), t.goZero(jt.Elem.T).term, deref(s, "x").term)
		body = fmt.Sprintf("(ite (= c 110) (jr %s %s sv) (let ((r (%s l %s p rt sv))) (jr %s (jr_rest r) (jr_sv r))))",
			ptrNil(s), skip, ed, into, ptrTo(s, "(jr_v r)"))
	case kind == goreader.JSONMap:
		// null makes it nil; an object puts each member's value, decoded
		// into a zero value, under its key, into the map, made first where
		// it is nil.
		ed, err := t.jsonDecoder(at, jt.Elem, false, false)
		if err != nil {
			return "", err
		}
		mf := t.mapFuns(s)
		zero := t.goZero(jt.Elem.T).term
		entries := t.fresh("jd_entries_" + base)
		members = entries
		t.funs = append(t.funs, fmt.Sprintf(`(define-fun-rec %s ((l JB) (x %s) (p JB) (rt String) (sv GoError)) (JR %s)
 (ite ((_ is jnil) l) (jr x jnil sv)
 (ite (= (jhd l) 125) (jr x (jtl l) sv)
 (let ((u (j_uq (jtl l))))
 (let ((k (jp_v u)))
 (let ((v0 (j_ws (jtl (j_ws (jp_rest u))))) (q (j_app p (jcons 46 (j_pesc k)))))
 (let ((r (%s v0 %s q rt sv)))
 (let ((m (%s (%s x) (%s x) (j_str k) (jr_v r))))
 (let ((nx (j_ws (jr_rest r))))
 (ite (and ((_ is jcons) nx) (= (jhd nx) 44))
  (%s (j_ws (jtl nx)) m p rt (jr_sv r))
  (jr m (ite ((_ is jcons) nx) (jtl nx) jnil) (jr_sv r))))))))))))`,
			entries, s.smt(), s.smt(), ed, zero, mf.put, mf.keys, mf.vals, entries))
		body = fmt.Sprintf("(ite (= c 110) (jr %s %s sv) (ite (= c 123) (%s (j_ws (jtl l)) (ite %s %s x) p rt sv) %s))",
			mapNil(s), skip, entries, isNilMap(s, "x"), mapEmpty(s), other)
	case kind == goreader.JSONStruct:
		m, err := t.jsonMembers(at, jt, s, base)
		if err != nil {
			return "", err
		}
		members = m
		body = fmt.Sprintf("(ite (= c 110) %s (ite (= c 123) (%s (j_ws (jtl l)) x p rt sv) %s))", keep, members, other)
	default:
		return "", unsup("%s: json.Unmarshal into %s is not modeled", at, jt.Reflect)
	}
	t.funs = append(t.funs, fmt.Sprintf("(define-fun-rec %s ((l JB) (x %s) (p JB) (rt String) (sv GoError)) (JR %s) (ite ((_ is jnil) l) (jr x jnil sv) (let ((c (jhd l))) %s)))", name, v, v, body))
	st.dec[key] = jsonFns{write: name}
	p := st.plan(key, jt, quoted, s)
	p.jd, p.app, p.rem, p.elemsD, p.members = name, app, rem, elems, members
	return name, nil
}

// jsonMembers defines the function that decodes the members of an object
// into a struct of the plan jt, from l past { or a comma, and answers its
// name.
func (t *translator) jsonMembers(at string, jt *goreader.JSONType, s sort, base string) (string, error) {
	vs := s.data.variants[0]
	// set is x with the field i decoded as the result r.
	set := func(i int, slice bool) string {
		terms := make([]string, len(vs.fields))
		for j, f := range vs.fields {
			switch {
			case !f.hidden && j == i && slice:
				terms[j] = "(jl_v (jr_v r))"
			case !f.hidden && j == i:
				terms[j] = "(jr_v r)"
			case f.hidden && f.of == i && strings.HasSuffix(f.name, "$nil"):
				terms[j] = "(jl_nil (jr_v r))"
			case f.hidden && f.of == i:
				terms[j] = "(jl_tail (jr_v r))"
			default:
				terms[j] = fmt.Sprintf("(%s x)", f.sel)
			}
		}
		return vs.build(terms)
	}
	field := make([]string, len(jt.Fields))
	for k, f := range jt.Fields {
		dec, err := t.jsonDecoder(at, f.T, f.Quoted, f.QuotedNull0)
		if err != nil {
			return "", err
		}
		sel := vs.fields[f.Index].sel
		into := fmt.Sprintf("(%s x)", sel)
		slice := f.T.Kind == goreader.JSONSlice
		if slice {
			n, tl := hiddenSel(s, f.Index, "nil"), hiddenSel(s, f.Index, "tail")
			if n == "" || tl == "" {
				return "", unsup("%s: no nil or tail of %s", at, sel)
			}
			into = fmt.Sprintf("(jl (%s x) (%s x) (%s x))", sel, n, tl)
		}
		field[k] = fmt.Sprintf("(let ((r (%s v0 %s q rt sv))) (jr %s (jr_rest r) (jr_sv r)))", dec, into, set(f.Index, slice))
	}
	chain := "(jr x (j_skip v0) sv)"
	for k := len(jt.Fields) - 1; k >= 0; k-- {
		chain = fmt.Sprintf("(ite (= fk %s) %s %s)", jbLitOf(jsonFold(jt.Fields[k].Name)), field[k], chain)
	}
	chain = fmt.Sprintf("(let ((fk (j_fold k))) %s)", chain)
	for k := len(jt.Fields) - 1; k >= 0; k-- {
		chain = fmt.Sprintf("(ite (= k %s) %s %s)", jbLitOf(jt.Fields[k].Name), field[k], chain)
	}
	name := t.fresh("jd_members_" + base)
	t.funs = append(t.funs, fmt.Sprintf(`(define-fun-rec %s ((l JB) (x %s) (p JB) (rt String) (sv GoError)) (JR %s)
 (ite ((_ is jnil) l) (jr x jnil sv)
 (ite (= (jhd l) 125) (jr x (jtl l) sv)
 (let ((u (j_uq (jtl l))))
 (let ((k (jp_v u)))
 (let ((v0 (j_ws (jtl (j_ws (jp_rest u))))) (q (j_app p (jcons 46 (j_pesc k)))))
 (let ((m %s))
 (let ((nx (j_ws (jr_rest m))))
 (ite (and ((_ is jcons) nx) (= (jhd nx) 44))
  (%s (j_ws (jtl nx)) (jr_v m) p rt (jr_sv m))
  (jr (jr_v m) (ite ((_ is jcons) nx) (jtl nx) jnil) (jr_sv m)))))))))))`, name, s.smt(), s.smt(), chain, name))
	return name, nil
}

// jsonUnmethod defines the functions of what the method m, an UnmarshalJSON
// or UnmarshalText read as writing what its receiver points at, makes of a
// value x of the sort s given the bytes b, and of the error it gives: its
// body, read once for an x and a b that may be any.
func (t *translator) jsonUnmethod(at string, m *goreader.Func, s sort) (jsonFns, error) {
	if !m.WritesRecv || len(m.Params) != 2 {
		return jsonFns{}, unsup("%s: %s is not read as encoding/json calls it", at, m.Qualified)
	}
	bs := t.goSort(m.Params[1].Type)
	if !bs.isStr {
		return jsonFns{}, unsup("%s: %s does not take a slice of bytes", at, m.Qualified)
	}
	x := t.standIn("recv", s).term
	b := t.standIn("raw", bs).term
	pendings, defs, decls, assumptions := len(t.pendings), len(t.defRecs), len(t.decls), len(t.assumptions)
	savedPC, savedReached, savedContract := t.pc, len(t.reached), t.inContract
	t.pc, t.inContract = "true", false
	res, err := t.inlineGo(m, []val{{term: x, sort: s}, {term: b, sort: bs}})
	t.pc, t.inContract = savedPC, savedContract
	t.reached = t.reached[:savedReached]
	if err != nil {
		return jsonFns{}, err
	}
	if len(t.pendings) != pendings || len(t.decls) != decls || len(t.assumptions) != assumptions {
		t.pendings = t.pendings[:pendings]
		return jsonFns{}, unsup("%s: %s, which encoding/json calls, may panic or holds what the model does not know of every value: it is not modeled", at, m.Qualified)
	}
	if len(res) != 2 || !res[0].sort.equal(s) || !res[1].sort.equal(errorSort) {
		return jsonFns{}, unsup("%s: %s does not give what its receiver points at and an error", at, m.Qualified)
	}
	v, e := t.letIn(defs, res[0].term), t.letIn(defs, res[1].term)
	v, e = renameSym(renameSym(v, x, "x"), b, "b"), renameSym(renameSym(e, x, "x"), b, "b")
	fns := jsonFns{write: t.fresh("ju_" + symbolPart(m.Qualified)), err: t.fresh("ju_err_" + symbolPart(m.Qualified))}
	t.funs = append(t.funs,
		fmt.Sprintf("(define-fun %s ((x %s) (b %s)) %s %s)", fns.write, s.smt(), bs.smt(), s.smt(), v),
		fmt.Sprintf("(define-fun %s ((x %s) (b %s)) GoError %s)", fns.err, s.smt(), bs.smt(), e))
	return fns, nil
}

// stdUnmarshal is x, err = json.Unmarshal(data, x), x holding its zero
// value.
func (t *translator) stdUnmarshal(e *goreader.Std, args []val, res []sort) ([]string, error) {
	jt := e.JSON
	if jt == nil || len(args) != 2 || !args[0].sort.isStr || len(res) != 2 || !res[1].equal(errorSort) {
		return nil, unsup("%s: json.Unmarshal is not modeled here", e.At)
	}
	dec, err := t.jsonDecoder(e.At.String(), jt, false, false)
	if err != nil {
		return nil, err
	}
	for _, c := range jsonSamplesOf(jt) {
		if !slices.Contains(t.jsonSamples, c) {
			t.jsonSamples = append(t.jsonSamples, c)
		}
	}
	x := args[1]
	cur := x.term
	if jt.Kind == goreader.JSONSlice {
		cur = fmt.Sprintf("(jl %s %s %s)", x.term, t.nilOf(x), nilOf(x.sort))
	}
	syn := t.define("json_syn", val{term: fmt.Sprintf("(j_check (j_of %s))", args[0].term), sort: stringSort}).term
	r := fmt.Sprintf("(%s (j_ws (j_of %s)) %s jnil %s %s)", dec, args[0].term, cur, stringLit(jt.Name), nilError)
	out := fmt.Sprintf("(jr_v %s)", r)
	if jt.Kind == goreader.JSONSlice {
		// Go sets the slice to nil on null, and to one not nil on [...];
		// on a syntax error it is left as it was.
		t.unmarshalNil = fmt.Sprintf(`(ite (= %s "") (jl_nil %s) %s)`, syn, out, t.nilOf(x))
		out = fmt.Sprintf("(jl_v %s)", out)
	}
	t.need(errorSort)
	return []string{
		fmt.Sprintf(`(ite (= %s "") %s %s)`, syn, out, x.term),
		fmt.Sprintf(`(ite (= %s "") (jr_sv %s) (goerr %s %s))`, syn, r, bvLit(errorMade, sort{bits: 32}), syn),
	}, nil
}

// jsonSamplesOf are a few texts that are read as a value of jt, the simple ones
// first: of a struct, an object with one of its fields.
func jsonSamplesOf(jt *goreader.JSONType) []string {
	switch jt.Kind {
	case goreader.JSONBool:
		return []string{"true", "false"}
	case goreader.JSONInt:
		return []string{"-1", "1", "0"}
	case goreader.JSONUint:
		return []string{"1", "0"}
	case goreader.JSONString:
		return []string{`"a"`, `""`}
	case goreader.JSONSlice, goreader.JSONArray:
		return []string{"[]"}
	case goreader.JSONMap:
		return []string{"{}"}
	case goreader.JSONStruct:
	default:
		return nil
	}
	// The first text of each field, and then the second of each.
	out := []string{"{}"}
	for k := range 2 {
		for _, f := range jt.Fields {
			values := []string(nil)
			if f.T.Kind != goreader.JSONStruct {
				values = jsonSamplesOf(f.T)
			}
			if k >= len(values) {
				continue
			}
			name, err := json.Marshal(f.Name)
			value := values[k]
			if f.Quoted {
				var quoted []byte
				quoted, _ = json.Marshal(value)
				value = string(quoted)
			}
			if err == nil {
				out = append(out, "{"+string(name)+":"+value+"}")
			}
		}
	}
	return out
}
