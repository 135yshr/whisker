package goreader_test

import (
	"slices"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A loop inside a loop is read as a loop in the body of the other. A variable
// declared outside both that the inner one assigns is carried by both; one
// declared in the outer body is carried by the inner one alone.
func TestALoopInsideALoopIsRead(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "func F(n int, xs []string) int {\n\ts := 0\n\tfor i := 0; i < n; i++ {\n\t\tc := 0\n\t\tfor j := i; j < n; j++ {\n\t\t\ts += j\n\t\t\tc++\n\t\t}\n\t\tfor _, x := range xs {\n\t\t\tc += len(x)\n\t\t}\n\t\ts += c\n\t}\n\treturn s\n}"), "F")
	var outer *goreader.For
	for _, s := range f.Body {
		if l, ok := s.(*goreader.For); ok {
			outer = l
		}
	}
	if outer == nil {
		t.Fatalf("no loop in %#v", f.Body)
	}
	if !slices.Equal(outer.Accs, []string{"s"}) {
		t.Errorf("the outer loop carries %v, want [s]", outer.Accs)
	}
	if !outer.Strings {
		t.Errorf("the outer loop does not read strings, which the loop inside it does")
	}
	var inner []*goreader.For
	for _, s := range outer.Body {
		if l, ok := s.(*goreader.For); ok {
			inner = append(inner, l)
		}
	}
	if len(inner) != 2 {
		t.Fatalf("the outer loop holds %d loops, want 2", len(inner))
	}
	if accs := inner[0].Accs; len(accs) != 2 || accs[0] != "s" {
		t.Errorf("the first inner loop carries %v, want s and c", accs)
	}
	if inner[0].Strings {
		t.Errorf("the first inner loop reads strings, which it does not")
	}
	if len(inner[1].Accs) != 1 || !inner[1].Strings {
		t.Errorf("the range over strings carries %v and reads strings %v, want c and true", inner[1].Accs, inner[1].Strings)
	}
}
