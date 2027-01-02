package compare

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/runtime/observe"
)

// dated is a side that gives a value which holds when its program was started,
// a method that tells it, and one that gives n.
type dated struct {
	started int
	at      *int
	n       string
	// tells is the time a start tells, the start itself where it is nil.
	tells func(start int) int
	// beside is a number that is given too, where it is not "".
	beside string
}

func (m *dated) Restart() { m.started = 0 }

func (m *dated) Call(how, _ string, _ []string) observe.Obs {
	if m.started == 0 {
		*m.at++
		m.started = *m.at
	}
	tells := m.started
	if m.tells != nil {
		tells = m.tells(tells)
	}
	at := strconv.Itoa(tells)
	v := observe.Node{Kind: observe.Held, Type: "*lib.T", Value: "#" + at + m.n, Layout: "l", Own: true, Sayable: true}
	if strings.Contains(how, observe.Say) {
		v.Asked = "lib.T"
		if !strings.Contains(how, "lib.T.At") {
			v.Seen = append(v.Seen, observe.Node{Of: "At", Value: at})
		}
		v.Seen = append(v.Seen, observe.Node{Of: "N", Value: m.n})
		if !strings.Contains(how, "lib.T.String") {
			v.Said = &at
		}
	}
	if m.beside != "" {
		return gives(v, scalar(m.beside))
	}
	return gives(v)
}

// A clock may tell two calls the same time, as one that ticks seldom does and a
// finer one never: what is compared, and what is said, is the same with each.
func TestACoarseClockTellsNothingElse(t *testing.T) {
	defer func(d time.Duration) { timeStep = d }(timeStep)
	timeStep = 0
	f := textFunc()
	f.Varies = "f.go:1: F uses time.Now"
	older := func(start int) int { return 2 * start }
	// The two sides are started at once: the same time is told of every second
	// start, of most, of every one or of none.
	clocks := []func(start int) int{
		func(start int) int { return 2*start + 1 },
		func(start int) int { return 2*start + start%2 },
		func(start int) int { return 2*start + 1/(1+start%5) },
		older,
	}
	for name, tt := range map[string]struct {
		n, beside string
		want      Status
	}{"what a method shows differs": {"2", "1", Differs}, "what is given differs": {"1", "2", Differs}, "nothing does": {"1", "1", Same}} {
		said := ""
		for i, newer := range clocks {
			old, now := 0, 0
			got := Run(f, &dated{at: &old, n: "1", beside: "1", tells: older}, &dated{at: &now, n: tt.n, beside: tt.beside, tells: newer}, opt)
			var out bytes.Buffer
			Report{What: "p", Old: "v1", New: "v2", Results: []Result{got}}.Write(&out)
			if said == "" {
				said = out.String()
			}
			if got.Status != tt.want || out.String() != said {
				t.Errorf("%s, with the clock %d: %s\nand with one that never tells the same time: %s", name, i, out.String(), said)
			}
		}
	}
}

func TestWhatAMethodShowsOtherwiseEachTimeDecidesNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		older, newer string
		want         Status
	}{
		"another method differs": {"1", "2", Differs},
		"none does":              {"1", "1", Same},
	} {
		// The two sides are called at once, and count apart.
		old, now := 0, 1000
		got := Run(textFunc(), &dated{at: &old, n: tt.older}, &dated{at: &now, n: tt.newer}, opt)
		if got.Status != tt.want {
			t.Errorf("%s: %+v", name, got)
		}
		if tt.want == Differs && (len(got.Kinds) != 1 || got.Kinds[0].NewGave != "a *lib.T whose N() gives 2") {
			t.Errorf("%s: %+v", name, got.Kinds)
		}
	}
}

// Which inputs came before the clock ended the calls is for the machine to say.
func TestWhereTheClockEndsCallsNoCountIsTold(t *testing.T) {
	stopping := func(after int) string {
		gave := func(v string) Side {
			calls := 0
			return side(func(tokens []string) observe.Obs {
				if strings.Contains(tokens[0], "a") {
					calls++
					if calls > after {
						return observe.Obs{Kind: observe.Stopped}
					}
				}
				return gives(scalar(v))
			})
		}
		var out bytes.Buffer
		Report{What: "p", Old: "v1", New: "v2", Results: []Result{Run(textFunc(), gave("1"), gave("2"), opt)}}.Write(&out)
		return out.String()
	}
	got := stopping(3)
	for _, want := range []string{"F: differs on some inputs; how many were run is not told", "  the results differ:\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if other := stopping(6); other != got {
		t.Errorf("not the same:\n%s%s", got, other)
	}
}

// halting is what the report says of the function that newer makes, and an older that
// gives 1, and its result.
func halting(newer Side) (string, Result) {
	got := Run(textFunc(), always(number(1)), newer, opt)
	var out bytes.Buffer
	Report{What: "p", Old: "v1", New: "v2", Results: []Result{got}}.Write(&out)
	return out.String(), got
}

func TestACallTheClockEndsOnceIsNotTheSame(t *testing.T) {
	calls := 0
	text, got := halting(side(func([]string) observe.Obs {
		calls++
		if calls == 5 {
			return observe.Obs{Kind: observe.Stopped}
		}
		return number(1)
	}))
	if len(got.Halts) != 1 || !got.Halts[0].Once || !got.Clocked || !strings.Contains(text, ", which ended when it was called again") {
		t.Errorf("%s%+v", text, got)
	}
}

// A lock that one call leaves locked is waited for by the next.
func TestACallThatDoesNotEndForTheOneBeforeIsTold(t *testing.T) {
	text, got := halting(&keeping{call: func(state map[string]int, s string) observe.Obs {
		if state["locked"] > 0 {
			return observe.Obs{Kind: observe.Stopped}
		}
		if strings.Contains(s, "a") {
			state["locked"]++
		}
		return number(1)
	}})
	if len(got.Halts) != 1 || !got.Halts[0].After || !strings.Contains(text, "v2 alone did not end within the time a call has") || !strings.Contains(text, "F: same on some inputs where both ended; ") || !strings.Contains(text, ", called after others") {
		t.Errorf("%s%+v", text, got)
	}
}

// One that runs out of its steps, and then of memory before it runs out of more of
// them, does not end.
func TestACallThatDoesNotEndMayAskForTooMuch(t *testing.T) {
	for _, first := range []string{observe.Slow, observe.Crashed} {
		starts := 0
		newer := &keeping{}
		newer.call = func(state map[string]int, _ string) observe.Obs {
			if state["gone"] > 0 {
				t.Error("a program that ended is called")
			}
			return observe.Obs{Kind: first}
		}
		text, got := halting(longer{newer, func() observe.Obs {
			starts++
			newer.state["gone"]++
			return observe.Obs{Kind: observe.TooMuch}
		}})
		if starts == 0 || got.Status != Differs || len(got.Halts) != 0 || len(got.Kinds) != 1 || got.Kinds[0].New != first {
			t.Errorf("%s%+v", text, got)
		}
	}
}

// longer is a side that does something else with more steps.
type longer struct {
	*keeping
	more func() observe.Obs
}

func (l longer) Call(how, key string, tokens []string) observe.Obs {
	if strings.Contains(how, observe.Long) {
		return l.more()
	}
	return l.keeping.Call(how, key, tokens)
}
