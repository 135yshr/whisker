package verify

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"

	"github.com/135yshr/whisker/pkg/goreader"
)

// What a proof that a value written as JSON is read back, or is valid JSON,
// rests on: lemmas of each plan, which say of every value of its type what
// the solver would find only by induction over the bytes written.
//
// For a plan T, with jm_T its writer and jd_T its decoder (see jsonenc.go
// and jsondec.go), and k bytes that may follow a value (j_stop):
//
//   - head: jm_T x d k starts with a byte a value of T starts with, which is
//     no white space;
//   - bytes: jm_T x d k is bytes when k is;
//   - scan: jsontext scans jm_T x d k as one value, k after it;
//   - read: jd_T reads jm_T x d k into the zero value of T as x again, k
//     after it, with no error, when x is what JSON keeps (wf): its strings
//     are valid UTF-8. What is read is x with what JSON does not write zero
//     (norm): a field tagged "-" or unexported, the array of a slice past
//     its length, and that an empty slice is nil where omitempty leaves it
//     out.
//
// Each is proved when it is used, by a script of its own put to the solver
// before the obligations (see Run): one unfolding of T's functions, with the
// lemmas of the plans it is made of, and, for the elements of a slice,
// induction on the list. A lemma not proved is left out of the obligations,
// and so is one that rests on it. They rest on the lemmas of the library
// (see jsonlemmalib.go), proved by TestTheJSONLemmasHold.
//
// With the lemmas, the functions of the model are left undefined, said only
// by them (see opaqueMark): the solver then finds what they say at once, and
// does not unfold the functions with no end. The obligations are asked with
// and without them (see askIn).

// jsonPlan is what the model has defined of a plan: its functions, and the
// plans of its element or fields.
type jsonPlan struct {
	key    string
	jt     *goreader.JSONType
	quoted bool
	s      sort
	// jm writes a value, and parts are the functions that write a struct's
	// fields; elemsW writes the elements of a slice.
	jm, elemsW string
	parts      []string
	// jd decodes a value; elemsD the elements of an array, app and rem
	// append and drop lists of them (see jsonDecoder); members decodes the
	// members of an object.
	jd, elemsD, app, rem, members string
}

// plan is the plan of key, made when it is not yet.
func (st *jsonState) plan(key string, jt *goreader.JSONType, quoted bool, s sort) *jsonPlan {
	if p, ok := st.plans[key]; ok {
		return p
	}
	p := &jsonPlan{key: key, jt: jt, quoted: quoted, s: s}
	if st.plans == nil {
		st.plans = map[string]*jsonPlan{}
	}
	st.plans[key] = p
	st.planOrder = append(st.planOrder, key)
	return p
}

// jsonSideProof is a lemma's proof: the script, unsat when the lemma holds,
// and the keys of the lemmas it rests on, which must hold too.
type jsonSideProof struct {
	key    string
	deps   []string
	script string
}

// jsonLemmaSet is what the lemmas of the plans add to a script.
type jsonLemmaSet struct {
	// lines are the lemmas, each an assertion marked with the key of its
	// proof (see jsonKeyMark) when it has one.
	lines []string
	// opaque are the functions left undefined with the lemmas.
	opaque map[string]bool
	proofs []jsonSideProof
	// at is how many plans and definitions the script had when the set was
	// made.
	at [2]int
}

// jsonKeyMark is put after a lemma's assertion, before lemmaMark, with the
// key of its proof and a space and a semicolon after it: the line is left
// out of the script when the proof fails (see dropJSONLemmas).
const jsonKeyMark = " ; json="

// jsonKeepRec are the recursive functions of the library left defined with
// the lemmas: they unfold only as far as a constant.
var jsonKeepRec = map[string]bool{"j_lit": true, "j_short": true}

// jsonLemmaParts is a lemma: its variables, what it says of them, and the
// pattern it is instantiated by.
type jsonLemmaParts struct{ binders, body, pattern string }

func (l jsonLemmaParts) forall() string { return jsonForall(l.binders, l.body, l.pattern) }

