package rttesting

import (
	"bytes"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// helped is a record whose clause calls a helper that has a requires of its
// own, x != 12345, divides by x - 777, and refuses x = -1 itself.
func helped(name string) TypeDecl {
	return TypeDecl{
		Name: name, Type: name,
		Fields: []Field{{Name: "x", Type: "int"}},
		Check: func(v rt.Value) {
			switch v.(*rt.Struct).Fields["x"].(*rt.Int).Val {
			case 12345:
				rt.Violated(rt.KindRequires, "helper", "x != 12345", "p.wsk:1:1")
			case 777:
				rt.Defectf("division by zero")
			case -1:
				rt.Violated(rt.KindRequires, name, "x != -1", "p.wsk:1:1")
			}
		},
	}
}

func boxed(typ string, x int64) rt.Value {
	return rt.NewStruct(typ, []string{"x"}, rt.NewInt(x))
}

// What a helper of a type's clause stops on is a failure of the program, not
// the type refusing the input, whether the record is the input or inside it.
func TestAHelperFailureInAClauseIsNotARefusal(t *testing.T) {
	t.Parallel()
	Declare(helped("HelpedSolved"),
		TypeDecl{Name: "HelpedOuter", Type: "HelpedOuter", Fields: []Field{{Name: "in", Type: "HelpedSolved"}}},
		TypeDecl{Name: "HelpedMaybe", Type: "HelpedMaybe", Variants: []Variant{
			{Name: "HelpedNone"},
			{Name: "HelpedSome", Fields: []Field{{Name: "value", Type: "HelpedSolved"}}},
		}})
	fn := func(...rt.Value) rt.Value { return rt.NewUnit() }
	for _, x := range []int64{12345, 777} {
		in := boxed("HelpedSolved", x)
		cases := map[string]rt.Value{
			"HelpedSolved":       in,
			"HelpedOuter":        rt.NewStruct("HelpedOuter", []string{"in"}, in),
			"list[HelpedSolved]": rt.NewList(in),
			"dict[HelpedSolved]": rt.NewMap(map[string]rt.Value{"k": in}),
			"HelpedMaybe":        rt.NewVariant("HelpedMaybe", "HelpedSome", []string{"value"}, in),
		}
		for typ, v := range cases {
			trial := TrialContract("f", []string{"v"}, []string{typ}, fn, 1, 1, Solved(v))
			if trial.Outcome != TrialError {
				t.Errorf("x = %d in %s: outcome %s, want %s", x, typ, trial.Outcome, TrialError)
			}
		}
	}

	// The type's own clause still refuses an input the solver found.
	trial := TrialContract("f", []string{"v"}, []string{"HelpedSolved"}, fn, 1, 1, Solved(boxed("HelpedSolved", -1)))
	if trial.Outcome != TrialPassed || trial.Solved != 0 {
		t.Errorf("a refused input: outcome %s with %d solved", trial.Outcome, trial.Solved)
	}
}

// Not parallel: serveCalls uses the package's markers.
func TestServeCallsTellsAHelperFailureFromARefusal(t *testing.T) {
	Declare(helped("HelpedCall"),
		TypeDecl{Name: "HelpedCallOuter", Type: "HelpedCallOuter", Fields: []Field{{Name: "in", Type: "HelpedCall"}}})
	fn := func(...rt.Value) rt.Value { return rt.NewInt(0) }
	var out strings.Builder
	serveCalls(strings.NewReader("f\t{-1}\nf\t{12345}\nf\t{777}\ng\t{{-1}}\ng\t{{12345}}\nh\t[{12345}]\n"), &out, []CallTarget{
		{Name: "f", Params: []string{"r"}, TypeNames: []string{"HelpedCall"}, Fn: fn},
		{Name: "g", Params: []string{"r"}, TypeNames: []string{"HelpedCallOuter"}, Fn: fn},
		{Name: "h", Params: []string{"r"}, TypeNames: []string{"list[HelpedCall]"}, Fn: fn},
	})
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	want := []string{CallRefused, CallContract, CallDefect + "\tdivByZero", CallRefused, CallContract, CallContract}
	if len(lines) != len(want) {
		t.Fatalf("answered %q", out.String())
	}
	for i, w := range want {
		if !strings.HasPrefix(lines[i], CallMark+"\t"+w) {
			t.Errorf("answer %d is %q, want %q", i, lines[i], w)
		}
	}
}

// inverse is a record whose clause is 10 / x >= 0, which stops on x = 0.
func inverse(name string) TypeDecl {
	return TypeDecl{
		Name: name, Type: name,
		Fields: []Field{{Name: "x", Type: "int"}},
		Check: func(v rt.Value) {
			x := v.(*rt.Struct).Fields["x"].(*rt.Int).Val
			if x == 0 {
				rt.Defectf("division by zero")
			}
			if 10/x < 0 {
				rt.Violated(rt.KindRequires, name, "10 / x >= 0", "p.wsk:1:1")
			}
		},
	}
}

// A clause that stops on a value met while shrinking does not take the place
// of the failure being shrunk.
// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestAClauseDefectWhileShrinkingKeepsTheFailure(t *testing.T) {
	Declare(inverse("Inverse"),
		TypeDecl{Name: "InverseOuter", Type: "InverseOuter", Fields: []Field{{Name: "in", Type: "Inverse"}}})
	prevOut, prevResults := output, results
	defer func() { output, results = prevOut, prevResults }()

	bad := func(...rt.Value) rt.Value { return &rt.Failure{Message: "error: bad"} }
	in := boxed("Inverse", 2)
	cases := map[string]rt.Value{
		"Inverse":       in,
		"InverseOuter":  rt.NewStruct("InverseOuter", []string{"in"}, in),
		"list[Inverse]": rt.NewList(in),
		"dict[Inverse]": rt.NewMap(map[string]rt.Value{"k": in}),
	}
	for typ, v := range cases {
		var buf bytes.Buffer
		output = &buf
		runProp("prop_r", []string{"r"}, []string{typ}, [][]rt.Value{{v}}, bad, 7, 1)
		got := buf.String()
		for _, want := range []string{"FAIL: prop_r - falsified by an example", "error: bad", "seed: 7"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: the report %q does not say %q", typ, got, want)
			}
		}
	}

	// One met while an input is generated is still reported: the first value
	// drawn has x = 0.
	var buf bytes.Buffer
	output = &buf
	runProp("prop_r", []string{"r"}, []string{"Inverse"}, nil, bad, 7, 1)
	for _, want := range []string{"an input could not be made", "division by zero", "seed: 7"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("the report %q does not say %q", buf.String(), want)
		}
	}

	// A contract's trial shrinks the same way.
	trial := TrialContract("f", []string{"r"}, []string{"Inverse"}, bad, 1, 1, Solved(in))
	if trial.Outcome != TrialFailed || trial.Seed != 1 {
		t.Errorf("outcome %s: %s", trial.Outcome, trial.Message)
	}
}
