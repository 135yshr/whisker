package verify_test

import (
	"fmt"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// foldOf is a function that folds xs from init with the function (a, x) step,
// and promises ensures of it.
func foldOf(clauses, init, step string) string {
	return fmt.Sprintf("fn f(xs List[Int]) Int\n  %s\n{\n  fold(xs, %s, fn(a, x) { %s })\n}\n", clauses, init, step)
}

const larger = "if x > a { x } else { a }"

func TestAFoldIsShownByInduction(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"largest":        foldOf("ensures result >= 0", "0", larger),
		"flag":           foldOf("ensures result >= 0 && result <= 1", "0", "if x > 0 { 1 } else { a }"),
		"capped":         foldOf("ensures result >= 0\n  ensures result <= 10", "0", "if a < 10 { a + 1 } else { a }"),
		"count":          foldOf("ensures result == len(xs)", "0", "a + 1"),
		"count some":     foldOf("ensures result >= 0", "0", "if x > 0 { a + 1 } else { a }"),
		"bounded sum":    foldOf("requires len(xs) <= 1000\n  ensures result >= 0\n  ensures result <= 10 * len(xs)", "0", "if x > 0 && x <= 10 { a + x } else { a }"),
		"clause helps":   foldOf("ensures result != 5\n  ensures result <= 3", "0", "if a == 3 { a } else { a + 1 }"),
		"named":          "fn g(a Int, b Int) Int\n  ensures result >= a && result >= b\n{\n  if a > b { a } else { b }\n}\n\nfn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  fold(xs, 0, g)\n}\n",
		"rest":           "fn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  match xs {\n    [] => 0,\n    [x, ..rest] => if x < 0 { 0 } else { fold(rest, x, fn(a, x) { " + larger + " }) },\n  }\n}\n",
		"of a filter":    "fn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  xs |> filter(fn(x) { x > 3 }) |> map(fn(x) { x / 2 }) |> fold(0, fn(a, x) { " + larger + " })\n}\n",
		"from a fold":    "fn f(xs List[Int], ys List[Int]) Int\n  ensures result >= 0\n{\n  fold(ys, fold(xs, 0, fn(a, x) { " + larger + " }), fn(a, x) { " + larger + " })\n}\n",
		"divides by it":  "fn f(xs List[Int]) Int\n  ensures result <= 100\n{\n  100 / fold(xs, 1, fn(a, x) { " + larger + " })\n}\n",
		"meets requires": "fn g(n Int) Int\n  requires n >= 0\n  ensures result >= 0\n{\n  n\n}\n\nfn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  g(fold(xs, 0, fn(a, x) { " + larger + " }))\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			proves(t, src)
		})
	}
}

func TestAFilterAndAMapAreShownByInduction(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"append":     "fn f(xs List[Int], y Int) List[Int]\n  ensures filter(result, fn(x) { x != y }) == result\n{\n  filter(append(xs, y), fn(x) { x != y })\n}\n",
		"none left":  "fn f(xs List[Int]) List[Int]\n  ensures len(filter(result, fn(x) { x <= 0 })) == 0\n{\n  filter(xs, fn(x) { x > 0 })\n}\n",
		"all kept":   "fn f(xs List[Int]) List[Int]\n  ensures filter(result, fn(x) { x > 0 }) == result\n{\n  filter(xs, fn(x) { x > 0 })\n}\n",
		"map":        "fn f(xs List[Int]) List[Int]\n  ensures len(filter(result, fn(x) { x < 0 })) == 0\n{\n  map(xs, fn(x) { if x < 0 { 0 } else { x } })\n}\n",
		"with input": "fn f(xs List[Int], k Int) List[Int]\n  requires k > 0\n  ensures len(filter(result, fn(x) { x == 0 })) == 0\n{\n  filter(xs, fn(x) { x >= k })\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			proves(t, src)
		})
	}
}

// A contract that is nearly right is never proved: each has an input that
// breaks it.
func TestNoInductionShowsAContractThatIsWrong(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		// It holds of every accumulator but the one the fold starts from.
		"start": foldOf("ensures result >= 1", "0", larger),
		// It holds of the start, and only the last step breaks it.
		"last step": foldOf("ensures result < 6", "0", "if a == 5 { 6 } else { a + 1 }"),
		// It is kept only of an accumulator no more than 8.
		"bound":      foldOf("ensures result <= 9", "0", "if a < 10 { a + 1 } else { a }"),
		"off by one": foldOf("ensures result < len(xs)", "0", "a + 1"),
		"last":       foldOf("ensures result >= 0", "0", "x"),
		// The requires is of xs, not of the lists an induction goes through.
		"requires of the list": foldOf("requires len(xs) > 0\n  ensures result == 0", "0", "1"),
		"filter of some":       "fn f(xs List[Int]) List[Int]\n  requires len(xs) > 0\n  ensures len(result) == 0\n{\n  filter(xs, fn(x) { x > 0 })\n}\n",
		"filter":               "fn f(xs List[Int]) List[Int]\n  ensures len(filter(result, fn(x) { x <= 1 })) == 0\n{\n  filter(xs, fn(x) { x > 0 })\n}\n",
		"map":                  "fn f(xs List[Int]) List[Int]\n  ensures len(filter(result, fn(x) { x <= 0 })) == 0\n{\n  map(xs, fn(x) { if x < 0 { 0 } else { x } })\n}\n",
		// The sum wraps around, so it is the overflow that breaks.
		"overflow":          foldOf("ensures result >= 0", "0", "if x > 0 { a + x } else { a }"),
		"overflow of one":   foldOf("ensures result >= 0", "9223372036854775800", "a + 1"),
		"breaks a requires": "fn g(n Int) Int\n  requires n >= 0\n  ensures result >= 0\n{\n  n\n}\n\nfn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  g(fold(xs, 0, fn(a, x) { if x > a { x } else { a - 1 } }))\n}\n",
		// Two folds alike but for the start: what is shown of one is not said
		// of the other.
		"two folds": "fn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  high := fold(xs, 0, fn(a, x) { " + larger + " })\n  if high > 0 { high } else { fold(xs, -1, fn(a, x) { " + larger + " }) }\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := solveWith(t, mustTranslate(t, src, "f")); rep.Status == verify.Proved {
				t.Errorf("proved, but it is wrong:\n%s", src)
			}
		})
	}
}
