package rt_test

import (
	"fmt"
	"math"
	"math/big"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/135yshr/whisker/runtime/rt"
)

// ran counts the methods of the types below that were run.
var ran int

type amount struct {
	value *big.Int
	exp   int32
}

func (a amount) String() string { ran++; return "said" }

type judged struct{ n int }

func (j judged) String() string { return fmt.Sprint("n=", j.n) }

type panics struct{ n int }

func (p panics) String() string { panic("no") }

type part struct {
	name string
	next *part
}

func (p part) String() string { ran++; return "part" }
func (p part) Error() string  { ran++; return "part" }
func (p part) Format(fmt.State, rune) {
	ran++
}

type deep struct {
	any   any
	parts map[part]*part
	fn    func()
	ch    *part
	f     float64
	b     []byte
	none  *int
	at    uintptr
	loc   *time.Location
	list  []part
}

func (d deep) Do() {}

type keeper struct {
	mu    sync.Mutex
	state map[string]int
}

func (k *keeper) Do() { k.mu.Lock(); defer k.mu.Unlock(); k.state["b"]++ }

type client struct{ token string }

func (c *client) Do() {}

func text(v any) string { return rt.FromGo(v).String() }

func TestTheTextOfAHeldValueTellsItFromAnother(t *testing.T) {
	for _, c := range []struct {
		name string
		v    any
		want string
	}{
		{"fields", amount{big.NewInt(-15), -1}, "<rt_test.amount {value: -15, exp: -1}>"},
		{"a nil pointer", amount{nil, 2}, "<rt_test.amount {value: nil, exp: 2}>"},
		{"parts", deep{any: part{name: "a"}, parts: map[part]*part{{name: "b"}: {name: "c"}, {name: "a"}: nil}, fn: func() {}, f: math.NaN(), ch: nil, b: []byte("x"), none: nil, at: 7, loc: time.Local, list: []part{{name: "z"}}},
			`<rt_test.deep {any: rt_test.part {name: "a", next: nil}, parts: {{name: "a", next: nil}: nil, {name: "b", next: nil}: {name: "c", next: nil}}, ` +
				`fn: func(), ch: nil, f: NaN, b: "x", none: nil, at: uintptr, loc: "Local", list: [{name: "z", next: nil}]}>`},
		{"a complex number", complex(1, 2), "<complex128 (1+2i)>"},
		{"a function", TestTheTextOfAHeldValueTellsItFromAnother, "<func(*testing.T)>"},
		{"an address", netip.MustParseAddr("10.0.0.1"), "<netip.Addr 10.0.0.1>"},
		{"a lock beside it", &keeper{state: map[string]int{"a": 1}}, "<*rt_test.keeper>"},
	} {
		if got := text(c.v); got != c.want {
			t.Errorf("%s: %s\nwant %s", c.name, got, c.want)
		}
	}
	if ran != 0 {
		t.Errorf("%d methods were run", ran)
	}
}

// What a handle keeps to itself is not written out, yet tells it from another.
func TestAHandleIsShownByADigest(t *testing.T) {
	t.Parallel()
	a, b := text(&client{"secret"}), text(&client{"other"})
	if a == b || a != text(&client{"secret"}) || strings.Contains(a, "secret") || !strings.HasPrefix(a, "<*rt_test.client #") {
		t.Errorf("shown as %s and %s", a, b)
	}
}

func TestTheStringOfAJudgedTypeIsRun(t *testing.T) {
	if got := text(judged{1}); got != "<rt_test.judged {n: 1}>" {
		t.Errorf("not judged yet: %s", got)
	}
	rt.ShownByString("github.com/135yshr/whisker/runtime/rt_test.judged", "github.com/135yshr/whisker/runtime/rt_test.panics")
	for want, v := range map[string]any{
		"<rt_test.judged n=1>":    judged{1},
		"<*rt_test.judged n=2>":   &judged{2},
		"<rt_test.panics {n: 3}>": panics{3},
	} {
		if got := text(v); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}

// A value that holds itself, a long one and one with more than is read end, and
// are shown alike each time.
func TestTheTextOfALargeHeldValueEnds(t *testing.T) {
	t.Parallel()
	loop := &part{name: "a"}
	loop.next = &part{"b", loop}
	if got := text(*loop); got != `<rt_test.part {name: "a", next: {name: "b", next: {name: "a", next: ^4}}}>` {
		t.Errorf("a loop: %s", got)
	}
	chain := func(last string) part {
		p := part{name: last}
		for range 5000 {
			p = part{"n", new(p)}
		}
		return p
	}
	if a, b := text(chain("x")), text(chain("y")); a == b || len(a) > 1000 {
		t.Errorf("two long chains: %s and %s", a, b)
	}
	// Each level is there twice: as many parts as 2 to its depth.
	type both struct{ l, r any }
	var wide any
	for range 60 {
		wide = both{wide, wide}
	}
	table := map[part]*part{}
	for i := range 200000 {
		table[part{name: fmt.Sprint(i)}] = &part{name: "v"}
	}
	for name, v := range map[string]deep{"wide": {any: wide}, "a map of wide ones": {any: map[int]any{1: wide, 2: 1, 3: wide}}, "a large map": {parts: table}} {
		a := text(v)
		for range 3 {
			if b := text(v); a != b {
				t.Errorf("%s: %s and then %s", name, a, b)
			}
		}
	}
}
