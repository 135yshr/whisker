package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// However a pure function comes to make a value of a type with clauses, the
// type is not proved unless that function is.
func TestAMakerByAnIndirectRouteIsNotLeftOut(t *testing.T) {
	t.Parallel()
	needZ3(t)
	const (
		// skipped and refuted are the line of the type where the maker named
		// f is skipped, and where it has a counterexample.
		skipped = "unknown: type Range (f, which makes one, is skipped)\n"
		refuted = "unknown: type Range (f, which makes one, has a counterexample)\n"
	)
	for name, tc := range map[string]struct{ src, want string }{
		"a binding of the constructor": {"c := Range\nfn f(a Int) Range { c(a, 0) }\n", skipped},
		"a chain of bindings":          {"c := Range\nd := c\nfn f(a Int) Range { d(a, 0) }\n", skipped},
		"a binding that is destructured": {
			"(c, d) := (Range, 1)\nfn f(a Int) Range { c(a, 0) }\n", skipped},
		"a lambda":              {"c := fn(a Int) { Range(a, 0) }\nfn f(a Int) Range { c(a) }\n", skipped},
		"a lambda given to map": {"c := fn(a Int) { Range(a, 0) }\nfn f(a Int) List[Range] { map([a], c) }\n", skipped},
		"a list": {
			"c := [Range]\nfn f(a Int) Range {\n  match c { [g, .._] => g(a, 0), _ => Range(0, 0) }\n}\n", skipped},
		"a list of a binding of a lambda": {
			"c := Range\nd := fn(a Int) { c(a, 0) }\ne := [d]\nfn f(a Int) Int { len(map(e, fn(g) { g(a) })) }\n", skipped},
		"a dict": {
			"c := {\"a\": Range}\nfn f(a Int) Int {\n  match get(c, \"a\") { Some(g) => g(a, 0).lo, None => 0 }\n}\n", skipped},
		"a struct":  {"type Box struct { g fn(Int, Int) Range }\nc := Box(Range)\nfn f(a Int) Range { c.g(a, 0) }\n", skipped},
		"a tuple":   {"fn f(a Int) Range {\n  (g, _) := (Range, 1)\n  g(a, 0)\n}\n", skipped},
		"a pipe":    {"c := fn(a Int) { Range(a, 0) }\nfn f(a Int) Range { a |> c }\n", skipped},
		"an update": {"c := fn(r Range) { { r | lo: 5 } }\nfn f(r Range) Range { c(r) }\n", skipped},
		"an update of a binding": {
			"c := Range(0, 1)\nfn f(a Int) Range { { c | lo: a } }\n", skipped},
		"a higher-order function": {
			"fn ap(g fn(Int, Int) Range, a Int) Range { g(a, 0) }\nfn f(a Int) Range { ap(Range, a) }\n", skipped},
		"a binding given to a function": {
			"c := Range\nfn ap(g fn(Int, Int) Range, a Int) Range { g(a, 0) }\nfn f(a Int) Range { ap(c, a) }\n", skipped},
		"a nested function": {
			"fn f(a Int) Range {\n  fn inner(b Int) Range { Range(b, 0) }\n  inner(a)\n}\n", skipped},
		"an ensures": {"c := Range\nfn f(a Int) Int\n  ensures c(result, 0).lo == result\n{ a }\n", skipped},
		"an ensures naming the constructor": {
			"fn f(a Int) Int\n  ensures Range(result, 0).lo == result\n{ a }\n", refuted},
		"a local":         {"fn f(a Int) Range {\n  g := Range\n  g(a, 0)\n}\n", refuted},
		"a local lambda":  {"fn f(a Int) Range {\n  g := fn(b Int) { Range(b, 0) }\n  g(a)\n}\n", refuted},
		"a name shadowed": {"c := Range\nfn g(c Int) Int { c }\nfn f(a Int) Range { c(a, 0) }\n", skipped},
		"a clause of another type": {
			"c := Range\ntype T struct { a Int }\n  requires c(a, 0).lo == a\nfn f(a Int) T { T(a) }\n",
			"unknown: type Range (a clause of T, which makes one, is skipped)\n"},
		"the constructor returned": {
			"fn f() fn(Int, Int) Range { Range }\nfn g(a Int) Int { f()(a, 0).lo }\n", skipped},
		"a lambda returned": {
			"fn f() fn(Int) Range { fn(a Int) { Range(a, 0) } }\nfn g(a Int) Int { f()(a).lo }\n", skipped},
		"the constructor in a result": {"fn f() List[fn(Int, Int) Range] { [Range] }\n", skipped},
		"a generic function": {
			"fn f[A](x A, a Int) Range { Range(a, 0) }\nfn g(a Int) Int\n  ensures result == a\n{ f(1, a).lo }\n", skipped},
		"a binding of a generic function": {
			"fn f[A](x A, a Int) Range { Range(a, 0) }\nc := f\nfn g(a Int) Int\n  ensures result == a\n{ c(1, a).lo }\n", skipped},
		"a test's name in an ordinary file": {
			"fn testRange(a Int) Range { Range(a, 0) }\n",
			"unknown: type Range (testRange, which makes one, has a counterexample)\n"},
		"the clauses of a generic type used nowhere": {
			"type Box[T] struct { v T }\n  requires Range(1, 0).lo == 1\n",
			"unknown: type Range (a clause of Box, which makes one, is skipped)\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, _ := verifyFile(t, dialect.Whisker, rangeType+tc.src, "-no-try")
			if !strings.Contains(out, tc.want) || strings.Contains(out, "proved: type Range") {
				t.Errorf("no %q, or the type is proved, in:\n%s", tc.want, out)
			}
		})
	}
}

