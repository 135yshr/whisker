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
	for _, tc := range []struct {
		what    string
		samples []string
		// asked is what the scripts have in a first try, and early whether the
		// short strings are put in it.
		asked string
		early bool
	}{
		{"no pattern", nil, "script rlimit=35000", true},
		{"a pattern", []string{"abc"}, "script rlimit=14000", false},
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
		first, whole := []string{tc.asked}, []string{"script rlimit=70000"}
		if tc.early {
			first = []string{inputs, tc.asked}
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
