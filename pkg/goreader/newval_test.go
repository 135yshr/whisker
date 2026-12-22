package goreader_test

import (
	"slices"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// new(v), of Go 1.26 on, points at a new variable that holds v: it is read
// as a pointer to v, not to the zero value.
func TestNewOfAValueIsRead(t *testing.T) {
	t.Parallel()
	mustRead(t, lib(t, "type I struct {\n\tN int\n}\n\nfunc F(n int) int {\n\tp := new(n * 2)\n\tq := new(I{N: n + 1})\n\treturn *p + *new(3) + q.N\n}"), "F")
}

// A struct written with its fields out of order keeps the order they are
// written in, which Go evaluates them in; the fields not written come last.
func TestAStructLiteralKeepsTheOrderItIsWrittenIn(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "type I struct {\n\tA, B, C int\n}\n\nfunc F(n int) int {\n\tp := I{B: n, A: 1}\n\treturn p.A\n}"), "F")
	var got *goreader.Composite
	for _, s := range f.Body {
		if a, ok := s.(*goreader.Assign); ok {
			if c, ok := a.Values[0].(*goreader.Composite); ok {
				got = c
			}
		}
	}
	if got == nil {
		t.Fatal("no struct literal read")
	}
	if want := []int{1, 0, 2}; !slices.Equal(got.Order, want) {
		t.Errorf("order %v, want %v", got.Order, want)
	}
}
