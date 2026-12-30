package leanexport_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

// A variable named as a word the export writes of its own is not read for it:
// each, a local, a parameter or a loop's variable, gives what Go gives.
func TestAVariableNamedAsAWordOfLeanGivesWhatGoGives(t *testing.T) {
	t.Parallel()
	var lib, src strings.Builder
	lib.WriteString("type T struct{ N int }\n\nfunc yes() bool { return true }\n\nfunc no() bool { return false }\n\n")
	var evals [][2]string
	for i, w := range leanexport.LeanWords() {
		// s is 3 times n+1 after the loop, which returns early past 100.
		fmt.Fprintf(&lib, "func Local%d(n int) int {\n\t%s := n + 1\n\ts := 0\n\tfor i := 0; i < 3; i++ {\n\t\tif s > 100 {\n\t\t\treturn %s\n\t\t}\n\t\ts += %s\n\t}\n"+
			"\tp := &T{N: s}\n\tif yes() && p != nil && len([]rune(\"ab\")) == 2 && no() == (2 < 1) {\n\t\treturn p.N + %s\n\t}\n\treturn 0\n}\n\n", i, w, w, w, w)
		fmt.Fprintf(&lib, "func Param%d(%s int) int { return Local%d(%s) + %s }\n\n", i, w, i, w, w)
		fmt.Fprintf(&lib, "func Index%d(n int) int {\n\ts := 0\n\tfor %s := 0; %s < n; %s++ {\n\t\ts += %s\n\t}\n\treturn s\n}\n\n", i, w, w, w, w)
		fmt.Fprintf(&lib, "func Flag%d(n int) bool {\n\t%s := n != 7\n\tif no() {\n\t\treturn %s\n\t}\n\treturn 1 < 2 && %s\n}\n\n", i, w, w, w)
		fmt.Fprintf(&src, "fn local%d(n Int) Int { lib.local%d(n) }\n\nfn param%d(n Int) Int { lib.param%d(n) }\n\nfn index%d(n Int) Int { lib.index%d(n) }\n\nfn flag%d(n Int) Bool { lib.flag%d(n) }\n\n", i, i, i, i, i, i, i, i)
		evals = append(evals,
			[2]string{fmt.Sprintf("local%d 1", i), "8"},
			[2]string{fmt.Sprintf("param%d 1", i), "9"},
			[2]string{fmt.Sprintf("index%d 4", i), "6"},
			[2]string{fmt.Sprintf("flag%d 7", i), "false"},
			[2]string{fmt.Sprintf("flag%d 8", i), "true"})
	}
	for _, w := range []string{"some", "none", "pure", "decide", "omega"} {
		fmt.Fprintf(&src, "fn whisker%s(n Int) Int {\n  %s := n + 1\n  match Some(%s) {\n    Some(%s) => %s * 2\n    None => 0\n  }\n}\n\n", w, w, w, w, w)
		fmt.Fprintf(&src, "fn given%s(%s Int) Int {\n  match map([%s], fn(%s Int) { %s + 1 }) {\n    [%s, ..rest] => %s\n    _ => 0\n  }\n}\n\n", w, w, w, w, w, w, w)
		evals = append(evals, [2]string{fmt.Sprintf("whisker%s 1", w), "Except.ok 4"}, [2]string{fmt.Sprintf("given%s 1", w), "Except.ok 2"})
	}
	r := exportGo(t, lib.String(), src.String())
	if len(r.Skipped) > 0 {
		t.Fatalf("left out: %v", r.Skipped)
	}
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source, evals...)
}
