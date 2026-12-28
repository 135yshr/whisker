package verify_test

import (
	"strings"
	"testing"
)

// parMap answers what map answers, so verify reads it as map: its length is
// the list's, and a wrong length is a counterexample.
func TestParMapKeepsTheLength(t *testing.T) {
	t.Parallel()
	proves(t, "fn f(xs List[Int]) List[Int]\n  ensures len(result) == len(xs)\n{\n  parMap(xs, fn(x) { x * 1 })\n}\n")
	counter(t, "fn f(xs List[Int]) List[Int]\n  ensures len(result) == len(xs) + 1\n{\n  parMap(xs, fn(x) { x * 1 })\n}\n", "")
	proves(t, "fn f(xs List[Int]) List[Int]\n  ensures len(result) == len(xs)\n{\n  xs |> parMap(fn(x) { x * 1 })\n}\n")
}

// A defect of the function given to parMap is found for the element that has
// it, as for map.
func TestParMapObligationsAreCheckedForEveryElement(t *testing.T) {
	t.Parallel()
	rep := counter(t, "fn f(xs List[Int]) List[Int]\n  ensures len(result) == len(xs)\n{\n  parMap(xs, fn(x) { 100 / x })\n}\n", "")
	if !strings.Contains(rep.Violates, "x") || !strings.Contains(rep.Violates, "zero") {
		t.Errorf("violates %q, want the division by zero", rep.Violates)
	}
}

// parMap is refused where map is, and the reason names parMap.
func TestParMapDoesNotMakeAListOfFloatsOrDicts(t *testing.T) {
	t.Parallel()
	refused(t, "fn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  ys := parMap(xs, fn(x) { 0.5 })\n  1\n}\n", "the function given to parMap returns a Float or a dict")
	refused(t, "fn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  ds := parMap(xs, fn(x) { {\"a\": x} })\n  1\n}\n", "the function given to parMap returns a Float or a dict")
}

// The builtins verify cannot look through are reported with the list of
// those it can, which names parMap.
func TestTheSupportedBuiltinsNameParMap(t *testing.T) {
	t.Parallel()
	refused(t, "fn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  len(reverse(xs))\n}\n", "slice, append, map, parMap, filter and fold are supported")
}
