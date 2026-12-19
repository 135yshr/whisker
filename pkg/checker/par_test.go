package checker_test

import (
	"strings"
	"testing"
)

// par2 to par8 run functions of no arguments on several goroutines, so every
// argument is a function the checker can show is pure: always, not only under
// verify -strict.
func TestParTakesOnlyPureFunctions(t *testing.T) {
	runEffectCases(t, []effectCase{
		{name: "two pure lambdas",
			wsk: "(name, age) := par2(fn() { \"tama\" }, fn() { 3 })\nprint(name)\nprint(age + 1)\n"},
		{name: "eight pure lambdas",
			wsk: "print(par8(fn() { 1 }, fn() { 2 }, fn() { 3 }, fn() { 4 }, fn() { 5 }, fn() { 6 }, fn() { 7 }, fn() { 8 }))\n"},
		{name: "pure functions by name, from a pure function",
			wsk: "fn one() Int { 1 }\nfn two() Int { 2 }\nfn both() (Int, Int) { par2(one, two) }\nprint(both())\n"},
		{name: "a lambda that prints, first",
			wsk:  "print(par2(fn() { print(1)\n 1 }, fn() { 2 }))\n",
			want: "par2 takes only a pure function, and this one can call print, which has side effects; call the functions one after another"},
		{name: "a lambda that prints, last of three, even at the top level",
			wsk:  "print(par3(fn() { 1 }, fn() { 2 }, fn() { print(3)\n 3 }))\n",
			want: "par3 takes only a pure function, and this one can call print, which has side effects"},
		{name: "a lambda that prints, in the middle of eight",
			wsk:  "print(par8(fn() { 1 }, fn() { 2 }, fn() { 3 }, fn() { print(4)\n 4 }, fn() { 5 }, fn() { 6 }, fn() { 7 }, fn() { 8 }))\n",
			want: "par8 takes only a pure function, and this one can call print"},
		{name: "an effect fn by name",
			wsk:  "effect fn show() Int {\n  print(1)\n  1\n}\nprint(par3(fn() { 1 }, show, fn() { 3 }))\n",
			want: "par3 takes only a pure function, and show has side effects"},
		{name: "a builtin that has effects",
			wsk:  "fn f() Int { 1 }\npar2(f, print)\n",
			want: "par2 takes only a pure function, and print has side effects"},
		{name: "a function of unknown type",
			wsk:  "g := fn(f) { par3(fn() { 1 }, fn() { 2 }, f) }\nprint(g(fn() { 3 }))\n",
			want: "par3 takes only a pure function, and the type of f is not known, so it cannot be shown to have no side effects"},
		{name: "a function of unknown type, first",
			wsk:  "g := fn(f) { par2(f, fn() { 2 }) }\nprint(g(fn() { 3 }))\n",
			want: "par2 takes only a pure function, and the type of f is not known"},
	})
}

// The functions are checked where par2 .. par8 and parMap are called, so they
// can only be called: held as a value, a function would reach them unchecked.
func TestParCanOnlyBeCalled(t *testing.T) {
	runEffectCases(t, []effectCase{
		{name: "par2 bound to a name and called through it",
			wsk:  "p := par2\nprint(p(fn() { print(1)\n 1 }, fn() { 2 }))\n",
			want: "par2 can only be called, not used as a value"},
		{name: "parMap bound to a name and called through it",
			wsk:  "m := parMap\nprint(m([1, 2], fn(x) { print(x) }))\n",
			want: "parMap can only be called, not used as a value"},
		{name: "par3 handed to a function",
			wsk:  "fn run(f) { f(fn() { 1 }, fn() { 2 }, fn() { 3 }) }\nprint(run(par3))\n",
			want: "par3 can only be called, not used as a value"},
		{name: "parMap piped into",
			wsk: "print([1, 2] |> parMap(fn(x) { x + 1 }))\n"},
		{name: "a name of its own called par2",
			wsk: "par2 := fn(a, b) { a + b }\nf := par2\nprint(f(1, 2))\n"},
	})
}

// Each element of the answer has the type its function answers.
func TestParAnswersATupleOfWhatTheFunctionsAnswer(t *testing.T) {
	runEffectCases(t, []effectCase{
		{name: "a declared type that fits",
			wsk: "x (String, Int) := par2(fn() { \"tama\" }, fn() { 3 })\nprint(x)\n"},
		{name: "a declared type of three that fits",
			wsk: "x (Int, String, Bool) := par3(fn() { 1 }, fn() { \"a\" }, fn() { true })\nprint(x)\n"},
		{name: "a declared type in the wrong order",
			wsk:  "x (Int, String) := par2(fn() { \"tama\" }, fn() { 3 })\nprint(x)\n",
			want: "(String, Int)"},
		{name: "the second element used as the wrong type",
			wsk:  "(name, age) := par2(fn() { \"tama\" }, fn() { 3 })\nprint(name + age)\n",
			want: "String"},
		{name: "a Result is an element, not a defect",
			wsk: "(a, b) := par2(fn() { Ok(1) }, fn() { Err(\"no\") })\nprint(a)\nprint(b)\n"},
	})
}

// parSource is a call of parN whose functions answer 1, except the last, which
// is last; and the declared type of the tuple it is bound to, Int for each
// element except the last, which is lastType.
func parSource(n int, last, lastType string) string {
	fs := make([]string, n)
	ts := make([]string, n)
	for i := range fs {
		fs[i], ts[i] = "fn() { 1 }", "Int"
	}
	fs[n-1], ts[n-1] = last, lastType
	call := "par" + string(rune('0'+n)) + "(" + strings.Join(fs, ", ") + ")"
	return "x (" + strings.Join(ts, ", ") + ") := " + call + "\nprint(x)\n"
}

// Every one of par2 to par8 gives its tuple the types its functions answer, and
// takes only pure functions, in the last position as in the first.
func TestEveryParChecksItsTypesAndItsPurity(t *testing.T) {
	for n := 2; n <= 8; n++ {
		word := "par" + string(rune('0'+n))
		runEffectCases(t, []effectCase{
			{name: word + " with the declared types",
				wsk: parSource(n, "fn() { \"a\" }", "String")},
			{name: word + " with the last declared type wrong",
				wsk:  parSource(n, "fn() { \"a\" }", "Int"),
				want: "String"},
			{name: word + " with a lambda that prints, last",
				wsk:  parSource(n, "fn() { print(1)\n 1 }", "Int"),
				want: word + " takes only a pure function, and this one can call print"},
		})
	}
}
