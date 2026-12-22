package rt

import (
	"math"
	"testing"
)

func handledFailure(msg string) *Failure { return &Failure{Message: msg} }

func TestAFailureIsAnOrdinaryValue(t *testing.T) {
	t.Parallel()
	e := handledFailure("error: x")
	if s, ok := ToString(e).(*String); !ok || s.Val != "error: x" {
		t.Errorf("ToString = %v", ToString(e))
	}
	if s, ok := Add(NewString("a: "), ToString(e)).(*String); !ok || s.Val != "a: error: x" {
		t.Errorf("Add = %v", Add(NewString("a: "), ToString(e)))
	}
	if n, ok := Len(ToString(e)).(*Int); !ok || n.Val != 8 {
		t.Errorf("Len = %v", Len(ToString(e)))
	}
	if b, ok := Equal(e, handledFailure("error: x")).(*Bool); !ok || !b.Val {
		t.Errorf("Equal = %v", Equal(e, handledFailure("error: x")))
	}
	// Nothing passes a failure on by itself: an operator that is handed one
	// has been misused, which is a defect.
	raw := &Failure{Message: "error: y"}
	_ = violation(t, func() { Add(raw, NewInt(1)) })
	// Nor is a failure a condition: it is neither true nor false.
	_ = violation(t, func() { Not(e) })
	_ = violation(t, func() { Or(e, NewString("alt")) })
}

func TestStructEqualDifferentTypes(t *testing.T) {
	t.Parallel()
	a := NewStruct("A", []string{"x"}, NewInt(1))
	b := NewStruct("B", []string{"x"}, NewInt(1))
	_ = violation(t, func() { Equal(a, b) })
	c1 := NewStruct("T", []string{"value"}, NewInt(1))
	c2 := NewStruct("H", []string{"value"}, NewInt(1))
	if r, ok := Equal(c1, c2).(*Bool); !ok || r.Val {
		t.Error("different newtypes compare false")
	}
	_ = violation(t, func() { Equal(c1, a) })
}

func TestHigherOrderBuiltinsCheckLambdaArity(t *testing.T) {
	t.Parallel()
	two := NewFuncWithArity("lambda", 2, func(args ...Value) Value { return args[1] })
	zero := NewFuncWithArity("lambda", 0, func(args ...Value) Value { return NewInt(1) })
	one := NewFuncWithArity("lambda", 1, func(args ...Value) Value { return args[0] })
	l := NewList(NewInt(1), NewInt(2))
	for name, call := range map[string]func(){
		"map":    func() { MapList(l, two) },
		"filter": func() { Filter(l, zero) },
		"fold":   func() { Fold(l, NewInt(0), one) },
	} {
		// A callback of the wrong shape is a defect in the program.
		t.Run(name, func(t *testing.T) { _ = violation(t, call) })
	}
	if _, ok := MapList(l, one).(*List); !ok {
		t.Error("matching arity must still work")
	}
}

// A float that has no integer to give is a defect: the argument's type said it
// would convert.
func TestToIntRefusesUnrepresentableFloats(t *testing.T) {
	t.Parallel()
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 1e30, -1e30} {
		if viol := violation(t, func() { ToInt(NewFloat(v)) }); viol.Kind != KindDefect {
			t.Errorf("ToInt(%v) must be a defect, got %v", v, viol.Kind)
		}
	}
	if n, ok := ToInt(NewFloat(-3.9)).(*Int); !ok || n.Val != -3 {
		t.Errorf("ToInt(-3.9) = %v", ToInt(NewFloat(-3.9)))
	}
}