// goal is the lemma's negation, its variables constants: unsat when it
// holds. extra are assertions of the constants.
func (l jsonLemmaParts) goal(extra ...string) string {
	var b strings.Builder
	for _, p := range smtTops(l.binders) {
		inner := strings.TrimSpace(p[1 : len(p)-1])
		i := strings.IndexAny(inner, " \t\n")
		fmt.Fprintf(&b, "(declare-const %s %s)\n", inner[:i], strings.TrimSpace(inner[i:]))
	}
	for _, e := range extra {
		fmt.Fprintf(&b, "(assert %s)\n", e)
	}
	fmt.Fprintf(&b, "(assert (not %s))\n(check-sat)\n", l.body)
	return b.String()
}

// jsonInfo is what the lemmas of a plan say of its values.
type jsonInfo struct {
	p     *jsonPlan
	heads string // of h, the byte a value starts with
	bound int    // the largest depth a value is scanned at
	zero  string
	// wf is what a value x must be to be read back, and norm what it is
	// read back as, of x and, for a slice, whether it is nil.
	wf   func(x string) string
	norm func(x, n string) string
	// el is a slice's element's.
	el *jsonInfo
	// read is whether the plan has a decoder, and its lemma of reading.
	read bool
	// keys are those of the plan's lemmas, and deps those of the lemmas its
	// proofs rest on.
	keys, deps []string
}

// slice says whether the plan is of a slice, whose functions take whether it
// is nil after the value.
func (i *jsonInfo) slice() bool { return i.p.jt.Kind == goreader.JSONSlice }

func (i *jsonInfo) binders() string {
	b := fmt.Sprintf("(x %s) (d Int)", i.p.s.smt())
	if i.slice() {
		b += " (n Bool)"
	}
	return b
}

func (i *jsonInfo) write(jm, k string) string {
	if i.slice() {
		return fmt.Sprintf("(%s x d n %s)", jm, k)
	}
	return fmt.Sprintf("(%s x d %s)", jm, k)
}

func (i *jsonInfo) head(jm string) jsonLemmaParts {
	m := i.write(jm, "k")
	return jsonLemmaParts{i.binders() + " (k JB)", fmt.Sprintf("(and ((_ is jcons) %s) (let ((h (jhd %s))) %s))", m, m, i.heads), m}
}

func (i *jsonInfo) bytes(jm string) jsonLemmaParts {
	m := i.write(jm, "k")
	return jsonLemmaParts{i.binders() + " (k JB)", fmt.Sprintf("(=> (j_bytes k) (j_bytes %s))", m), m}
}

func (i *jsonInfo) scan(jm, cv string) jsonLemmaParts {
	c := fmt.Sprintf("(%s %s dd)", cv, i.write(jm, "k"))
	return jsonLemmaParts{i.binders() + " (k JB) (dd Int)", fmt.Sprintf(`(=> (and (j_stop k) (<= 1 dd %d)) (= %s (jv k "")))`, i.bound, c), c}
}

// zeroOf says that z is what a value is decoded into for the lemma: the
// zero value, or for a slice no list and no array.
func (i *jsonInfo) zeroOf(z string) string {
	if i.slice() {
		s := i.p.s
		return fmt.Sprintf("(and %s %s)", isNil(s, "(jl_v "+z+")"), isNil(s, "(jl_tail "+z+")"))
	}
	return fmt.Sprintf("(= %s %s)", z, i.zero)
}

func (t *translator) jsonReadLemma(i *jsonInfo, jm, jd string) jsonLemmaParts {
	c := fmt.Sprintf(`(%s %s z p rt %s)`, jd, i.write(jm, "k"), nilError)
	pre := []string{"(j_stop k)", i.zeroOf("z")}
	if w := i.wf("x"); w != "true" {
		pre = append(pre, w)
	}
	return jsonLemmaParts{
		fmt.Sprintf("%s (k JB) (z %s) (p JB) (rt String)", i.binders(), t.jsonValSort(i.p.jt)),
		fmt.Sprintf(`(=> (and %s) (= %s (jr %s k %s)))`, strings.Join(pre, " "), c, i.norm("x", "n"), nilError),
		c,
	}
}

// The lemmas of the elements of a slice, said of the list x: written, they
// start as an element does, are bytes, are scanned as the rest of an array,
// and are read back.
func (i *jsonInfo) elemsWrite(w, x, k string) string { return fmt.Sprintf("(%s %s d %s)", w, x, k) }

