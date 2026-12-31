package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goproxytest"
	"github.com/135yshr/whisker/internal/short"
)

// Not parallel: it sets GOPROXY, GOMODCACHE and GOFLAGS, which the Go commands
// it runs read.
func TestCompareIsNotSpoiledByTheMethodsItAsks(t *testing.T) {
	short.Skip(t)
	const older = `package lib

import (
	"errors"
	"fmt"
	"time"
)

type Set struct{ m map[string]bool }

func NewSet(xs []string) *Set {
	s := &Set{map[string]bool{}}
	for _, x := range xs {
		s.m[x] = true
	}
	return s
}

func (s *Set) Keys() (out []string) {
	for k := range s.m {
		out = append(out, k)
	}
	return out
}

func (s *Set) N() int { return len(s.m) + 0 }

type Held struct {
	f func()
	n int
}

func New(n int) *Held { return &Held{n: n, f: func() {}} }

func (h *Held) Changed() int { return h.n + 0 }

func (h *Held) Kept() int { return h.n }

func (h *Held) Start() int {
	go func() { select {} }()
	return 0
}

func (h *Held) Wait() int {
	never := make(chan int)
	return <-never
}

func (h *Held) Size() int { return h.n + 0 }

var (
	ErrShort = errors.New("short")
	ErrOdd   = errors.New("odd")
)

type Bad struct{ N int }

func (b *Bad) Error() string { return "bad" }

func Kind(n int) error {
	if n%2 == 0 {
		return fmt.Errorf("kind %d: %w", n, ErrShort)
	}
	return &Bad{n}
}

func Words(n int) error { return fmt.Errorf("first %d", n) }

type Dated struct {
	n  int
	at time.Time
}

func NewDated(n int) *Dated { return &Dated{n, time.Now()} }

func (d *Dated) Get() int  { return d.n + 0 }
func (d *Dated) At() int64 { return d.at.UnixNano() }
func (d *Dated) Kept() int { return d.n - 0 }

type Placed struct{ n int }

func NewPlaced(n int) *Placed { return &Placed{n} }

func (p *Placed) Get() int       { return p.n + 0 }
func (p *Placed) String() string { return fmt.Sprintf("%p", p) }
func (p *Placed) Kept() int      { return p.n - 0 }

var many = 1

func Much() int { return len(make([]byte, 1*many)) }

var last []byte

func Churn() (n int) {
	for i := 0; i < 5; i++ {
		last = make([]byte, 1000)
		n += len(last)
	}
	return n
}
`
	newer := strings.NewReplacer(
		"len(s.m) + 0", "len(s.m) + 1",
		"func (h *Held) Changed() int { return h.n + 0 }", "func (h *Held) Changed() int { return h.n + 1 }",
		"func (h *Held) Size() int { return h.n + 0 }", "func (h *Held) Size() int { return h.n + 2 }",
		"n, ErrShort)", "n, ErrOdd)",
		"first %d", "second %d",
		"(d *Dated) Get() int  { return d.n + 0 }", "(d *Dated) Get() int  { return d.n + 1 }",
		"(p *Placed) Get() int       { return p.n + 0 }", "(p *Placed) Get() int       { return p.n + 1 }",
		"d.n - 0", "d.n - 0 - 0",
		"p.n - 0", "p.n - 0 - 0",
		"i < 5", "i >= 0",
		"1*many", "1<<46*many",
	).Replace(older)
	module := func(source string) map[string]string {
		return map[string]string{"go.mod": "module example.com/looks\n\ngo 1.22\n", "lib.go": source}
	}
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/looks@v1.0.0": module(older),
		"example.com/looks@v1.1.0": module(newer),
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())

	out, notes, status := runCompare("-prop-count", "40", "example.com/looks", "v1.0.0", "v1.1.0")
	for _, want := range []string{"Set.N: differs on ", "Held.Changed: differs on ", "Held.Size: differs on ", "Held.Kept: same on ", "New: same on ",
		"Kind: differs on ", "(which is lib.ErrOdd)", "Words: same on ",
		"Dated.Get: differs on ", "Dated.Kept: same on ", "Placed.Get: differs on ", "Placed.Kept: same on ",
		"Churn: differs on ", "v1.1.0 did not end within 20000000 steps and the memory of a call where v1.0.0 returns",
		"v1.1.0 alone asked for more memory than a call may on "} {
		if !strings.Contains(out, want) {
			t.Errorf("status %d, no %q in:\n%s%s", status, want, out, notes)
		}
	}
}
