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
// condition there.
func TestALoopWithOnlyAConditionInsideALoopIsNotRead(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ src, why string }{
		"inside a loop": {"func F(n int) int {\n\tc := 0\n\tfor i := range n {\n\t\tfor c < i {\n\t\t\tc++\n\t\t}\n\t}\n\treturn c\n}", "lib/lib.go:6: a loop with only a condition inside a loop is not read"},
		"no condition":  {"func F(n int) int {\n\tc := 0\n\tfor i := range n {\n\t\tfor {\n\t\t\tif c >= i {\n\t\t\t\tbreak\n\t\t\t}\n\t\t\tc++\n\t\t}\n\t}\n\treturn c\n}", "lib/lib.go:6: a loop without a condition inside a loop is not read"},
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

// A loop without a condition is read as one whose condition is true, which
// only a return, a panic or a break ends.
func TestALoopWithoutAConditionIsRead(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "func F(n int) int {\n\tc := 0\n\tfor {\n\t\tif n <= 0 {\n\t\t\treturn c\n\t\t}\n\t\tn--\n\t\tc++\n\t}\n}"), "F")
	var loop *goreader.While
	for _, s := range f.Body {
		if l, ok := s.(*goreader.While); ok {
			loop = l
		}
	}
	if loop == nil {
		t.Fatalf("no loop in %#v", f.Body)
	}
	if c, ok := loop.Cond.(*goreader.Lit); !ok || !c.Bool || !loop.NoCond {
		t.Errorf("the condition is %#v, NoCond %v", loop.Cond, loop.NoCond)
	}
	if strings.Join(loop.Accs, ",") != "n,c" || loop.At.String() != "lib/lib.go:5" {
		t.Errorf("the loop at %s carries %v", loop.At, loop.Accs)
	}
	if f.WhileAt("lib/lib.go:5") != loop {
		t.Error("WhileAt does not find it")
	}
}
