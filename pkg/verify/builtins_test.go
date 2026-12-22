package verify_test

import "testing"

func TestMapKeepsTheLength(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(xs List[Int]) List[Int]\n  requires len(xs) >= 0\n  ensures len(result) == len(xs)\n{\n  map(xs, fn(x) { x * 1 })\n}\n")
	counter(t, "fn f(xs List[Int]) List[Int]\n  ensures len(result) == len(xs) + 1\n{\n  map(xs, fn(x) { x * 1 })\n}\n", "")
}

// The issue's reproduction: an overflow of x + 1 is a defect, so it is found
// for the element that has it; bounded, it is proved.
func TestMapObligationsAreCheckedForEveryElement(t *testing.T) {
	t.Parallel()
	rep := counter(t, "fn f(xs List[Int]) List[Int]\n  ensures len(result) == len(xs)\n{\n  map(xs, fn(x) { x + 1 })\n}\n", "")
	if rep.Violates != "x + 1 does not overflow" {
		t.Errorf("violates %q", rep.Violates)
	}
	counter(t, "fn f(xs List[Int]) List[Int]\n  ensures len(result) == len(xs)\n{\n  map(xs, fn(x) { 100 / x })\n}\n", "")
	proves(t, "fn f(a Int, b Int) List[Int]\n  requires a > 0 && a < 100 && b > 0 && b < 100\n  ensures len(result) == 2\n{\n  map([a, b], fn(x) { x + 1 })\n}\n")
}

func TestFilterIsNotLongerThanTheList(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(xs List[Int]) List[Int]\n  ensures len(result) <= len(xs)\n{\n  filter(xs, fn(x) { x % 2 == 0 })\n}\n")
	counter(t, "fn f(xs List[Int]) List[Int]\n  ensures len(result) == len(xs)\n{\n  filter(xs, fn(x) { x > 0 })\n}\n", "")
}

func TestFilterOfAnEmptyListAndOfAShortOne(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(xs List[Int]) Int\n  requires len(xs) == 0\n  ensures result == 0\n{\n  len(filter(xs, fn(x) { x > 0 }))\n}\n")
	proves(t, "fn f(x Int) Int\n  ensures result <= 1\n{\n  len(filter([x], fn(y) { y > 0 }))\n}\n")
	proves(t, "fn f(x Int) Int\n  requires x > 0\n  ensures result == 1\n{\n  len(filter([x], fn(y) { y > 0 }))\n}\n")
}

func TestFoldSums(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(x Int, y Int) Int\n  requires x > 0 && x < 100 && y > 0 && y < 100\n  ensures result == x + y\n{\n  fold([x, y], 0, fn(a, b) { a + b })\n}\n")
	counter(t, "fn f(x Int, y Int) Int\n  requires x > 0 && x < 100 && y > 0 && y < 100\n  ensures result == x + y + 1\n{\n  fold([x, y], 0, fn(a, b) { a + b })\n}\n", "")
}

// The accumulator an overflow is asked of is the one the fold has reached, not
// any number: a sum of large numbers overflows, a sum of small ones does not.
func TestFoldOverflowUsesTheAccumulatorReached(t *testing.T) {
	t.Parallel()
	counter(t, "fn f(xs List[Int]) Int\n  ensures result == result\n{\n  fold(xs, 0, fn(a, x) { a + x })\n}\n", "")
	proves(t, "fn f(xs List[Int]) Int\n  requires len(xs) < 3\n  ensures result == result\n{\n  fold(xs, 0, fn(a, x) { if x > 0 && x < 10 { a + x } else { a } })\n}\n")
}

func TestAFunctionParameterAndANamedFunctionAreApplied(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(xs List[Int], g fn(Int) Int) List[Int]\n  ensures len(result) == len(xs)\n{\n  map(xs, g)\n}\n")
	proves(t, "fn inc(x Int) Int\n  requires x < 100\n  ensures result == x + 1\n{\n  x + 1\n}\n\nfn f(x Int) Int\n  requires x < 50\n  ensures result == 2\n{\n  len(map([x, x], inc))\n}\n")
}

func TestAPipedBuiltin(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(xs List[Int]) List[Int]\n  ensures len(result) <= len(xs)\n{\n  xs |> filter(fn(x) { x > 0 })\n}\n")
}

func TestNestedBuiltinsAndCapturedValues(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(xs List[Int], k Int) List[Int]\n  requires k > 0 && k < 10\n  ensures len(result) <= len(xs)\n{\n  xs |> filter(fn(x) { x > k }) |> map(fn(x) { x })\n}\n")
	proves(t, "fn f(xs List[List[Int]]) List[Int]\n  ensures len(result) == len(xs)\n{\n  map(xs, fn(ys) { len(ys) })\n}\n")
}

// A list of Floats or of dicts is refused as a type, so map does not make one:
// the solver's = on it would say a list holding NaN equals itself.
func TestMapDoesNotMakeAListOfFloatsOrDicts(t *testing.T) {
	t.Parallel()
	refused(t, "fn f(xs List[Int]) Bool\n  ensures result\n{\n  ys := map(xs, fn(x) { 0.0 / 0.0 })\n  ys == ys\n}\n", "returns a Float or a dict")
	refused(t, "fn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  ds := map(xs, fn(x) { {\"a\": x} })\n  1\n}\n", "returns a Float or a dict")
}
