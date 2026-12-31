package observe

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

type cached struct {
	text string
	n    int
}

func (c *cached) Len() int        { c.n = len(c.text); return c.n }
func (c *cached) At(i int) string { return c.text[i:] }

func TestWhatAValueKeepsIsSeenByItsMethods(t *testing.T) {
	own := Own{Module: "github.com/135yshr/whisker", Looks: map[string][]string{
		"github.com/135yshr/whisker/runtime/observe.cached": {"At", "Len"},
	}}
	targets := map[string]Target{
		"make": {Fn: func() *cached { return &cached{text: "ab"} }},
		"rest": {Fn: func() *strings.Reader {
			r := strings.NewReader("abc")
			_, _ = r.ReadByte()
			return r
		}},
		"buffer": {Fn: func() *bytes.Buffer { return bytes.NewBufferString("x") }},
		"nil":    {Fn: func() (func(), chan int) { return nil, nil }},
	}
	ask := func(name string) Obs {
		var out bytes.Buffer
		serve(strings.NewReader(mark+"\n"+name+"\n"), &out, io.Discard, nil, own, targets)
		return parsed(t, out.String())
	}
	if n := ask("make").Values[0]; !n.Own || !n.Sayable || n.Seen != nil {
		t.Errorf("unasked: %+v", n)
	}
	n := ask(Say + "make").Values[0]
	if len(n.Seen) != 2 || n.Seen[0].Of != "At" || n.Seen[0].Value != `"ab"` || n.Seen[1].Of != "Len" || n.Seen[1].Value != "2" {
		t.Errorf("asked: %+v", n.Seen)
	}
	for name, want := range map[string]string{
		"rest":   `strings.Reader with "bc" left`,
		"buffer": `bytes.Buffer holding "x"`,
	} {
		if got := ask(name).Values[0].Value; got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if o := ask("nil"); o.Values[0].Kind != Nil || o.Values[1].Kind != Nil {
		t.Errorf("nil: %+v", o.Values)
	}
}

type shaky struct{ m map[int]bool }

func (s *shaky) Len() int { return len(s.m) }
func (s *shaky) Keys() (out []int) {
	for k := range s.m {
		out = append(out, k)
	}
	return out
}

type stuck struct{ n int }

func (s *stuck) Val() int { return s.n }
func (s *stuck) Wait() int {
	never := make(chan int)
	return <-never
}

func TestAMethodThatCannotBeBelievedDecidesNothing(t *testing.T) {
	const path = "github.com/135yshr/whisker/runtime/observe."
	own := Own{Module: "github.com/135yshr/whisker", Looks: map[string][]string{
		path + "shaky": {"Keys", "Len"},
		path + "stuck": {"Val", "Wait"},
	}}
	targets := map[string]Target{
		"shaky": {Fn: func() *shaky {
			// Many keys, so that two readings are hardly ever in one order.
			m := map[int]bool{}
			for i := range 100 {
				m[i] = true
			}
			return &shaky{m: m}
		}},
		"stuck": {Fn: func() *stuck { return &stuck{1} }},
	}
	ask := func(name string) Obs {
		var out bytes.Buffer
		serve(strings.NewReader(mark+"\n"+name+"\n"), &out, io.Discard, nil, own, targets)
		return parsed(t, out.String())
	}
	if o := ask(Say + "shaky"); o.Spoiled != nil || len(o.Values[0].Seen) != 1 || o.Values[0].Seen[0].Of != "Len" {
		t.Errorf("shaky: %+v", o)
	}
	o := ask(Say + "stuck")
	if o.Kind != OK || len(o.Spoiled) != 1 || o.Running || len(o.Values[0].Seen) != 1 || o.Values[0].Seen[0].Of != "Val" {
		t.Errorf("stuck: %+v", o)
	}
	drop := Drop + o.Spoiled[0] + Drop
	if o := ask(drop + Say + "stuck"); o.Spoiled != nil || len(o.Values[0].Seen) != 1 {
		t.Errorf("dropped: %+v", o)
	}
	if o := ask(Direct + Say + "stuck"); o.Spoiled != nil || o.Values[0].Seen != nil {
		t.Errorf("direct: %+v", o)
	}
}

// What was asked of values is no part of the digest of a result too large.
func TestBoundedDigestsWhatTheCallGave(t *testing.T) {
	long := strings.Repeat("x", maxWritten)
	asked := func(said string) Obs {
		return bounded(Obs{Kind: OK, Values: []Node{{Kind: Held, Value: "#1", Seen: []Node{{Value: said, Of: "Len"}}}}})
	}
	a, b := asked(long+"a"), asked(long+"b")
	if len(a.Values) != 1 || a.Values[0].Kind != Held || a.Values[0].Value != b.Values[0].Value || len(a.Values[0].Seen) != 0 {
		t.Errorf("got %+v", a.Values)
	}
}
