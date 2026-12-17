package goreader_test

import "testing"

// new(v), of Go 1.26 on, points at a new variable that holds v: it is read
// as a pointer to v, not to the zero value.
func TestNewOfAValueIsRead(t *testing.T) {
	mustRead(t, lib(t, "type I struct {\n\tN int\n}\n\nfunc F(n int) int {\n\tp := new(n * 2)\n\tq := new(I{N: n + 1})\n\treturn *p + *new(3) + q.N\n}"), "F")
}
