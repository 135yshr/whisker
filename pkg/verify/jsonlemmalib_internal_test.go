package verify

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// The proofs of the lemmas of encoding/json's model (see jsonlemmalib.go):
// each step of a function by its definition, unfolded once, and each lemma of
// all lists, strings or numbers by induction, the lemma assumed of what is
// smaller. Each script is unsat when what it proves holds.

// lemmaHead is the library with its recursive functions left undefined but
// those that unfold only to a constant, each function of unfold defined
// again as itself with __1 after its name, unfolded once, and the facts of
// the empty list unless noFacts.
func lemmaHead(unfold []string, noFacts bool) string {
	var b strings.Builder
	b.WriteString("(set-option :encoding ascii)\n(set-logic ALL)\n")
	for _, d := range jsonTestDatatypes() {
		b.WriteString(d + "\n")
	}
	defs := map[string]smtDef{}
	for _, d := range jsonLibrary() {
		fs := splitDefs(d)
		hide := len(fs) > 0
		for _, f := range fs {
			defs[f.name] = f
			hide = hide && f.rec && !jsonKeepRec[f.name]
		}
		if !hide {
			b.WriteString(d + "\n")
			continue
		}
		for _, f := range fs {
			b.WriteString(declOf(f) + "\n")
		}
	}
	b.WriteString(jsonStop + "\n")
	for _, f := range unfold {
		b.WriteString(copyDef(defs[f], f+"__1", nil) + "\n")
	}
	if !noFacts {
		for _, f := range jsonFacts {
			fmt.Fprintf(&b, "(assert %s)\n", f)
		}
	}
	return b.String()
}

// lemmaParts is what the lemma l says: its variables, and the formula.
func lemmaParts(l jsonLemma) jsonLemmaParts {
	tops := smtTops(l.text[1 : len(l.text)-1])
	binders := tops[0][1 : len(tops[0])-1]
	inner := smtTops(tops[1][1 : len(tops[1])-1])
	return jsonLemmaParts{binders: binders, body: inner[0]}
}

// substVars is the formula f with each variable of to, as a whole symbol,
// the term to gives it.
func substVars(f string, to map[string]string) string {
	var b strings.Builder
	for i := 0; i < len(f); {
		if strings.ContainsRune("() ", rune(f[i])) {
			b.WriteByte(f[i])
			i++
			continue
		}
		j := i
		for j < len(f) && !strings.ContainsRune("() ", rune(f[j])) {
			j++
		}
		if t, ok := to[f[i:j]]; ok {
			b.WriteString(t)
		} else {
			b.WriteString(f[i:j])
		}
		i = j
	}
	return b.String()
}

// lemmaProof is a script that proves the lemma named lemma, or a case of
// it, which name says.
type lemmaProof struct {
	name, lemma string
	script      string
}

// stepProof proves l by one unfolding of f where it is first applied, in
// the case that each of cases says, or in one.
func stepProof(l jsonLemma, f string, cases ...string) []lemmaProof {
	p := lemmaParts(l)
	p.body = strings.Replace(p.body, "("+f+" ", "("+f+"__1 ", 1)
	if len(cases) == 0 {
		return []lemmaProof{{l.name, l.name, lemmaHead([]string{f}, false) + p.goal()}}
	}
	var out []lemmaProof
	for _, c := range cases {
		out = append(out, lemmaProof{l.name + ", " + c, l.name, lemmaHead([]string{f}, false) + p.goal(c)})
	}
	return out
}

func asserted(ls []jsonLemma) string {
	var b strings.Builder
	for _, l := range ls {
		fmt.Fprintf(&b, "(assert %s)\n", l.text)
	}
	return b.String()
}

