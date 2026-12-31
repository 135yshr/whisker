package rt_test

import (
	"fmt"
	"math"
	"math/big"
	"net/netip"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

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

type unjudged struct{ n int }

func (u unjudged) String() string { return fmt.Sprint("n=", u.n) }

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
	parts []*part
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

type client struct{ token string }

func (c *client) Do() {}

// secret has a String that hides what it holds, which is not judged.
type secret[T any] struct{ v T }

func (secret[T]) String() string { ran++; return "[REDACTED]" }

type nested struct{ in secret[string] }

func (nested) Do() {}

type set struct{ m map[int]int }

func (s set) Do() {}

type boxed struct{ first, any any }

func (boxed) Do() {}

type fraction struct{ f *big.Float }

func (fraction) Do() {}

func text(v any) string { return rt.FromGo(v).String() }

// Any value but one whose String was judged is shown as its type and a digest,
// which tells it from another, runs none of its methods and says nothing of what
// it holds.
func TestTheTextOfAHeldValueTellsItFromAnother(t *testing.T) {
	word := func(s string) *string { return &s }
	loop := func(last string) part {
		p := &part{name: "a"}
		p.next = &part{last, p}
		return *p
	}
	for _, c := range []struct {
		name string
		make func() any
		not  any
		want string
	}{
		{"a number behind a pointer", func() any { return amount{big.NewInt(-15), -1} }, amount{big.NewInt(-16), -1}, "rt_test.amount"},
		{"a nil pointer", func() any { return amount{nil, 2} }, amount{new(big.Int), 2}, "rt_test.amount"},
		{"many kinds", func() any {
			return deep{any: part{name: "secret"}, parts: []*part{{name: "b"}, nil}, fn: func() {}, f: math.NaN(), ch: nil, b: []byte("x"), none: nil, at: 7, loc: time.Local, list: []part{{name: "z"}}}
		}, deep{any: part{name: "other"}, parts: []*part{{name: "b"}, nil}, fn: func() {}, f: math.NaN(), b: []byte("x"), at: 7, loc: time.Local, list: []part{{name: "z"}}}, "rt_test.deep"},
		{"a complex number", func() any { return complex(1, 2) }, complex(1, 3), "complex128"},
		{"a pointer to a text", func() any { return word("secret") }, word("other"), "*string"},
		{"a handle", func() any { return &client{"secret"} }, &client{"other"}, "*rt_test.client"},
		{"one that hides itself", func() any { return secret[string]{"secret"} }, secret[string]{"other"}, "rt_test.secret[string]"},
		{"one within another", func() any { return nested{secret[string]{"secret"}} }, nested{secret[string]{"other"}}, "rt_test.nested"},
		{"one that holds itself", func() any { return loop("secret") }, loop("other"), "rt_test.part"},
		{"a real number", func() any { return fraction{big.NewFloat(1.5)} }, fraction{big.NewFloat(3)}, "rt_test.fraction"},
	} {
		a, again, b := text(c.make()), text(c.make()), text(c.not)
		if a != again || a == b || !strings.HasPrefix(a, "<"+c.want+" #") || len(a) != len(c.want)+20 {
			t.Errorf("%s: %s, again %s, and another %s", c.name, a, again, b)
		}
	}
	for want, v := range map[string]any{
		"<func(*testing.T)>":    TestTheTextOfAHeldValueTellsItFromAnother,
		"<netip.Addr 10.0.0.1>": netip.MustParseAddr("10.0.0.1"),
	} {
		if got := text(v); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	if ran != 0 {
		t.Errorf("%d methods were run", ran)
	}
}

// The digests of numbers do not turn on how wide a word of the system is: these
// are the same on one of 32 bits.
func TestTheDigestIsTheSameOnEverySystem(t *testing.T) {
	t.Parallel()
	for want, v := range map[string]any{
		"<rt_test.amount #d16c739912b43f31>":   amount{new(big.Int).Lsh(big.NewInt(3), 70), 1},
		"<rt_test.fraction #41f96f0de41c4fb4>": fraction{big.NewFloat(1.5)},
	} {
		if got := text(v); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}

type base struct{ mu sync.Mutex }

type embeds struct {
	base
	m map[int]int
}

func (*embeds) Do() {}

type listed struct {
	m  map[int]int
	of [2][]*base
}

func (*listed) Do() {}

type byValue struct {
	m  map[int]int
	to *embeds
}

func (byValue) Do() {}

type hidden struct {
	list []int
	any  any
}

func (*hidden) Do() {}

type receives struct{ c <-chan int }

type sends struct {
	m  map[int]int
	to func() chan int
	ch receives
}

func (*sends) Do() {}

type bare struct{ m map[int]int }

func (*bare) Do() {}

type locker struct {
	m  map[int]int
	mu sync.Locker
}

func (locker) Do() {}

// What another goroutine may be changing is not read, since reading a map as it
// changes ends the program: a value with a lock anywhere in it, and one with a map,
// the lock of which may be anywhere.
func TestAHeldValueThatMayBeSharedIsShownByItsType(t *testing.T) {
	t.Parallel()
	m := map[int]int{}
	var mu sync.Mutex
	stop := make(chan struct{})
	var ended sync.WaitGroup
	ended.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			mu.Lock()
			m[i%5000] = i
			mu.Unlock()
		}
	})
	defer func() { close(stop); ended.Wait() }()
	for want, v := range map[string]any{
		"<*rt_test.embeds>": &embeds{base: base{mu: sync.Mutex{}}, m: m},
		"<*rt_test.listed>": &listed{m: m, of: [2][]*base{}},
		"<rt_test.byValue>": byValue{m: m, to: nil},
		"<*rt_test.hidden>": &hidden{list: nil, any: &embeds{m: m}},
		"<*rt_test.sends>":  &sends{m: m, to: nil, ch: receives{c: nil}},
		"<*rt_test.bare>":   &bare{m},
		"<rt_test.set>":     set{m},
		"<rt_test.boxed>":   boxed{1, m},
		"<rt_test.locker>":  locker{m: m, mu: &mu},
	} {
		for range 200 {
			if got := text(v); got != want {
				t.Errorf("%s, want %s", got, want)
				break
			}
		}
	}
}

