package rttesting

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// A function that keeps something between calls does not pass, though no input
// broke its contract when it was tried.
func TestTrialOfAFunctionThatChangesBetweenCalls(t *testing.T) {
	withNamed(t, `{}`)
	calls := 0
	for name, c := range map[string]struct {
		types []string
		fn    func(args ...rt.Value) rt.Value
		want  string
	}{
		"no input, a result that changes": {nil, func(...rt.Value) rt.Value { calls++; return rt.NewInt(int64(calls)) }, "it does not give the same each time: 1, and then 2, so"},
		"no input, a contract that breaks": {nil, func(...rt.Value) rt.Value {
			calls++
			if calls > 50 {
				rt.Defectf("broken")
			}
			return rt.NewInt(0)
		}, "0, and then what breaks its contract, so"},
		"an input":        {[]string{"int"}, func(args ...rt.Value) rt.Value { calls++; return rt.NewInt(int64(calls)) }, " on n = "},
		"always the same": {[]string{"int"}, func(args ...rt.Value) rt.Value { return args[0] }, ""},
		"not a number":    {[]string{"float"}, func(args ...rt.Value) rt.Value { return args[0] }, ""},
	} {
		calls = 0
		got := TrialContract("f", []string{"n"}[:len(c.types)], c.types, c.fn, 1, 200)
		if c.want == "" && got.Outcome != TrialPassed || c.want != "" && (got.Outcome != TrialSkipped || !strings.Contains(got.Message, c.want)) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