// A name that is a local, or a binding that holds no function, makes nothing.
func TestWhatOnlyNamesABindingMakesNothing(t *testing.T) {
	t.Parallel()
	needZ3(t)
	for name, src := range map[string]string{
		"a parameter of the name": "c := Range\nfn f(c Int) Int\n  ensures result == c\n{ c }\n",
		"a local of the name":     "c := Range\nfn f(a Int) Int\n  ensures result == a\n{\n  c := a\n  c\n}\n",
		"a pattern of the name": "c := Range\nfn f(a Option[Int]) Int\n  ensures true\n{\n" +
			"  match a { Some(c) => c, None => 0 }\n}\n",
		"a number made of one":      "c := Range(0, 1).lo\nfn f(a Int) Int\n  ensures result == a\n{\n  _ := c\n  a\n}\n",
		"a number bound beside one": "(c, d) := (10, Range)\nfn f(a Int) Int\n  ensures result == a\n{\n  _ := c\n  a\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, _ := verifyFile(t, dialect.Whisker, rangeType+src, "-no-try")
			want := "proved: type Range\n  no pure function of its file makes one"
			if !strings.Contains(out, want) {
				t.Errorf("no %q in:\n%s", want, out)
			}
		})
	}
}

// What the test file of a file makes of its types is reported when it is not
// proved, and -strict refuses it.
func TestVerifyStrictRefusesASkippedMakerOfATestFile(t *testing.T) {
	t.Parallel()
	needZ3(t)
	const all = "fn all(d Dict[Int]) List[Range] {\n  _ := keys(d)\n  [Range(1, 2)]\n}\n"
	const want = "unknown: type Range (all, which makes one, is skipped)\n"
	for name, tc := range map[string]struct {
		test  string
		flags []string
		code  int
		both  bool
	}{
		"both files":         {all, nil, 0, true},
		"both files, strict": {all, []string{"-strict"}, 1, true},
		"the test file":      {all, []string{"-strict"}, 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeGuardFile(t, dir, "f.wsk", rangeType)
			writeGuardFile(t, dir, "f_test.wsk", tc.test)
			args := append([]string{"-no-try"}, tc.flags...)
			if tc.both {
				args = append(args, filepath.Join(dir, "f.wsk"))
			}
			out, errs, code := verifyIn(t, append(args, filepath.Join(dir, "f_test.wsk"))...)
			if code != tc.code || !strings.Contains(out, want) {
				t.Errorf("code %d, want %d\nstdout:\n%s\nstderr:\n%s", code, tc.code, out, errs)
			}
		})
	}
}
