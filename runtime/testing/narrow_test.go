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
	t.Parallel()
	got := rttesting.TrialContract("f", []string{"x"}, []string{"int"}, twoClauses, 7, 100)
	if got.Outcome != rttesting.TrialSkipped {
		t.Fatalf("got %+v", got)
	}
	if !strings.Contains(got.Message, "; most were refused by requires x % 1000 == 7") {
		t.Errorf("message %q", got.Message)
	}
}

// requiring makes a function that refuses, at the clause named, every input ok
// says no to, and records the inputs it took. Its parameters are a, b, ...
func requiring(clause string, ok func(args []rt.Value) bool, took *[][]rt.Value) func(args ...rt.Value) rt.Value {
	return func(args ...rt.Value) rt.Value {
		if !ok(args) {
			kv := []any{}
			for i, a := range args {
				kv = append(kv, string(rune('a'+i)), a)
			}
			rt.Violated(rt.KindRequires, "f", clause, "t.wsk:1:1", kv...)
		}
		*took = append(*took, append([]rt.Value(nil), args...))
		return args[0]
	}
}

func intOf(v rt.Value) int64 {
	n, _ := rt.TryAsInt(v)
	return n
}

// A bound on one parameter narrows its generator: no input is dropped, and
// one that no random draw would make is still tried.
func TestABoundNarrowsTheGenerator(t *testing.T) {
	t.Parallel()
	var took [][]rt.Value
	f := requiring("a == 12345", func(args []rt.Value) bool { return intOf(args[0]) == 12345 }, &took)
	got := rttesting.TrialContract("f", []string{"a"}, []string{"int"}, f, 7, 100,
		rttesting.Bound(0, "==", rt.NewInt(12345)))
	if got.Outcome != rttesting.TrialPassed || got.Cases != 100 || got.Attempts != 100 {
		t.Errorf("got %+v", got)
	}
}

// The edge values of a narrowed generator are those within its range, and its
// own ends: for n >= 0, 0, 1 and the largest Int come first.
func TestANarrowedGeneratorKeepsTheEdgesInItsRange(t *testing.T) {
	t.Parallel()
	var took [][]rt.Value
	f := requiring("a >= 0", func(args []rt.Value) bool { return intOf(args[0]) >= 0 }, &took)
	got := rttesting.TrialContract("f", []string{"a"}, []string{"int"}, f, 7, 100,
		rttesting.Bound(0, ">=", rt.NewInt(0)))
	if got.Outcome != rttesting.TrialPassed || got.Attempts != 100 {
		t.Fatalf("got %+v", got)
	}
	var first []int64
	for _, args := range took[:3] {
		first = append(first, intOf(args[0]))
	}
	if first[0] != 0 || first[1] != 1 || first[2] != 9223372036854775807 {
		t.Errorf("first inputs %v", first)
	}
}

// A strict bound and a bound of the other side make a range; the inputs all
// fall in it.
func TestBoundsOnBothSidesMakeARange(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		typeName string
		hints    []rttesting.Hint
		in       func(rt.Value) bool
	}{
		{"int", "int", []rttesting.Hint{rttesting.Bound(0, ">", rt.NewInt(-3)), rttesting.Bound(0, "<", rt.NewInt(10))},
			func(v rt.Value) bool { n := intOf(v); return n > -3 && n < 10 }},
		{"uint", "uint", []rttesting.Hint{rttesting.Bound(0, ">=", rt.NewUInt(5)), rttesting.Bound(0, "<=", rt.NewUInt(7))},
			func(v rt.Value) bool { n := v.(*rt.UInt).Val; return n >= 5 && n <= 7 }},
		{"float", "float", []rttesting.Hint{rttesting.Bound(0, ">", rt.NewFloat(0)), rttesting.Bound(0, "<=", rt.NewFloat(1))},
			func(v rt.Value) bool { x := v.(*rt.Float).Val; return x > 0 && x <= 1 }},
		{"float above", "float", []rttesting.Hint{rttesting.Bound(0, ">=", rt.NewFloat(1e6))},
			func(v rt.Value) bool { return v.(*rt.Float).Val >= 1e6 }},
		{"rune", "rune", []rttesting.Hint{rttesting.Bound(0, ">=", rt.NewRune('a')), rttesting.Bound(0, "<=", rt.NewRune('z'))},
			func(v rt.Value) bool { c := v.(*rt.Rune).Val; return c >= 'a' && c <= 'z' }},
		{"rune across the surrogates", "rune", []rttesting.Hint{rttesting.Bound(0, ">", rt.NewRune(0xD000)), rttesting.Bound(0, "<", rt.NewRune(0xE100))},
			func(v rt.Value) bool {
				c := v.(*rt.Rune).Val
				return c > 0xD000 && c < 0xE100 && rt.ValidRune(int64(c))
			}},
		{"length", "list[int]", []rttesting.Hint{rttesting.LenBound(0, ">", 5)},
			func(v rt.Value) bool { return len(v.(*rt.List).Items) > 5 }},
		{"length range", "list[string]", []rttesting.Hint{rttesting.LenBound(0, ">=", 2), rttesting.LenBound(0, "<", 4)},
			func(v rt.Value) bool { n := len(v.(*rt.List).Items); return n >= 2 && n < 4 }},
		{"long", "list", []rttesting.Hint{rttesting.LenBound(0, ">=", 30)},
			func(v rt.Value) bool { return len(v.(*rt.List).Items) >= 30 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var took [][]rt.Value
			f := requiring("a in range", func(args []rt.Value) bool { return tc.in(args[0]) }, &took)
			got := rttesting.TrialContract("f", []string{"a"}, []string{tc.typeName}, f, 7, 100, tc.hints...)
			if got.Outcome != rttesting.TrialPassed || got.Attempts != 100 {
				t.Errorf("got %+v", got)
			}
		})
	}
}

