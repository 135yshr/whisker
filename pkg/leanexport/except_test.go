package leanexport_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
	"github.com/135yshr/whisker/pkg/leanexport"
)

// wantsWhisker fails the test unless the export of a Whisker program holds
// every one of the texts, nothing was skipped, and Lean takes the file.
func wantsWhisker(t *testing.T, src string, texts ...string) *leanexport.Result {
	t.Helper()
	r := export(t, src, withTheorems)
	if len(r.Skipped) > 0 {
		t.Errorf("skipped: %v", r.Skipped)
	}
	for _, s := range texts {
		if !strings.Contains(r.Source, s) {
			t.Errorf("no %q in:\n%s", s, r.Source)
		}
	}
	leanAccepts(t, r.Source)
	return r
}

// leanTakesWhole has Lean check the file when lean is on the PATH, and fails
// the test on any error, a termination proof Lean could not find included.
func leanTakesWhole(t *testing.T, src string) {
	t.Helper()
	lean, err := leantest.LookLean()
	if err != nil {
		return
	}
	path := filepath.Join(t.TempDir(), "Export.lean")
	if err = os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(lean, path).CombinedOutput(); err != nil || strings.Contains(string(out), "error") {
		t.Errorf("lean refuses the file: %v\n%s\n%s", err, out, src)
	}
}

// leanEvals has Lean work out each expression, inside the file's namespace
// Whisker, when lean is on the PATH, and fails the test unless each gives
// what is wanted, as Repr writes it.
func leanEvals(t *testing.T, src string, evals ...[2]string) {
	t.Helper()
	lean, err := leantest.LookLean()
	if err != nil {
		return
	}
	var b strings.Builder
	for _, ev := range evals {
		fmt.Fprintf(&b, "#eval s!\"%s = {repr (%s)}\"\n", ev[0], ev[0])
	}
	body, ok := strings.CutSuffix(src, "end Whisker\n")
	if !ok {
		t.Fatalf("the file does not end its namespace Whisker:\n%s", src)
	}
	path := filepath.Join(t.TempDir(), "Export.lean")
	if err = os.WriteFile(path, []byte(body+b.String()+"\nend Whisker\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(lean, path).CombinedOutput()
	if err != nil {
		t.Fatalf("lean refuses the file: %v\n%s\n%s", err, out, src)
	}
	for _, ev := range evals {
		if want := fmt.Sprintf("%q", ev[0]+" = "+ev[1]); !strings.Contains(string(out), want) {
			t.Errorf("no %s in what Lean says:\n%s\n%s", want, out, src)
		}
	}
}

const defect = "inductive Defect where\n  | divByZero\n  | overflow\n  | index\n  | nil\n  | shift\n  | panic\n  deriving Repr, DecidableEq\n"

// A division by a value that may be 0 stops the program: the function gives an
// Except, the zero divisor .error .divByZero, and the defects are those of
// Whisker's Lean library, which the file imports (#209). A division of Ints
// can overflow too, the smallest by -1 (see int_test.go).
func TestADivisionThatMayStopGivesAnExcept(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn half(x Int, y Int) Int { x / y }\n\nfn rest(x UInt, y UInt) UInt { x % y }\n",
		"def half (x : Int) (y : Int) : Except Whisker.Defect Int := do\n  if y == 0 then .error .divByZero\n  if x == -2 ^ 63 && y == -1 then .error .overflow\n  pure (Int.tdiv x y)\n",
		"def rest (x : Nat) (y : Nat) : Except Whisker.Defect Nat := do\n  if y == 0 then .error .divByZero\n  pure (x % y)\n",
		"\nimport Whisker\n",
	)
	if strings.Contains(r.Source, defect) {
		t.Errorf("the file declares the defects itself:\n%s", r.Source)
	}
}

// A division by a literal that is not 0 cannot stop: the function returns its
// value as before, and the file declares no defects.
func TestADivisionThatCannotStopIsWrittenAsBefore(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn half(n Int) Int { n / 2 }\n\nfn halve(a Float) Float { a / 2.0 }\n\nfn flip(a Float) Float { a / -2.0 }\n",
		"def half (n : Int) : Int := Int.tdiv n 2\n",
		"def halve (a : Float) : Float := a / 2.0\n",
		"def flip (a : Float) : Float := a / ",
	)
	if strings.Contains(r.Source, "Defect") || strings.Contains(r.Source, "Except") {
		t.Errorf("nothing here can stop:\n%s", r.Source)
	}
}

