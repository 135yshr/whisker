package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// What a top-level binding was given by a function may hold the constructor,
// so that function is gone into when the binding is named.
func TestAMakerThroughWhatAFunctionReturnsIsNotLeftOut(t *testing.T) {
	t.Parallel()
	needZ3(t)
	const (
		want   = "unknown: type Range (f, which makes one, is skipped)\n"
		maker  = "effect fn mk() fn(Int, Int) Range { Range }\n"
		called = "fn f(a Int) Int { c(a, 0).lo }\n"
	)
	for name, src := range map[string]string{
		"an effect fn":           maker + "c := mk()\n" + called,
		"a function it names":    maker + "effect fn outer() fn(Int, Int) Range { mk() }\nc := outer()\n" + called,
		"a function it is given": maker + "effect fn run(g effect fn() fn(Int, Int) Range) fn(Int, Int) Range { g() }\nc := run(mk)\n" + called,
		"a lambda returned": "effect fn mk() fn(Int) Range { fn(a Int) { Range(a, 0) } }\nc := mk()\n" +
			"fn f(a Int) Int { c(a).lo }\n",
		"a struct returned": "type Box struct { g fn(Int, Int) Range }\neffect fn mk() Box { Box(Range) }\nc := mk()\n" +
			"fn f(a Int) Int { c.g(a, 0).lo }\n",
		"a list returned": "effect fn mk() List[fn(Int, Int) Range] { [Range] }\nc := mk()\n" +
			"fn f(a Int) Int {\n  match c { [g, .._] => g(a, 0).lo, _ => 0 }\n}\n",
		"a dict returned": "effect fn mk() Dict[fn(Int, Int) Range] { {\"a\": Range} }\nc := mk()\n" +
			"fn f(a Int) Int {\n  match get(c, \"a\") { Some(g) => g(a, 0).lo, None => 0 }\n}\n",
		"an option returned": "effect fn mk() Option[fn(Int, Int) Range] { Some(Range) }\nc := mk()\n" +
			"fn f(a Int) Int {\n  match c { Some(g) => g(a, 0).lo, None => 0 }\n}\n",
		"a destructured one":         maker + "(c, d) := (mk(), 1)\n" + called,
		"a function held as it is":   maker + "d := mk\nc := d()\n" + called,
		"a choice between two":       maker + "c := match 1 { 1 => mk(), _ => mk() }\n" + called,
		"a constructor given to one": "effect fn id(g fn(Int, Int) Range) fn(Int, Int) Range { g }\nc := id(Range)\n" + called,
		"a nested function of its own": "effect fn mk() fn(Int, Int) Range {\n  fn inner() fn(Int, Int) Range { Range }\n  inner()\n}\n" +
			"c := mk()\n" + called,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, _ := verifyFile(t, dialect.Whisker, rangeType+src, "-no-try")
			if !strings.Contains(out, want) || strings.Contains(out, "proved: type Range") {
				t.Errorf("no %q, or the type is proved, in:\n%s", want, out)
			}
		})
	}
}

// A function a binding was given data by holds no constructor to apply later.
func TestAFunctionThatGivesABindingDataMakesNothingLater(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, _ := verifyFile(t, dialect.Whisker, rangeType+"effect fn low() Int { Range(0, 1).lo }\nc := low()\n"+
		"fn f(a Int) Int\n  ensures result == a\n{\n  _ := c\n  a\n}\n", "-no-try")
	want := "proved: type Range\n  no pure function of its file makes one"
	if !strings.Contains(out, want) {
		t.Errorf("no %q in:\n%s", want, out)
	}
}

// A pure function that applies a function it is given may make a value, and
// what gives it the constructor is named on the type's lines.
func TestAConstructorGivenToAParameterIsAccountedFor(t *testing.T) {
	t.Parallel()
	needZ3(t)
	const app = "fn app(f fn(Int, Int) Range, a Int) Range { f(a, 0) }\n"
	for name, tc := range map[string]struct{ src, want string }{
		"by no one": {"", "proved: type Range\n  no pure function of its file makes one"},
		"by the top level": {"x := app(Range, 0)\n",
			"  checked when it runs, not proved: the top level (line 4)\n"},
		"by an effect fn": {"effect fn run() Range { app(Range, 0) }\n",
			"  checked when it runs, not proved: run\n"},
		"by a pure function": {"fn g(a Int) Range { app(Range, a) }\n",
			"unknown: type Range (g, which makes one, is skipped)\n"},
		"by the top level, through a binding": {"c := Range\nx := app(c, 0)\n",
			"  checked when it runs, not proved: the top level (line 4), the top level (line 5)\n"},
		"by the top level, from a function": {"effect fn mk() fn(Int, Int) Range { Range }\nc := mk()\nx := app(c, 0)\n",
			"  checked when it runs, not proved: mk, the top level (line 6)\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, _ := verifyFile(t, dialect.Whisker, rangeType+app+tc.src, "-no-try")
			if !strings.Contains(out, tc.want) {
				t.Errorf("no %q in:\n%s", tc.want, out)
			}
		})
	}
}
