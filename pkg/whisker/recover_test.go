package whisker

import (
	"strings"
	"testing"
)

func errorsOf(t *testing.T, src string) []string {
	t.Helper()
	_, errs := Parse(src, "a.wsk")
	out := make([]string, len(errs))
	for i, e := range errs {
		out[i] = e.Error()
	}
	return out
}

// One mistake is said once, with what to write, and nothing after it in the
// same statement.
func TestOneMistakeGivesOneError(t *testing.T) {
	t.Parallel()
	tests := map[string]struct{ src, want string }{
		"no struct":            {"type Cart {\n  items List[Int]\n  total Int\n}\n", "needs the word struct: type Cart struct"},
		"arrow lambda":         {"print(map([1], fn(x) => x + 1))\n", "=> is only for a match arm"},
		"bare lambda":          {"print(map([1], x => x + 1))\n", "=> is only for a match arm"},
		"and":                  {"fn f(a Bool) Bool {\n  a and a\n}\n", "and is written &&"},
		"or":                   {"fn f(a Bool) Bool {\n  if a or a { true } else { false }\n}\n", "or is written ||"},
		"not":                  {"x := not true\n", "not is written !"},
		"func":                 {"func f() Int { 1 }\n", "declared with fn, not func: fn f("},
		"var":                  {"var x = 1\n", "has no var: write x := ..."},
		"thin arrow":           {"fn f(x Int) -> Int { x }\n", "there is no ->"},
		"arm arrow":            {"fn f(x Int) Int {\n  match x {\n    1 -> 2\n    _ -> 3\n  }\n}\n", "written with =>, not ->"},
		"case":                 {"fn f(x Int) Int {\n  match x {\n    case 1 => 2\n    _ => 3\n  }\n}\n", "has no case"},
		"switch":               {"fn f(x Int) Int {\n  switch x {\n  case 1:\n    2\n  default:\n    3\n  }\n}\n", "there is no switch: write match x"},
		"elif":                 {"fn f(x Int) Int {\n  if x > 0 { 1 } elif x < 0 { 2 } else { 3 }\n}\n", "write else if"},
		"colon type":           {"fn f(x: Int): Int { x }\n", "write x Int"},
		"angle brackets":       {"fn f(x List<Int>) Int { len(x) }\n", "in brackets: List[T]"},
		"slice type":           {"fn f(x []Int) Int { len(x) }\n", "written List[Int], not []Int"},
		"semicolon":            {"x := 1; print(x);\n", "no semicolons"},
		"hash comment":         {"# a comment\n", "begins with //"},
		"open string":          {"print(\"abc)\nprint(1)\n", "string is never closed"},
		"open comment":         {"x := 1\n/* abc\nprint(1)\n", "comment is never closed"},
		"plus equal":           {"x := 1\nx += 1\n", "never changed"},
		"record literal":       {"p := P{x: 1}\n", "calling its name"},
		"open block":           {"fn f(x Int) Int {\n  x\nfn g() Int { 2 }\n", "the { on line 1 is not closed"},
		"open bracket":         {"print((1 + 2)\nx := 1\n", "expected )"},
		"no brace":             {"fn f(x Int) Int\n  if x > 0 {\n    print(x)\n  }\n  x\n}\nfn g() Int { 1 }\n", "expected { but got if"},
		"no brace of an if":    {"fn f(x Int) Int {\n  if x > 0\n    print(x)\n  }\n  x\n}\n", "expected { but got"},
		"no brace on one line": {"fn f() Int 1\n}\n", "expected {"},
		"nothing after :=":     {"x :=", "a.wsk:1:5:"},
		"var named a type":     {"var list = [1]\n", "write list := ..."},
		"nothing to hint":      {"fn f(x Int Int {\n  x\n}\n", "expected ) but got"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := errorsOf(t, tt.src)
			if len(got) != 1 || !strings.Contains(got[0], tt.want) {
				t.Errorf("want one error with %q, got:\n%s", tt.want, strings.Join(got, "\n"))
			}
		})
	}
}

