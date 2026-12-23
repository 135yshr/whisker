package goreader_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A loop with only a condition is read, with the condition and the variables
// declared outside it that its body assigns, which the next iteration starts
// from; its body may break, continue and hold a loop.
func TestALoopWithOnlyAConditionIsRead(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "func F(n int) int {\n\tc := 0\n\tfor n > 0 {\n\t\tif n == 7 {\n\t\t\tbreak\n\t\t}\n\t\tfor i := range n {\n\t\t\tc += i\n\t\t}\n\t\tn /= 2\n\t}\n\treturn c\n}"), "F")
	var loop *goreader.While
	for _, s := range f.Body {
		if l, ok := s.(*goreader.While); ok {
			loop = l
		}
	}
	if loop == nil {
		t.Fatalf("no loop with only a condition in %#v", f.Body)
	}
	if b, ok := loop.Cond.(*goreader.Binary); !ok || b.Op != ">" {
		t.Errorf("the condition is %#v", loop.Cond)
	}
	if strings.Join(loop.Accs, ",") != "c,n" {
		t.Errorf("the loop carries %v, want [c n]", loop.Accs)
	}
	if !f.Loops {
		t.Error("the function is not said to have a loop")
	}
}

// A loop with only a condition inside a loop is not read, nor is one with no
// condition.
func TestALoopWithOnlyAConditionInsideALoopIsNotRead(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ src, why string }{
		"inside a loop": {"func F(n int) int {\n\tc := 0\n\tfor i := range n {\n\t\tfor c < i {\n\t\t\tc++\n\t\t}\n\t}\n\treturn c\n}", "lib/lib.go:6: a loop with only a condition inside a loop is not read"},
		"no condition":  {"func F(n int) int {\n\tfor {\n\t\tif n <= 0 {\n\t\t\treturn n\n\t\t}\n\t\tn--\n\t}\n}", "lib/lib.go:4: a loop without a condition is not read"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, rej := lib(t, tc.src).Read(libPath, "F")
			if rej == nil || !strings.HasPrefix(rej.Error(), tc.why) {
				t.Errorf("got %v, want %s", rej, tc.why)
			}
		})
	}
}
