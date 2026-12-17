package verify

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// Marshal, as encoding/json/v2 does it under encoding/json's options: for
// each type the reader planned (goreader.JSONType), a function of the
// solver's writes the bytes of a value of it, as a JB before the bytes k:
//
//	(jm_T x d k)
//
// and another the message of the first error writing it gives, "" when it
// gives none:
//
//	(je_T x d)
//
// d is the depth jsontext is at where the value is written: the top-level
// value's is 1, and a value in an object or an array is one deeper. It
// matters only to what a MarshalJSON method writes, which jsontext reads
// again (WriteValue), and refuses past its depth (see jsonsyntax.go).
//
// What a value is written as:
//
//   - a bool, true or false; an integer, its decimal digits; a string,
//     appendString's escaping (j_esc); with the tag option string, each
//     within quotes;
//   - a slice, null if it is nil, [] if it is empty, else its elements;
//   - a struct, its fields that omitempty does not leave out, in order;
//   - a map, null if it is nil, and otherwise an object of its keys, written
//     as strings are, in the order of their bytes, each with its value;
//   - a value whose type has a MarshalJSON method, what the method gives,
//     read again by WriteValue (j_rv), which leaves out white space and
//     escapes <, >, & and U+2028 and U+2029 in strings; one with a
//     MarshalText method, the text as a string.
//
// A method's error, or a MarshalJSON that gives what is not one JSON value,
// is the error Marshal gives: json: error calling MarshalJSON for type *T:
// and the message, encoding/json/v2 naming the type of the value's address.

// jsonState is what the model of encoding/json has put in the script.
type jsonState struct {
	// enc and dec are the names of the functions of each type's plan, by
	// the type's key.
	enc, dec map[string]jsonFns
	// bytesOf are the functions from a list of bytes to a JB, by the sort.
	bytesOf map[string]string
	// plans are the plans by their keys, in the order they were made, each
	// after those it is made of, and lemmas what they say (see
	// jsonlemma.go).
	plans     map[string]*jsonPlan
	planOrder []string
	lemmas    *jsonLemmaSet
}

type jsonFns struct {
	write, err string
	// noErr is whether the plan gives no error for any value: then its err
	// is "" by its definition, and not by what the solver would have to
	// show of each element of a list by induction.
	noErr bool
}

// useJSON puts the model's datatypes and library in the script, once.
func (t *translator) useJSON() *jsonState {
	if t.json == nil {
		t.json = &jsonState{enc: map[string]jsonFns{}, dec: map[string]jsonFns{}, bytesOf: map[string]string{}}
		t.usesStrings = true
		// The decoder keeps the first error as a GoError (see JR).
		t.need(errorSort)
		t.datatypes = append(t.datatypes, jsonDatatypes...)
		t.funs = append(t.funs, jsonLibrary()...)
	}
	return t.json
}

// jsonKey is how a plan is known: its type, and the tag option string.
func jsonKey(jt *goreader.JSONType, quoted bool) string {
	key := jt.Key
	if key == "" {
		key = jt.Reflect
	}
	if quoted {
		return key + ",string"
	}
	return key
}

// intOf is the integer a bit-vector of the sort s stands for.
func intOf(x string, s sort) string {
	if !s.signed {
		return fmt.Sprintf("(bv2nat %s)", x)
	}
	return fmt.Sprintf("(ite (bvslt %s %s) (- (bv2nat %s) %s) (bv2nat %s))", x, bvLit(0, s), x, new(big.Int).Lsh(big.NewInt(1), uint(s.bits)).String(), x)
}

// jbBefore is the bytes of s before the JB k.
func jbBefore(s, k string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		fmt.Fprintf(&b, "(jcons %d ", s[i])
	}
	b.WriteString(k)
	b.WriteString(strings.Repeat(")", len(s)))
	return b.String()
}

