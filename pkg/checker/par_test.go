package checker_test

import (
	"fmt"
	"strings"
	"testing"
)

// parallel run functions of no arguments on several goroutines, so every
// argument is a function the checker can show is pure: always, not only under
// verify -strict.
func TestParTakesOnlyPureFunctions(t *testing.T) {
	t.Parallel()
	runEffectCases(t, []effectCase{
		{name: "two pure lambdas",
			wsk: "(name, age) := parallel(fn() { \"tama\" }, fn() { 3 })\nprint(name)\nprint(age + 1)\n"},
		{name: "eight pure lambdas",
			wsk: "print(parallel(fn() { 1 }, fn() { 2 }, fn() { 3 }, fn() { 4 }, fn() { 5 }, fn() { 6 }, fn() { 7 }, fn() { 8 }))\n"},
		{name: "pure functions by name, from a pure function",
			wsk: "fn one() Int { 1 }\nfn two() Int { 2 }\nfn both() (Int, Int) { parallel(one, two) }\nprint(both())\n"},
		{name: "a lambda that prints, first",
			wsk:  "print(parallel(fn() { print(1)\n 1 }, fn() { 2 }))\n",
			want: "parallel takes only a pure function, and this one can call print, which has side effects; call the functions one after another"},
		{name: "a lambda that prints, last of three, even at the top level",
			wsk:  "print(parallel(fn() { 1 }, fn() { 2 }, fn() { print(3)\n 3 }))\n",
			want: "parallel takes only a pure function, and this one can call print, which has side effects"},
		{name: "a lambda that prints, in the middle of eight",
			wsk:  "print(parallel(fn() { 1 }, fn() { 2 }, fn() { 3 }, fn() { print(4)\n 4 }, fn() { 5 }, fn() { 6 }, fn() { 7 }, fn() { 8 }))\n",
			want: "parallel takes only a pure function, and this one can call print"},
		{name: "an effect fn by name",
			wsk:  "effect fn show() Int {\n  print(1)\n  1\n}\nprint(parallel(fn() { 1 }, show, fn() { 3 }))\n",
			want: "parallel takes only a pure function, and show has side effects"},
		{name: "a builtin that has effects",
			wsk:  "fn f() Int { 1 }\nparallel(f, print)\n",
			want: "parallel takes only a pure function, and print has side effects"},
		{name: "a function of unknown type",
			wsk:  "g := fn(f) { parallel(fn() { 1 }, fn() { 2 }, f) }\nprint(g(fn() { 3 }))\n",
			want: "parallel takes only a pure function, and the type of f is not known, so it cannot be shown to have no side effects"},
		{name: "a function of unknown type, first",
			wsk:  "g := fn(f) { parallel(f, fn() { 2 }) }\nprint(g(fn() { 3 }))\n",
			want: "parallel takes only a pure function, and the type of f is not known"},
	})
}

// The functions are checked where parallel and parMap are called, so they
// can only be called: held as a value, a function would reach them unchecked.
func TestParCanOnlyBeCalled(t *testing.T) {
	t.Parallel()
	runEffectCases(t, []effectCase{
		{name: "parallel bound to a name and called through it",
			wsk:  "p := parallel\nprint(p(fn() { print(1)\n 1 }, fn() { 2 }))\n",
			want: "parallel can only be called, not used as a value"},
		{name: "parMap bound to a name and called through it",
			wsk:  "m := parMap\nprint(m([1, 2], fn(x) { print(x) }))\n",
			want: "parMap can only be called, not used as a value"},
		{name: "parallel handed to a function",
			wsk:  "fn run(f) { f(fn() { 1 }, fn() { 2 }, fn() { 3 }) }\nprint(run(parallel))\n",
			want: "parallel can only be called, not used as a value"},
		{name: "parMap piped into",
			wsk: "print([1, 2] |> parMap(fn(x) { x + 1 }))\n"},
		{name: "a name of its own called par2, as before",
			wsk: "par2 := fn(a, b) { a + b }\nf := par2\nprint(f(1, 2))\n"},
	})
}