// A run stops on a Float divided by zero (#256), so the function gives an
// Except, and so does one that calls it. Lean's == takes -0.0 for a zero, as a
// run does.
func TestAFloatDividedByZeroStops(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn ratio(a Float, b Float) Float { a / b }\n\nfn twice(a Float) Float { ratio(a, 0.5) * 2.0 }\n\nfn never() Float { 1.0 / 0.0 }\n",
		"def ratio (a : Float) (b : Float) : Except Whisker.Defect Float := do\n  if b == 0.0 then .error .divByZero\n  pure (a / b)\n",
		"def twice (a : Float) : Except Whisker.Defect Float := do\n",
		"def never : Except Whisker.Defect Float := do\n  if 0.0 == 0.0 then .error .divByZero\n",
	)
}

// A call of a function that can stop can stop too: what it gives is bound
// with ←, and a function that calls none that can stop returns its value.
func TestACallOfAFunctionThatCanStopIsBound(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn half(x Int, y Int) Int { x / y }\n\nfn twice(x Int, y Int) Int { half(x, y) * 2 }\n\nfn same(x Int, y Int) Int { half(x, y) }\n\nfn plain(x Int) Bool { x > 1 }\n",
		"def twice (x : Int) (y : Int) : Except Whisker.Defect Int := do\n  let __v1 : Int ← half x y\n  if __v1 * 2 < -2 ^ 63 || __v1 * 2 >= 2 ^ 63 then .error .overflow\n  pure (__v1 * 2)\n",
		"def same (x : Int) (y : Int) : Except Whisker.Defect Int := do\n  half x y\n",
		"def plain (x : Int) : Bool := x > 1\n",
	)
}

// Each statement does what can stop in it before it binds or returns, in the
// order the program does it; a binding that is thrown away still does it.
func TestStatementsThatCanStop(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn f(x Int, y Int) Int {\n  q := x / y\n  _ := 1 / x\n  if q > 0 {\n    q % y\n  } else {\n    0\n  }\n}\n",
		"def f (x : Int) (y : Int) : Except Whisker.Defect Int := do\n  if y == 0 then .error .divByZero\n  if x == -2 ^ 63 && y == -1 then .error .overflow\n  let q : Int := Int.tdiv x y\n  if x == 0 then .error .divByZero\n  if q > 0 then\n    if y == 0 then .error .divByZero\n    if q == -2 ^ 63 && y == -1 then .error .overflow\n    pure (Int.tmod q y)\n  else\n    pure 0\n",
	)
}

// A branch whose value is not needed still runs, so what can stop in it is
// written, under its condition.
func TestABranchWithoutAReturnThatCanStop(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn f(b Bool, d Int) Int {\n  if b {\n    y := 1 / d\n  }\n  1\n}\n",
		"def f (b : Bool) (d : Int) : Except Whisker.Defect Int := do\n  if b then\n    if d == 0 then .error .divByZero\n    let y : Int := Int.tdiv 1 d\n    pure ()\n  else\n    pure ()\n  pure 1\n",
	)
}

