package rt

import (
	"strings"
	"testing"
)

// expectDefect asserts that fn is a defect — an operation that cannot be done
// ends the program, and nothing catches it — whose message contains msg.
func expectDefect(t *testing.T, msg string, fn func() Value) {
	t.Helper()
	defer func() {
		r := recover()
		v, ok := AsViolation(r)
		if !ok || v.Kind != KindDefect {
			t.Fatalf("expected a defect containing %q, got %#v", msg, r)
		}
		if !strings.Contains(v.Message, msg) {
			t.Fatalf("defect %q does not contain %q", v.Message, msg)
		}
	}()
	fn()
}

// --- Add ---

func TestAddIntInt(t *testing.T) {
	t.Parallel()
	result := Add(NewInt(1), NewInt(2))
	if result.(*Int).Val != 3 {
		t.Errorf("expected 3, got %s", result)
	}
}

func TestAddFloatFloat(t *testing.T) {
	t.Parallel()
	result := Add(NewFloat(1.5), NewFloat(2.5))
	if result.(*Float).Val != 4.0 {
		t.Errorf("expected 4.0, got %s", result)
	}
}

func TestAddStringString(t *testing.T) {
	t.Parallel()
	result := Add(NewString("hello"), NewString(" world"))
	if result.(*String).Val != "hello world" {
		t.Errorf("expected 'hello world', got %s", result)
	}
}

func TestAddIntFloat_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot add", func() Value { return Add(NewInt(1), NewFloat(2.0)) })
}

func TestAddIntString_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot add", func() Value { return Add(NewInt(1), NewString("hello")) })
}

func TestAddStringInt_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot add", func() Value { return Add(NewString("hello"), NewInt(1)) })
}

// --- Sub ---

func TestSubIntInt(t *testing.T) {
	t.Parallel()
	result := Sub(NewInt(5), NewInt(3))
	if result.(*Int).Val != 2 {
		t.Errorf("expected 2, got %s", result)
	}
}

func TestSubFloatFloat(t *testing.T) {
	t.Parallel()
	result := Sub(NewFloat(5.5), NewFloat(2.5))
	if result.(*Float).Val != 3.0 {
		t.Errorf("expected 3.0, got %s", result)
	}
}

func TestSubIntFloat_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot subtract", func() Value { return Sub(NewInt(1), NewFloat(2.0)) })
}

func TestSubStringString_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot subtract", func() Value { return Sub(NewString("a"), NewString("b")) })
}

// --- Mul ---

func TestMulIntInt(t *testing.T) {
	t.Parallel()
	result := Mul(NewInt(3), NewInt(4))
	if result.(*Int).Val != 12 {
		t.Errorf("expected 12, got %s", result)
	}
}

func TestMulFloatFloat(t *testing.T) {
	t.Parallel()
	result := Mul(NewFloat(2.0), NewFloat(3.0))
	if result.(*Float).Val != 6.0 {
		t.Errorf("expected 6.0, got %s", result)
	}
}

func TestMulIntFloat_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot multiply", func() Value { return Mul(NewInt(1), NewFloat(2.0)) })
}

// --- Div ---

func TestDivIntInt(t *testing.T) {
	t.Parallel()
	result := Div(NewInt(10), NewInt(2))
	if result.(*Int).Val != 5 {
		t.Errorf("expected 5, got %s", result)
	}
}

func TestDivFloatFloat(t *testing.T) {
	t.Parallel()
	result := Div(NewFloat(7.5), NewFloat(2.5))
	if result.(*Float).Val != 3.0 {
		t.Errorf("expected 3.0, got %s", result)
	}
}

func TestDivIntByZero_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Division by zero", func() Value { return Div(NewInt(1), NewInt(0)) })
}

func TestDivFloatByZero_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Division by zero", func() Value { return Div(NewFloat(1.0), NewFloat(0.0)) })
}

func TestDivIntFloat_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot divide", func() Value { return Div(NewInt(1), NewFloat(2.0)) })
}

// --- Mod ---

func TestModIntInt(t *testing.T) {
	t.Parallel()
	result := Mod(NewInt(10), NewInt(3))
	if result.(*Int).Val != 1 {
		t.Errorf("expected 1, got %s", result)
	}
}

func TestModByZero_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Division by zero", func() Value { return Mod(NewInt(10), NewInt(0)) })
}

