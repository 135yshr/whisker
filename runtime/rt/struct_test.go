package rt

import (
	"strings"
	"testing"
)

func mustStruct(t *testing.T, v Value) *Struct {
	t.Helper()
	k, ok := v.(*Struct)
	if !ok {
		t.Fatalf("expected *Struct, got %T (%v)", v, v)
	}
	return k
}

func TestNewStruct(t *testing.T) {
	t.Parallel()
	k := mustStruct(t, NewStruct("Cat", []string{"name", "age"}, NewString("Tama"), NewInt(3)))
	if k.TypeName != "Cat" {
		t.Errorf("TypeName = %q, want %q", k.TypeName, "Cat")
	}
	if k.Fields["name"].String() != "Tama" {
		t.Errorf("name = %q, want %q", k.Fields["name"].String(), "Tama")
	}
	if k.Fields["age"].(*Int).Val != 3 {
		t.Errorf("age = %d, want %d", k.Fields["age"].(*Int).Val, 3)
	}
}

func TestNewStructArgCountMismatch(t *testing.T) {
	t.Parallel()
	v := defectAsFailure(func() Value { return NewStruct("Cat", []string{"name", "age"}, NewString("Tama")) })
	f, ok := v.(*Failure)
	if !ok {
		t.Fatalf("expected *Failure, got %T", v)
	}
	if !strings.Contains(f.Message, "expects 2 fields but got 1") {
		t.Errorf("unexpected message: %q", f.Message)
	}
}

func TestStructType(t *testing.T) {
	t.Parallel()
	k := mustStruct(t, NewStruct("Dog", []string{"breed"}, NewString("Shiba")))
	if k.Type() != "Dog" {
		t.Errorf("Type() = %q, want %q", k.Type(), "Dog")
	}
}

func TestStructString(t *testing.T) {
	t.Parallel()
	k := mustStruct(t, NewStruct("Cat", []string{"name", "age"}, NewString("Tama"), NewInt(3)))
	want := "Cat{name: Tama, age: 3}"
	if k.String() != want {
		t.Errorf("String() = %q, want %q", k.String(), want)
	}
}

func TestStructIsTruthy(t *testing.T) {
	t.Parallel()
	k := mustStruct(t, NewStruct("Cat", []string{"name"}, NewString("Tama")))
	if !k.IsTruthy() {
		t.Error("IsTruthy() = false, want true")
	}
}

func TestStructGetField(t *testing.T) {
	t.Parallel()
	k := mustStruct(t, NewStruct("Cat", []string{"name", "age"}, NewString("Tama"), NewInt(3)))
	if v := k.GetField("name"); v.String() != "Tama" {
		t.Errorf("GetField(name) = %q, want %q", v.String(), "Tama")
	}
	if v := k.GetField("age").(*Int); v.Val != 3 {
		t.Errorf("GetField(age) = %d, want %d", v.Val, 3)
	}
}

func TestStructGetFieldMissingReturnsFailure(t *testing.T) {
	t.Parallel()
	k := mustStruct(t, NewStruct("Cat", []string{"name"}, NewString("Tama")))
	v := defectAsFailure(func() Value { return k.GetField("unknown") })
	f, ok := v.(*Failure)
	if !ok {
		t.Fatalf("expected *Failure, got %T", v)
	}
	if !strings.Contains(f.Message, "has no field unknown") {
		t.Errorf("unexpected message: %q", f.Message)
	}
}

func TestStructEqual(t *testing.T) {
	t.Parallel()
	a := NewStruct("Cat", []string{"name", "age"}, NewString("Tama"), NewInt(3))
	b := NewStruct("Cat", []string{"name", "age"}, NewString("Tama"), NewInt(3))
	c := NewStruct("Cat", []string{"name", "age"}, NewString("Tyako"), NewInt(5))

	if eq := Equal(a, b).(*Bool); !eq.Val {
		t.Error("Equal(a, b) = false, want true")
	}
	if eq := Equal(a, c).(*Bool); eq.Val {
		t.Error("Equal(a, c) = true, want false")
	}
}

func TestStructToJSON(t *testing.T) {
	t.Parallel()
	k := NewStruct("Cat", []string{"name", "age"}, NewString("Tama"), NewInt(3))
	want := `{"name":"Tama","age":3}`
	if got := ToJSON(k); got != want {
		t.Errorf("ToJSON() = %q, want %q", got, want)
	}
}