// The right side of && and || runs only when the left side does not settle
// it, and a match arm only when it is taken: what can stop in them stops only
// then.
func TestWhatRunsOnlySometimesStopsOnlyThen(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn both(x Int, y Int) Bool { x > 0 && x / y > 1 }\n\nfn either(x Int, y Int) Bool { x > 0 || x / y > 1 }\n\nfn pick(n Int, y Int) Int {\n  match n {\n    0 => 10 / y,\n    _ => 30\n  }\n}\n",
		"def both (x : Int) (y : Int) : Except Whisker.Defect Bool := do\n  if x > 0 then\n    do\n      if y == 0 then .error .divByZero\n      if x == -2 ^ 63 && y == -1 then .error .overflow\n      pure (Int.tdiv x y > 1)\n  else\n    pure false\n",
		"def either (x : Int) (y : Int) : Except Whisker.Defect Bool := do\n  if x > 0 then\n    pure true\n  else\n    do\n      if y == 0 then .error .divByZero\n      if x == -2 ^ 63 && y == -1 then .error .overflow\n      pure (Int.tdiv x y > 1)\n",
		"def pick (n : Int) (y : Int) : Except Whisker.Defect Int := do\n  match n with\n  | 0 => do\n    if y == 0 then .error .divByZero\n    pure (Int.tdiv 10 y)\n  | _ => pure 30\n",
	)
}

// A match or an && that can stop, used inside a larger expression, is bound
// first, and its value used after.
func TestWhatRunsOnlySometimesIsBoundWhenItIsUsed(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn pick(n Int, y Int) Int {\n  match n {\n    0 => 10 / y,\n    _ => 30\n  } + 1\n}\n\nfn both(x Int, y Int) Int {\n  if x > 0 && x / y > 1 { 1 } else { 0 }\n}\n",
		"def pick (n : Int) (y : Int) : Except Whisker.Defect Int := do\n  let __v1 : Int ← do\n    match n with\n    | 0 => do\n      if y == 0 then .error .divByZero\n      pure (Int.tdiv 10 y)\n    | _ => pure 30\n  if __v1 + 1 < -2 ^ 63 || __v1 + 1 >= 2 ^ 63 then .error .overflow\n  pure (__v1 + 1)\n",
		"def both (x : Int) (y : Int) : Except Whisker.Defect Int := do\n  let __v1 : Bool ← do\n    if x > 0 then\n      do\n        if y == 0 then .error .divByZero\n        if x == -2 ^ 63 && y == -1 then .error .overflow\n        pure (Int.tdiv x y > 1)\n    else\n      pure false\n  if __v1 then\n    pure 1\n  else\n    pure 0\n",
	)
}

// A match that takes a list apart, with an arm that can stop.
func TestAListMatchWithAnArmThatCanStop(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn first(xs List[Int], d Int) Int {\n  match xs {\n    [] => 0,\n    [x, ..rest] => x / d\n  }\n}\n",
		"def first (xs : List Int) (d : Int) : Except Whisker.Defect Int := do\n  match xs with\n  | [] => pure 0\n  | x :: rest => do\n      if d == 0 then .error .divByZero\n      if x == -2 ^ 63 && d == -1 then .error .overflow\n      pure (Int.tdiv x d)\n",
	)
}

// The theorem of a function that can stop states that it gives .ok and that
// the ensures clause holds of what it gives, so a proof shows it does not stop.
func TestTheTheoremOfAFunctionThatCanStopSaysItDoesNot(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn half(x Int, y Int) Int\n  requires y > 0\n  requires x >= 0\n  ensures result <= x\n{\n  x / y\n}\n",
		"theorem half_ensures_1 (x : Int) (y : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) (y_range : -2 ^ 63 ≤ y ∧ y < 2 ^ 63) (h1 : y > 0) (h2 : x >= 0) : match half x y with | .ok result => (result <= x) | .error _ => False := by sorry\n",
	)
}

