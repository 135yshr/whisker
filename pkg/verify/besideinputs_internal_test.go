package verify

import (
	"context"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// An input tried beside the solver is the answer when it breaks the obligation,
// and a proof is when the solver has one, whichever ends first.
func TestWhichEndsFirstChangesNothing(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	head := byteAtDecl + "\n(declare-const s String)\n"
	o := Obligation{head: head, goal: "true", Script: finish(head, "true")}
	const (
		breaks = `printf 'sat\n((s "a"))\n(:rlimit 10)\n'`
		holds  = `printf 'unsat\n(:rlimit 10)\n'`
		own    = `printf 'sat\n((s "its own"))\n(((str.len s) 0))\n(:rlimit 10)\n'`
		open   = `printf 'unknown\n(:rlimit 999999999)\n'`
	)
	for _, tc := range []struct{ what, input, whole, want string }{
		{"an input breaks it", breaks, open, `sat "a"`},
		{"an input breaks it, and the solver finds another", breaks, own, `sat "a"`},
		{"it holds", open, holds, "unsat "},
		{"neither decides", holds, open, "limit "},
	} {
		for _, slow := range []string{"input", "whole", "neither"} {
			wait := map[string]string{slow: "sleep 0.3; "}
			// The few steps asked first decide nothing.
			z3 := fakeSolver(t, `case "$1 $script" in
*'(define-fun byte_at'*) `+wait["input"]+tc.input+` ;;
rlimit=2800*) `+open+` ;;
*) `+wait["whole"]+tc.whole+` ;;
esac`)
			v := &Verification{Params: []Param{{Sym: "s", Sort: "String"}}}
			verdict, model, _, err := v.byteVerdict(z3, o, Limit{Steps: 70_000, short: new(atomic.Bool)})
			if got := verdict + " " + model["s"].atom; got != tc.want || err != nil {
				t.Errorf("%s, %s slow: %s, %v, want %s", tc.what, slow, got, err, tc.want)
			}
		}
	}
}

// The short strings are given as many steps where JSON is read, and values of its
// types are tried after them, as where it is not.
func TestTheShortStringsHaveTheirStepsWhereJSONIsRead(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	head := byteAtDecl + "\n(declare-const s String)\n"
	o := Obligation{head: head, goal: "true", Script: finish(head, "true")}
	z3 := fakeSolver(t, `case "$1 $script" in
"rlimit=10000 "*'(define-fun byte_at'*'"c"'*) printf 'sat\n((s "c"))\n(:rlimit 10)\n' ;;
*) printf 'unknown\n(:rlimit 999999999)\n' ;;
esac`)
	o.goal = `(= s "c")`
	for _, json := range []bool{false, true} {
		v := &Verification{Params: []Param{{Sym: "s", Sort: "String"}}, readsJSON: json, jsonSamples: jsonSamplesOf(&goreader.JSONType{Kind: goreader.JSONInt})}
		verdict, model, _, err := v.tryCandidates(t.Context(), z3, o, Limit{Steps: 70_000, short: new(atomic.Bool)})
		if verdict != "sat" || model["s"].atom != `"c"` || err != nil {
			t.Errorf("JSON is read %v: %s, %v, %v", json, verdict, model, err)
		}
	}
}

// What rests on what is only promised is left to the solver first: an input
// that breaks it may be no counterexample where another is.
func TestAnInputIsNotPreferredWhereItMayNotBeReal(t *testing.T) {
	t.Parallel()
	alone := &Verification{}
	if !alone.standsAlone(Obligation{Kind: "ensures"}) {
		t.Error("an ensures that rests on nothing does not stand alone")
	}
	for what, v := range map[string]*Verification{
		"a callee's contract": {Calls: []string{"g"}},
		"a group":             {Group: []string{"g"}},
		"a call of itself":    {selfCalls: true},
		"a lemma":             {Induction: "f"},
	} {
		if v.standsAlone(Obligation{Kind: "ensures"}) {
			t.Errorf("%s: it is taken to stand alone", what)
		}
	}
	for _, kind := range []string{endsKind, keptKind, decreaseKind, "capacity"} {
		if alone.standsAlone(Obligation{Kind: kind}) {
			t.Errorf("%s: it is taken to stand alone", kind)
		}
	}
}

// Every sample of a type is JSON that is of the type, and a struct has one with
// each of its fields.
func TestTheSamplesOfAJSONTypeAreJSON(t *testing.T) {
	t.Parallel()
	of := func(k goreader.JSONKind) *goreader.JSONType { return &goreader.JSONType{Kind: k} }
	jt := &goreader.JSONType{Kind: goreader.JSONStruct, Fields: []goreader.JSONField{
		{Name: "amount", T: of(goreader.JSONInt)}, {Name: "n", T: of(goreader.JSONUint), Quoted: true},
		{Name: `a<"b`, T: of(goreader.JSONString)}, {Name: "ok", T: of(goreader.JSONBool)},
		{Name: "in", T: of(goreader.JSONStruct)}, {Name: "xs", T: of(goreader.JSONSlice)}, {Name: "m", T: of(goreader.JSONMap)},
		{Name: "p", T: of(goreader.JSONPointer)},
	}}
	got := jsonSamplesOf(jt)
	for _, want := range []string{"{}", `{"amount":-1}`, `{"n":"1"}`, `{"ok":true}`, `{"xs":[]}`, `{"m":{}}`} {
		if !slices.Contains(got, want) {
			t.Errorf("%s is not among %q", want, got)
		}
	}
	for _, c := range got {
		if !json.Valid([]byte(c)) {
			t.Errorf("%s is not JSON", c)
		}
	}
}

// The values tried are ones z3 reads, for a parameter of each kind.
func TestTheValuesTriedAreRead(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	src := "fn f(n Int, u UInt, b Bool, r Rune, x Float, s String, xs List[Int]) Bool\n  ensures result\n{\n  n == n\n}\n"
	v := translated(t, src)
	v.readsJSON, v.jsonSamples = true, []string{`{"amount":-1}`}
	o := v.Obligations[0]
	inputs, _ := v.candidates(o)
	if len(inputs) < 8 || len(inputs) > maxCandidates {
		t.Fatalf("%d inputs are tried", len(inputs))
	}
	for _, input := range inputs {
		verdict, _, _, err := solveIn(context.Background(), z3, o.head+fixParams(v.Params, input)+"(check-sat)\n", v.Params, nil, Limit{})
		if verdict != "sat" || err != nil {
			t.Errorf("%v: %s, %v", input, verdict, err)
		}
	}
	if verdict, _, _, err := v.tryCandidates(context.Background(), z3, o, Limit{}); verdict != "unknown" || err != nil {
		t.Errorf("no input breaks it, got %s, %v", verdict, err)
	}
}

// Whether an input meets the requires is seen from a short string where the
// solver does not find one, and requires that conflict are met by none.
func TestAShortStringMeetsTheRequires(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	const usable = "fn f(s String) Bool\n  requires len(s) >= 12 && len(s) <= 64\n  requires filter(toBytes(s), fn(b) { b < 33 || b > 126 }) == []\n"
	for _, tc := range []struct {
		what, more string
		want       bool
	}{
		{"it is met", "", true},
		{"it conflicts", "  requires len(s) > 64\n", false},
	} {
		v := translated(t, usable+tc.more+"  ensures result\n{\n  true\n}\n")
		tr := newTranslator(v.prog, v.info, v.fn, false, 0, nil, -1, false)
		tr.requiresOnly = true
		x, err := tr.run()
		if err != nil {
			t.Fatal(err)
		}
		if got := x.shortInput(z3, x.Obligations[0], Limit{}); got != tc.want {
			t.Errorf("%s: %v", tc.what, got)
		}
		// A z3 that fails here says nothing: the whole question is asked then.
		if x.shortInput(fakeSolver(t, "exit 3"), x.Obligations[0], Limit{}) {
			t.Errorf("%s: a z3 that fails shows an input", tc.what)
		}
		if strings.Contains(x.Obligations[0].Script, "byte_at") {
			t.Errorf("%s: the script is not the one of the requires alone", tc.what)
		}
	}
}

// translated is the function of src, translated.
func translated(t *testing.T, src string) *Verification {
	t.Helper()
	prog, info, fn := parsed(t, src)
	v, err := Translate(prog, info, fn)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