// The function a hint says to write is one that is read.
func TestTheSuggestedLambdaIsRead(t *testing.T) {
	t.Parallel()
	got := errorsOf(t, "f := (x) => x\n")
	if len(got) != 1 {
		t.Fatalf("errors: %v", got)
	}
	_, written, ok := strings.Cut(got[0], "is written ")
	if !ok {
		t.Fatalf("no function is suggested: %s", got[0])
	}
	if errs := errorsOf(t, "f := "+written+"\n"); len(errs) != 0 {
		t.Errorf("%q: %v", written, errs)
	}
}

// A mistake that only looks like another language's is not said to be one.
func TestNoHintWhereItWouldBeWrong(t *testing.T) {
	t.Parallel()
	tests := map[string]struct{ src, never string }{
		"a named argument":        {"print(f(x: 1))\n", "no colon"},
		"a slice":                 {"print(xs[a:b])\n", "no colon"},
		"a loop's colon":          {"while true:\n", "no colon"},
		"a keyed arm":             {"fn f(n Int) Int {\n  match n {\n    n: 1\n  }\n}\n", "no colon"},
		"a binding named default": {"default := max(1 2)\n", "match arm"},
		"a binding named case":    {"case := f(1 2)\n", "match arm"},
		"a binding named or":      {"or := 1\nprint(or 2)\n", "written ||"},
		"a binding named elif":    {"elif := max(1 2)\n", "else if"},
		"a type named enum":       {"type X Int\nenum X := max(1 2)\n", "there is no enum"},
		"after a closed match":    {"fn case(x Int) Int { x }\nfn f() Int {\n  match 1 { _ => 0 }\n  case(1 2)\n}\n", "match arm"},
	}
	for name, tt := range tests {
		got := strings.Join(errorsOf(t, tt.src), "\n")
		if got == "" || strings.Contains(got, tt.never) {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

// Mistakes in different statements are each said, inside a block and between
// declarations, however one of them leaves the brackets.
// The word before the end of the file is no reason to leave unsaid that a
// block is open: each is its own mistake.
func TestAnOpenBlockIsNamedBesideTheWordBeforeTheEnd(t *testing.T) {
	t.Parallel()
	got := errorsOf(t, "fn f() Int {\n  a and")
	if len(got) != 2 || !strings.Contains(got[1], "the { on line 1 is not closed") {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}
}

func TestEachStatementsMistakeIsSaid(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		src  string
		want []string
	}{
		"declarations": {"type A {\n  x Int\n}\nfn f(a Bool) Bool {\n  a and a\n}\nfunc g() {}\n", []string{"a.wsk:1:", "a.wsk:5:", "a.wsk:7:"}},
		"in a block":   {"fn f(a Int) Int {\n  x := a +* 2\n  y := a +* 3\n  a\n}\n", []string{"a.wsk:2:", "a.wsk:3:"}},
		"open bracket": {"fn f() Int {\n  g(1\n}\nfn h(a Int) Int {\n  a a\n}\n", []string{"a.wsk:3:", "a.wsk:5:"}},
		"stray closer": {"x := 1)\n}\ny := 2 2\n", []string{"a.wsk:1:", "a.wsk:2:", "a.wsk:3:"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := errorsOf(t, tt.src)
			ok := len(got) == len(tt.want)
			for i := 0; ok && i < len(got); i++ {
				ok = strings.HasPrefix(got[i], tt.want[i])
			}
			if !ok {
				t.Errorf("want errors at %v, got:\n%s", tt.want, strings.Join(got, "\n"))
			}
		})
	}
}

// A source that is wrong throughout is given up, not read to its end over and
// over.
func TestAWrongSourceIsGivenUp(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		strings.Repeat("x := (\n", 20000),
		strings.Repeat("fn f( {\n", 20000),
		strings.Repeat("} ) ] => \n", 20000),
		strings.Repeat("{ ", 20000),
	} {
		if got := errorsOf(t, src); len(got) == 0 || len(got) > maxSyntaxErrors+1 {
			t.Errorf("%q...: %d errors", src[:8], len(got))
		}
	}
}

// Words the hints know are names like any other in a program that is right.
func TestHintWordsAreStillNames(t *testing.T) {
	t.Parallel()
	src := "and := 1\nor := 2\nnot := 3\nnew := 4\ncase := 5\ndef := 6\nswitch := 7\nprint(and + or + not + new + case + def + switch)\n"
	if got := errorsOf(t, src); len(got) != 0 {
		t.Errorf("errors: %v", got)
	}
}
