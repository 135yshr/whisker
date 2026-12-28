package main

import (
	"fmt"
	"slices"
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