// jsonEmpty says of x, a value of the plan jt, whether omitempty leaves it out
// (isLegacyEmpty).
func jsonEmpty(jt *goreader.JSONType, x string, s sort) string {
	switch jt.Kind {
	case goreader.JSONBool:
		return fmt.Sprintf("(not %s)", x)
	case goreader.JSONInt, goreader.JSONUint:
		return fmt.Sprintf("(= %s %s)", x, bvLit(0, s))
	case goreader.JSONString:
		return fmt.Sprintf(`(= %s "")`, x)
	case goreader.JSONSlice:
		return isNil(s, x)
	case goreader.JSONArray:
		return fmt.Sprint(jt.T.Len == 0)
	case goreader.JSONPointer:
		return isNilPtr(s, x)
	case goreader.JSONMap:
		ks, _, _ := mapParts(s)
		return fmt.Sprintf("(or %s %s)", isNilMap(s, x), isNil(ks, fmt.Sprintf("(%s %s)", s.data.variants[1].fields[0].sel, x)))
	}
	return "false"
}

// jsonEncoder defines the functions that write a value of the plan jt, with
// the tag option string if quoted, and answers their names. A slice's take
// whether it is nil after the value.
func (t *translator) jsonEncoder(at string, jt *goreader.JSONType, quoted bool) (jsonFns, error) {
	st := t.useJSON()
	key := jsonKey(jt, quoted)
	if fns, ok := st.enc[key]; ok {
		return fns, nil
	}
	s := t.goSort(jt.T)
	base := symbolPart(key)
	fns := jsonFns{write: t.fresh("jm_" + base), err: t.fresh("je_" + base)}
	params := fmt.Sprintf("((x %s) (d Int)", s.smt())
	var (
		elemsW string
		parts  []string
	)
	if jt.Kind == goreader.JSONSlice {
		params += " (n Bool)"
	}
	switch {
	case jt.MarshalJSON != nil || jt.MarshalText != nil:
		out, errMsg, err := t.jsonMethod(at, jt, s)
		if err != nil {
			return jsonFns{}, err
		}
		t.funs = append(t.funs,
			fmt.Sprintf("(define-fun %s %s (k JB)) JB %s)", fns.write, params, out),
			fmt.Sprintf("(define-fun %s %s) String %s)", fns.err, params, errMsg))
	case jt.Kind == goreader.JSONBool:
		w := `(ite x (jcons 116 (jcons 114 (jcons 117 (jcons 101 k)))) (jcons 102 (jcons 97 (jcons 108 (jcons 115 (jcons 101 k))))))`
		if quoted {
			w = `(jcons 34 (ite x (jcons 116 (jcons 114 (jcons 117 (jcons 101 (jcons 34 k))))) (jcons 102 (jcons 97 (jcons 108 (jcons 115 (jcons 101 (jcons 34 k))))))))`
		}
		t.jsonPlain(&fns, params, w)
	case jt.Kind == goreader.JSONInt || jt.Kind == goreader.JSONUint:
		w := fmt.Sprintf("(j_itoa %s k)", intOf("x", s))
		if quoted {
			w = fmt.Sprintf("(jcons 34 (j_itoa %s (jcons 34 k)))", intOf("x", s))
		}
		t.jsonPlain(&fns, params, w)
	case jt.Kind == goreader.JSONString:
		w := "(jcons 34 (j_esc (j_of x) true (jcons 34 k)))"
		if quoted {
			// The string written as JSON, written again as a string.
			w = "(jcons 34 (j_esc (jcons 34 (j_esc (j_of x) true (jcons 34 jnil))) true (jcons 34 k)))"
		}
		t.jsonPlain(&fns, params, w)
	case jt.Kind == goreader.JSONSlice:
		el, err := t.jsonEncoder(at, jt.Elem, false)
		if err != nil {
			return jsonFns{}, err
		}
		if jt.Elem.Kind == goreader.JSONSlice {
			return jsonFns{}, unsup("%s: encoding/json of a slice of slices is not modeled", at)
		}
		elems := t.fresh("jm_elems_" + base)
		elemsW = elems
		t.funs = append(t.funs,
			// The list is never empty where it is written, but its
			// definition answers k for one, so that it starts with an ite
			// on its argument: without, the solver unfolds it with no end.
			fmt.Sprintf("(define-fun-rec %s ((x %s) (d Int) (k JB)) JB (ite %s k (%s %s d (ite %s k (jcons 44 (%s %s d k))))))",
				elems, s.smt(), isNil(s, "x"), el.write, hd(s, "x"), isNil(s, tl(s, "x")), elems, tl(s, "x")),
			fmt.Sprintf("(define-fun %s %s (k JB)) JB (ite %s (ite n (jcons 110 (jcons 117 (jcons 108 (jcons 108 k)))) (jcons 91 (jcons 93 k))) (jcons 91 (%s x (+ d 1) (jcons 93 k)))))",
				fns.write, params, isNil(s, "x"), elems))
		if el.noErr {
			fns.noErr = true
			t.funs = append(t.funs, fmt.Sprintf("(define-fun %s %s) String \"\")", fns.err, params))
			break
		}
		elemErrs := t.fresh("je_elems_" + base)
		t.funs = append(t.funs,
			fmt.Sprintf("(define-fun-rec %s ((x %s) (d Int)) String (ite %s \"\" (let ((e (%s %s d))) (ite (= e \"\") (%s %s d) e))))",
				elemErrs, s.smt(), isNil(s, "x"), el.err, hd(s, "x"), elemErrs, tl(s, "x")),
			fmt.Sprintf("(define-fun %s %s) String (%s x (+ d 1)))", fns.err, params, elemErrs))
	case jt.Kind == goreader.JSONArray:
		// As a slice's, but never null.
		el, err := t.jsonEncoder(at, jt.Elem, false)
		if err != nil {
			return jsonFns{}, err
		}
		elems := t.fresh("jm_elems_" + base)
		t.funs = append(t.funs,
			fmt.Sprintf("(define-fun-rec %s ((x %s) (d Int) (k JB)) JB (ite %s k (%s %s d (ite %s k (jcons 44 (%s %s d k))))))",
				elems, s.smt(), isNil(s, "x"), el.write, hd(s, "x"), isNil(s, tl(s, "x")), elems, tl(s, "x")),
			fmt.Sprintf("(define-fun %s %s (k JB)) JB (ite %s (jcons 91 (jcons 93 k)) (jcons 91 (%s x (+ d 1) (jcons 93 k)))))",
				fns.write, params, isNil(s, "x"), elems))
		if el.noErr {
			fns.noErr = true
			t.funs = append(t.funs, fmt.Sprintf("(define-fun %s %s) String \"\")", fns.err, params))
			break
		}
		elemErrs := t.fresh("je_elems_" + base)
		t.funs = append(t.funs,
			fmt.Sprintf("(define-fun-rec %s ((x %s) (d Int)) String (ite %s \"\" (let ((e (%s %s d))) (ite (= e \"\") (%s %s d) e))))",
				elemErrs, s.smt(), isNil(s, "x"), el.err, hd(s, "x"), elemErrs, tl(s, "x")),
			fmt.Sprintf("(define-fun %s %s) String (%s x (+ d 1)))", fns.err, params, elemErrs))
	case jt.Kind == goreader.JSONPointer:
		// null, or what it points at, at the same depth.
		el, err := t.jsonEncoder(at, jt.Elem, false)
		if err != nil {
			return jsonFns{}, err
		}
		d := deref(s, "x").term
		t.funs = append(t.funs, fmt.Sprintf("(define-fun %s %s (k JB)) JB (ite %s %s (%s %s d k)))",
			fns.write, params, isNilPtr(s, "x"), jbBefore("null", "k"), el.write, d))
		if el.noErr {
			fns.noErr = true
			t.funs = append(t.funs, fmt.Sprintf("(define-fun %s %s) String \"\")", fns.err, params))
			break
		}
		t.funs = append(t.funs, fmt.Sprintf("(define-fun %s %s) String (ite %s \"\" (%s %s d)))", fns.err, params, isNilPtr(s, "x"), el.err, d))
	case jt.Kind == goreader.JSONMap:
		// null, {}, or each key as a string and its value, in the order of
		// the keys, which is the order of their bytes.
		el, err := t.jsonEncoder(at, jt.Elem, false)
		if err != nil {
			return jsonFns{}, err
		}
		mf := t.mapFuns(s)
		ks, vs, _ := mapParts(s)
		elems := t.fresh("jm_entries_" + base)
		elemsW = elems
		t.funs = append(t.funs,
			fmt.Sprintf(`(define-fun-rec %s ((ks %s) (vs %s) (d Int) (k JB)) JB (ite %s k
 (jcons 34 (j_esc (j_of %s) true (jcons 34 (jcons 58 (%s %s d (ite %s k (jcons 44 (%s %s %s d k))))))))))`,
				elems, ks.smt(), vs.smt(), isNil(ks, "ks"), hd(ks, "ks"), el.write, hd(vs, "vs"), isNil(ks, tl(ks, "ks")), elems, tl(ks, "ks"), tl(vs, "vs")),
			fmt.Sprintf("(define-fun %s %s (k JB)) JB (ite %s %s (ite %s (jcons 123 (jcons 125 k)) (jcons 123 (%s (%s x) (%s x) (+ d 1) (jcons 125 k))))))",
				fns.write, params, isNilMap(s, "x"), jbBefore("null", "k"), isNil(ks, fmt.Sprintf("(%s x)", mf.keys)), elems, mf.keys, mf.vals))
		if el.noErr {
			fns.noErr = true
			t.funs = append(t.funs, fmt.Sprintf("(define-fun %s %s) String \"\")", fns.err, params))
			break
		}
		elemErrs := t.fresh("je_entries_" + base)
		t.funs = append(t.funs,
			fmt.Sprintf("(define-fun-rec %s ((vs %s) (d Int)) String (ite %s \"\" (let ((e (%s %s d))) (ite (= e \"\") (%s %s d) e))))",
				elemErrs, vs.smt(), isNil(vs, "vs"), el.err, hd(vs, "vs"), elemErrs, tl(vs, "vs")),
			fmt.Sprintf("(define-fun %s %s) String (%s (%s x) (+ d 1)))", fns.err, params, elemErrs, mf.vals))
	case jt.Kind == goreader.JSONStruct:
		noErr, names, err := t.jsonStruct(at, jt, s, fns, base)
		if err != nil {
			return jsonFns{}, err
		}
		fns.noErr, parts = noErr, names
	default:
		return jsonFns{}, unsup("%s: encoding/json of %s is not modeled", at, jt.Reflect)
	}
	st.enc[key] = fns
	p := st.plan(key, jt, quoted, s)
	p.jm, p.elemsW, p.parts = fns.write, elemsW, parts
	return fns, nil
}