func (i *jsonInfo) elemsHead(w, x string) jsonLemmaParts {
	m := i.elemsWrite(w, x, "k")
	return jsonLemmaParts{"(d Int) (k JB)", fmt.Sprintf("(=> (not %s) (and ((_ is jcons) %s) (let ((h (jhd %s))) %s)))", isNil(i.p.s, x), m, m, i.el.heads), m}
}

func (i *jsonInfo) elemsBytes(w, x string) jsonLemmaParts {
	m := i.elemsWrite(w, x, "k")
	return jsonLemmaParts{"(d Int) (k JB)", fmt.Sprintf("(=> (j_bytes k) (j_bytes %s))", m), m}
}

func (i *jsonInfo) elemsScan(w, cae, x string) jsonLemmaParts {
	c := fmt.Sprintf("(%s %s dd)", cae, i.elemsWrite(w, x, "(jcons 93 k)"))
	return jsonLemmaParts{"(d Int) (k JB) (dd Int)", fmt.Sprintf(`(=> (and (not %s) (<= 1 dd %d)) (= %s (jv k "")))`, isNil(i.p.s, x), i.el.bound, c), c}
}

func (i *jsonInfo) elemsRead(w, dec, x, at string) jsonLemmaParts {
	c := fmt.Sprintf(`(%s %s %s %s p rt %s)`, dec, i.elemsWrite(w, x, "(jcons 93 k)"), nilOf(i.p.s), at, nilError)
	return jsonLemmaParts{"(d Int) (k JB) (i Int) (p JB) (rt String)", fmt.Sprintf(`(=> (not %s) (= %s (jr %s k %s)))`, isNil(i.p.s, x), c, x, nilError), c}
}

// jsonLemmas are the lemmas of the plans the script has and their proofs.
func (t *translator) jsonLemmas() *jsonLemmaSet {
	st := t.json
	if st == nil {
		return nil
	}
	at := [2]int{len(st.planOrder), len(t.funs)}
	if st.lemmas != nil && st.lemmas.at == at {
		return st.lemmas
	}
	set := &jsonLemmaSet{opaque: map[string]bool{}, at: at}
	st.lemmas = set
	defs := map[string]smtDef{}
	for _, d := range t.funs {
		// An entry may hold several commands: each definition of each.
		var fs []smtDef
		for _, c := range smtTops(d) {
			fs = append(fs, splitDefs(c)...)
		}
		for _, f := range fs {
			defs[f.name] = f
			if f.rec && strings.HasPrefix(f.name, "j_") && !jsonKeepRec[f.name] {
				set.opaque[f.name] = true
			}
		}
	}
	infos := map[string]*jsonInfo{}
	var planLines []string
	for _, key := range st.planOrder {
		info := t.jsonPlanInfo(st.plans[key], infos)
		if info == nil {
			continue
		}
		infos[key] = info
		p := info.p
		for _, n := range append([]string{p.jm, p.elemsW}, p.parts...) {
			set.opaque[n] = true
		}
		if info.read {
			for _, n := range []string{p.jd, p.elemsD, p.app, p.rem, p.members} {
				set.opaque[n] = true
			}
		}
		delete(set.opaque, "")
		planLines = append(planLines, t.jsonPlanProofs(set, info, infos, defs)...)
	}
	if len(planLines) == 0 {
		return set
	}
	lib := []jsonLemma{lemOf, lemStr, lemBytesCons, lemWsKeep, lemWsSkip}
	if _, ok := defs["valid_from"]; ok {
		lib = append(lib, lemValidUTF8)
	}
	for _, f := range jsonFacts {
		set.lines = append(set.lines, fmt.Sprintf("(assert %s)%s", f, lemmaMark))
	}
	for _, l := range lib {
		set.lines = append(set.lines, fmt.Sprintf("(assert %s)%s", l.text, lemmaMark))
	}
	set.lines = append(set.lines, planLines...)
	return set
}

// jsonLine is the lemma l as a line of an obligation, marked with key.
func jsonLine(l jsonLemmaParts, key string) string {
	return fmt.Sprintf("(assert %s)%s%s ;%s", l.forall(), jsonKeyMark, key, lemmaMark)
}

