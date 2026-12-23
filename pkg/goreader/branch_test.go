package goreader_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// break and continue in the body of a loop are read as statements of their
// own, in a branch of the body too; a switch in the loop may continue it.
func TestBreakAndContinueInALoopAreRead(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "func F(xs []int) int {\n\ts := 0\n\tfor _, x := range xs {\n\t\tif x < 0 {\n\t\t\tbreak\n\t\t}\n\t\tswitch x {\n\t\tcase 0:\n\t\t\tcontinue\n\t\t}\n\t\ts += x\n\t}\n\treturn s\n}"), "F")
	var loop *goreader.For
	for _, s := range f.Body {
		if l, ok := s.(*goreader.For); ok {
			loop = l
		}
	}
	if loop == nil {
		t.Fatalf("no loop in %#v", f.Body)
	}
	var breaks, continues int
	var walk func([]goreader.Stmt)
	walk = func(stmts []goreader.Stmt) {
		for _, s := range stmts {
			switch s := s.(type) {
			case *goreader.Break:
				breaks++
			case *goreader.Continue:
				continues++
			case *goreader.If:
				walk(s.Then)
				walk(s.Else)
			}
		}
	}
	walk(loop.Body)
	if breaks != 1 || continues != 1 {
		t.Errorf("the loop holds %d breaks and %d continues, want 1 and 1", breaks, continues)
	}
	if len(loop.Accs) != 1 || loop.Accs[0] != "s" {
		t.Errorf("the loop carries %v, want [s]", loop.Accs)
	}
}