// A clause that can stop is worked out in Except too: a requires gives the
// hypothesis that it gives .ok true, and an ensures the conclusion.
func TestAClauseThatCanStopIsWorkedOutInExcept(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn f(x Int, y Int) Int\n  requires x / y > 0\n  ensures result + x / y > 0\n{\n  1\n}\n\nfn half(x Int, y Int) Int\n  requires y != 0\n  ensures result == x / y\n{\n  x / y\n}\n",
		"theorem f_ensures_1 (x : Int) (y : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) (y_range : -2 ^ 63 ≤ y ∧ y < 2 ^ 63) (h1 : ((if y == 0 then .error .divByZero else if x == -2 ^ 63 && y == -1 then .error .overflow else pure (Int.tdiv x y > 0)) : Except Whisker.Defect Bool) = .ok true) : ((if y == 0 then .error .divByZero else if x == -2 ^ 63 && y == -1 then .error .overflow else if f x y + Int.tdiv x y < -2 ^ 63 || f x y + Int.tdiv x y >= 2 ^ 63 then .error .overflow else pure (f x y + Int.tdiv x y > 0)) : Except Whisker.Defect Bool) = .ok true := by sorry\n",
		"theorem half_ensures_1 (x : Int) (y : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) (y_range : -2 ^ 63 ≤ y ∧ y < 2 ^ 63) (h1 : y != 0) : match half x y with | .ok result => (((if y == 0 then .error .divByZero else if x == -2 ^ 63 && y == -1 then .error .overflow else pure (result == Int.tdiv x y)) : Except Whisker.Defect Bool) = .ok true) | .error _ => False := by sorry\n",
	)
}

// A clause that calls a function that can stop binds what it gives.
func TestAClauseThatCallsAFunctionThatCanStop(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn half(x Int, y Int) Int { x / y }\n\nfn g(x Int) Int\n  ensures result == half(x, 2)\n{\n  x / 2\n}\n",
		"theorem g_ensures_1 (x : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) : (((half x 2) >>= fun (__v1 : Int) => pure (g x == __v1)) : Except Whisker.Defect Bool) = .ok true := by sorry\n",
	)
}

// The name the theorem gives the result hides no function.
func TestTheResultNameHidesNoFunction(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn result(x Int) Int { x }\n\nfn half(x Int, y Int) Int\n  ensures true\n{\n  x / y\n}\n",
		": match half x y with | .ok result_ => true | .error _ => False := by sorry\n",
	)
}

// Functions that call each other can stop together: one that divides makes
// the other stop too.
func TestMutuallyRecursiveFunctionsStopTogether(t *testing.T) {
	t.Parallel()
	r := export(t, "fn even(n Int, d Int) Bool {\n  if n == 0 { true } else { odd(n - 1, d) }\n}\nfn odd(n Int, d Int) Bool {\n  if n == 0 { 1 / d > 0 } else { even(n - 1, d) }\n}\n", leanexport.Options{})
	for _, want := range []string{
		"def even (n : Int) (d : Int) : Except Whisker.Defect Bool := do\n  if n == 0 then\n    pure true\n  else\n    if n - 1 < -2 ^ 63 || n - 1 >= 2 ^ 63 then .error .overflow\n    odd (n - 1) d\n",
		"def odd (n : Int) (d : Int) : Except Whisker.Defect Bool := do\n  if n == 0 then\n    if d == 0 then .error .divByZero\n    pure (Int.tdiv 1 d > 0)\n  else\n    if n - 1 < -2 ^ 63 || n - 1 >= 2 ^ 63 then .error .overflow\n    even (n - 1) d\n",
	} {
		if !strings.Contains(r.Source, want) {
			t.Errorf("no %q in:\n%s", want, r.Source)
		}
	}
	leanAccepts(t, r.Source)
}

// The file no longer says that a division by zero gives 0: it gives .error.
func TestTheHeaderNoLongerSaysADivisionGivesZero(t *testing.T) {
	t.Parallel()
	r := export(t, "fn half(n Int, d Int) Int { n / d }\n", leanexport.Options{})
	if strings.Contains(r.Source, "returns 0 when it divides by zero") {
		t.Errorf("the header says a division by zero gives 0:\n%s", r.Source)
	}
	head, _, _ := strings.Cut(r.Source, "namespace")
	if !strings.Contains(head, "Except") {
		t.Errorf("the header should say what an Except means here:\n%s", head)
	}
}

