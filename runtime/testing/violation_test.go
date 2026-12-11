package rttesting_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// breaks is a function that breaks fn's beg, as a generated contract check does.
func breaks(fn, clause string, kv ...any) *rt.Func {
	return rt.NewFunc(fn, func(...rt.Value) rt.Value {
		rt.Violated(rt.KindBeg, fn, clause, "t.wsk:1:1", kv...)
		return rt.NewUnit()
	})
}

func TestAssertViolatesPassesWhenAContractBreaksAndReturnsTheReport(t *testing.T) {
	setup(t)
	v := rttesting.AssertViolates(breaks("clamp", "lo <= hi", "lo", rt.NewInt(5), "hi", rt.NewInt(2)))
	k, ok := v.(*rt.Struct)
	if !ok {
		t.Fatalf("got %T (%v), want the report", v, v)
	}
	if got := k.Fields["clause"].(*rt.String).Val; got != "lo <= hi" {
		t.Errorf("clause = %q", got)
	}
}

func TestAssertViolatesFailsWhenTheFunctionRunsToTheEnd(t *testing.T) {
	setup(t)
	v := failing(func() rt.Value {
		return rttesting.AssertViolates(rt.NewFunc("ok", func(...rt.Value) rt.Value { return rt.NewInt(1) }))
	})
	f, ok := v.(*rt.Failure)
	if !ok || !strings.Contains(f.Msg(), "ran to the end") {
		t.Errorf("got %v", v)
	}
}

func TestAssertViolatesFailsOnAnOrdinaryError(t *testing.T) {
	setup(t)
	for name, fn := range map[string]*rt.Func{
		"a returned furball": rt.NewFunc("e", func(...rt.Value) rt.Value { return &rt.Failure{Message: "Hiss! boom, nya~"} }),
	} {
		v := failing(func() rt.Value { return rttesting.AssertViolates(fn) })
		f, ok := v.(*rt.Failure)
		if !ok || !strings.Contains(f.Msg(), "failed with an error") {
			t.Errorf("%s: got %v", name, v)
		}
	}
}

// A test that ends at a broken contract fails, with the report; the next test
// runs.
func TestRunReportsAViolationAsAFailureAndGoesOn(t *testing.T) {
	out, code := setup(t)
	rttesting.Run(rt.NewString("test_a"), breaks("clamp", "lo <= hi", "lo", rt.NewInt(5)))
	rttesting.Run(rt.NewString("test_b"), rt.NewFunc("b", func(...rt.Value) rt.Value { return rt.NewUnit() }))
	rttesting.Report()

	got := out.String()
	for _, want := range []string{
		"FAIL: test_a - t.wsk:1:1: Yowl! clamp's beg was ignored: lo <= hi, nya~\n      lo = 5\n",
		"PASS: test_b",
		"1 passed, 1 failed",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if *code != 1 {
		t.Errorf("exit status %d, want 1 (tests failed)", *code)
	}
}

// The properties of a contract rely on seeing a violation: a requires the
// generated input does not meet is dropped without being counted, and an
// ensures that breaks falsifies the contract.
func TestContractPropDropsInputsThatBreakItsOwnRequires(t *testing.T) {
	out, _ := setup(t)
	t.Setenv(rttesting.EnvPropSeed, "7")
	rttesting.ContractProp("f", []string{"x"}, []string{"int"}, func(args ...rt.Value) rt.Value {
		n, _ := rt.TryAsInt(args[0])
		if n <= 0 {
			rt.Violated(rt.KindBeg, "f", "x > 0", "", "x", args[0])
		}
		return args[0]
	})
	if got := out.String(); !strings.Contains(got, "PASS: contract of f (100 cases)") {
		t.Errorf("got:\n%s", got)
	}
}

func TestContractPropFalsifiedByABrokenEnsures(t *testing.T) {
	out, _ := setup(t)
	t.Setenv(rttesting.EnvPropSeed, "7")
	rttesting.ContractProp("g", []string{"x"}, []string{"int"}, func(args ...rt.Value) rt.Value {
		n, _ := rt.TryAsInt(args[0])
		if n >= 10 {
			rt.Violated(rt.KindVow, "g", "prey < 10", "t.wsk:1:1", "prey", args[0])
		}
		return args[0]
	})
	got := out.String()
	for _, want := range []string{"FAIL: contract of g - falsified", "x = 10", "Yowl! g broke its vow: prey < 10"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// Another function's broken beg inside the one being tried is a real defect, not
// the function refusing its input.
func TestContractPropDoesNotDropAnotherFunctionsBeg(t *testing.T) {
	out, _ := setup(t)
	t.Setenv(rttesting.EnvPropSeed, "7")
	rttesting.ContractProp("f", []string{"x"}, []string{"int"}, func(args ...rt.Value) rt.Value {
		rt.Violated(rt.KindBeg, "helper", "x > 0", "t.wsk:2:2", "x", args[0])
		return args[0]
	})
	if got := out.String(); !strings.Contains(got, "FAIL: contract of f") {
		t.Errorf("got:\n%s", got)
	}
}

// The failure says its framing once: the error it quotes is given without its
// own opener and closer, in each dialect's voice.
func TestAssertViolatesFailureReadsCleanlyOnceInEachVoice(t *testing.T) {
	setup(t)
	fails := func(msg rt.Value) *rt.Func {
		return rt.NewFunc("e", func(...rt.Value) rt.Value { return msg })
	}
	for name, tt := range map[string]struct {
		fn   *rt.Func
		want string
	}{
		"a runtime error": {fails(&rt.Failure{Message: "Hiss! Division by zero, nya~"}),
			"Hiss! assertViolates expected the function to break a contract, but it failed with an error: Division by zero, nya~"},
	} {
		f, ok := failing(func() rt.Value { return rttesting.AssertViolates(tt.fn) }).(*rt.Failure)
		if !ok {
			t.Fatalf("%s: not a failure", name)
		}
		if got := f.String(); got != tt.want {
			t.Errorf("%s: meow says %q, want %q", name, got, tt.want)
		}
	}

	rt.UseWords(map[string]string{"Hiss!": "error:", "nya~": ""})
	t.Cleanup(func() { rt.UseWords(nil) })
	f, _ := failing(func() rt.Value {
		return rttesting.AssertViolates(fails(&rt.Failure{Message: "Hiss! Division by zero, nya~"}))
	}).(*rt.Failure)
	if want := "error: assertViolates expected the function to break a contract, but it failed with an error: Division by zero"; f.String() != want {
		t.Errorf("whisker says %q, want %q", f.String(), want)
	}
}
