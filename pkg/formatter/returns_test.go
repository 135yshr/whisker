package formatter

import (
	"testing"
)

func runStyle(t *testing.T, cases map[string]migrateCase) {
	t.Helper()
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := tc.want
			if want == "" {
				want = tc.in
			}
			got := FormatSource(tc.in, "t")
			if got != want {
				t.Errorf("formatted\n%s\nwant\n%s", got, want)
			}
			if parseSource(tc.in, "t") != nil && parseSource(got, "t") == nil {
				t.Errorf("the result does not parse:\n%s", got)
			}
			if again := FormatSource(got, "t"); again != got {
				t.Errorf("not idempotent:\n%s\nthen\n%s", got, again)
			}
		})
	}
}

// A `return` that ends a body is the value of the body already.
func TestFormatDropsATrailingReturn(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"whisker": {
			"fn f(x Int) Int {\n  y := x + 1\n  return y * 2\n}\n",
			"fn f(x Int) Int {\n  y := x + 1\n  y * 2\n}\n"},
		"a function over a record": {
			"type Box struct { n Int }\nfn get(b Box) Int {\n  return b.n\n}\n",
			"type Box struct { n Int }\nfn get(b Box) Int {\n  b.n\n}\n"},
		"a failing function": {
			"fn f(x Int) Result[Int, String] {\n  return x\n}\n",
			"fn f(x Int) Result[Int, String] {\n  x\n}\n"},
		"a one line body": {
			"fn f(x Int) Int { return x }\n",
			"fn f(x Int) Int { x }\n"},
	})
}

// The branches of an if/else or a match that ends the body give its value.
func TestFormatDropsTheReturnsOfATrailingIfOrMatch(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"if else": {
			"fn f(x Int) Int {\n  if x > 0 {\n    return 1\n  } else {\n    return 2\n  }\n}\n",
			"fn f(x Int) Int {\n  if x > 0 {\n    1\n  } else {\n    2\n  }\n}\n"},
		"an else if chain": {
			"fn f(x Int) Int {\n  if x > 0 {\n    return 1\n  } else if x < 0 {\n    return 2\n  } else {\n    return 3\n  }\n}\n",
			"fn f(x Int) Int {\n  if x > 0 {\n    1\n  } else if x < 0 {\n    2\n  } else {\n    3\n  }\n}\n"},
		"one branch already a value": {
			"fn f(x Int) Int {\n  if x > 0 {\n    return 1\n  } else {\n    2\n  }\n}\n",
			"fn f(x Int) Int {\n  if x > 0 {\n    1\n  } else {\n    2\n  }\n}\n"},
		"statements before the return": {
			"fn f(x Int) Int {\n  if x > 0 {\n    y := x * 2\n    return y\n  } else {\n    return 0\n  }\n}\n",
			"fn f(x Int) Int {\n  if x > 0 {\n    y := x * 2\n    y\n  } else {\n    0\n  }\n}\n"},
		"a match": {
			"fn f(x Int) Int {\n  match x {\n    0 => {\n      return 1\n    }\n    _ => {\n      return 2\n    }\n  }\n}\n",
			"fn f(x Int) Int {\n  match x {\n    0 => {\n      1\n    }\n    _ => {\n      2\n    }\n  }\n}\n"},
		"an if in a match arm": {
			"fn f(x Int) Int {\n  match x {\n    0 => {\n      if x > 1 {\n        return 1\n      } else {\n        return 2\n      }\n    }\n    _ => 3\n  }\n}\n",
			"fn f(x Int) Int {\n  match x {\n    0 => {\n      if x > 1 {\n        1\n      } else {\n        2\n      }\n    }\n    _ => 3\n  }\n}\n"},
	})
}