// Each element of the answer has the type its function answers.
func TestParAnswersATupleOfWhatTheFunctionsAnswer(t *testing.T) {
	t.Parallel()
	runEffectCases(t, []effectCase{
		{name: "a declared type that fits",
			wsk: "x (String, Int) := parallel(fn() { \"tama\" }, fn() { 3 })\nprint(x)\n"},
		{name: "a declared type of three that fits",
			wsk: "x (Int, String, Bool) := parallel(fn() { 1 }, fn() { \"a\" }, fn() { true })\nprint(x)\n"},
		{name: "a declared type in the wrong order",
			wsk:  "x (Int, String) := parallel(fn() { \"tama\" }, fn() { 3 })\nprint(x)\n",
			want: "(String, Int)"},
		{name: "the second element used as the wrong type",
			wsk:  "(name, age) := parallel(fn() { \"tama\" }, fn() { 3 })\nprint(name + age)\n",
			want: "String"},
		{name: "a Result is an element, not a defect",
			wsk: "(a, b) := parallel(fn() { Ok(1) }, fn() { Err(\"no\") })\nprint(a)\nprint(b)\n"},
	})
}

// parSource is a call of parallel with n functions that answer 1, except the
// last, which is last; and the declared type of the tuple it is bound to, Int
// for each element except the last, which is lastType.
func parSource(n int, last, lastType string) string {
	fs := make([]string, n)
	ts := make([]string, n)
	for i := range fs {
		fs[i], ts[i] = "fn() { 1 }", "Int"
	}
	fs[n-1], ts[n-1] = last, lastType
	call := "parallel(" + strings.Join(fs, ", ") + ")"
	return "x (" + strings.Join(ts, ", ") + ") := " + call + "\nprint(x)\n"
}

// parallel gives its tuple the types its functions answer, however many there
// are, and takes only pure functions, in the last position as in the first.
func TestParallelChecksItsTypesAndItsPurity(t *testing.T) {
	t.Parallel()
	for _, n := range []int{2, 3, 8, 9, 64} {
		word := fmt.Sprintf("parallel of %d", n)
		runEffectCases(t, []effectCase{
			{name: word + " with the declared types",
				wsk: parSource(n, "fn() { \"a\" }", "String")},
			{name: word + " with the last declared type wrong",
				wsk:  parSource(n, "fn() { \"a\" }", "Int"),
				want: "String"},
			{name: word + " with a lambda that prints, last",
				wsk:  parSource(n, "fn() { print(1)\n 1 }", "Int"),
				want: "parallel takes only a pure function, and this one can call print"},
		})
	}
}

// parallel takes two functions or more, and par2 to par8, which it replaced,
// say to write it.
func TestParallelCountsAndTheRetiredNames(t *testing.T) {
	t.Parallel()
	cases := []effectCase{
		{name: "no functions", wsk: "print(parallel())\n",
			want: "parallel requires at least 2 argument(s), got 0"},
		{name: "one function", wsk: "print(parallel(fn() { 1 }))\n",
			want: "parallel requires at least 2 argument(s), got 1"},
		{name: "one function piped", wsk: "f := fn() { 1 }\nprint(f |> parallel)\n",
			want: "parallel"},
		{name: "a value that is no function piped alone is said once", wsk: "print(3 |> parallel)\n",
			want: "1:12: error: parallel requires at least 2 argument(s), got 1"},
		{name: "one piped and one written", wsk: "f := fn() { 1 }\nx (Int, String) := f |> parallel(fn() { \"a\" })\nprint(x)\n"},
		{name: "a name of its own called parallel", wsk: "parallel := fn(a) { a }\nprint(parallel(1))\n"},
	}
	for n := 2; n <= 8; n++ {
		old := fmt.Sprintf("par%d", n)
		cases = append(cases,
			effectCase{name: old + " called", wsk: "print(" + old + "(fn() { 1 }, fn() { 2 }))\n",
				want: old + " is not part of Whisker: write parallel(f1, f2, …)"},
			effectCase{name: old + " named", wsk: "p := " + old + "\nprint(p)\n",
				want: old + " is not part of Whisker: write parallel(f1, f2, …)"})
	}
	runEffectCases(t, cases)
}

