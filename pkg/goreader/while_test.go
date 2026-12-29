package goreader_test

import (
	"slices"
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

// One inside a loop is read, whichever that is, and WhileAt finds it.
func TestALoopWithOnlyAConditionInsideALoopIsRead(t *testing.T) {
	t.Parallel()
	for _, outer := range []string{"for i := range n", "for i := n; i > 0; i--"} {
		f := mustRead(t, lib(t, "func F(n int) int {\n\tc := 0\n\t"+outer+" {\n\t\tfor c < i {\n\t\t\tc++\n\t\t}\n\t}\n\treturn c\n}"), "F")
		if w := f.WhileAt("lib/lib.go:6"); w == nil || strings.Join(w.Accs, ",") != "c" {
			t.Errorf("in %s: got %#v", outer, w)
		}
	}
}

// A loop that is no plain count up is read as one with a condition: the init
// statement comes before it, its variables are what the loop carries, and the
// post statement is run at the end of the body and before a continue. One that
// is, but whose body changes its index or its bound, is so too.
func TestALoopThatDoesNotCountUpIsReadAsAWhile(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]bool{
		"for i := 0; i < n; i++ {\n\t\tc += i\n\t}":                            false,
		"for i := 0; i < len(xs); i++ {\n\t\txs[i] = c\n\t\tc++\n\t}":          false,
		"for i := 0; i < xs[0]; i++ {\n\t\txs[i] = c\n\t\tc++\n\t}":            true,
		"for i := 0; i < len(xs); i++ {\n\t\txs = append(xs, c)\n\t\tc++\n\t}": true,
		"for i := 0; i < len(m); i++ {\n\t\tm[\"a\"] = c\n\t\tc++\n\t}":        true,
		"for i := 0; i < n; i++ {\n\t\tn--\n\t}":                               true,
		"for i := 0; i < n; i++ {\n\t\tfor i = 3; i < 5; i++ {\n\t\t}\n\t}":    true,
		"for i := 0; i < n; i++ {\n\t\ti := c\n\t\ti++\n\t}":                   false,
		"for i := 0; i < n; i += 2 {\n\t}":                                     true,
		"for i := 0; i <= n; i++ {\n\t}":                                       true,
		"for i := 0; i < n-i; i++ {\n\t}":                                      true,
		"for i := 0; n > i; i++ {\n\t}":                                        true,
	} {
		f := mustRead(t, lib(t, "func F(n int) int {\n\tc := 0\n\txs := []int{1, 2, 3}\n\tm := map[string]int{}\n\t_, _ = len(xs), len(m)\n\t"+src+"\n\treturn c + n\n}"), "F")
		w := f.WhileAt("lib/lib.go:8")
		if (w != nil) != want {
			t.Errorf("%s: read as a While: %v", src, w != nil)
		}
		if w != nil && !slices.Contains(w.Accs, "i") {
			t.Errorf("%s: carries %v, not i", src, w.Accs)
		}
	}
	f := mustRead(t, lib(t, "func F(n int) int {\n\tc := 0\n\tfor i, j := n, 1; i > j; i, j = i-1, j+1 {\n\t\tif i == 3 {\n\t\t\tcontinue\n\t\t}\n\t\tc++\n\t}\n\treturn c\n}"), "F")
	w := f.WhileAt("lib/lib.go:5")
	if w == nil {
		t.Fatal("not read as a While")
	}
	var seen []string
	for _, v := range w.Visible {
		seen = append(seen, v.Go)
	}
	if strings.Join(seen, ",") != "c,i,j,n" {
		t.Errorf("an invariant sees %v", seen)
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
