package rttesting

import (
	"math"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
	"github.com/135yshr/whisker/runtime/steps"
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

// The inputs are run again though the trial made all of its steps, and one that
// then does not end is not the same.
func TestTrialThatMadeItsStepsRunsAgain(t *testing.T) {
	withNamed(t, `{}`)
	calls := 0
	turn := func(n int) {
		for range n {
			steps.Step()
		}
	}
	for name, c := range map[string]struct {
		fn   func(args ...rt.Value) rt.Value
		want string
	}{
		"the same":      {func(...rt.Value) rt.Value { turn(TrialSteps / 100); return rt.NewInt(1) }, ""},
		"another":       {func(...rt.Value) rt.Value { calls++; turn(TrialSteps / 100); return rt.NewInt(int64(calls / 101)) }, "0, and then 1"},
		"one no longer": {func(...rt.Value) rt.Value { calls++; turn(TrialSteps / 100 * (1 + calls/101*9)); return rt.NewInt(1) }, "1, and then no end"},
	} {
		calls = 0
		got := trialContract("f", []string{"n"}, []string{"int"}, c.fn, 1, 10_000, trialMode{}, &budget{left: TrialSteps}, nil)
		if c.want == "" && (got.Outcome != TrialPassed || got.Cases < 100) || c.want != "" && (got.Outcome != TrialSkipped || !strings.Contains(got.Message, c.want)) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// kept is held whole from Go: it has a method and no field that is read.
type kept struct{ hidden int }

func (k kept) String() string { return "kept" }

// What a held value keeps to itself is compared too, whatever its text says,
// and as it was when the function gave it.
func TestTrialSeesAHeldValueThatChangesBetweenCalls(t *testing.T) {
	withNamed(t, `{}`)
	rt.ShownByString("github.com/135yshr/whisker/runtime/testing.kept")
	calls, one := 0, &kept{}
	for name, c := range map[string]struct {
		fn   func() any
		same bool
	}{
		"another each time":      {func() any { calls++; return kept{hidden: calls} }, false},
		"in a list":              {func() any { calls++; return []any{1, kept{hidden: calls}} }, false},
		"one that is changed":    {func() any { one.hidden++; return one }, false},
		"the same each time":     {func() any { return kept{hidden: 1} }, true},
		"a number that is not":   {func() any { return struct{ F any }{math.NaN()} }, true},
		"a function, not looked": {func() any { return func() {} }, true},
	} {
		fn := func(...rt.Value) rt.Value { return rt.FromGo(c.fn()) }
		got := TrialContract("f", nil, nil, fn, 1, 200)
		if c.same != (got.Outcome == TrialPassed) || !c.same && !strings.Contains(got.Message, "it does not give the same each time") {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