// What parallel and parMap take is checked as verify -strict checks it,
// with or without -strict: a function is pure only when everything it calls can
// be shown to be, through the names, the parameters, the bindings and the
// branches it reaches the call by.
func TestParFollowsWhatAFunctionCalls(t *testing.T) {
	t.Parallel()
	run := func(body string) string {
		return "run := fn(u) {\n" + body + "\n}\nprint(run(fn() { 1 }))\n"
	}
	runStrictCases(t, []strictCase{
		{name: "a lambda that calls a value of unknown type",
			wsk:      run("parallel(fn() { u() }, fn() { 1 })"),
			wantWsk:  "parallel takes only a pure function, and this one can call u, whose type is not known",
			looseWsk: "parallel takes only a pure function, and this one can call u, whose type is not known"},
		{name: "a lambda that calls a function that calls one",
			wsk:      run("f := fn() { u() }\nparallel(fn() { f() }, fn() { 1 })"),
			wantWsk:  "parallel takes only a pure function, and this one can call f, which has side effects",
			looseWsk: "parallel takes only a pure function, and this one can call f, which has side effects"},
		{name: "a binding of such a function",
			wsk:      run("f := fn() { u() }\nparallel(f, fn() { 1 })"),
			wantWsk:  "parallel takes only a pure function, and f has side effects",
			looseWsk: "parallel takes only a pure function, and f has side effects"},
		{name: "a pipe into a value of unknown type",
			wsk:      run("parallel(fn() { 1 |> u }, fn() { 1 })"),
			wantWsk:  "parallel takes only a pure function, and this one can call u",
			looseWsk: "parallel takes only a pure function, and this one can call u"},
		{name: "a value of unknown type handed to map",
			wsk:      run("parMap([1], fn(x) { map([x], u) })"),
			wantWsk:  "parMap takes only a pure function, and this one can call map with u",
			looseWsk: "parMap takes only a pure function, and this one can call map with u"},
		{name: "a function applied in part",
			wsk:      run("g := fn(a, b) { u() }\nparMap([1], g(1))"),
			wantWsk:  "parMap takes only a pure function, and g(1) has side effects",
			looseWsk: "parMap takes only a pure function, and g(1) has side effects"},
		{name: "a binding that writes a pure function type",
			wsk:      run("f fn() Int := fn() { u() }\nparallel(f, fn() { 1 })"),
			wantWsk:  "has side effects",
			looseWsk: "parallel takes only a pure function, and f has side effects"},
		{name: "a parameter that writes a pure function type",
			wsk:      "fn both(g fn() Int) (Int, Int) { parallel(g, fn() { 1 }) }\nrun := fn(u) { both(fn() { u() }) }\nprint(run(fn() { 1 }))\n",
			wantWsk:  "has side effects",
			looseWsk: "parallel takes only a pure function, and g has side effects"},
		{name: "a field that writes a pure function type",
			wsk:      "type Job struct { work fn() Int }\nrun := fn(u) {\n  j := Job(fn() { u() })\n  parallel(j.work, fn() { 1 })\n}\nprint(run(fn() { 1 }))\n",
			wantWsk:  "has side effects",
			looseWsk: "parallel takes only a pure function, and j.work has side effects"},
		{name: "an if whose second branch has side effects",
			wsk:      run("f := if true { fn() { 1 } } else { fn() { u() } }\nparallel(f, fn() { 2 })"),
			wantWsk:  "parallel takes only a pure function, and f has side effects",
			looseWsk: "parallel takes only a pure function, and f has side effects"},
		{name: "an if whose second branch prints",
			wsk:      "f := if true { fn() { 1 } } else { fn() { print(2)\n 2 } }\nprint(parallel(f, fn() { 2 }))\n",
			wantWsk:  "parallel takes only a pure function, and f has side effects",
			looseWsk: "parallel takes only a pure function, and f has side effects"},
		{name: "a match whose last arm prints",
			wsk:      "f := match 1 {\n  1 => fn() { 1 },\n  _ => fn() { print(2)\n 2 }\n}\nprint(parallel(f, fn() { 2 }))\n",
			wantWsk:  "parallel takes only a pure function, and f has side effects",
			looseWsk: "parallel takes only a pure function, and f has side effects"},
		{name: "a function that reads a value of unknown type",
			wsk:      "import go \"strings\"\nr := strings.newReader(\"ab\")\nfn next() Int {\n  _ := r.readRune()\n  1\n}\nfn twice() Int { next() + next() }\nprint(parallel(twice, fn() { 1 }))\n",
			wantWsk:  "function next is pure, so it cannot call r.readRune",
			looseWsk: "parallel takes only a pure function, and twice has side effects"},
		{name: "a method of a Go value",
			wsk:      "import go \"strings\"\nb := strings.builder()\nprint(parallel(b.len, b.len))\n",
			gp:       callGo,
			wantWsk:  "parallel takes only a pure function, and b.len has side effects",
			looseWsk: "parallel takes only a pure function, and b.len has side effects"},
		{name: "a function that calls a method of a Go value",
			wsk:      "import go \"strings\"\nb := strings.builder()\nfn size() Int { b.len() }\nprint(parallel(size, fn() { 1 }))\n",
			gp:       callGo,
			wantWsk:  "function size is pure, so it cannot call b.len",
			looseWsk: "parallel takes only a pure function, and size has side effects"},
	})
}

