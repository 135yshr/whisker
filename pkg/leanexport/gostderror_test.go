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

// goOnly is a Go function that answers one of two sentinel errors of one
// message, which the program, comparing held errors by their messages, takes
// for the same.
const goOnly = "import \"errors\"\n\n" +
	"var (\n\tErrA = errors.New(\"same\")\n\tErrB = errors.New(\"same\")\n)\n\n" +
	"func Only(n int) error {\n\tif n == 9 {\n\t\treturn ErrA\n\t}\n\treturn ErrB\n}\n"

// Two values that may each hold a Go error are not compared in the Lean
// written, which tells apart two errors of one message, wherever they are
// compared: == and !=, inside Ok, Some, a list or a tuple, a branch whose
// sibling holds none, and a pattern that is a value. Compared with a value
// that holds none, they are.
func TestAHeldGoErrorIsNotComparedWhereverItSits(t *testing.T) {
	t.Parallel()
	r := exportGo(t, goOnly,
		"fn okOk(a Int) Bool { Ok(lib.only(a)) == Ok(lib.only(5)) }\n\n"+
			"fn branch(a Int) Bool { (if a == 5 { Err(\"s\") } else { Ok(lib.only(a)) }) == Ok(lib.only(5)) }\n\n"+
			"fn branches(a Int) Bool {\n  (if a == 5 { Err(\"s\") } else { Ok(lib.only(a)) }) != (if a == 6 { Err(\"s\") } else { Ok(lib.only(5)) })\n}\n\n"+
			"fn matched(a Int) Bool {\n  Ok(match a { 0 => Err(\"s\")\n    _ => lib.only(a) }) == Ok(lib.only(5))\n}\n\n"+
			"fn inList(a Int) Bool { Ok([lib.only(a)]) == Ok([lib.only(5)]) }\n\n"+
			"fn inTuple(a Int) Bool { (Ok(lib.only(a)), 1) == (Ok(lib.only(5)), 1) }\n\n"+
			"fn inSome(a Int) Bool { Some(lib.only(a)) == Some(lib.only(5)) }\n\n"+
			"fn named(a Int) Bool {\n  expected := lib.only(5)\n  match lib.only(a) {\n    expected => true\n    _ => false\n  }\n}\n\n"+
			"fn called(a Int) Bool {\n  match lib.only(a) {\n    lib.only(5) => true\n    _ => false\n  }\n}\n\n"+
			"fn pattern(a Int) Bool {\n  match lib.only(a) {\n    Err(\"same\") => true\n    _ => false\n  }\n}\n\n"+
			"fn none(a Int) Bool { Some(lib.only(a)) == None }\n\n"+
			"fn notNone(a Int) Bool { None != Some(lib.only(a)) }\n")
	for _, fn := range []string{"okOk", "branch", "branches", "matched", "inList", "inTuple", "inSome", "named", "called", "pattern"} {
		why := "may each hold a Go error"
		if fn == "pattern" {
			why = "of a Go error"
		}
		if strings.Contains(r.Source, "def "+fn+" ") || !slices.ContainsFunc(r.Skipped, func(s leanexport.Skipped) bool {
			return s.Func == fn && strings.Contains(s.Reason, why)
		}) {
			t.Errorf("%s is not left out: %v", fn, r.Skipped)
		}
	}
	for _, fn := range []string{"none", "notNone"} {
		if !strings.Contains(r.Source, "def "+fn+" ") {
			t.Errorf("%s is not written: %v", fn, r.Skipped)
		}
	}
	leanTakesWhole(t, r.Source)
}
