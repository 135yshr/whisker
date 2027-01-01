package compare

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/observe"
)

func TestWhatAValueKeepsToItselfDiffersOnlyWhereAMethodShowsIt(t *testing.T) {
	held := func(digest, shows string) observe.Obs {
		n := observe.Node{Kind: observe.Held, Type: "*lib.Memo", Value: digest, Layout: "l", Own: true, Sayable: true}
		if shows != "" {
			n.Seen = []observe.Node{{Value: "1", Of: "Len"}, {Value: shows, Of: "Low"}}
		}
		return observe.Obs{Kind: observe.OK, Values: []observe.Node{n}}
	}
	if !sayWanted(held("#1", ""), held("#2", ""), false) {
		t.Error("its methods are not asked")
	}
	for name, tt := range map[string]struct {
		a, b observe.Obs
		want verdict
	}{
		"no method shows it": {held("#1", `"a"`), held("#2", `"a"`), same},
		"a method shows it":  {held("#1", `"a"`), held("#2", `"b"`), differs},
		"no method is there": {held("#1", ""), held("#2", ""), same},
	} {
		got, notes := judge(tt.a, tt.b)
		if got != tt.want {
			t.Errorf("%s: %d, want %d (%v)", name, got, tt.want, notes)
		}
		if got == same && !strings.Contains(strings.Join(notes, " "), "not counted as a difference") {
			t.Errorf("%s: no note in %v", name, notes)
		}
	}
	x, y := given(held("#1", `"a"`), held("#2", `"b"`))
	if x != `a *lib.Memo whose Low() gives "a"` || y != `a *lib.Memo whose Low() gives "b"` {
		t.Errorf("shown as %q and %q", x, y)
	}
}

func TestACallOneSideAloneDoesNotFinishIsTold(t *testing.T) {
	var r Result
	stopped, ok := observe.Obs{Kind: observe.Stopped}, observe.Obs{Kind: observe.OK}
	r.Key, r.Status, r.Compared = "F", Same, 3
	r.halted(Func{Key: "F"}, ok, stopped, nil, nil)
	r.halted(Func{Key: "F"}, ok, stopped, nil, nil)
	r.halted(Func{Key: "F"}, stopped, stopped, nil, nil)
	var out strings.Builder
	report := Report{What: "lib", Old: "v1", New: "v2", Results: []Result{r}}
	report.Write(&out)
	for _, want := range []string{"v2 alone did not end within the time a call has on 2 inputs", "as F()", "did not finish some calls of 1 function"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
	if !report.Unfinished() || report.Differs() {
		t.Error("it is neither the same nor differs")
	}
}