func TestTheStringOfAJudgedTypeIsRun(t *testing.T) {
	if got := text(unjudged{1}); !strings.HasPrefix(got, "<rt_test.unjudged #") {
		t.Errorf("not judged: %s", got)
	}
	rt.ShownByString("github.com/135yshr/whisker/runtime/rt_test.judged", "github.com/135yshr/whisker/runtime/rt_test.panics")
	for want, v := range map[string]any{
		"<rt_test.judged n=1>":  judged{1},
		"<*rt_test.judged n=2>": &judged{2},
	} {
		if got := text(v); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	if got := text(panics{3}); !strings.HasPrefix(got, "<rt_test.panics #") {
		t.Errorf("one that stops: %s", got)
	}
}

// A value with more than is read ends, and reads the same each time.
func TestTheTextOfALargeHeldValueEnds(t *testing.T) {
	t.Parallel()
	chain := func(last string) part {
		p := part{name: last}
		for range 5000 {
			p = part{"n", new(p)}
		}
		return p
	}
	if a, b := text(chain("x")), text(chain("y")); a == b {
		t.Errorf("two long chains: %s and %s", a, b)
	}
	// Each level is there twice: as many parts as 2 to its depth.
	type both struct{ l, r any }
	var wide any
	for range 60 {
		wide = both{wide, wide}
	}
	var table []*part
	for i := range 200000 {
		table = append(table, &part{name: fmt.Sprint(i)})
	}
	for name, v := range map[string]deep{"wide": {any: wide}, "a large list": {parts: table}} {
		a := text(v)
		for range 3 {
			if b := text(v); a != b {
				t.Errorf("%s: %s and then %s", name, a, b)
			}
		}
	}
}

type listing struct{ items []int }

func (*listing) Do() {}

// A slice read as another goroutine puts another in its place may have the length
// of one and the memory of the other, and reading it panics: the value is shown by
// its type. Here it has a length and no memory.
func TestAHeldValueWhoseReadingPanicsIsShownByItsType(t *testing.T) {
	t.Parallel()
	torn := struct {
		p        unsafe.Pointer
		len, cap int
	}{nil, 3, 3}
	if got := text(&listing{*(*[]int)(unsafe.Pointer(&torn))}); got != "<*rt_test.listing>" {
		t.Errorf("shown as %s", got)
	}
}

type twice struct{ p **int }

func (twice) Do() {}

// A pointer to nil is not nil.
func TestTheTextOfAHeldValueTellsAPointerToNilFromNil(t *testing.T) {
	t.Parallel()
	var p *int
	if a, b := text(twice{nil}), text(twice{&p}); a == b {
		t.Errorf("both read %s", a)
	}
}

// Of a number with more words than are read, only those that are read are
// copied.
func TestALargeHeldNumberIsNotCopiedWhole(t *testing.T) {
	one := new(big.Int).Lsh(big.NewInt(1), 16<<23)
	other := new(big.Int).Lsh(big.NewInt(3), 16<<23-1)
	long := new(big.Float).SetPrec(16 << 23).SetInt(new(big.Int).Sub(one, big.NewInt(1)))
	for _, v := range []any{amount{one, 1}, fraction{long}} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		got := text(v)
		runtime.ReadMemStats(&after)
		if copied := after.TotalAlloc - before.TotalAlloc; copied > 8<<20 {
			t.Errorf("%s: %d bytes were taken", got, copied)
		}
	}
	if a, b := text(amount{one, 1}), text(amount{other, 1}); a == b {
		t.Errorf("both read %s", a)
	}
}