// jsonPlanInfo is what the lemmas of the plan p say, or nil when it has
// none: a plan with a method or the tag option string, of a float or a map,
// a slice of what is not a bool or an integer, a struct with a field of
// such a plan, or one whose name a JSON string writes otherwise than as its
// bytes.
func (t *translator) jsonPlanInfo(p *jsonPlan, infos map[string]*jsonInfo) *jsonInfo {
	jt := p.jt
	if p.jm == "" || p.quoted || jt.MarshalJSON != nil || jt.MarshalText != nil {
		return nil
	}
	info := &jsonInfo{p: p, zero: t.goZero(jt.T).term, bound: jsonMaxDepth, read: p.jd != ""}
	info.wf = func(string) string { return "true" }
	info.norm = func(x, _ string) string { return x }
	switch jt.Kind {
	case goreader.JSONBool:
		info.heads = "(or (= h 116) (= h 102))"
	case goreader.JSONInt:
		info.heads = "(or (= h 45) (j_isdigit h))"
	case goreader.JSONUint:
		info.heads = "(j_isdigit h)"
	case goreader.JSONString:
		info.heads = "(= h 34)"
		info.wf = func(x string) string { return fmt.Sprintf("(j_utf8 (j_of %s))", x) }
	case goreader.JSONSlice:
		el := infos[jsonKey(jt.Elem, false)]
		k := jt.Elem.Kind
		if el == nil || p.elemsW == "" || k != goreader.JSONBool && k != goreader.JSONInt && k != goreader.JSONUint {
			return nil
		}
		info.el = el
		info.read = info.read && el.read && p.elemsD != ""
		info.heads = "(or (= h 110) (= h 91))"
		info.bound = el.bound - 1
		s := p.s
		info.norm = func(x, n string) string {
			return fmt.Sprintf("(jl %s (and %s %s) %s)", x, n, isNil(s, x), nilOf(s))
		}
		info.deps = append(info.deps, el.keys...)
	case goreader.JSONStruct:
		info.heads = "(= h 123)"
		vs := p.s.data.variants[0]
		byIndex := map[int]goreader.JSONField{}
		fieldInfo := map[int]*jsonInfo{}
		for _, f := range jt.Fields {
			fi := infos[jsonKey(f.T, f.Quoted)]
			if fi == nil || !jsonPlainName(f.Name) {
				return nil
			}
			byIndex[f.Index], fieldInfo[f.Index] = f, fi
			info.bound = min(info.bound, fi.bound-1)
			info.read = info.read && fi.read
			info.deps = append(info.deps, fi.keys...)
		}
		info.read = info.read && p.members != ""
		zero := info.zero
		info.wf = func(x string) string {
			var parts []string
			for _, f := range jt.Fields {
				if w := fieldInfo[f.Index].wf(fmt.Sprintf("(%s %s)", vs.fields[f.Index].sel, x)); w != "true" {
					parts = append(parts, w)
				}
			}
			switch len(parts) {
			case 0:
				return "true"
			case 1:
				return parts[0]
			}
			return "(and " + strings.Join(parts, " ") + ")"
		}
		info.norm = func(x, _ string) string {
			terms := make([]string, len(vs.fields))
			for j, fs := range vs.fields {
				own := fmt.Sprintf("(%s %s)", fs.sel, x)
				ofZero := fmt.Sprintf("(%s %s)", fs.sel, zero)
				if !fs.hidden {
					f, ok := byIndex[j]
					switch {
					case !ok:
						terms[j] = ofZero
					case f.T.Kind == goreader.JSONSlice:
						terms[j] = own
					default:
						terms[j] = fieldInfo[j].norm(own, "")
					}
					continue
				}
				f, ok := byIndex[fs.of]
				switch {
				case !ok:
					terms[j] = ofZero
				case strings.HasSuffix(fs.name, "$nil"):
					empty := isNil(vs.fields[fs.of].sort, fmt.Sprintf("(%s %s)", vs.fields[fs.of].sel, x))
					if f.OmitEmpty {
						terms[j] = empty
					} else {
						terms[j] = fmt.Sprintf("(and %s %s)", own, empty)
					}
				default:
					terms[j] = nilOf(fs.sort)
				}
			}
			return vs.build(terms)
		}
	default:
		return nil
	}
	return info
}