// `if c { return a }` and the rest of the body is an if with an else.
func TestFormatTurnsAnEarlyExitIntoAnElse(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"whisker": {
			"fn f(x Int) Int {\n  if x < 2 {\n    return x\n  }\n  y := f(x - 1)\n  return y + 1\n}\n",
			"fn f(x Int) Int {\n  if x < 2 {\n    x\n  } else {\n    y := f(x - 1)\n    y + 1\n  }\n}\n"},
		"the rest ends in a value": {
			"fn f(x Int) Int {\n  if x < 2 {\n    return x\n  }\n  f(x - 1) + 1\n}\n",
			"fn f(x Int) Int {\n  if x < 2 {\n    x\n  } else {\n    f(x - 1) + 1\n  }\n}\n"},
		"two early exits": {
			"fn f(x Int) Int {\n  if x < 0 {\n    return 0\n  }\n  if x < 2 {\n    return x\n  }\n  return f(x - 1)\n}\n",
			"fn f(x Int) Int {\n  if x < 0 {\n    0\n  } else {\n    if x < 2 {\n      x\n    } else {\n      f(x - 1)\n    }\n  }\n}\n"},
		"a comment after the exit": {
			"fn f(x Int) Int {\n  if x < 2 {\n    return x\n  } // base\n  return f(x - 1)\n}\n",
			"fn f(x Int) Int {\n  if x < 2 {\n    x\n  } else {\n    // base\n    f(x - 1)\n  }\n}\n"},
		"the rest ends in an if with returns": {
			"fn f(x Int) Int {\n  if x < 0 {\n    return 0\n  }\n  if x > 9 {\n    return 9\n  } else {\n    return x\n  }\n}\n",
			"fn f(x Int) Int {\n  if x < 0 {\n    0\n  } else {\n    if x > 9 {\n      9\n    } else {\n      x\n    }\n  }\n}\n"},
	})
}

// A bare return that ends a function that gives no value is dropped.
func TestFormatDropsABareReturnAtTheEnd(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"unit": {
			"effect fn f() Unit {\n  print(1)\n  return\n}\n",
			"effect fn f() Unit {\n  print(1)\n}\n"},
		"no result type": {
			"effect fn f() {\n  print(1)\n  return\n}\n",
			"effect fn f() {\n  print(1)\n}\n"},
		"only a return": {
			"effect fn f() {\n  return\n}\n",
			"effect fn f() {\n}\n"},
		"a branch that ends in one": {
			"effect fn f(x Int) {\n  if x > 0 {\n    print(1)\n    return\n  } else {\n    print(2)\n    return\n  }\n}\n",
			"effect fn f(x Int) {\n  if x > 0 {\n    print(1)\n  } else {\n    print(2)\n  }\n}\n"},
		"an if without an else that ends the body": {
			"effect fn f(x Int) {\n  if x > 0 {\n    print(1)\n    return\n  }\n}\n",
			"effect fn f(x Int) {\n  if x > 0 {\n    print(1)\n  }\n}\n"},
		"a match arm that ends in one": {
			"effect fn f(x Int) {\n  match x {\n    0 => {\n      print(0)\n      return\n    }\n    _ => print(1)\n  }\n}\n",
			"effect fn f(x Int) {\n  match x {\n    0 => {\n      print(0)\n    }\n    _ => print(1)\n  }\n}\n"},
	})
}

