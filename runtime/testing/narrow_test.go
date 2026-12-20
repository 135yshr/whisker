package rttesting_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// twoClauses refuses x at its first clause, x > -1000, when it is far below
// 0, which a quarter of the inputs are, and at its second, x % 1000 == 7,
// nearly all of the rest.
func twoClauses(args ...rt.Value) rt.Value {
	n, _ := rt.TryAsInt(args[0])
	if n <= -1000 {
		rt.Violated(rt.KindRequires, "f", "x > -1000", "t.wsk:1:1", "x", args[0])
	}
	if n%1000 != 7 {
		rt.Violated(rt.KindRequires, "f", "x % 1000 == 7", "t.wsk:1:1", "x", args[0])
	}
	return args[0]
}

// A skip names the requires clause that refused the most inputs, so that the
// reader knows which one to look at.
func TestTrialContractSkipNamesTheClauseThatRefusedMost(t *testing.T) {
	setup(t)
	got := rttesting.TrialContract("f", []string{"x"}, []string{"int"}, twoClauses, 7, 100)
	if got.Outcome != rttesting.TrialSkipped {
		t.Fatalf("got %+v", got)
	}
	if !strings.Contains(got.Message, "; most were refused by requires x % 1000 == 7") {
		t.Errorf("message %q", got.Message)
	}
}
