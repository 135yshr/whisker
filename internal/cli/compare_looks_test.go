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
`
	newer := strings.NewReplacer(
		"len(s.m) + 0", "len(s.m) + 1",
		"func (h *Held) Changed() int { return h.n + 0 }", "func (h *Held) Changed() int { return h.n + 1 }",
		"func (h *Held) Size() int { return h.n + 0 }", "func (h *Held) Size() int { return h.n + 2 }",
		"n, ErrShort)", "n, ErrOdd)",
		"first %d", "second %d",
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

	out, notes, status := runCompare("-prop-count", "100", "example.com/looks", "v1.0.0", "v1.1.0")
	for _, want := range []string{"Set.N: differs on ", "Held.Changed: differs on ", "Held.Size: differs on ", "Held.Kept: same on ", "New: same on ",
		"Kind: differs on ", "(which is lib.ErrOdd)", "Words: same on "} {
		if !strings.Contains(out, want) {
			t.Errorf("status %d, no %q in:\n%s%s", status, want, out, notes)
		}
	}
}