// In a function that gives no value, `if c { a; return }` and the rest of the
// block is an if with an else, and a return with a value loses its keyword.
func TestFormatTurnsAnEarlyExitOfAUnitFunctionIntoAnElse(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"a bare return": {
			"effect fn f(x Int) {\n  if x > 0 {\n    print(1)\n    return\n  }\n  print(x)\n}\n",
			"effect fn f(x Int) {\n  if x > 0 {\n    print(1)\n  } else {\n    print(x)\n  }\n}\n"},
		"unit": {
			"effect fn f(x Int) Unit {\n  if x > 0 {\n    print(1)\n    return\n  }\n  print(x)\n}\n",
			"effect fn f(x Int) Unit {\n  if x > 0 {\n    print(1)\n  } else {\n    print(x)\n  }\n}\n"},
		"an exit that has nothing else to do": {
			"effect fn f(x Int) {\n  if x > 0 {\n    return\n  }\n  print(x)\n}\n",
			"effect fn f(x Int) {\n  if x > 0 {\n  } else {\n    print(x)\n  }\n}\n"},
		"a rest that does not end in a value": {
			"effect fn f(x Int) {\n  if x > 0 {\n    return\n  }\n  y := x + 1\n}\n",
			"effect fn f(x Int) {\n  if x > 0 {\n  } else {\n    y := x + 1\n  }\n}\n"},
		"an else if chain": {
			"effect fn f(x Int) {\n  if x > 0 {\n    return\n  } else if x < 0 {\n    print(1)\n    return\n  }\n  print(x)\n}\n",
			"effect fn f(x Int) {\n  if x > 0 {\n  } else if x < 0 {\n    print(1)\n  } else {\n    print(x)\n  }\n}\n"},
		"two early exits": {
			"effect fn f(x Int) {\n  if x < 0 {\n    return\n  }\n  if x > 9 {\n    return\n  }\n  print(x)\n}\n",
			"effect fn f(x Int) {\n  if x < 0 {\n  } else {\n    if x > 9 {\n    } else {\n      print(x)\n    }\n  }\n}\n"},
		"a value, no result type": {
			"fn f(x Int) {\n  return x\n}\n",
			"fn f(x Int) {\n  x\n}\n"},
		"a value in an early exit": {
			"effect fn f(x Int) {\n  if x > 0 {\n    return print(1)\n  }\n  print(x)\n}\n",
			"effect fn f(x Int) {\n  if x > 0 {\n    print(1)\n  } else {\n    print(x)\n  }\n}\n"},
		"a value, a result type of unit": {
			"effect fn f(x Int) Unit {\n  return print(x)\n}\n", ""},
		"an exit at depth": {
			"effect fn f(x Int) {\n  if x > 0 {\n    if x > 5 {\n      return\n    }\n    print(1)\n  } else {\n    print(2)\n  }\n}\n",
			"effect fn f(x Int) {\n  if x > 0 {\n    if x > 5 {\n    } else {\n      print(1)\n    }\n  } else {\n    print(2)\n  }\n}\n"},
		"an exit that may not return": {
			"effect fn f(x Int) {\n  if x > 0 {\n    if x > 3 {\n      return\n    }\n  }\n  print(x)\n}\n", ""},
	})
}

// An early exit is turned into an else in any block whose end is known.
func TestFormatTurnsAnEarlyExitAtDepthIntoAnElse(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"in an if branch": {
			"fn f(x Int) Int {\n  if x > 0 {\n    if x > 5 {\n      return 5\n    }\n    return 1\n  } else {\n    return 0\n  }\n}\n",
			"fn f(x Int) Int {\n  if x > 0 {\n    if x > 5 {\n      5\n    } else {\n      1\n    }\n  } else {\n    0\n  }\n}\n"},
		"in an else": {
			"fn f(x Int) Int {\n  if x > 0 {\n    return 1\n  } else {\n    if x < -5 {\n      return -5\n    }\n    return 0\n  }\n}\n",
			"fn f(x Int) Int {\n  if x > 0 {\n    1\n  } else {\n    if x < -5 {\n      -5\n    } else {\n      0\n    }\n  }\n}\n"},
		"in a match arm": {
			"fn f(x Int) Int {\n  match x {\n    0 => {\n      if x > 5 {\n        return 5\n      }\n      return 1\n    }\n    _ => 3\n  }\n}\n",
			"fn f(x Int) Int {\n  match x {\n    0 => {\n      if x > 5 {\n        5\n      } else {\n        1\n      }\n    }\n    _ => 3\n  }\n}\n"},
		"in a lambda": {
			"nums := map([1, 2], fn(x) {\n  if x > 1 {\n    return 10\n  }\n  return 20\n})\n",
			"nums := map([1, 2], fn(x) {\n  if x > 1 {\n    10\n  } else {\n    20\n  }\n})\n"},
		"in an else if, which has no braces of its own": {
			"fn f(x Int) Int {\n  if x > 0 {\n    return 1\n  } else if x < -5 {\n    if x < -9 {\n      return -9\n    }\n    return -5\n  } else {\n    return 0\n  }\n}\n",
			"fn f(x Int) Int {\n  if x > 0 {\n    1\n  } else if x < -5 {\n    if x < -9 {\n      -9\n    } else {\n      -5\n    }\n  } else {\n    0\n  }\n}\n"},
	})
}

