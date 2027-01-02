package checker_test

import (
	"testing"
	"time"
)

// A generic type that holds itself, given a value of unknown type in a program
// that calls parallel, is looked into once: the strict check of what parallel takes
// ends.
func TestParCheckEndsOnATypeThatHoldsItself(t *testing.T) {
	t.Parallel()
	const wsk = "type Nest[T] struct { next List[Nest[List[T]]] }\nrun := fn(g) {\n  x Nest[fn(Int) Int] := g\n  parallel(fn() { 1 }, fn() { 2 })\n}\nprint(run(1))\n"
	done := make(chan string, 1)
	go func() { done <- strictErrs(t, wsk, false, nil) }()
	select {
	case got := <-done:
		if got != "" {
			t.Errorf("unexpected errors:\n%s", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the check did not finish in 5s")
	}
}

// A function that has effects is followed wherever in a type it is: what a
// function returns, an element of a list, an arm of a match. parallel and
// parMap refuse it however it is taken out, with or without -strict.
func TestParFollowsFunctionsInsideAType(t *testing.T) {
	t.Parallel()
	run := func(body, arg string) string {
		return "run := fn(u) {\n" + body + "\n}\nprint(run(" + arg + "))\n"
	}
	runStrictCases(t, []strictCase{
		{name: "a function that returns one that calls a value of unknown type",
			wsk:      run("f fn() fn() Int := fn() { fn() { u() } }\nparallel(f(), f())", "fn() { 1 }"),
			wantWsk:  "Variable f declared as fn() fn() Int but assigned fn() effect fn()",
			looseWsk: "parallel takes only a pure function, and f() has side effects"},
		{name: "a function that returns one that prints",
			wsk:      "f fn() fn() Int := fn() { fn() { print(1)\n 1 } }\nprint(parallel(f(), f()))\n",
			wantWsk:  "Variable f declared as fn() fn() Int but assigned fn() effect fn() Int",
			looseWsk: "Variable f declared as fn() fn() Int but assigned fn() effect fn() Int"},
		{name: "a match whose last arm is of unknown type",
			wsk:      run("f := match false {\n  true => fn() { 1 },\n  _ => u\n}\nparallel(f, f)", "fn() { 1 }"),
			wantWsk:  "parallel takes only a pure function, and the type of f is not known",
			looseWsk: "parallel takes only a pure function, and the type of f is not known"},
		{name: "a list whose last element is of unknown type",
			wsk:      run("fs := [fn() { 1 }, u]\nparallel(fs[1], fs[1])", "fn() { 1 }"),
			wantWsk:  "parallel takes only a pure function, and the type of fs[1] is not known",
			looseWsk: "parallel takes only a pure function, and the type of fs[1] is not known"},
		{name: "a list of pure functions given a value of unknown type",
			wsk:      run("fs List[fn() Int] := u\nparallel(fs[0], fs[0])", "[fn() { 1 }]"),
			wantWsk:  "cannot be shown to hold only pure functions",
			looseWsk: "parallel takes only a pure function, and fs[0] has side effects"},
		{name: "an if whose second branch is a list of a function that prints",
			wsk:      "fs := if false {\n  [fn() { 1 }]\n} else {\n  [fn() { print(1)\n    1 }]\n}\nprint(parallel(fs[0], fs[0]))\n",
			wantWsk:  "parallel takes only a pure function, and fs[0] has side effects",
			looseWsk: "parallel takes only a pure function, and fs[0] has side effects"},
		{name: "a list whose second element prints",
			wsk:      "fs := [fn() { 1 }, fn() { print(1)\n 1 }]\nprint(parallel(fs[0], fs[0]))\n",
			wantWsk:  "parallel takes only a pure function, and fs[0] has side effects",
			looseWsk: "parallel takes only a pure function, and fs[0] has side effects"},
		{name: "a list of pure functions given one that prints",
			wsk:      "fs List[fn() Int] := [fn() { print(1)\n 1 }]\nprint(fs)\n",
			wantWsk:  "Variable fs declared as List[fn() Int] but assigned List[effect fn() Int]",
			looseWsk: "Variable fs declared as List[fn() Int] but assigned List[effect fn() Int]"},
	})
}

// What holds only pure functions stays accepted.
func TestParStillTakesPureFunctionsInsideAType(t *testing.T) {
	t.Parallel()
	runStrictCases(t, []strictCase{
		{name: "a function that returns a pure one",
			wsk: "f fn() fn() Int := fn() { fn() { 1 } }\nprint(parallel(f(), f()))\n"},
		{name: "a list of pure functions",
			wsk: "fs := [fn() { 1 }, fn() { 2 }]\nprint(parallel(fs[0], fs[1]))\n"},
		{name: "an if of lists of pure functions",
			wsk: "fs := if false { [fn() { 1 }] } else { [fn() { 2 }] }\nprint(parallel(fs[0], fs[0]))\n"},
		{name: "a match of pure functions",
			wsk: "f := match 1 {\n  1 => fn() { 1 },\n  _ => fn() { 2 }\n}\nprint(parallel(f, f))\n"},
	})
}