// The namespace a file is written in names its defects.
func TestTheDefectsAreInTheFilesNamespace(t *testing.T) {
	t.Parallel()
	r := export(t, "fn half(n Int, d Int) Int { n / d }\n", leanexport.Options{Language: "Tabby"})
	if !strings.Contains(r.Source, ": Except Tabby.Defect Int := do") {
		t.Errorf("got:\n%s", r.Source)
	}
	leanAccepts(t, r.Source)
}

// A match that starts with a binding of its subject (one with a guard or a
// range, or a list match on a literal), used inside a larger expression, is
// bound as a `do` of its own, so that Lean reads its binding as part of it.
func TestABoundMatchThatBindsItsSubject(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn pick(n Int, y Int) Int {\n  match n {\n    0 if y > 0 => 10 / y,\n    1..5 => n,\n    _ => 30\n  } + 1\n}\n\nfn first(n Int, d Int) Int {\n  match [n, n + 1] {\n    [] => 0,\n    [x, ..rest] => x / d\n  } + 1\n}\n",
		"def pick (n : Int) (y : Int) : Except Whisker.Defect Int := do\n  let __v1 : Int ← do\n",
		"def first (n : Int) (d : Int) : Except Whisker.Defect Int := do\n  if n + 1 < -2 ^ 63 || n + 1 >= 2 ^ 63 then .error .overflow\n  let __v1 : Int ← do\n",
	)
}

// An ensures clause that is a match, of a function that can stop, stays in
// the .ok arm of the theorem.
func TestAMatchEnsuresOfAFunctionThatCanStop(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn half(x Int, y Int) Int\n  requires y != 0\n  ensures match result { 0 => true, _ => result != 0 }\n{\n  x / y\n}\n",
		"theorem half_ensures_1 (x : Int) (y : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) (y_range : -2 ^ 63 ≤ y ∧ y < 2 ^ 63) (h1 : y != 0) : match half x y with | .ok result => (match result with | 0 => true | _ => result != 0) | .error _ => False := by sorry\n",
	)
}

// A parameter or a binding named pure does not hide the pure the monadic code
// writes.
func TestANameCalledPureHidesNothing(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn f(pure Int, y Int) Int { pure / y }\n\nfn g(x Int, y Int) Int {\n  pure := x\n  pure / y\n}\n\nfn pure(x Int) Int { x }\n\nfn h(x Int, y Int) Int { pure(x) / y }\n",
		"def f (pure : Int) (y : Int) : Except Whisker.Defect Int := do\n  if y == 0 then .error .divByZero\n  if pure == -2 ^ 63 && y == -1 then .error .overflow\n  Pure.pure (Int.tdiv pure y)\n",
		"def g (x : Int) (y : Int) : Except Whisker.Defect Int := do\n  let pure : Int := x\n  if y == 0 then .error .divByZero\n  if pure == -2 ^ 63 && y == -1 then .error .overflow\n  Pure.pure (Int.tdiv pure y)\n",
		"def h (x : Int) (y : Int) : Except Whisker.Defect Int := do\n  if y == 0 then .error .divByZero\n  if (pure x) == -2 ^ 63 && y == -1 then .error .overflow\n  Pure.pure (Int.tdiv (pure x) y)\n",
	)
}