// jsonPlainName says whether a field's name is written as its bytes, each a
// plain one (see lemScanSteps).
func jsonPlainName(name string) bool {
	for i := 0; i < len(name); i++ {
		if c := name[i]; c < 32 || c >= 128 || c == '"' || c == '\\' {
			return false
		}
	}
	return true
}

// jsonPlanProofs adds the proofs of the lemmas of the plan info to set, and
// answers the lemmas as lines of an obligation.
func (t *translator) jsonPlanProofs(set *jsonLemmaSet, info *jsonInfo, infos map[string]*jsonInfo, defs map[string]smtDef) []string {
	p := info.p
	key := func(what string) string { return p.jm + "." + what }
	copyOf := func(f, name string, wiring map[string]string) string {
		return copyDef(defs[f], name, wiring)
	}
	keep := map[string]bool{p.jm: true}
	for _, n := range p.parts {
		keep[n] = true
	}
	// The lemmas the proofs of the plan's rest on: its element's or
	// fields'.
	var subs []string
	add := func(i *jsonInfo) {
		subs = append(subs, i.head(i.p.jm).forall(), i.bytes(i.p.jm).forall(), i.scan(i.p.jm, "j_cv").forall())
		if i.read {
			subs = append(subs, t.jsonReadLemma(i, i.p.jm, i.p.jd).forall())
		}
	}
	var lines []string
	prove := func(what string, l jsonLemmaParts, lemmas []string, copies []string, deps []string, extra ...string) {
		k := key(what)
		set.proofs = append(set.proofs, jsonSideProof{key: k, deps: deps, script: t.jsonSideScript(set, keep, copies, lemmas, l.goal(extra...))})
		info.keys = append(info.keys, k)
	}
	deps := info.deps
	switch p.jt.Kind {
	case goreader.JSONSlice:
		el := info.el
		add(el)
		// The elements, by induction on the list: the lemma of the rest of
		// it is assumed.
		ew, ed := p.elemsW+"__1", p.elemsD+"__1"
		ecopies := []string{copyOf(p.elemsW, ew, nil)}
		if info.read {
			ecopies = append(ecopies, copyOf(p.elemsD, ed, nil))
		}
		ih := func(l jsonLemmaParts) string { return l.body }
		rest := tl(p.s, "x")
		eh := info.elemsHead(p.elemsW, "x")
		withX := func(l jsonLemmaParts) jsonLemmaParts {
			l.binders = fmt.Sprintf("(x %s) %s", p.s.smt(), l.binders)
			return l
		}
		var elems []jsonLemmaParts
		ekeys := []string{}
		eprove := func(what string, goal jsonLemmaParts, l jsonLemmaParts, lemmas, copies []string, ihl jsonLemmaParts) {
			// Scanning and reading the elements rest on the lemma of their
			// head, proved first.
			on := el.keys
			if what != "head" && what != "bytes" {
				on = append(append([]string{}, el.keys...), key("elems head"))
			}
			prove("elems "+what, withX(goal), lemmas, copies, on, ih(ihl))
			ekeys = append(ekeys, key("elems "+what))
			elems = append(elems, withX(l))
		}
		eprove("head", info.elemsHead(ew, "x"), eh, subs, ecopies, info.elemsHead(p.elemsW, rest))
		eprove("bytes", info.elemsBytes(ew, "x"), info.elemsBytes(p.elemsW, "x"), subs, ecopies, info.elemsBytes(p.elemsW, rest))
		withHead := append(append([]string{}, subs...), withX(eh).forall())
		eprove("scan", info.elemsScan(ew, "j_cae__1", "x"), info.elemsScan(p.elemsW, "j_cae", "x"),
			withHead, append(ecopies, copyOf("j_cae", "j_cae__1", nil)), info.elemsScan(p.elemsW, "j_cae", rest))
		if info.read {
			l := info.elemsRead(ew, ed, "x", "i")
			r := info.elemsRead(p.elemsW, p.elemsD, rest, "(+ i 1)")
			eprove("read", l, info.elemsRead(p.elemsW, p.elemsD, "x", "i"), withHead, ecopies, r)
		}
		var elemLemmas []string
		for _, l := range elems {
			elemLemmas = append(elemLemmas, l.forall())
		}
		deps = ekeys
		subs = elemLemmas
	case goreader.JSONStruct:
		seen := map[string]bool{}
		for _, f := range p.jt.Fields {
			fi := infos[jsonKey(f.T, f.Quoted)]
			if !seen[fi.p.key] {
				seen[fi.p.key] = true
				add(fi)
			}
		}
	}
	prove("head", info.head(p.jm), subs, nil, deps)
	prove("bytes", info.bytes(p.jm), subs, nil, deps)
	// The scan, by one unfolding of the scanner, and the decoding, by one of
	// the decoder.
	var cv []string
	scanner := "j_cv"
	switch p.jt.Kind {
	case goreader.JSONString, goreader.JSONBool:
		cv, scanner = []string{copyOf("j_cv", "j_cv__1", nil)}, "j_cv__1"
	case goreader.JSONSlice:
		cv = []string{copyOf("j_ca", "j_ca__1", nil), copyOf("j_cv", "j_cv__1", map[string]string{"j_ca": "j_ca__1"})}
		scanner = "j_cv__1"
	case goreader.JSONStruct:
		n := max(1, len(p.jt.Fields))
		cv = append(cv, copyOf("j_com", "j_com__1", nil))
		for i := 2; i <= n; i++ {
			cv = append(cv, copyOf("j_com", fmt.Sprintf("j_com__%d", i), map[string]string{"j_com": fmt.Sprintf("j_com__%d", i-1)}))
		}
		cv = append(cv, copyOf("j_co", "j_co__1", map[string]string{"j_com": fmt.Sprintf("j_com__%d", n)}),
			copyOf("j_cv", "j_cv__1", map[string]string{"j_co": "j_co__1"}))
		scanner = "j_cv__1"
	}
	prove("scan", info.scan(p.jm, scanner), subs, cv, deps)
	if info.read {
		jd := p.jd + "__1"
		var dec []string
		switch p.jt.Kind {
		case goreader.JSONSlice:
			dec = []string{copyOf(p.app, p.app+"__1", nil), copyOf(p.rem, p.rem+"__1", nil),
				copyOf(p.jd, jd, map[string]string{p.app: p.app + "__1", p.rem: p.rem + "__1"})}
		case goreader.JSONStruct:
			n := max(1, len(p.jt.Fields))
			dec = append(dec, copyOf(p.members, p.members+"__1", nil))
			for i := 2; i <= n; i++ {
				dec = append(dec, copyOf(p.members, fmt.Sprintf("%s__%d", p.members, i), map[string]string{p.members: fmt.Sprintf("%s__%d", p.members, i-1)}))
			}
			dec = append(dec, copyOf(p.jd, jd, map[string]string{p.members: fmt.Sprintf("%s__%d", p.members, n)}))
		default:
			dec = []string{copyOf(p.jd, jd, nil)}
		}
		prove("read", t.jsonReadLemma(info, p.jm, jd), subs, dec, deps)
	}
	lines = append(lines,
		jsonLine(info.head(p.jm), key("head")),
		jsonLine(info.bytes(p.jm), key("bytes")),
		jsonLine(info.scan(p.jm, "j_cv"), key("scan")))
	if info.read {
		lines = append(lines, jsonLine(t.jsonReadLemma(info, p.jm, p.jd), key("read")))
	}
	return lines
}

