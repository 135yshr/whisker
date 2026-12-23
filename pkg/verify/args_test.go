package verify_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

// A counterexample's input is also given as the arguments of a call, one
// Whisker expression each, for a run of the function to try: a UInt with its
// suffix, a tuple put back together, a list of UInts as a list.
func TestACounterexampleIsGivenAsTheArgumentsOfACall(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn f(n UInt, p (Int, Bool), xs List[UInt]) Int
  ensures result != 7
{
  (a, flag) := p
  match xs {
    [] => 0,
    [x, .._] => if flag && n == 3u && x == 4u { a } else { 0 }
  }
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || len(rep.Args) != 3 {
		t.Fatalf("got %+v", rep)
	}
	for i, want := range []string{`^3u$`, `^\(7, true\)$`, `^\[4u(, \d+u)*\]$`} {
		if !regexp.MustCompile(want).MatchString(rep.Args[i]) {
			t.Errorf("argument %d: %q does not match %s", i, rep.Args[i], want)
		}
	}
}

// A string, a dict's key among them, is given as Whisker reads it: a newline
// with Whisker's escape, and a character Whisker has no escape for as it is,
// not as Go would escape it.
func TestAStringArgumentIsWhiskerSource(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "fn f(s String, d Dict[Int], n Option[String]) Int\n  ensures result != 7\n{\n"+
		"  note := match n { Some(x) => x, None => \"\" }\n"+
		"  if s == \"\a\\n\" && note == \"\x01\" && unwrapOr(get(d, \"\v\"), 0) == 3 { 7 } else { 0 }\n}\n", "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || len(rep.Args) != 3 {
		t.Fatalf("got %+v", rep)
	}
	for i, want := range []string{"^\"\a\\\\n\"$", "^\\{(.*, )?\"\v\": 3(, .*)?\\}$", "^Some\\(\"\x01\"\\)$"} {
		if !regexp.MustCompile(want).MatchString(rep.Args[i]) {
			t.Errorf("argument %d: %q does not match %q", i, rep.Args[i], want)
		}
		if _, errs := whisker.Parse("_ := f("+rep.Args[i]+")\n", "a.wsk"); len(errs) > 0 {
			t.Errorf("argument %d: %q does not parse: %v", i, rep.Args[i], errs)
		}
	}
	// What is shown is as before.
	if want := "s = \"\\a\\n\""; !strings.Contains(rep.Detail, want) {
		t.Errorf("shown %q, want %q in it", rep.Detail, want)
	}
}

// A UInt keeps its suffix however deep it is: in a tuple, a tuple in a tuple,
// a tuple in a list, and a struct.
func TestAUIntArgumentKeepsItsSuffixAtAnyDepth(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `type Box[T] struct { v T }

fn f(p (UInt, Bool), q (Int, (UInt, Bool)), xs List[(UInt, Int)], b Box[UInt]) Int
  ensures result != 7
{
  (n, flag) := p
  (_, inner) := q
  (m, _) := inner
  match xs {
    [] => 0,
    [x, .._] => {
      (k, _) := x
      if flag && n == 3u && m == 5u && k == 6u && b.v == 8u { 7 } else { 0 }
    }
  }
}
`, "f")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || len(rep.Args) != 4 {
		t.Fatalf("got %+v", rep)
	}
	for i, want := range []string{`^\(3u, true\)$`, `^\(-?\d+, \(5u, (true|false)\)\)$`, `^\[\(6u, -?\d+\)(, \(\d+u, -?\d+\))*\]$`, `^Box\{v: 8u\}$`} {
		if !regexp.MustCompile(want).MatchString(rep.Args[i]) {
			t.Errorf("argument %d: %q does not match %s", i, rep.Args[i], want)
		}
	}
}