// An else-if chain whose every branch exits is one early exit.
func TestFormatTurnsAnElseIfChainIntoAnElse(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"whisker": {
			"fn f(x Int) Int {\n  if x > 0 {\n    return 1\n  } else if x < 0 {\n    return 2\n  }\n  return 3\n}\n",
			"fn f(x Int) Int {\n  if x > 0 {\n    1\n  } else if x < 0 {\n    2\n  } else {\n    3\n  }\n}\n"},
		"three ifs and statements before the rest": {
			"fn f(x Int) Int {\n  if x > 0 {\n    return 1\n  } else if x < 0 {\n    return 2\n  } else if x == 0 {\n    return 3\n  }\n  y := 4\n  return y\n}\n",
			"fn f(x Int) Int {\n  if x > 0 {\n    1\n  } else if x < 0 {\n    2\n  } else if x == 0 {\n    3\n  } else {\n    y := 4\n    y\n  }\n}\n"},
		"a branch that does not exit": {
			"fn f(x Int) Int {\n  if x > 0 {\n    return 1\n  } else if x < 0 {\n    y := 2\n  }\n  return 3\n}\n", ""},
		"an else that ends the chain, and more after it": {
			"fn f(x Int) Int {\n  if x > 0 {\n    return 1\n  } else if x < 0 {\n    return 2\n  } else {\n    return 3\n  }\n  return 4\n}\n", ""},
	})
}

