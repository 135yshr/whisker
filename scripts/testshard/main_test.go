package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestEveryTestIsInExactlyOneShare(t *testing.T) {
	t.Parallel()
	var tests []test
	weights := map[test]float64{}
	for i := range 100 {
		x := test{fmt.Sprintf("p%d", i%3), fmt.Sprintf("Test%d", i)}
		tests = append(tests, x)
		if i%4 == 0 {
			weights[x] = float64(i)
		}
	}
	for _, n := range []int{1, 3, 14, 101} {
		var got []test
		for _, share := range deal(tests, weights, n) {
			got = append(got, share...)
		}
		if len(got) != len(tests) {
			t.Fatalf("%d shares hold %d tests of %d", n, len(got), len(tests))
		}
		for _, x := range tests {
			if !slices.Contains(got, x) {
				t.Errorf("%d shares leave %v out", n, x)
			}
		}
	}
}

func TestTheSharesDoNotDependOnTheOrderOfTheList(t *testing.T) {
	t.Parallel()
	tests := []test{{"p", "TestA"}, {"p", "TestB"}, {"q", "TestA"}, {"q", "TestC"}}
	backwards := slices.Clone(tests)
	slices.Reverse(backwards)
	weights := map[test]float64{{"q", "TestC"}: 9}
	if a, b := fmt.Sprint(deal(tests, weights, 3)), fmt.Sprint(deal(backwards, weights, 3)); a != b {
		t.Errorf("%s, and %s from the list backwards", a, b)
	}
}

func TestASplitTestIsRunWholeAcrossTheShares(t *testing.T) {
	t.Parallel()
	weights := map[test]float64{{"p", "TestA/x"}: 50, {"p", "TestA/y"}: 40, {"p", "TestA"}: 1, {"p", "TestGone/z"}: 9}
	all := units([]test{{"p", "TestA"}, {"p", "TestB"}}, weights)
	if len(all) != 4 {
		t.Fatalf("units are %v", all)
	}
	for _, n := range []int{1, 2, 3} {
		// The subtests each run of TestA leaves out, and those it keeps to.
		var runs []string
		for _, share := range deal(all, weights, n) {
			for _, r := range plan(share, all) {
				runs = append(runs, strings.Join(r.args, " "))
			}
		}
		slices.Sort(runs)
		want := map[int][]string{
			1: {"-run ^(TestB)$", "-run ^TestA$"},
			2: {"-run ^(TestB)$", "-run ^TestA$ -skip ^TestA$/^(x)$", "-run ^TestA$/^(x)$"},
			3: {"-run ^(TestB)$", "-run ^TestA$ -skip ^TestA$/^(x|y)$", "-run ^TestA$/^(x)$", "-run ^TestA$/^(y)$"},
		}[n]
		if !slices.Equal(runs, want) {
			t.Errorf("%d shares run %q, not %q", n, runs, want)
		}
	}
}