// tailInduction proves the lemma l, of every list l, from l of each of the
// first four tails of l, which is what a step of escaping takes at most, and
// of the empty list. Each function of unfold is unfolded once where it is
// applied to l; the lemma's other variables are constants.
func tailInduction(l jsonLemma, unfold []string, uses []jsonLemma) []lemmaProof {
	p := lemmaParts(l)
	decls, _, _ := strings.Cut(p.goal(), "(assert (not")
	consts := strings.Replace(decls, "(declare-const l JB)\n", "", 1)
	head := lemmaHead(unfold, false) + asserted(uses) + consts + fmt.Sprintf("(define-fun P ((m JB)) Bool %s)\n", substVars(p.body, map[string]string{"l": "m"}))
	pl := p.body
	for _, f := range unfold {
		pl = strings.ReplaceAll(pl, "("+f+" l ", "("+f+"__1 l ")
		pl = strings.ReplaceAll(pl, "("+f+" l)", "("+f+"__1 l)")
	}
	var step strings.Builder
	step.WriteString("(declare-const l JB)\n(assert ((_ is jcons) l))\n")
	tail := "l"
	for range 4 {
		fmt.Fprintf(&step, "(assert (=> ((_ is jcons) %s) (P (jtl %s))))\n", tail, tail)
		tail = "(jtl " + tail + ")"
	}
	fmt.Fprintf(&step, "(assert (not %s))\n(check-sat)\n", pl)
	return []lemmaProof{
		{l.name + ", of the empty list", l.name, head + fmt.Sprintf("(assert (not %s))\n(check-sat)\n", substVars(pl, map[string]string{"l": "jnil"}))},
		{l.name, l.name, head + step.String()},
	}
}

// utoaProof proves l, of a number n that is not negative, from l of n's
// digits but the last.
func utoaProof(l jsonLemma, uses []jsonLemma, extra string) lemmaProof {
	p := lemmaParts(l)
	ih := substVars(p.body, map[string]string{"n": "(div n 10)", "k": "(jcons (+ 48 (mod n 10)) k)"})
	goal := strings.ReplaceAll(p.body, "(j_utoa n ", "(j_utoa__1 n ")
	return lemmaProof{l.name, l.name, lemmaHead([]string{"j_utoa"}, false) + asserted(uses) + extra + p.goalOnly() +
		"(declare-const q Int)\n(declare-const dg Int)\n" +
		"(assert (=> (>= n 10) (and (= n (+ (* 10 q) dg)) (= (div n 10) q) (= (mod n 10) dg) (<= 0 dg 9))))\n" +
		fmt.Sprintf("(assert (=> (>= n 10) %s))\n(assert (not %s))\n(check-sat)\n", ih, goal)}
}

// unfoldFirst is l with its first application of f one of f__1.
func unfoldFirst(l jsonLemmaParts, f string) jsonLemmaParts {
	l.body = strings.Replace(l.body, "("+f+" ", "("+f+"__1 ", 1)
	return l
}

// goalOnly declares the lemma's variables.
func (l jsonLemmaParts) goalOnly() string {
	decls, _, _ := strings.Cut(l.goal(), "(assert (not")
	return decls
}

// p10 leaves j_p10 undefined but for what its definition says at n and at
// q, n with its last digit dropped.
const p10Opaque = "(declare-fun j_p10 (Int) Int)\n"