// jsonPlain defines the functions of a plan that writes w and gives no error.
func (t *translator) jsonPlain(fns *jsonFns, params, w string) {
	fns.noErr = true
	t.funs = append(t.funs,
		fmt.Sprintf("(define-fun %s %s (k JB)) JB %s)", fns.write, params, w),
		fmt.Sprintf("(define-fun %s %s) String \"\")", fns.err, params))
}

// jsonFieldArgs is the value of the field f of the struct x of the sort s,
// its depth, and for a slice whether it is nil: the arguments, but the text
// after, that the field's functions take.
func jsonFieldArgs(s sort, f goreader.JSONField, x string) (string, error) {
	sel := s.data.variants[0].fields[f.Index].sel
	v := fmt.Sprintf("(%s %s) (+ d 1)", sel, x)
	if f.T.Kind == goreader.JSONSlice {
		n := hiddenSel(s, f.Index, "nil")
		if n == "" {
			return "", fmt.Errorf("no nil of %s", sel)
		}
		return fmt.Sprintf("%s (%s %s)", v, n, x), nil
	}
	return v, nil
}

// jsonStruct defines the functions of a struct's plan: a function for each
// field, from it on, written first in the object or after another. It
// answers whether the plan gives no error for any value, and the functions'
// names.
func (t *translator) jsonStruct(at string, jt *goreader.JSONType, s sort, fns jsonFns, base string) (noErr bool, made []string, err error) {
	n := len(jt.Fields)
	type fieldFns struct {
		jsonFns
		args string
	}
	fs := make([]fieldFns, n)
	for i, f := range jt.Fields {
		ff, err := t.jsonEncoder(at, f.T, f.Quoted)
		if err != nil {
			return false, nil, err
		}
		args, err := jsonFieldArgs(s, f, "x")
		if err != nil {
			return false, nil, unsup("%s: %v", at, err)
		}
		fs[i] = fieldFns{ff, args}
	}
	// from(i, first) writes the fields from i on, then the closing brace.
	names := map[[2]int]string{}
	var from func(i int, first bool) string
	from = func(i int, first bool) string {
		if i == n {
			return "(jcons 125 k)"
		}
		fb := 0
		if first {
			fb = 1
		}
		if name, ok := names[[2]int{i, fb}]; ok {
			return fmt.Sprintf("(%s x d k)", name)
		}
		f := jt.Fields[i]
		lead := `"` + f.Name + `":`
		if !first {
			lead = "," + lead
		}
		w := jbBefore(lead, fmt.Sprintf("(%s %s %s)", fs[i].write, fs[i].args, from(i+1, false)))
		if f.OmitEmpty {
			sel := s.data.variants[0].fields[f.Index].sel
			w = fmt.Sprintf("(ite %s %s %s)", jsonEmpty(f.T, fmt.Sprintf("(%s x)", sel), t.goSort(f.T.T)), from(i+1, first), w)
		}
		name := t.fresh(fmt.Sprintf("jm_%s_%d", base, i))
		t.funs = append(t.funs, fmt.Sprintf("(define-fun %s ((x %s) (d Int) (k JB)) JB %s)", name, s.smt(), w))
		names[[2]int{i, fb}] = name
		made = append(made, name)
		return fmt.Sprintf("(%s x d k)", name)
	}
	body := from(0, true)
	errs := `""`
	noErr = true
	for i := n - 1; i >= 0; i-- {
		f := jt.Fields[i]
		if fs[i].noErr {
			continue
		}
		noErr = false
		e := fmt.Sprintf("(%s %s)", fs[i].err, fs[i].args)
		if f.OmitEmpty {
			sel := s.data.variants[0].fields[f.Index].sel
			e = fmt.Sprintf(`(ite %s "" %s)`, jsonEmpty(f.T, fmt.Sprintf("(%s x)", sel), t.goSort(f.T.T)), e)
		}
		errs = fmt.Sprintf(`(let ((e%d %s)) (ite (= e%d "") %s e%d))`, i, e, i, errs, i)
	}
	t.funs = append(t.funs,
		fmt.Sprintf("(define-fun %s ((x %s) (d Int) (k JB)) JB (jcons 123 %s))", fns.write, s.smt(), body),
		fmt.Sprintf("(define-fun %s ((x %s) (d Int)) String %s)", fns.err, s.smt(), errs))
	return noErr, made, nil
}