// An order between two parameters generates both, then orders them, within
// the bounds of each.
func TestAnOrderBetweenTwoParametersOrdersThem(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"<=", "<"} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			var took [][]rt.Value
			f := requiring("0 <= a && a "+op+" b && b < 100", func(args []rt.Value) bool {
				a, b := intOf(args[0]), intOf(args[1])
				ordered := a <= b
				if op == "<" {
					ordered = a < b
				}
				return a >= 0 && ordered && b < 100
			}, &took)
			got := rttesting.TrialContract("f", []string{"a", "b"}, []string{"int", "int"}, f, 7, 100,
				rttesting.Bound(0, ">=", rt.NewInt(0)), rttesting.Order(0, op, 1), rttesting.Bound(1, "<", rt.NewInt(100)))
			if got.Outcome != rttesting.TrialPassed || got.Attempts != 100 {
				t.Errorf("got %+v", got)
			}
		})
	}
}

// Moving one of two equal values apart for a strict order can put another
// order out of place: the orders are gone over again until all hold, and no
// input is refused for them.
func TestStrictOrdersHoldTogether(t *testing.T) {
	t.Parallel()
	var took [][]rt.Value
	f := requiring("0 <= a, b, c <= 3 && a < b && c < a", func(args []rt.Value) bool {
		a, b, c := intOf(args[0]), intOf(args[1]), intOf(args[2])
		for _, x := range []int64{a, b, c} {
			if x < 0 || x > 3 {
				return false
			}
		}
		return a < b && c < a
	}, &took)
	var hints []rttesting.Hint
	for i := range 3 {
		hints = append(hints, rttesting.Bound(i, ">=", rt.NewInt(0)), rttesting.Bound(i, "<=", rt.NewInt(3)))
	}
	hints = append(hints, rttesting.Order(0, "<", 1), rttesting.Order(2, "<", 0))
	got := rttesting.TrialContract("f", []string{"a", "b", "c"}, []string{"int", "int", "int"}, f, 7, 100, hints...)
	if got.Outcome != rttesting.TrialPassed || got.Attempts != 100 {
		t.Errorf("got %+v", got)
	}
}

// Shrinking stays within the narrowed range: it heads for the end nearest 0.
func TestShrinkingStaysWithinTheBound(t *testing.T) {
	t.Parallel()
	f := func(args ...rt.Value) rt.Value {
		if intOf(args[0]) < 10 {
			rt.Violated(rt.KindRequires, "f", "a >= 10", "t.wsk:1:1", "a", args[0])
		}
		if intOf(args[0]) >= 37 {
			rt.Violated(rt.KindEnsures, "f", "result < 37", "t.wsk:1:1", "result", args[0])
		}
		return args[0]
	}
	got := rttesting.TrialContract("f", []string{"a"}, []string{"int"}, f, 7, 100, rttesting.Bound(0, ">=", rt.NewInt(10)))
	if got.Outcome != rttesting.TrialFailed || got.Args != "a = 37" {
		t.Errorf("got %+v", got)
	}
}

// A bound that leaves nothing, or one on a type it does not fit, narrows
// nothing: the inputs are dropped as before.
func TestABoundThatDoesNotFitNarrowsNothing(t *testing.T) {
	t.Parallel()
	var took [][]rt.Value
	f := requiring("a > 5 && a < 5", func([]rt.Value) bool { return false }, &took)
	got := rttesting.TrialContract("f", []string{"a"}, []string{"int"}, f, 7, 100,
		rttesting.Bound(0, ">", rt.NewInt(5)), rttesting.Bound(0, "<", rt.NewInt(5)), rttesting.Bound(0, ">", rt.NewFloat(1)))
	if got.Outcome != rttesting.TrialSkipped {
		t.Errorf("got %+v", got)
	}
}

