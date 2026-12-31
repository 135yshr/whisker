package compare

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/observe"
)

// dated is a side that gives a value which holds when its program was started,
// a method that tells it, and one that gives n.
type dated struct {
	started int
	at      *int
	n       string
}

func (m *dated) Restart() { m.started = 0 }

func (m *dated) Call(how, _ string, _ []string) observe.Obs {
	if m.started == 0 {
		*m.at++
		m.started = *m.at
	}
	at := strconv.Itoa(m.started)
	v := observe.Node{Kind: observe.Held, Type: "*lib.T", Value: "#" + at, Layout: "l", Own: true, Sayable: true, Asked: "lib.T"}
	if strings.Contains(how, observe.Say) {
		if !strings.Contains(how, "lib.T.At") {
			v.Seen = append(v.Seen, observe.Node{Of: "At", Value: at})
		}
		v.Seen = append(v.Seen, observe.Node{Of: "N", Value: m.n})
		if !strings.Contains(how, "lib.T.String") {
			v.Said = &at
		}
	}
	return gives(v)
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

func TestACallTheClockEndsOnceIsNotToldOf(t *testing.T) {
	calls := 0
	got := Run(textFunc(), always(gives(scalar("1"))), side(func([]string) observe.Obs {
		calls++
		if calls == 5 {
			return observe.Obs{Kind: observe.Stopped}
		}
		return gives(scalar("1"))
	}), opt)
	if got.Status != Same || len(got.Halts) != 0 || !got.Clocked {
		t.Errorf("%+v", got)
	}
}