// A match in a contract that binds its subject first binds it on the line of
// the statement, so that the ensures of a function that can stop, put on one
// line in its arm, still reads as Lean's.
func TestAMatchInAContractBindsItsSubjectOnOneLine(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn u(n Int, d Int) Int\n  ensures match n { 0 => true, 1..5 => true, _ => result == 2 }\n{\n  2 / d\n}\n\n"+
		"fn w(n Int, d Int) Int\n  ensures match [n, d] { [] => true, [x, ..rest] => x + result > 0 }\n{\n  2 / d\n}\n\n"+
		"fn v(n Int) Int\n  ensures match n { 0 => true, 1..5 => true, _ => result == 2 }\n{\n  2\n}\n",
		": match u n d with | .ok result => (let __s := n; if __s == 0 then true else if 1 <= __s && __s <= 5 then true else result == 2) | .error _ => False := by sorry\n",
		": match w n d with | .ok result => (((let __s := ([n, d] : List Int); match __s with | [] => pure true | x :: rest => if x + result < -2 ^ 63 || x + result >= 2 ^ 63 then .error .overflow else pure (x + result > 0)) : Except Whisker.Defect Bool) = .ok true) | .error _ => False := by sorry\n",
		"theorem v_ensures_1 (n : Int) (n_range : -2 ^ 63 ≤ n ∧ n < 2 ^ 63) : let __s := n; if __s == 0 then true else if 1 <= __s && __s <= 5 then true else v n == 2 := by sorry\n",
	)
}

// A name called pure that a pattern of a contract binds does not hide the
// pure the clause writes either.
func TestAPatternOfAContractCalledPureHidesNothing(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn half(xs List[Int], d Int) Int\n  ensures match xs { [] => true, [pure, ..rest] => pure / d > 0 }\n{\n  1 / d\n}\n",
		"| pure :: rest => if d == 0 then .error .divByZero else if pure == -2 ^ 63 && d == -1 then .error .overflow else Pure.pure (Int.tdiv pure d > 0)",
	)
}

// Where nothing is called pure, pure is written by its short name.
func TestPureIsWrittenShortWhereNothingHidesIt(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn half(x Int, y Int) Int { x / y }\n")
	if strings.Contains(r.Source, "Pure.pure") {
		t.Errorf("got:\n%s", r.Source)
	}
}

// A guard that can stop is not written yet: the function is skipped, and the
// reason names the guard.
func TestAGuardThatCanStopIsSkipped(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(n Int, d Int) Int {\n  match n {\n    0 if 1 / d > 0 => 1,\n    _ => 2\n  }\n}\n", leanexport.Options{})
	if why := skipped(r)["f"]; !strings.Contains(why, "the guard 1 / d > 0 can stop") {
		t.Errorf("skipped: %v\n%s", r.Skipped, r.Source)
	}
}

// A function that can stop and calls itself on the rest of a list is still
// structural recursion, which Lean sees end by itself.
func TestStructuralRecursionThatCanStop(t *testing.T) {
	t.Parallel()
	r := export(t, "fn sumDiv(xs List[Int], d Int) Int {\n  match xs {\n    [] => 0,\n    [x, ..rest] => x / d + sumDiv(rest, d)\n  }\n}\n", leanexport.Options{})
	want := "def sumDiv (xs : List Int) (d : Int) : Except Whisker.Defect Int := do\n  match xs with\n  | [] => pure 0\n  | x :: rest => do\n      if d == 0 then .error .divByZero\n      if x == -2 ^ 63 && d == -1 then .error .overflow\n      let __v1 : Int ← sumDiv rest d\n      if Int.tdiv x d + __v1 < -2 ^ 63 || Int.tdiv x d + __v1 >= 2 ^ 63 then .error .overflow\n      pure (Int.tdiv x d + __v1)\n"
	if !strings.Contains(r.Source, want) {
		t.Errorf("no %q in:\n%s", want, r.Source)
	}
	leanTakesWhole(t, r.Source)
}

