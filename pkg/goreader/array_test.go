package goreader_test

import (
	"strings"
	"testing"
)

// An array is read as a value: indexed, measured, written out, written to,
// copied and ranged over. What would share it, or what the model does not
// follow, is refused with its reason.
func TestArraysAreReadAsValues(t *testing.T) {
	t.Parallel()
	mustRead(t, lib(t, "type B struct {\n\tD [3]int\n}\n\nfunc F(a [3]int, n int) int {\n\tb := a\n\tb[0] = n\n\tb[1]++\n\tvar z [2]bool\n\tc := [...]int{1, 2}\n\ts := 0\n\tfor i, x := range b {\n\t\ts += i * x\n\t}\n\tif z[1] {\n\t\treturn 0\n\t}\n\treturn s + len(c) + c[1] + B{}.D[2]\n}"), "F")
	for _, c := range []struct{ name, src, reason string }{
		{"slicing", "func F(a [3]int) int {\n\treturn len(a[1:])\n}", "slicing an array is not read: the slice would share it"},
		{"comparing", "func F(a, b [3]int) bool {\n\treturn a == b\n}", "comparing arrays is not read"},
		{"a long one", "func F(a [65]int) int {\n\treturn a[0]\n}", "an array of more than 64 elements is not read"},
		{"an index written", "func F() int {\n\tn := 1\n\ta := [3]int{2: n}\n\treturn a[2]\n}", "an element of a slice or an array written with its index is read only where every element is a constant"},
		{"of errors", "func F(a [2]error) bool {\n\treturn a[0] == nil\n}", "an array of errors is not read"},
		{"a pointer to one", "func F(a *[2]int) int {\n\treturn a[0]\n}", "a pointer to anything but a struct, an integer, a bool or a string is not read"},
		{"converted from a slice", "func F(xs []int) int {\n\ta := [2]int(xs)\n\treturn a[0]\n}", "a conversion of a slice to an array is not read"},
		{"of slices of bytes", "func F(a [2][]byte) int {\n\treturn len(a[0])\n}", "an array of slices of bytes is not read"},
		{"one that holds itself", "type A [1][]A\n\nfunc F(a A) int {\n\treturn len(a)\n}", "an array that holds itself is not read"},
		{"too many in all", "func F() bool {\n\tvar a [64][64][64][64]bool\n\treturn a[0][0][0][0]\n}", "an array of more than 4096 elements in all"},
		{"empty ones, many in all", "func F() int {\n\tvar a [64][64][64][64][0]bool\n\treturn len(a)\n}", "an array of more than 4096 elements in all"},
		{"too many in a struct", "type S struct {\n\tA [64]int\n\tB [64]int\n}\n\nfunc F(a [64]S) int {\n\treturn a[0].A[0]\n}", "an array of more than 4096 elements in all"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, rej := lib(t, c.src).Read(libPath, "F")
			if rej == nil || !strings.Contains(rej.Error(), c.reason) {
				t.Fatalf("got %v, want %q", rej, c.reason)
			}
		})
	}
}