func jsonLemmaProofs() []lemmaProof {
	var out []lemmaProof
	// Steps.
	for _, s := range []struct {
		l jsonLemma
		f string
	}{
		{lemBytesCons, "j_bytes"}, {lemStrCons, "j_str"}, {lemWsKeep, "j_ws"}, {lemWsSkip, "j_ws"},
		{lemTokStep, "j_tok"}, {lemTokEnd, "j_tok"}, {lemDigsStep, "j_digs"}, {lemDigsEnd, "j_digs"},
		{lemDigitStep, "j_digits"}, {lemDigitEnd, "j_digits"},
	} {
		out = append(out, stepProof(s.l, s.f)...)
	}
	for _, l := range lemScanSteps {
		out = append(out, stepProof(l, "j_cs")...)
	}
	for _, l := range lemReadSteps[:len(lemReadSteps)-1] {
		out = append(out, stepProof(l, "j_uq")...)
	}
	// Four bytes, for each first byte: the solver is slow to see the rune
	// they decode to encoded as them again, its arithmetic not linear, but
	// for one first byte at a time.
	var leads []string
	for b := 240; b <= 244; b++ {
		leads = append(leads, fmt.Sprintf("(= b0 %d)", b))
	}
	out = append(out, stepProof(lemReadSteps[len(lemReadSteps)-1], "j_uq", leads...)...)
	out = append(out,
		lemmaProof{"bytes of the empty list", "bytes of the empty list", lemmaHead([]string{"j_bytes"}, true) + "(assert (not (j_bytes__1 jnil)))\n(check-sat)\n"},
		lemmaProof{"string of the empty list", "string of the empty list", lemmaHead([]string{"j_str"}, true) + "(assert (not (= (j_str__1 jnil) \"\")))\n(check-sat)\n"})

	// A string's bytes, by induction on its length, and bytes' string, on
	// the list.
	ofHead := lemmaHead([]string{"j_of"}, false) + asserted([]jsonLemma{lemBytesCons, lemStrCons})
	out = append(out,
		lemmaProof{lemOf.name, lemOf.name, ofHead + "(declare-const s String)\n(define-fun r () String (str.substr s 1 (- (str.len s) 1)))\n" +
			"(assert (> (str.len s) 0))\n(assert (and (j_bytes (j_of r)) (= (j_str (j_of r)) r)))\n" +
			"(assert (not (and (j_bytes (j_of__1 s)) (= (j_str (j_of__1 s)) s))))\n(check-sat)\n"},
		lemmaProof{lemOf.name + ", of the empty string", lemOf.name, ofHead + "(declare-const s String)\n(assert (= (str.len s) 0))\n" +
			"(assert (not (and (j_bytes (j_of__1 s)) (= (j_str (j_of__1 s)) s))))\n(check-sat)\n"},
		// Of a cons l, its head c and tail r, with t the string of r named:
		// the solver finds the proof quickly only so.
		lemmaProof{lemStr.name, lemStr.name, ofHead + "(declare-const c Int)\n(declare-const r JB)\n(declare-const t String)\n(define-fun l () JB (jcons c r))\n" +
			"(assert (= t (j_str r)))\n(assert (=> (j_bytes r) (= (j_of t) r)))\n" +
			"(assert (j_bytes l))\n(assert (not (= (j_of__1 (j_str l)) l)))\n(check-sat)\n"},
		lemmaProof{lemStr.name + ", of the empty list", lemStr.name, ofHead + "(assert (not (= (j_of__1 (j_str jnil)) jnil)))\n(check-sat)\n"})

	// Escaping, by induction on the bytes.
	out = append(out, tailInduction(lemEscBytes, []string{"j_esc"}, []jsonLemma{lemBytesCons})...)
	out = append(out, tailInduction(lemEscScan, []string{"j_esc"}, append([]jsonLemma{lemBytesCons}, lemScanSteps...))...)
	out = append(out, tailInduction(lemEscRead, []string{"j_esc", "j_utf8"}, append([]jsonLemma{lemBytesCons}, lemReadSteps...))...)

	// A number's digits, by induction on it.
	p10 := "(assert (=> (< n 10) (= (j_p10 n) 10)))\n(assert (=> (>= n 10) (= (j_p10 n) (* 10 (j_p10 (div n 10))))))\n" +
		"(assert (=> (>= n 10) (= (* acc (j_p10 n)) (* 10 (* acc (j_p10 (div n 10)))))))\n"
	out = append(out,
		utoaProof(lemUtoaHead, nil, ""),
		utoaProof(lemUtoaBytes, []jsonLemma{lemBytesCons}, ""),
		utoaProof(lemUtoaDigs, []jsonLemma{lemDigsStep}, ""),
		utoaProof(lemUtoaTok, []jsonLemma{lemTokStep}, ""),
		lemmaProof{lemUtoaZero.name, lemUtoaZero.name, lemmaHead([]string{"j_utoa"}, false) + unfoldFirst(lemmaParts(lemUtoaZero), "j_utoa").goal()},
		lemmaProof{lemUtoaValue0.name, lemUtoaValue0.name, lemmaHead(nil, false) + p10Opaque + asserted([]jsonLemma{lemUtoaValue}) + lemmaParts(lemUtoaValue0).goal()},
	)
	uv := utoaProof(lemUtoaValue, []jsonLemma{lemDigitStep}, p10Opaque)
	// The facts of j_p10 are said of the constants, after they are declared.
	uv.script = strings.Replace(uv.script, "(assert (=> (>= n 10) (and", p10+"(assert (=> (>= n 10) (and", 1)
	out = append(out, uv)

	// strconv.AppendInt's, from the digits'.
	itoa := func(l jsonLemma, copies map[string]bool, uses ...jsonLemma) lemmaProof {
		p := lemmaParts(l)
		unfold := []string{"j_itoa"}
		p.body = strings.ReplaceAll(p.body, "(j_itoa ", "(j_itoa__1 ")
		for _, f := range []string{"j_cv", "j_pis", "j_pus"} {
			if copies[f] {
				unfold = append(unfold, f)
				p.body = strings.ReplaceAll(p.body, "("+f+" ", "("+f+"__1 ")
			}
		}
		return lemmaProof{l.name, l.name, lemmaHead(unfold, false) + asserted(uses) + p.goal()}
	}
	out = append(out,
		itoa(lemItoaHead, nil, lemUtoaHead),
		itoa(lemItoaBytes, nil, lemUtoaHead, lemUtoaBytes, lemBytesCons),
		itoa(lemItoaTok, nil, lemUtoaTok, lemTokStep, lemTokEnd),
		itoa(lemItoaInt, map[string]bool{"j_pis": true}, lemUtoaValue0, lemDigitEnd, lemUtoaHead),
		itoa(lemItoaUint, map[string]bool{"j_pus": true}, lemUtoaValue0, lemDigitEnd, lemUtoaHead),
		itoa(lemItoaScan, map[string]bool{"j_cv": true}, lemUtoaHead, lemUtoaDigs, lemUtoaZero, lemDigsEnd),
	)
	return out
}