// jsonMethod is what a value x of the plan jt, whose type has a MarshalJSON
// or MarshalText method, is written as, before k, and the message of the
// error it gives: the method's body, read once for an x that may be any,
// and what encoding/json does with what it gives.
func (t *translator) jsonMethod(at string, jt *goreader.JSONType, s sort) (out, errMsg string, err error) {
	m, which := jt.MarshalJSON, "MarshalJSON"
	if m == nil {
		m, which = jt.MarshalText, "MarshalText"
	}
	x := t.declare("recv", s).term
	pendings, defs, decls, assumptions := len(t.pendings), len(t.defRecs), len(t.decls), len(t.assumptions)
	savedPC, savedReached, savedContract := t.pc, len(t.reached), t.inContract
	t.pc, t.inContract = "true", false
	res, err := t.inlineGo(m, []val{{term: x, sort: s}})
	t.pc, t.inContract = savedPC, savedContract
	t.reached = t.reached[:savedReached]
	if err != nil {
		return "", "", err
	}
	if len(t.pendings) != pendings || len(t.decls) != decls || len(t.assumptions) != assumptions {
		t.pendings = t.pendings[:pendings]
		return "", "", unsup("%s: %s, which encoding/json calls, may panic or holds what the model does not know of every value: it is not modeled", at, m.Qualified)
	}
	if len(res) != 2 || !res[0].sort.isStr || !res[1].sort.equal(errorSort) {
		return "", "", unsup("%s: %s does not give a slice of bytes and an error", at, m.Qualified)
	}
	b, e := t.letIn(defs, res[0].term), t.letIn(defs, res[1].term)
	prefix := stringLit(fmt.Sprintf("json: error calling %s for type *%s: ", which, jt.Reflect))
	// The receiver is the parameter x of the functions the caller defines.
	b, e = renameSym(b, x, "x"), renameSym(e, x, "x")
	if which == "MarshalText" {
		return fmt.Sprintf("(jcons 34 (j_esc (j_of %s) true (jcons 34 k)))", b),
			fmt.Sprintf(`(let ((err %s)) (ite %s "" (str.++ %s %s)))`, e, isNilError("err"), prefix, errorMessage("err")), nil
	}
	// WriteValue: white space, the value read again, white space, and
	// nothing more.
	rv := fmt.Sprintf("(j_wv (j_of %s) d)", b)
	return fmt.Sprintf("(j_app (jw_out %s) k)", rv),
		fmt.Sprintf(`(let ((err %s)) (ite %s (let ((w %s)) (ite (= (jw_err w) "") "" (str.++ %s (jw_err w)))) (str.++ %s %s)))`,
			e, isNilError("err"), rv, prefix, prefix, errorMessage("err")), nil
}

