package checker_test

import (
	"strings"
	"testing"
)

// An expression statement that is not the last of its block has to be unit; so
// does every one at the top level of a program and in a function that gives
// nothing. `_` discards a value on purpose.
func TestAnUnusedValueIsAnError(t *testing.T) {
	t.Parallel()
	const wskPre = "fn inc(x Int) Int { x + 1 }\n" +
		"fn parse(s String) Result[Int, String] { Ok(1) }\n"
	tests := []struct {
		name string
		wsk  string // Whisker source after wskPre
		want string // the type named; empty when the program is accepted
	}{
		{"an int", "fn f() Int { inc(1)\n inc(2) }\n", "Int"},
		{"a result", "fn f() Int { parse(\"1\")\n 2 }\n", "Result[Int, String]"},
		{"a string literal", "fn f() Int { \"x\"\n 2 }\n", "String"},
		{"a list", "fn f() Int { [1, 2]\n 2 }\n", "List[Int]"},
		{"a tuple", "fn f() Int { (1, 2)\n 2 }\n", "(Int, Int)"},
		{"a function value", "fn f() Int { inc\n 2 }\n", "fn(Int) Int"},
		{"an if used for its branches", "fn f() Int { if true { inc(1) } else { inc(2) }\n 2 }\n", "Int"},
		{"a match", "fn f() Int { match 1 { 1 => inc(1), _ => 2 }\n 2 }\n", "Int"},
		{"in a lambda, before its last expression", "g := fn(x Int) { inc(x)\n x }\n", "Int"},
		{"in a branch of an if statement", "fn f() { if true { inc(1) } }\n", "Int"},
		{"at the top level", "inc(1)\nprint(2)\n", "Int"},
		{"the last expression of a program", "print(1)\ninc(1)\n", "Int"},
		{"the last expression of a function that gives nothing", "fn f() { inc(1) }\n", "Int"},
		{"the last expression of a function declared to give unit", "fn f() Unit { inc(1) }\n", "Int"},
		{"the last expression of an effect function", "effect fn f() { inc(1) }\n", "Int"},
		{"a ? is judged by what it unwraps", "fn f() Result[Int, String] { parse(\"1\")?\n Ok(1) }\n", "Int"},

		{"the last expression is the block's value", "fn f() Int { inc(1)\n }\n", ""},
		{"discarded", "fn f() Int { _ := inc(1)\n _ := inc(2)\n inc(3) }\n", ""},
		{"a result discarded", "fn f() { _ := parse(\"1\") }\n", ""},
		{"a ? bound", "fn f() Result[Int, String] { _ := parse(\"1\")?\n Ok(1) }\n", ""},
		{"the last expression of a lambda", "g := fn(x Int) { x }\n", ""},
		{"the last expression of an if used as a value", "fn f() Int { if true { inc(1) } else { inc(2) } }\n", ""},
		{"a unit call", "effect fn f() Int { print(1)\n 2 }\n", ""},
		{"a value of unknown type", "g := fn(x) { x }\nfn f() { g(1)\n }\n", ""},
		{"an assertion", "fn testA() { assertEq(1, 1)\n assert(true) }\n", ""},
		{"each", "effect fn f() { each([1], fn(x) { print(x) }) }\n", ""},
		{"discard as often as wanted at the top level", "_ := inc(1)\n_ := inc(2)\nprint(3)\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			check1(t, "whisker", wskErrs(t, wskPre+tt.wsk), tt.want, "_ := …")
		})
	}
}

// check1 holds the errors of a program to the one message about an unused
// value, naming the type and the fix.
func check1(t *testing.T, who, got, typ, discard string) {
	t.Helper()
	if typ == "" {
		if got != "" {
			t.Errorf("%s: errors %q, want none", who, got)
		}
		return
	}
	want := "this " + typ + " is never used: use it, or write " + discard + " to discard it"
	if !strings.Contains(got, want) {
		t.Errorf("%s: errors %q, want %q", who, got, want)
	}
}

// `_` binds nothing: it cannot be read (a _ is a Go out-parameter, or nothing), and it is not a redeclaration.
func TestUnderscoreBindsNothing(t *testing.T) {
	t.Parallel()
	if got := wskErrs(t, "_ := 1\n_ := 2\nprint(_)\n"); !strings.Contains(got, "_ marks a Go out-parameter") {
		t.Errorf("errors %q, want _ refused", got)
	}
	if got := wskErrs(t, "_ := 1\n_ := \"x\"\n"); got != "" {
		t.Errorf("errors %q, want none", got)
	}
}
