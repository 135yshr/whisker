package leanexport_test

import (
	"strings"
	"testing"
)

// Another name of an error of the standard library is that error, and so is
// the standard library's own name of it: one constructor.
func TestAnotherNameOfAStandardErrorIsOneConstructor(t *testing.T) {
	t.Parallel()
	r := exportGo(t, "import \"path\"\n\nvar ErrPattern = path.ErrBadPattern\n\n"+
		"func Check(n int) error {\n\tif n > 0 {\n\t\treturn ErrPattern\n\t}\n\tif n < 0 {\n\t\treturn path.ErrBadPattern\n\t}\n\treturn nil\n}\n\n"+
		"func Same(n int) bool { return Check(n) == ErrPattern }\n",
		"fn same(n Int) Bool { lib.same(n) }\n")
	wants(t, r, "def lib.Check ", "def lib.Same ")
	at := strings.Index(r.Source, "inductive GoError where")
	if at < 0 {
		t.Fatalf("no GoError in:\n%s", r.Source)
	}
	decl, _, _ := strings.Cut(r.Source[at:], "deriving")
	if n := strings.Count(decl, "\n  | "); n != 2 {
		t.Errorf("%d constructors, not nil and one error:\n%s", n, decl)
	}
	leanTakesWhole(t, r.Source)
}