func TestTheJSONLemmasHold(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	proofs := jsonLemmaProofs()
	// Each lemma the obligations or the plans' proofs say is proved.
	proved := map[string]bool{}
	for _, p := range proofs {
		proved[p.lemma] = true
	}
	for _, l := range append(append(jsonTypeLibLemmas(), lemScanSteps...), lemReadSteps...) {
		if !proved[l.name] {
			t.Errorf("%s: no proof", l.name)
		}
	}
	for _, p := range proofs {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			verdict, rest, err := askOnce(context.Background(), z3, p.script, 60*time.Second)
			if err != nil || verdict != "unsat" {
				t.Errorf("z3 answered %s %v %.300s", verdict, err, rest)
			}
		})
	}
}

// TestTheUTF8BridgeHolds: utf8.ValidString of a string is j_utf8 of its
// bytes, as lemValidUTF8 says; the two models agree with Go.
func TestTheUTF8BridgeHolds(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	samples := []string{"", "a", "é", "\xff", "\xc3", "\xc3\xa9x", "\xe2\x82", "\xe2\x82\xac", "\xed\xa0\x80", "\xef\xbf\xbd",
		"\xf0\x9f\x98\x80", "\xf0\x9f\x98", "\xf4\x90\x80\x80", "\xc0\xaf", "\xe0\x80\xaf", "a\x80b", "\xf0\x80\x80\x80", "\x7f\xc2\x80"}
	tr := &translator{declared: map[string]bool{}}
	tr.utf8StdFun()
	tr.useJSON()
	var script strings.Builder
	script.WriteString("(set-option :encoding ascii)\n")
	for _, d := range append(tr.datatypes, tr.funs...) {
		script.WriteString(strings.Replace(d, byteAtDecl, byteAtDefined, 1) + "\n")
	}
	script.WriteString("(check-sat)\n")
	for _, s := range samples {
		fmt.Fprintf(&script, "(eval (ite (valid_from %[1]s (_ bv0 64)) (ite (j_utf8 (j_of %[1]s)) \"tt\" \"tf\") (ite (j_utf8 (j_of %[1]s)) \"ft\" \"ff\")))\n", stringLit(s))
	}
	cmd := exec.Command(z3, "-in", "-T:300")
	cmd.Stdin = strings.NewReader(script.String())
	out, err := cmd.CombinedOutput()
	answers := readSexps(string(out))
	if err != nil || len(answers) != len(samples)+1 {
		t.Fatalf("z3 answered %v:\n%s", err, firstLines(string(out), 8))
	}
	for i, s := range samples {
		got, _ := stringValue(answers[i+1])
		want := "ff"
		if utf8.ValidString(s) {
			want = "tt"
		}
		if got != want {
			t.Errorf("%q: valid_from and j_utf8 say %s, Go %s", s, got, want)
		}
	}
}
