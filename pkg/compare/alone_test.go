package compare

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/observe"
)

// keeping is a side whose program keeps state from call to call, and starts with
// none.
type keeping struct {
	state map[string]int
	call  func(state map[string]int, s string) observe.Obs
	// started is how many times the program was started.
	started int
}

func (k *keeping) Restart() { k.state = nil }

func (k *keeping) Call(_, _ string, tokens []string) observe.Obs {
	if k.state == nil {
		k.state = map[string]int{}
		k.started++
	}
	s, _ := strconv.Unquote(tokens[0])
	return k.call(k.state, s)
}

func number(n int) observe.Obs { return gives(scalar(strconv.Itoa(n))) }

func TestWhatDiffersOnlyAfterOtherCallsIsToldApart(t *testing.T) {
	length := func(key func(string) string) *keeping {
		return &keeping{call: func(state map[string]int, s string) observe.Obs {
			if n, ok := state[key(s)]; ok {
				return number(n)
			}
			state[key(s)] = len(s)
			return number(len(s))
		}}
	}
	whole := func(s string) string { return s }
	first := func(s string) string { return s[:min(1, len(s))] }
	older, newer := length(whole), length(first)
	f := textFunc()
	f.Keeps = "it keeps the lengths"
	got := Run(f, older, newer, opt)
	if got.Status != AfterOthers || got.Differing != 0 || got.Carried == nil || got.Carried.Count == 0 || got.Keeps != f.Keeps {
		t.Errorf("%+v", got)
	}
	if most := 2 + 2*maxAlone; newer.started > most {
		t.Errorf("the program was started %d times, and %d are enough", newer.started, most)
	}
	var out bytes.Buffer
	r := Report{What: "p", Old: "v1", New: "v2", Results: []Result{got}}
	r.Write(&out)
	if s := out.String(); !r.Differs() || !strings.Contains(s, "F: differs only after earlier calls, on ") || !strings.Contains(s, "it keeps the lengths") || !strings.Contains(s, " 1 only after earlier calls,") {
		t.Errorf("%s", s)
	}

	// The newer also counts one too many of what has a space, alone too.
	inner := length(first)
	spaced := &keeping{call: func(state map[string]int, s string) observe.Obs {
		if strings.Contains(s, " ") {
			return number(len(s) + 1)
		}
		return inner.call(state, s)
	}}
	got = Run(f, length(whole), spaced, opt)
	if got.Status != Differs || len(got.Kinds) != 1 || !strings.Contains(got.Kinds[0].Call, " ") {
		t.Errorf("%+v", got)
	}
}

func TestAStateThatIsTheSameOnBothSidesIsNoDifference(t *testing.T) {
	counts := func() *keeping {
		return &keeping{call: func(state map[string]int, _ string) observe.Obs {
			state["n"]++
			return number(state["n"])
		}}
	}
	if got := Run(textFunc(), counts(), counts(), opt); got.Status != Same {
		t.Errorf("%+v", got)
	}
	// What each program decides as it starts differs from one to the next.
	starts := 0
	chooses := &keeping{}
	chooses.call = func(map[string]int, string) observe.Obs {
		starts = chooses.started
		return number(starts)
	}
	if got := Run(textFunc(), always(number(0)), chooses, opt); got.Status != NotCompared || !strings.Contains(got.Why, "does not give the same each time") {
		t.Errorf("%+v", got)
	}
}

func TestAGoroutineLeftRunningIsSaidAndEndsTheComparison(t *testing.T) {
	calls := 0
	leaves := side(func([]string) observe.Obs {
		calls++
		o := number(1)
		o.Running = true
		return o
	})
	got := Run(textFunc(), always(number(1)), leaves, opt)
	if got.Status != NotCompared || !strings.Contains(got.Why, "in the newer version") || calls != 1 {
		t.Errorf("%d calls: %+v", calls, got)
	}
}
