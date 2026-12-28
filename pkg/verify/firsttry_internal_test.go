package verify

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// A first try puts the short strings to z3 with all the steps they ever have,
// so the try with all of them does not put them again. Those of a pattern wait
// until then.
func TestAFirstTryPutsTheShortStringsOnce(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	head := byteAtDecl + "\n(declare-const s String)\n"
	o := Obligation{head: head, goal: "true", Script: finish(head, "true")}
	all := Limit{Steps: 70_000}
	const asked = "script rlimit=14000"
	for _, tc := range []struct {
		what    string
		samples []string
		// early is whether the short strings are put in a first try.
		early bool
	}{
		{"no pattern", nil, true},
		{"a pattern", []string{"abc"}, false},
	} {
		log := filepath.Join(t.TempDir(), "asked")
		z3 := fakeSolver(t, `case "$script" in
*'(define-fun byte_at'*) echo "input $1" >>'`+log+`'; printf 'unsat\n(:rlimit 10)\n' ;;
*) echo "script $1" >>'`+log+`'; printf 'unknown\n(:rlimit 999999999)\n' ;;
esac`)
		v := &Verification{Params: []Param{{Sym: "s", Sort: "String"}}, regexpSamples: tc.samples}
		// put is the kinds of question put for a try, each once.
		put := func(l Limit) []string {
			t.Helper()
			if err := os.WriteFile(log, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			l.short = new(atomic.Bool)
			verdict, _, _, err := v.byteVerdict(z3, o, l)
			// As run notes of a first try.
			v.triedFirst, v.undecided = true, map[string]bool{o.key(): true}
			if verdict == "sat" || verdict == "unsat" || err != nil || !l.short.Load() {
				t.Errorf("%s: %s, out of steps %v, %v", tc.what, verdict, l.short.Load(), err)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			slices.Sort(lines)
			return slices.Compact(lines)
		}
		inputs := "input rlimit=10000"
		first, whole := []string{asked}, []string{"script rlimit=70000"}
		if tc.early {
			first = []string{inputs, asked}
		} else {
			whole = []string{inputs, whole[0]}
		}
		if got := put(all.Early(5)); !slices.Equal(got, first) {
			t.Errorf("%s: a first try put %q, want %q", tc.what, got, first)
		}
		if got := put(all); !slices.Equal(got, whole) {
			t.Errorf("%s: a try with all the steps put %q, want %q", tc.what, got, whole)
		}
	}
}

// A z3 that ends without an answer on a short string leaves a first try as it
// would be without it: all of it is asked again.
func TestAFirstTryOutlivesAFailureOnAShortString(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	head := byteAtDecl + "\n(declare-const s String)\n"
	o := Obligation{head: head, goal: "true", Script: finish(head, "true")}
	for _, signal := range []string{"SEGV", "KILL"} {
		z3 := fakeSolver(t, `case "$script" in
*'(define-fun byte_at'*) kill -`+signal+` $$ ;;
*) printf 'unknown\n(:rlimit 10)\n' ;;
esac`)
		v := &Verification{Params: []Param{{Sym: "s", Sort: "String"}}}
		first := Limit{Steps: 70_000, short: new(atomic.Bool)}.Early(5)
		if verdict, _, _, err := v.byteVerdict(z3, o, first); verdict != "unknown" || err != nil || !first.short.Load() {
			t.Errorf("%s in a first try: %s, out of steps %v, %v", signal, verdict, first.short.Load(), err)
		}
		if _, _, _, err := v.byteVerdict(z3, o, Limit{Steps: 70_000}); err == nil {
			t.Errorf("%s with all the steps: no error", signal)
		}
	}
}

// A script with lemmas has a larger part of the steps in a first try than the
// same without them, and no more than all of them ever.
func TestLemmasHaveMoreStepsInAFirstTry(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	log := filepath.Join(t.TempDir(), "asked")
	z3 := fakeSolver(t, `case "$script" in
*lemma*) echo "lemmas $1" >>'`+log+`' ;;
*) echo "without $1" >>'`+log+`' ;;
esac
printf 'unknown\n(:rlimit 10)\n'`)
	for _, tc := range []struct {
		l    Limit
		want []string
	}{
		{Limit{Steps: 60_000}.Early(5), []string{"lemmas rlimit=20000", "without rlimit=12000"}},
		{Limit{Steps: 60_000}, []string{"lemmas rlimit=60000", "without rlimit=60000"}},
	} {
		if err := os.WriteFile(log, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := askLemmas(t.Context(), z3, "(assert true)"+lemmaMark+"\n(check-sat)\n", tc.l); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Split(strings.TrimSpace(string(data)), "\n")
		slices.Sort(got)
		if !slices.Equal(got, tc.want) {
			t.Errorf("put %q, want %q", got, tc.want)
		}
	}
}