// A return in a lambda belongs to the lambda: it is planned apart from the
// function around it.
func TestFormatDropsTheReturnsOfALambda(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"a value": {
			"fn f(xs List[Int]) List[Int] {\n  return map(xs, fn(x) {\n    return x + 1\n  })\n}\n",
			"fn f(xs List[Int]) List[Int] {\n  map(xs, fn(x) {\n    x + 1\n  })\n}\n"},
		"at the top of the program": {
			"inc := fn(x) {\n  y := x + 1\n  return y\n}\n",
			"inc := fn(x) {\n  y := x + 1\n  y\n}\n"},
		"in a binding": {
			"fn f(n Int) Int {\n  g := fn(x) {\n    return x\n  }\n  return g(n)\n}\n",
			"fn f(n Int) Int {\n  g := fn(x) {\n    x\n  }\n  g(n)\n}\n"},
		"a lambda with a bare return": {
			"each([1], effect fn(x) {\n  print(x)\n  return\n})\n", ""},
		"an if else": {
			"nums := map([1], fn(x) {\n  if x > 0 {\n    return 1\n  } else {\n    return 2\n  }\n})\n",
			"nums := map([1], fn(x) {\n  if x > 0 {\n    1\n  } else {\n    2\n  }\n})\n"},
		"an early exit with a bare return": {
			"each([1], effect fn(x) {\n  if x > 0 {\n    print(x)\n    return\n  }\n  print(0)\n})\n", ""},
		"a lambda with a lambda": {
			"g := fn(x) {\n  h := fn(y) {\n    return y\n  }\n  return h(x)\n}\n",
			"g := fn(x) {\n  h := fn(y) {\n    y\n  }\n  h(x)\n}\n"},
		"in a function that cannot be rewritten": {
			"fn f(x Int) Int {\n  y := if x > 0 {\n    return 1\n  } else {\n    2\n  }\n  g := fn(z) {\n    return z\n  }\n  return g(y)\n}\n",
			"fn f(x Int) Int {\n  y := if x > 0 {\n    return 1\n  } else {\n    2\n  }\n  g := fn(z) {\n    z\n  }\n  return g(y)\n}\n"},
		"a lambda of one kind of literal": {
			"classify := fn(n) { if n > 10 { return \"big\" } else { return \"small\" } }\n",
			"classify := fn(n) { if n > 10 { \"big\" } else { \"small\" } }\n"},
		"a lambda of booleans": {
			"big := fn(n) {\n  if n > 10 {\n    return true\n  }\n  return false\n}\n",
			"big := fn(n) {\n  if n > 10 {\n    true\n  } else {\n    false\n  }\n}\n"},
		"branches of two types": {
			"ys := map([1, 2], fn(x) { if x > 1 { return 10 } else { return \"small\" } })\n", ""},
		"an early exit whose rest has another type": {
			"each([1], effect fn(x) {\n  if x > 1 {\n    return 10\n  }\n  print(x)\n})\n", ""},
		"a unit lambda with a value after the exit": {
			"f := fn(x) {\n  if x > 1 {\n    return\n  }\n  x + 1\n}\n", ""},
		"an early exit whose rest is not a literal": {
			"g := fn(x) {\n  if x > 1 {\n    return 10\n  }\n  x\n}\n", ""},
		"a rest that ends in an if without an else": {
			"a := map([0, 1, 2], effect fn(x) {\n  if x > 1 {\n    return 10\n  }\n  if x == 0 {\n    print(\"zero\")\n  }\n})\n", ""},
		"returns of ints and floats": {
			"g := fn(x) {\n  if x > 1 {\n    return 1\n  }\n  return 2.5\n}\n", ""},
		"returns that are not literals": {
			"g := fn(x) {\n  if x > 1 {\n    return x\n  }\n  return 2\n}\n", ""},
		"a lambda that mixes bare returns and values": {
			"g := fn(x) {\n  if x > 0 {\n    return\n  }\n  return x\n}\n", ""},
		"a lambda that may not return": {
			"g := fn(x) {\n  if x > 0 {\n    return x\n  }\n}\n", ""},
		"a lambda in a map literal": {
			"m := {\"a\": fn(x) {\n  return x\n}}\n",
			"m := {\"a\": fn(x) {\n    x\n  }}\n"},
	})
}

// A contract does not keep a function from being rewritten.
func TestFormatDropsTheReturnsOfAFunctionWithAContract(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"whisker": {
			"fn f(x Int) Int\n  requires x > 0\n  ensures result > 0\n{\n  return x\n}\n",
			"fn f(x Int) Int\n  requires x > 0\n  ensures result > 0\n{\n  x\n}\n"},
		"an early exit": {
			"fn f(x Int) Int\n  requires x > 0\n  ensures result > 0\n{\n  if x < 2 {\n    return 1\n  }\n  return x\n}\n",
			"fn f(x Int) Int\n  requires x > 0\n  ensures result > 0\n{\n  if x < 2 {\n    1\n  } else {\n    x\n  }\n}\n"},
	})
}