// jsonSideScript is the script of a lemma's proof: the definitions of the
// obligations, each recursive function and each plan's left undefined but
// those of keep, then copies, which unfold them once, the lemmas it rests
// on, and its goal.
func (t *translator) jsonSideScript(set *jsonLemmaSet, keep map[string]bool, copies, lemmas []string, goal string) string {
	var b strings.Builder
	b.WriteString("(set-option :encoding ascii)\n(set-logic ALL)\n")
	for _, d := range t.datatypes {
		b.WriteString(d + "\n")
	}
	hides := func(f smtDef) bool {
		if keep[f.name] {
			return false
		}
		if f.rec {
			return !jsonKeepRec[f.name]
		}
		return set.opaque[f.name]
	}
	for _, d := range t.funs {
		if strings.HasSuffix(d, definitionMark) {
			continue
		}
		d = strings.TrimSuffix(d, opaqueMark)
		defs := splitDefs(d)
		all := len(defs) > 0
		for _, f := range defs {
			all = all && hides(f)
		}
		if !all {
			b.WriteString(d + "\n")
			continue
		}
		for _, f := range defs {
			b.WriteString(declOf(f) + "\n")
		}
	}
	b.WriteString(jsonStop + "\n")
	for _, c := range copies {
		b.WriteString(c + "\n")
	}
	for _, f := range jsonFacts {
		fmt.Fprintf(&b, "(assert %s)\n", f)
	}
	for _, l := range jsonTypeLibLemmas() {
		fmt.Fprintf(&b, "(assert %s)\n", l.text)
	}
	for _, l := range lemmas {
		fmt.Fprintf(&b, "(assert %s)\n", l)
	}
	b.WriteString(goal)
	return b.String()
}

