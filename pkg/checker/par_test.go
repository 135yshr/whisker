package checker_test

import "testing"

// par2 .. par8 run their functions on several goroutines, so each takes only
// functions the checker can show are pure: always, not only under -strict.
func TestParNTakesOnlyPureFunctions(t *testing.T) {
	runEffectCases(t, []effectCase{
		{name: "pure lambdas",
			wsk: "print(par2(fn() { 1 }, fn() { \"two\" }))\n"},
		{name: "pure functions by name, from a pure function",
			wsk: "fn one() Int { 1 }\nfn two() Int { 2 }\nfn both() (Int, Int) { par2(one, two) }\nprint(both())\n"},
		{name: "a lambda that prints, in the first position, at the top level",
			wsk:  "print(par2(fn() { print(1)\n 1 }, fn() { 2 }))\n",
			want: "par2 takes only a pure function, and this one can call print, which has side effects; call functions that have side effects one after another"},
		{name: "a lambda that prints, in the last position",
			wsk:  "print(par4(fn() { 1 }, fn() { 2 }, fn() { 3 }, fn() { print(4)\n 4 }))\n",
			want: "par4 takes only a pure function, and this one can call print"},
		{name: "an effect fn by name",
			wsk:  "effect fn hello() Int {\n  print(\"hi\")\n  1\n}\nprint(par3(fn() { 1 }, hello, fn() { 2 }))\n",
			want: "par3 takes only a pure function, and hello has side effects"},
		{name: "a function of unknown type",
			wsk:  "g := fn(f) { par3(fn() { 1 }, f, fn() { 2 }) }\nprint(g(fn() { 1 }))\n",
			want: "par3 takes only a pure function, and the type of f is not known, so it cannot be shown to have no side effects"},
		{name: "a lambda that calls a function of unknown type",
			wsk:  "g := fn(f) { par2(fn() { f() }, fn() { 1 }) }\nprint(g(fn() { 1 }))\n",
			want: "par2 takes only a pure function, and this one calls f, whose type is not known, so it cannot be shown to have no side effects"},
		{name: "a lambda bound to a name that calls a function of unknown type",
			wsk:  "g := fn(u) {\n  f := fn() { u() }\n  par2(f, fn() { 1 })\n}\nprint(g(fn() { 1 }))\n",
			want: "par2 takes only a pure function, and f calls u, whose type is not known, so it cannot be shown to have no side effects"},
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
	})
}

// The tuple par2 answers holds what each function answers, with its own type.
func TestParNAnswersATupleOfTheTypesOfItsFunctions(t *testing.T) {
	runEffectCases(t, []effectCase{
		{name: "each element keeps its type",
			wsk: "(a, b) := par2(fn() { \"tama\" }, fn() { 3 })\nprint(a + \"!\")\nprint(b + 1)\n"},
		{name: "a String is not added to an Int",
			wsk:  "(a, b) := par2(fn() { \"tama\" }, fn() { 3 })\nprint(a + b)\n",
			want: "Cannot add String and Int"},
		{name: "a declared tuple type",
			wsk: "fn pair() (String, Int) { par2(fn() { \"tama\" }, fn() { 3 }) }\nprint(pair())\n"},
		{name: "a declared tuple type that does not fit",
			wsk:  "fn pair() (Int, Int) { par2(fn() { \"tama\" }, fn() { 3 }) }\nprint(pair())\n",
			want: "String"},
	})
}