// A pattern or a range bound that can stop is worked out only when its arm is
// tried, after the arms before it failed, as the program does: an arm never
// reached does not stop the function, nor a clause of a contract.
func TestAPatternThatCanStopStopsOnlyWhenItsArmIsTried(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn half(x Int, y Int) Int { x / y }\n\n"+
		"fn g(n Int, d Int) Int {\n  match n {\n    0 => 1,\n    half(1, d) => 2,\n    _ => 3\n  }\n}\n\n"+
		"fn r(n Int, d Int) Int {\n  match n {\n    0 => 1,\n    1..half(1, d) => 2,\n    _ => 3\n  }\n}\n\n"+
		"fn q(n Int, d Int) Int {\n  match n {\n    0 => 1,\n    half(10, d) => 2,\n    _ => 3\n  } + 1\n}\n\n"+
		"fn s(n Int, d Int) Int\n  ensures match n { 0 => true, half(1, d) => result == 2, _ => true }\n{\n  2\n}\n",
		"def g (n : Int) (d : Int) : Except Whisker.Defect Int := do\n  let __s := n\n  if __s == 0 then\n    pure 1\n  else\n    do\n      let __v1 : Int ← half 1 d\n      if __s == __v1 then\n        pure 2\n      else\n        pure 3\n",
		"def r (n : Int) (d : Int) : Except Whisker.Defect Int := do\n  let __s := n\n  if __s == 0 then\n    pure 1\n  else\n    do\n      let __v1 : Int ← half 1 d\n      if 1 <= __s && __s <= __v1 then\n        pure 2\n      else\n        pure 3\n",
		"def q (n : Int) (d : Int) : Except Whisker.Defect Int := do\n  let __v2 ← do\n    let __s := n\n    if __s == 0 then\n      pure 1\n    else\n      do\n        let __v1 : Int ← half 10 d\n        if __s == __v1 then\n          pure 2\n        else\n          pure 3\n  if (__v2 : Int) + 1 < -2 ^ 63 || (__v2 : Int) + 1 >= 2 ^ 63 then .error .overflow\n  pure ((__v2 : Int) + 1)\n",
		"if __s == 0 then (pure true) else ((half 1 d) >>= fun (__v1 : Int) => if __s == __v1 then (pure (s n d == 2)) else (pure true))",
	)
	leanEvals(t, r.Source,
		[2]string{"g 0 0", "Except.ok 1"}, [2]string{"g 1 0", "Except.error (Whisker.Defect.divByZero)"},
		[2]string{"g 1 1", "Except.ok 2"}, [2]string{"g 5 1", "Except.ok 3"},
		[2]string{"r 0 0", "Except.ok 1"}, [2]string{"r 1 0", "Except.error (Whisker.Defect.divByZero)"},
		[2]string{"r 1 1", "Except.ok 2"}, [2]string{"r 1 2", "Except.ok 3"},
		[2]string{"q 0 0", "Except.ok 2"}, [2]string{"q 5 0", "Except.error (Whisker.Defect.divByZero)"},
		[2]string{"q 5 2", "Except.ok 3"}, [2]string{"q 7 1", "Except.ok 4"},
	)
}

// A divisor built from literals alone is checked at the type the checker
// gives it, as a match subject is: Lean would read 1 - 2 as a Nat, which is
// 0, and refuse a division that cannot divide by zero.
func TestADivisorOfLiteralsIsCheckedAtItsType(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn f(x Int) Int { x / (1 - 2) }\n\nfn g(x Int) Int { x % (1 - 2) }\n",
		"def f (x : Int) : Except Whisker.Defect Int := do\n  if (1 : Int) - 2 < -2 ^ 63 || (1 : Int) - 2 >= 2 ^ 63 then .error .overflow\n  if ((1 : Int) - 2) == 0 then .error .divByZero\n  if x == -2 ^ 63 && ((1 : Int) - 2) == -1 then .error .overflow\n  pure (Int.tdiv x ((1 : Int) - 2))\n",
		"def g (x : Int) : Except Whisker.Defect Int := do\n  if (1 : Int) - 2 < -2 ^ 63 || (1 : Int) - 2 >= 2 ^ 63 then .error .overflow\n  if ((1 : Int) - 2) == 0 then .error .divByZero\n  if x == -2 ^ 63 && ((1 : Int) - 2) == -1 then .error .overflow\n  pure (Int.tmod x ((1 : Int) - 2))\n",
	)
	leanEvals(t, r.Source, [2]string{"f 6", "Except.ok (-6)"}, [2]string{"g 6", "Except.ok 0"})
}
