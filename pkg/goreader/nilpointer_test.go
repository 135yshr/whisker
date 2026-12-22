package goreader_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A pointer is nil or the value it points at: its zero value, nil written
// out, &T{...} and new(T) are read, as are a comparison with nil and what it
// points at.
func TestAPointerThatMayBeNilIsRead(t *testing.T) {
	t.Parallel()
	const types = "type S struct{ X int }\n\ntype Q struct {\n\tB *S\n\tN int\n}\n\ntype E struct {\n\t*S\n\tN int\n}\n\n"
	for _, c := range []struct{ name, src string }{
		{"var of a pointer", "func F(n int) int {\n\tp := &S{X: 0}\n\tif n == 777777 {\n\t\tvar q *S\n\t\tp = q\n\t}\n\treturn p.X + n\n}"},
		{"var of a struct with a pointer field", "func F(n int) int {\n\tvar q Q\n\treturn q.N + n\n}"},
		{"pointer field left out", "func F(n int) int { return Q{N: n}.N }"},
		{"embedded pointer left out", "func F(n int) int { return E{N: n}.N }"},
		{"named pointer result", "func F(n int) (p *S) {\n\treturn &S{X: n}\n}"},
		{"nil returned", "func F(n int) *S {\n\tif n > 0 {\n\t\treturn nil\n\t}\n\treturn new(S)\n}"},
		{"compared with nil", "func F(p *S) int {\n\tif p != nil && nil != p {\n\t\treturn (*p).X\n\t}\n\treturn 0\n}"},
		{"pointer to an int", "func F(p *int) int {\n\tif p == nil {\n\t\treturn 0\n\t}\n\treturn *p\n}"},
		{"pointer passed nil", "func G(p *S) bool { return p == nil }\n\nfunc F(n int) bool { return G(nil) }"},
		{"slices and arrays of pointers", "func F(n int) int {\n\txs := make([]*S, n)\n\tvar a [2]*S\n\tys := []*S{&S{X: n}, nil}\n\tif xs[0] == nil && a[1] == nil {\n\t\treturn ys[0].X\n\t}\n\treturn 0\n}"},
		{"fields", "func F(n int) int {\n\tq := Q{B: &S{X: n}, N: n}\n\te := E{S: &S{X: 1}}\n\treturn q.B.X + e.N + e.X\n}"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			mustRead(t, lib(t, types+c.src), "F")
		})
	}
}

// p.X reads what p points at, which Go panics on when p is nil.
func TestAFieldThroughAPointerIsADeref(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "type S struct{ X int }\n\nfunc F(p *S) int { return p.X }"), "F")
	ret := f.Body[len(f.Body)-1].(*goreader.Return)
	sel, ok := ret.Values[0].(*goreader.Select)
	if !ok {
		t.Fatalf("got %T", ret.Values[0])
	}
	if _, ok := sel.X.(*goreader.Deref); !ok {
		t.Fatalf("the field is of %T, not of a Deref", sel.X)
	}
}

// A struct that points at its own type is refused, as a type that holds
// itself.
func TestAStructThatPointsAtItselfIsNotRead(t *testing.T) {
	t.Parallel()
	_, rej := lib(t, "type Node struct {\n\tV    int\n\tNext *Node\n}\n\nfunc F(n *Node) int { return n.V }").Read(libPath, "F")
	if rej == nil || !strings.Contains(rej.Error(), "a struct that holds itself is not read") {
		t.Fatalf("got %v", rej)
	}
}