// The inputs the solver found are run first, and counted as cases of their
// own; one the function refuses after all is dropped like any other.
func TestSolvedInputsRunFirst(t *testing.T) {
	t.Parallel()
	var took [][]rt.Value
	f := requiring("a % 1000 == 7", func(args []rt.Value) bool { return intOf(args[0])%1000 == 7 }, &took)
	got := rttesting.TrialContract("f", []string{"a"}, []string{"int"}, f, 7, 2,
		rttesting.Solved(rt.NewInt(8)), rttesting.Solved(rt.NewInt(1007)), rttesting.Solved(rt.NewInt(2007)), rttesting.Solved(rt.NewInt(3007)))
	if got.Outcome != rttesting.TrialPassed || got.Cases != 2 || got.Solved != 2 || got.Attempts != 3 {
		t.Errorf("got %+v", got)
	}
	if len(took) != 2 || intOf(took[0][0]) != 1007 || intOf(took[1][0]) != 2007 {
		t.Errorf("took %v", took)
	}
}

// Solved inputs the function refuses do not use up the attempts the generated
// ones are given: with a count of 1, ten refused solved inputs still leave the
// generated inputs their ten tries.
func TestRefusedSolvedInputsLeaveTheGeneratedTheirAttempts(t *testing.T) {
	t.Parallel()
	var took [][]rt.Value
	f := requiring("a >= 0", func(args []rt.Value) bool { return intOf(args[0]) >= 0 }, &took)
	var solved []rttesting.Hint
	for i := range 10 {
		solved = append(solved, rttesting.Solved(rt.NewInt(int64(-1-i))))
	}
	got := rttesting.TrialContract("f", []string{"a"}, []string{"int"}, f, 7, 1, solved...)
	if got.Outcome != rttesting.TrialPassed || got.Cases != 1 || got.Solved != 0 {
		t.Errorf("got %+v", got)
	}
}

// A solved input that breaks the contract is shrunk, within the requires, as
// a generated one is.
func TestASolvedInputThatBreaksTheContractIsShrunk(t *testing.T) {
	t.Parallel()
	f := func(args ...rt.Value) rt.Value {
		if intOf(args[0]) < 10 {
			rt.Violated(rt.KindRequires, "f", "a >= 10", "t.wsk:1:1", "a", args[0])
		}
		if intOf(args[0]) == 1000 || intOf(args[0]) == 500 {
			rt.Violated(rt.KindEnsures, "f", "result != 1000", "t.wsk:1:1", "result", args[0])
		}
		return args[0]
	}
	got := rttesting.TrialContract("f", []string{"a"}, []string{"int"}, f, 7, 100, rttesting.Solved(rt.NewInt(1000)))
	if got.Outcome != rttesting.TrialFailed || got.Args != "a = 500" || got.Original != "a = 1000" || got.Cases != 1 {
		t.Errorf("got %+v", got)
	}
}

// A skip says how many of the inputs that were left the solver found.
func TestASkipSaysHowManyInputsCameFromTheSolver(t *testing.T) {
	t.Parallel()
	got := rttesting.TrialContract("f", []string{"x"}, []string{"int"}, twoClauses, 7, 100,
		rttesting.Solved(rt.NewInt(7)), rttesting.Solved(rt.NewInt(1007)))
	if got.Outcome != rttesting.TrialSkipped || got.Solved != 2 {
		t.Fatalf("got %+v", got)
	}
	if !strings.Contains(got.Message, "of 1002 inputs, 2 of them from z3, satisfied requires") {
		t.Errorf("message %q", got.Message)
	}
}

// A contract check says how many of its cases the solver found.
// Not parallel: writes the package's shared output, and TryContract and ContractProp read WHISKER_PROP_* from the process environment.
func TestContractPropSaysHowManyCasesCameFromTheSolver(t *testing.T) {
	out, _ := setup(t)
	t.Setenv(rttesting.EnvPropSeed, "7")
	t.Setenv(rttesting.EnvPropCount, "50")
	rttesting.ContractProp("f", []string{"a"}, []string{"int"}, func(args ...rt.Value) rt.Value { return args[0] },
		rttesting.Solved(rt.NewInt(1)), rttesting.Solved(rt.NewInt(2)))
	if !strings.Contains(out.String(), "PASS: contract of f (50 cases, 2 from z3)") {
		t.Errorf("output %q", out.String())
	}
	out.Reset()
	rttesting.ContractProp("g", []string{"a"}, []string{"int"}, func(args ...rt.Value) rt.Value { return args[0] })
	if !strings.Contains(out.String(), "PASS: contract of g (50 cases)\n") {
		t.Errorf("output %q", out.String())
	}
}
