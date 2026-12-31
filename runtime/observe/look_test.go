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