// Whatever is not certain is left as written.
func TestFormatLeavesAReturnItCannotRemove(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"an if without an else that is last": {
			"fn f(x Int) Int {\n  if x > 0 {\n    return 1\n  }\n}\n", ""},
		"an early exit whose body goes on": {
			"fn f(x Int) Int {\n  if x > 0 {\n    y := 1\n  }\n  return 2\n}\n",
			"fn f(x Int) Int {\n  if x > 0 {\n    y := 1\n  }\n  2\n}\n"},
		"an early exit that may not return": {
			"fn f(x Int) Int {\n  if x > 0 {\n    if x > 3 {\n      return 1\n    }\n  }\n  return 2\n}\n", ""},
		"a rest that cannot be rewritten": {
			"fn f(x Int) Int {\n  if x > 0 {\n    return 1\n  }\n  y := 2\n}\n", ""},
		"a return in a binding": {
			"fn f(x Int) Int {\n  y := if x > 0 {\n    return 1\n  } else {\n    2\n  }\n  return y\n}\n", ""},
		"an early exit followed by a bare else": {
			"fn f(x Int) Int {\n  if x > 0 {\n    return 1\n  } else {\n    y := 2\n  }\n  return 3\n}\n", ""},
		"a return with no value in a function with a result": {
			"fn f(x Int) Int {\n  return\n}\n", ""},
	})
}

// The marker for a pure function is gone, and means nothing.
func TestFormatRemovesTheRetiredPureMarkers(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"pure fn": {
			"pure fn f(x Int) Int {\n  x\n}\n",
			"fn f(x Int) Int {\n  x\n}\n"},
		"pure effect fn is left to the parser": {
			"pure fn f() {\n}\n",
			"fn f() {\n}\n"},
		"a variable called pure": {
			"pure fn(Int) Int := f\n", ""},
	})
}

// Whisker's reduce is fold.
func TestFormatWritesReduceAsFold(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"a call": {
			"total := reduce([1, 2], 0, fn(a, b) { a + b })\n",
			"total := fold([1, 2], 0, fn(a, b) { a + b })\n"},
		"a name the program declares": {
			"fn reduce(x Int) Int {\n  x\n}\nprint(reduce(1))\n", ""},
		"a method": {
			"x := s.reduce(1)\n", ""},
		"a binding is untouched": {
			"reduce := 1\n", ""},
		"a field a clause calls": {
			"type T struct { reduce fn(Int) Bool }\n  requires reduce(1)\n", ""},
		"a field a clause calls, named fold": {
			"type T struct { fold fn(Int) Bool }\n  requires fold(1)\ny := reduce([1], 0, add)\n", ""},
	})
}

// A source that does not parse is left alone.
func TestFormatLeavesReturnsInASourceThatDoesNotParse(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"unfinished": {"fn f(x Int) Int {\n  return x\n", ""},
	})
}

// The braces of a condition are not the braces of the body.
func TestFormatFindsTheBodyOfAnIfWhoseConditionHasBraces(t *testing.T) {
	t.Parallel()
	runStyle(t, map[string]migrateCase{
		"a match": {
			"fn g(x Int) Int {\n  return x + 1\n}\nfn f(x Int) Int {\n  if match x {\n    0 => true\n    _ => false\n  } {\n    return 10\n  }\n  return x\n}\n",
			"fn g(x Int) Int {\n  x + 1\n}\nfn f(x Int) Int {\n  if match x {\n    0 => true\n    _ => false\n  } {\n    return 10\n  }\n  return x\n}\n"},
		"a one line match": {
			"fn g(x Int) Int {\n  return x + 1\n}\nfn f(x Int) Int {\n  if match x { 0 => true, _ => false } {\n    return 10\n  }\n  return x\n}\n",
			"fn g(x Int) Int {\n  x + 1\n}\nfn f(x Int) Int {\n  if match x { 0 => true, _ => false } {\n    return 10\n  }\n  return x\n}\n"},
		"a map literal": {
			"fn g(x Int) Int {\n  return x + 1\n}\nfn f(m Dict[Int]) Int {\n  if m == {} {\n    return 10\n  }\n  return 1\n}\n",
			"fn g(x Int) Int {\n  x + 1\n}\nfn f(m Dict[Int]) Int {\n  if m == {} {\n    return 10\n  }\n  return 1\n}\n"},
	})
}