// What can be shown pure stays accepted, the same ways round.
func TestParStillTakesWhatIsShownPure(t *testing.T) {
	t.Parallel()
	runStrictCases(t, []strictCase{
		{name: "a function that calls a pure one",
			wsk: "fn one() Int { 1 }\nfn two() Int { one() + 1 }\nprint(parallel(one, two))\n"},
		{name: "a parameter of a pure function type given a pure lambda",
			wsk: "fn both(g fn() Int) (Int, Int) { parallel(g, g) }\nprint(both(fn() { 1 }))\n"},
		{name: "a binding that writes a pure function type",
			wsk: "f fn() Int := fn() { 1 }\nprint(parallel(f, f))\n"},
		{name: "an if of pure functions",
			wsk: "f := if true { fn() { 1 } } else { fn() { 2 } }\nprint(parallel(f, f))\n"},
		{name: "a field given a pure lambda",
			wsk: "type Job struct { work fn() Int }\nj := Job(fn() { 1 })\nprint(parallel(j.work, j.work))\n"},
	})
}

// What is not a function of no arguments is refused wherever it stands, before
// the program runs.
func TestParallelTakesOnlyFunctionsOfNoArguments(t *testing.T) {
	t.Parallel()
	runEffectCases(t, []effectCase{
		{name: "an Int, last",
			wsk:  "print(parallel(fn() { 1 }, fn() { 2 }, 3))\n",
			want: "parallel takes a function of 0 arguments, but this is Int"},
		{name: "a function of one argument, ninth",
			wsk:  "f := fn() { 1 }\nprint(parallel(f, f, f, f, f, f, f, f, fn(x Int) { x }))\n",
			want: "parallel takes a function of 0 arguments"},
		{name: "a function with side effects that one of them answers keeps them",
			wsk:  "fn go() Int {\n  (f, n) := parallel(fn() { fn() { print(1)\n 1 } }, fn() { 2 })\n  f() + n\n}\nprint(go())\n",
			want: "go"},
	})
}