// renameSym replaces the symbol from with to in term, where it stands alone.
func renameSym(term, from, to string) string {
	var b strings.Builder
	isSym := func(c byte) bool { return c != ' ' && c != '(' && c != ')' && c != '\n' && c != '\t' && c != '"' }
	for i := 0; i < len(term); {
		if term[i] == '"' {
			j := i + 1
			for j < len(term) {
				if term[j] == '"' {
					if j+1 < len(term) && term[j+1] == '"' {
						j += 2
						continue
					}
					break
				}
				j++
			}
			b.WriteString(term[i:min(j+1, len(term))])
			i = j + 1
			continue
		}
		if strings.HasPrefix(term[i:], from) && (i == 0 || !isSym(term[i-1])) && (i+len(from) == len(term) || !isSym(term[i+len(from)])) {
			b.WriteString(to)
			i += len(from)
			continue
		}
		b.WriteByte(term[i])
		i++
	}
	return b.String()
}

// stdJSON is a call of Marshal, MarshalIndent, Valid or Unmarshal, as the
// reader reads it: the bytes of JSON are a string of the solver's.
func (t *translator) stdJSON(e *goreader.Std, args []val, res []sort) ([]string, error) {
	t.useJSON()
	switch e.Name {
	case "Valid":
		if len(args) != 1 || !args[0].sort.isStr {
			return nil, unsup("%s: json.Valid is given a value of an unexpected sort", e.At)
		}
		return []string{fmt.Sprintf(`(= (j_check (j_of %s)) "")`, args[0].term)}, nil
	case "Marshal", "MarshalIndent":
		if e.JSON == nil || len(res) != 2 || !res[0].isStr || !res[1].equal(errorSort) {
			return nil, unsup("%s: json.%s is not modeled here", e.At, e.Name)
		}
		fns, err := t.jsonEncoder(e.At.String(), e.JSON, false)
		if err != nil {
			return nil, err
		}
		x := args[0]
		a := x.term + " 1"
		if e.JSON.Kind == goreader.JSONSlice {
			a += " " + t.nilOf(x)
		}
		out := fmt.Sprintf("(%s %s jnil)", fns.write, a)
		if e.Name == "MarshalIndent" {
			if len(args) != 3 || !args[1].sort.isStr || !args[2].sort.isStr {
				return nil, unsup("%s: json.MarshalIndent is given a value of an unexpected sort", e.At)
			}
			out = fmt.Sprintf("(j_indent %s (j_of %s) (j_of %s))", out, args[1].term, args[2].term)
		}
		msg := t.define("json_err", val{term: fmt.Sprintf("(%s %s)", fns.err, a), sort: stringSort}).term
		t.need(errorSort)
		return []string{
			fmt.Sprintf(`(ite (= %s "") (j_str %s) "")`, msg, out),
			fmt.Sprintf(`(ite (= %s "") %s (goerr %s %s))`, msg, nilError, bvLit(errorMade, sort{bits: 32}), msg),
		}, nil
	case "Unmarshal":
		return t.stdUnmarshal(e, args, res)
	}
	return nil, unsup("%s: json.%s is not modeled", e.At, e.Name)
}