// jsonOpaque is the definition d as a script has it with the lemmas: when it
// defines functions the lemmas say, the definition, left out with them, and
// their declarations, left out without them.
func (set *jsonLemmaSet) jsonOpaque(d string) (string, bool) {
	defs := splitDefs(d)
	if len(defs) == 0 {
		return "", false
	}
	for _, f := range defs {
		if !set.opaque[f.name] {
			return "", false
		}
	}
	var b strings.Builder
	b.WriteString(oneLine(d) + definitionMark + "\n")
	for _, f := range defs {
		b.WriteString(declOf(f) + opaqueMark + "\n")
	}
	return b.String(), true
}

// dropJSONLemmas is script without the lemmas whose proofs failed.
func dropJSONLemmas(script string, failed map[string]bool) string {
	if len(failed) == 0 || !strings.Contains(script, jsonKeyMark) {
		return script
	}
	lines := strings.SplitAfter(script, "\n")
	kept := lines[:0]
	for _, l := range lines {
		i := strings.Index(l, jsonKeyMark)
		if i >= 0 {
			rest := l[i+len(jsonKeyMark):]
			if j := strings.Index(rest, " ;"); j >= 0 && failed[rest[:j]] {
				continue
			}
		}
		kept = append(kept, l)
	}
	return strings.Join(kept, "")
}

// jsonProved are the scripts of lemmas' proofs the solver has been put, by
// the solver, its limit and the script: a jsonProof.
var jsonProved sync.Map

// jsonProof is what became of one: whether the solver proved the lemma, or made
// all its steps, which is told of each function that rests on it.
type jsonProof struct{ held, ranOut bool }

// jsonFailed are the keys of the lemmas of v whose proofs fail, or rest on
// one that fails. The proofs are put to the solver at once, and each is put
// once for each solver and limit.
func (v *Verification) jsonFailed(z3 string, limit Limit) (map[string]bool, error) {
	if len(v.jsonSide) == 0 {
		return nil, nil
	}
	held := make([]bool, len(v.jsonSide))
	errs := make([]error, len(v.jsonSide))
	var wg sync.WaitGroup
	turn := make(chan struct{}, max(1, runtime.GOMAXPROCS(0)))
	for i, p := range v.jsonSide {
		wg.Add(1)
		go func() {
			defer wg.Done()
			turn <- struct{}{}
			defer func() { <-turn }()
			id := z3 + "\x00" + fmt.Sprint(limit.steps(p.script)) + "\x00" + p.script
			if h, ok := jsonProved.Load(id); ok {
				p := h.(jsonProof)
				if held[i] = p.held; p.ranOut {
					limit.ranOut()
				}
				return
			}
			verdict, _, err := askOnce(context.Background(), z3, p.script, limit)
			// A lemma z3 crashed on is one it did not prove.
			if err != nil && !isCrash(err) {
				errs[i] = err
				return
			}
			held[i] = verdict == "unsat"
			jsonProved.Store(id, jsonProof{held: held[i], ranOut: verdict == "limit"})
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	failed := map[string]bool{}
	// Each rests only on lemmas before it.
	for i, p := range v.jsonSide {
		ok := held[i]
		for _, d := range p.deps {
			ok = ok && !failed[d]
		}
		if !ok {
			failed[p.key] = true
		}
	}
	return failed, nil
}