func TestModFloat_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot modulo", func() Value { return Mod(NewFloat(10.0), NewFloat(3.0)) })
}

// --- Equal ---

func TestEqualIntInt(t *testing.T) {
	t.Parallel()
	result := Equal(NewInt(1), NewInt(1))
	if !result.(*Bool).Val {
		t.Error("expected true")
	}
	result = Equal(NewInt(1), NewInt(2))
	if result.(*Bool).Val {
		t.Error("expected false")
	}
}

func TestEqualStringString(t *testing.T) {
	t.Parallel()
	result := Equal(NewString("cat"), NewString("cat"))
	if !result.(*Bool).Val {
		t.Error("expected true")
	}
}

func TestEqualBoolBool(t *testing.T) {
	t.Parallel()
	result := Equal(NewBool(true), NewBool(true))
	if !result.(*Bool).Val {
		t.Error("expected true")
	}
}

func TestEqualNilNil(t *testing.T) {
	t.Parallel()
	result := Equal(NewUnit(), NewUnit())
	if !result.(*Bool).Val {
		t.Error("expected true")
	}
}

func TestEqualIntString_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot compare", func() Value { return Equal(NewInt(1), NewString("1")) })
}

func TestEqualIntFloat_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot compare", func() Value { return Equal(NewInt(1), NewFloat(1.0)) })
}

// --- NotEqual ---

func TestNotEqualIntInt(t *testing.T) {
	t.Parallel()
	result := NotEqual(NewInt(1), NewInt(2))
	if !result.(*Bool).Val {
		t.Error("expected true")
	}
}

// --- Comparison ---

func TestLessThanIntInt(t *testing.T) {
	t.Parallel()
	result := LessThan(NewInt(1), NewInt(2))
	if !result.(*Bool).Val {
		t.Error("expected true")
	}
}

func TestLessThanFloatFloat(t *testing.T) {
	t.Parallel()
	result := LessThan(NewFloat(1.0), NewFloat(2.0))
	if !result.(*Bool).Val {
		t.Error("expected true")
	}
}

func TestLessThanIntFloat_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot compare", func() Value { return LessThan(NewInt(1), NewFloat(2.0)) })
}

func TestGreaterThanIntInt(t *testing.T) {
	t.Parallel()
	result := GreaterThan(NewInt(2), NewInt(1))
	if !result.(*Bool).Val {
		t.Error("expected true")
	}
}

func TestLessEqualIntInt(t *testing.T) {
	t.Parallel()
	result := LessEqual(NewInt(1), NewInt(1))
	if !result.(*Bool).Val {
		t.Error("expected true")
	}
}

func TestGreaterEqualIntInt(t *testing.T) {
	t.Parallel()
	result := GreaterEqual(NewInt(2), NewInt(1))
	if !result.(*Bool).Val {
		t.Error("expected true")
	}
}

func TestGreaterThanIntFloat_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot compare", func() Value { return GreaterThan(NewInt(1), NewFloat(2.0)) })
}

func TestLessEqualIntFloat_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot compare", func() Value { return LessEqual(NewInt(1), NewFloat(2.0)) })
}

func TestGreaterEqualIntFloat_Failure(t *testing.T) {
	t.Parallel()
	expectDefect(t, "Cannot compare", func() Value { return GreaterEqual(NewInt(1), NewFloat(2.0)) })
}

// Comparing a value to () is how a program asks "is this missing?" — an
// unset env var, an absent map key — so it answers instead of failing.
func TestEqualNilAgainstOtherTypes(t *testing.T) {
	t.Parallel()
	others := []Value{
		NewString("cat"),
		NewInt(0),
		NewFloat(0),
		NewBool(false),
		NewList(),
	}
	for _, v := range others {
		if Equal(v, NewUnit()).(*Bool).Val {
			t.Errorf("%s == (): expected false", v.Type())
		}
		if Equal(NewUnit(), v).(*Bool).Val {
			t.Errorf("() == %s: expected false", v.Type())
		}
		if !NotEqual(v, NewUnit()).(*Bool).Val {
			t.Errorf("%s != (): expected true", v.Type())
		}
	}
}

func TestNotEqualNilNil(t *testing.T) {
	t.Parallel()
	if NotEqual(NewUnit(), NewUnit()).(*Bool).Val {
		t.Error("() != (): expected false")
	}
}
