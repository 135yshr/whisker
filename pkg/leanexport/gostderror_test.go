package leanexport_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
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

// The program compares two values that hold Go errors by the errors' messages,
// where GoError tells two sentinels of one message apart: no definition is
// written of such a comparison. One side written Ok(...) holds no error, and
// is written.
func TestTwoValuesHoldingGoErrorsAreNotCompared(t *testing.T) {
	t.Parallel()
	r := exportGo(t, "import \"errors\"\n\nvar ErrA = errors.New(\"bad\")\nvar ErrB = errors.New(\"bad\")\n\n"+
		"func A(n int) (int, error) {\n\tif n > 0 {\n\t\treturn n, ErrA\n\t}\n\treturn n, nil\n}\n\n"+
		"func B(n int) (int, error) {\n\tif n > 0 {\n\t\treturn n, ErrB\n\t}\n\treturn n, nil\n}\n",
		"fn same(n Int) Bool\n  ensures result == false\n{\n  lib.a(n) == lib.b(n) && n > 0\n}\n\n"+
			"fn differ(n Int) Bool { lib.a(n) != lib.b(n) }\n\n"+
			"fn kept(n Int) Bool { lib.a(n) == Ok(n) }\n")
	if !strings.Contains(r.Source, "def kept ") {
		t.Errorf("kept is not written: %v", r.Skipped)
	}
	for _, name := range []string{"same", "differ"} {
		if strings.Contains(r.Source, "def "+name+" ") || !slices.ContainsFunc(r.Skipped, func(s leanexport.Skipped) bool {
			return s.Func == name && strings.Contains(s.Reason, "may each hold a Go error")
		}) {
			t.Errorf("%s: %v\n%s", name, r.Skipped, r.Source)
		}
	}
	leanTakesWhole(t, r.Source)
}
