package rttesting_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// underTen breaks its ensures (result < 10) on every input from 10 up.
func underTen(args ...rt.Value) rt.Value {
	n, _ := rt.TryAsInt(args[0])
	if n >= 10 {
		rt.Violated(rt.KindEnsures, "g", "result < 10", "t.wsk:1:1", "result", args[0])
	}
	return args[0]
}

// A contract that breaks is reported with the smallest input found, which
// clause it broke, the whole message and the seed, for verify to show.
func TestTrialContractFailsWithTheShrunkInput(t *testing.T) {
	t.Parallel()
	got := rttesting.TrialContract("g", []string{"x"}, []string{"int"}, underTen, 7, 100)
	if got.Outcome != rttesting.TrialFailed || got.Args != "x = 10" || got.Breaks != "ensures result < 10" || got.Seed != 7 {
		t.Errorf("got %+v", got)
	}
	if !strings.Contains(got.Message, "contract violated: g ensures result < 10") {
		t.Errorf("message %q", got.Message)
	}
}

// A contract no input broke passes, with the number of inputs it was run on.
func TestTrialContractPassesWithTheCasesRun(t *testing.T) {
	t.Parallel()
	got := rttesting.TrialContract("f", []string{"x"}, []string{"int"}, func(args ...rt.Value) rt.Value { return args[0] }, 7, 30)
	if got.Outcome != rttesting.TrialPassed || got.Cases != 30 || got.Args != "" {
		t.Errorf("got %+v", got)
	}
}

// When nearly every input breaks the function's own requires, the contract
// was not tried: it is skipped, saying how few inputs were left.
func TestTrialContractIsSkippedWhenTheRequiresRefusesNearlyAll(t *testing.T) {
	t.Parallel()
	got := rttesting.TrialContract("f", []string{"x"}, []string{"int"}, func(args ...rt.Value) rt.Value {
		if n, _ := rt.TryAsInt(args[0]); n != 12345 {
			rt.Violated(rt.KindRequires, "f", "x == 12345", "", "x", args[0])
		}
		return args[0]
	}, 7, 100)
	if got.Outcome != rttesting.TrialSkipped || got.Cases != 0 || got.Attempts != 1000 {
		t.Errorf("got %+v", got)
	}
}

// recur requires x >= 0 and, given 0, calls itself on -1: what breaks is not
// its refusal of the input it was given but a call it made.
func recur(args ...rt.Value) rt.Value {
	n, _ := rt.TryAsInt(args[0])
	if n < 0 {
		rt.Violated(rt.KindRequires, "f", "x >= 0", "t.wsk:1:1", "x", args[0])
	}
	if n == 0 {
		return recur(rt.NewInt(-1))
	}
	return args[0]
}

// Only the function refusing the input it was given drops the input: its own
// requires broken by a call it makes, on itself, is a counterexample.
func TestTrialContractKeepsARequiresBrokenByARecursiveCall(t *testing.T) {
	t.Parallel()
	got := rttesting.TrialContract("f", []string{"x"}, []string{"int"}, recur, 7, 100)
	if got.Outcome != rttesting.TrialFailed || got.Args != "x = 0" || got.Breaks != "contract violated: f requires x >= 0" {
		t.Errorf("got %+v", got)
	}
}

// A list given and a list a call makes are told apart by what they hold, not
// by how they print: [] and [""] print alike.
func TestTrialContractTellsListsApartByWhatTheyHold(t *testing.T) {
	t.Parallel()
	var f func(args ...rt.Value) rt.Value
	f = func(args ...rt.Value) rt.Value {
		xs := args[0].(*rt.List)
		if len(xs.Items) != 0 {
			rt.Violated(rt.KindRequires, "f", "len(xs) == 0", "t.wsk:1:1", "xs", args[0])
		}
		return f(rt.NewList(rt.NewString("")))
	}
	got := rttesting.TrialContract("f", []string{"xs"}, []string{"list[string]"}, f, 7, 100)
	if got.Outcome != rttesting.TrialFailed || got.Args != "xs = []" {
		t.Errorf("got %+v", got)
	}
}

// What breaks in a function it calls is named with the whole message: it is
// not a clause of the function tried.
func TestTrialContractNamesAnotherFunctionsRequires(t *testing.T) {
	t.Parallel()
	got := rttesting.TrialContract("f", []string{"x"}, []string{"int"}, func(args ...rt.Value) rt.Value {
		rt.Violated(rt.KindRequires, "helper", "x > 0", "t.wsk:2:2", "x", args[0])
		return args[0]
	}, 7, 100)
	if got.Outcome != rttesting.TrialFailed || got.Breaks != "contract violated: helper requires x > 0" {
		t.Errorf("got %+v", got)
	}
}

// verify's trial takes what the functions it calls promise on trust, as its
// proof does: an input on which a callee breaks its ensures is dropped, not
// counted, like one the function refuses, and the callee answers for it.
// Not parallel: writes the package's shared output, and TryContract and ContractProp read WHISKER_PROP_* from the process environment.
func TestTryContractDropsInputsOnWhichACalleeBreaksItsEnsures(t *testing.T) {
	out, _ := setup(t)
	t.Setenv(rttesting.EnvPropSeed, "7")
	t.Setenv(rttesting.EnvPropCount, "40")
	rttesting.TryContract("f", []string{"x"}, []string{"int"}, func(args ...rt.Value) rt.Value {
		if n, _ := rt.TryAsInt(args[0]); n < 0 {
			rt.Violated(rt.KindEnsures, "helper", "result >= 0", "t.wsk:2:2", "result", args[0])
		}
		return args[0]
	})
	got := readTrial(t, out.String())
	if got.Outcome != rttesting.TrialPassed || got.Cases != 40 || got.Attempts <= 40 {
		t.Errorf("got %+v", got)
	}
}

