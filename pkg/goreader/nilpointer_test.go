package goreader_test

import (
	"strings"
	"testing"
)

// A pointer is read as what it points at, so a pointer that may be nil is not
// read: every way to its zero value is refused, and one made with &T{...} is
// read.
func TestAPointerThatMayBeNilIsNotRead(t *testing.T) {
	const types = "type S struct{ X int }\n\ntype Q struct {\n\tB *S\n\tN int\n}\n\ntype E struct {\n\t*S\n\tN int\n}\n\n"
	const nilPtr = "holds a nil pointer"
	for _, c := range []struct{ name, src, line, reason string }{
		{"var of a pointer", "func F(n int) int {\n\tp := &S{X: 0}\n\tif n == 777777 {\n\t\tvar q *S\n\t\tp = q\n\t}\n\treturn p.X + n\n}", "18", "the zero value of *lib.S " + nilPtr},
		{"var of a struct with a pointer field", "func F(n int) int {\n\tvar q Q\n\treturn q.N + n\n}", "16", "the zero value of lib.Q " + nilPtr},
		{"pointer field left out", "func F(n int) int { return Q{N: n}.N }", "15", "a struct written out without its field B, whose zero value " + nilPtr},
		{"embedded pointer left out", "func F(n int) int { return E{N: n}.N }", "15", "a struct written out without its field S, whose zero value " + nilPtr},
		{"named pointer result", "func F(n int) (p *S) {\n\treturn &S{X: n}\n}", "15", "the zero value of *lib.S " + nilPtr},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, rej := lib(t, types+c.src).Read(libPath, "F")
			if rej == nil {
				t.Fatal("should be refused")
			}
			want := "lib/lib.go:" + c.line + ": " + c.reason
			if !strings.HasPrefix(rej.Error(), want) {
				t.Errorf("got %q, want it to start with %q", rej.Error(), want)
			}
		})
	}
	mustRead(t, lib(t, types+"func F(n int) int {\n\tq := Q{B: &S{X: n}, N: n}\n\te := E{S: &S{X: 1}}\n\treturn q.B.X + e.N\n}"), "F")
}
