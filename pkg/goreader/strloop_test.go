package goreader_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// loopsOf is the loops a function's body holds, at its top level.
func loopsOf(f *goreader.Func) []*goreader.For {
	var out []*goreader.For
	for _, s := range f.Body {
		if l, ok := s.(*goreader.For); ok {
			out = append(out, l)
		}
	}
	return out
}

// A loop that reads the elements of a slice of strings, or of structs that
// hold one, is read and marked, so that the model of it is evaluated with
// the loop said at every index (see #159). A loop over other slices is not
// marked.
func TestALoopOverStringsIsReadAndMarked(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		src     string
		strings bool
	}{
		"range over strings":               {"func F(xs []string) bool {\n\tfor _, x := range xs {\n\t\tif len(x) == 0 {\n\t\t\treturn true\n\t\t}\n\t}\n\treturn false\n}", true},
		"index of strings":                 {"func F(xs []string) int {\n\tfor i := 0; i < len(xs); i++ {\n\t\tif xs[i] == \"\" {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}", true},
		"range over structs with a string": {"type T struct{ Name string }\n\nfunc F(xs []T) int {\n\tfor _, x := range xs {\n\t\tif len(x.Name) == 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn 0\n}", true},
		"slice of strings":                 {"func F(xs []string, n int) int {\n\tfor i := 0; i < n; i++ {\n\t\tys := xs[i:]\n\t\tif len(ys) == 0 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}", true},
		"range over an array of strings":   {"func F(xs [3]string) int {\n\tfor i, x := range xs {\n\t\tif len(x) == 0 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}", true},
		"slice of ints":                    {"func F(xs []int, n int) int {\n\tfor i := 0; i < n; i++ {\n\t\tys := xs[i:]\n\t\tif len(ys) == 0 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}", false},
		"range over ints":                  {"func F(xs []int) int {\n\tfor _, x := range xs {\n\t\tif x == 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn 0\n}", false},
		"range over structs of ints":       {"type T struct{ N int }\n\nfunc F(xs []T) int {\n\tfor _, x := range xs {\n\t\tif x.N == 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn 0\n}", false},
		"a string's bytes":                 {"func F(s string) int {\n\tfor i := 0; i < len(s); i++ {\n\t\tif s[i] == 0 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mustRead(t, lib(t, tc.src), "F")
			loops := loopsOf(f)
			if len(loops) != 1 {
				t.Fatalf("read %d loops, want 1", len(loops))
			}
			if loops[0].Strings != tc.strings {
				t.Errorf("Strings = %v, want %v", loops[0].Strings, tc.strings)
			}
		})
	}
}

// A loop over strings does not mark the loop after it.
func TestALoopOverStringsDoesNotMarkTheNextLoop(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "func F(xs []string, n int) int {\n\tfor _, x := range xs {\n\t\tif len(x) == 0 {\n\t\t\treturn 1\n\t\t}\n\t}\n\tfor i := 0; i < n; i++ {\n\t\tif i > 3 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn 0\n}"), "F")
	loops := loopsOf(f)
	if len(loops) != 2 || !loops[0].Strings || loops[1].Strings {
		t.Fatalf("loops %v, want the first marked and the second not", loops)
	}
}

// A slice of strings read outside a loop does not mark the loop that follows.
func TestAStringSliceOutsideALoopDoesNotMarkTheNextLoop(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "func F(xs []string, n int) int {\n\tm := len(xs[0])\n\tfor i := 0; i < n; i++ {\n\t\tif i > m {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn 0\n}"), "F")
	loops := loopsOf(f)
	if len(loops) != 1 || loops[0].Strings {
		t.Fatalf("loops %v, want one that is not marked", loops)
	}
}