// When a callee breaks its ensures on nearly every input, the contract was
// not tried, and the reason says so.
// Not parallel: writes the package's shared output, and TryContract and ContractProp read WHISKER_PROP_* from the process environment.
func TestTryContractIsSkippedWhenCalleesBreakTheirEnsuresOnNearlyAll(t *testing.T) {
	out, _ := setup(t)
	t.Setenv(rttesting.EnvPropSeed, "7")
	rttesting.TryContract("f", []string{"x"}, []string{"int"}, func(args ...rt.Value) rt.Value {
		rt.Violated(rt.KindEnsures, "helper", "false", "t.wsk:2:2")
		return args[0]
	})
	got := readTrial(t, out.String())
	if got.Outcome != rttesting.TrialSkipped || !strings.Contains(got.Message, "kept the ensures of the functions it calls") {
		t.Errorf("got %+v", got)
	}
}

// With WHISKER_TRIAL_FUNC set, a program that tries several contracts tries
// only that one, so that each runs in a process of its own.
// Not parallel: writes the package's shared output, and TryContract and ContractProp read WHISKER_PROP_* from the process environment.
func TestTryContractTriesOnlyTheFunctionNamed(t *testing.T) {
	out, _ := setup(t)
	t.Setenv(rttesting.EnvTrialFunc, "g")
	rttesting.TryContract("f", []string{"x"}, []string{"int"}, func(args ...rt.Value) rt.Value { return args[0] })
	if out.Len() != 0 {
		t.Errorf("f was tried: %q", out.String())
	}
	rttesting.TryContract("g", []string{"x"}, []string{"int"}, underTen)
	if got := readTrial(t, out.String()); got.Func != "g" {
		t.Errorf("got %+v", got)
	}
}

// readTrial reads the one line TryContract printed.
func readTrial(t *testing.T, out string) rttesting.ContractTrial {
	t.Helper()
	line, ok := strings.CutPrefix(strings.TrimSuffix(out, "\n"), rttesting.TrialMark)
	if !ok || strings.Contains(line, "\n") {
		t.Fatalf("output %q", out)
	}
	var got rttesting.ContractTrial
	if err := json.Unmarshal([]byte(line), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// TryContract prints the trial as one line, the mark and then JSON, with the
// seed and the number of inputs read from the environment as a prop_ does.
// Not parallel: writes the package's shared output, and TryContract and ContractProp read WHISKER_PROP_* from the process environment.
func TestTryContractPrintsOneMarkedLine(t *testing.T) {
	out, _ := setup(t)
	t.Setenv(rttesting.EnvPropSeed, "7")
	t.Setenv(rttesting.EnvPropCount, "40")
	rttesting.TryContract("g", []string{"x"}, []string{"int"}, underTen)
	line, ok := strings.CutPrefix(strings.TrimSuffix(out.String(), "\n"), rttesting.TrialMark)
	if !ok || strings.Contains(line, "\n") {
		t.Fatalf("output %q", out.String())
	}
	var got rttesting.ContractTrial
	if err := json.Unmarshal([]byte(line), &got); err != nil {
		t.Fatal(err)
	}
	if got.Func != "g" || got.Outcome != rttesting.TrialFailed || got.Args != "x = 10" || got.Seed != 7 {
		t.Errorf("got %+v", got)
	}
}

// With WHISKER_TRIAL_COUNT set, a trial goes on after a break, counts what
// broke the contract apart from what stopped, and keeps the first of each.
// Not parallel: writes the package's shared output, and TryContract reads WHISKER_PROP_* from the process environment.
func TestTryContractCountsEveryBreak(t *testing.T) {
	out, _ := setup(t)
	t.Setenv(rttesting.EnvTrialCount, "100")
	t.Setenv(rttesting.EnvPropSeed, "7")
	t.Setenv(rttesting.EnvPropCount, "400")
	rttesting.TryContract("g", []string{"x"}, []string{"int"}, func(args ...rt.Value) rt.Value {
		n, _ := rt.TryAsInt(args[0])
		if n < 0 {
			rt.Violated(rt.KindEnsures, "g", "result >= 0", "t.wsk:1:1", "result", args[0])
		}
		if n > 50 {
			panic("too large")
		}
		return args[0]
	})
	got := readTrial(t, out.String())
	if got.Outcome != rttesting.TrialFailed || got.Cases != 400 || got.Broken == 0 || got.Stops == 0 || got.Broken+got.Stops >= got.Cases {
		t.Errorf("got %+v", got)
	}
	if len(got.Examples) != 1 || got.Examples[0].Args != "x = -1" || got.Examples[0].Gives != "-1" || got.Shapes != 1 || got.Examples[0].Of != got.Grouped {
		t.Errorf("the broken inputs, grouped: %+v", got)
	}
	if got.Stop == nil || got.Stop.Args != "x = 51" {
		t.Errorf("the first stop, made small: %+v", got.Stop)
	}
}
