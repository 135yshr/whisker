package rt_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

func TestToJSONString(t *testing.T) {
	t.Parallel()
	got := rt.ToJSON(rt.NewString("hello"))
	if got != `"hello"` {
		t.Errorf("expected %q, got %q", `"hello"`, got)
	}
}

func TestToJSONStringEscape(t *testing.T) {
	t.Parallel()
	got := rt.ToJSON(rt.NewString(`say "hi"`))
	if got != `"say \"hi\""` {
		t.Errorf("expected %q, got %q", `"say \"hi\""`, got)
	}
}

func TestToJSONInt(t *testing.T) {
	t.Parallel()
	got := rt.ToJSON(rt.NewInt(42))
	if got != "42" {
		t.Errorf("expected %q, got %q", "42", got)
	}
}

func TestToJSONFloat(t *testing.T) {
	t.Parallel()
	got := rt.ToJSON(rt.NewFloat(3.14))
	if got != "3.14" {
		t.Errorf("expected %q, got %q", "3.14", got)
	}
}

func TestToJSONBool(t *testing.T) {
	t.Parallel()
	if got := rt.ToJSON(rt.NewBool(true)); got != "true" {
		t.Errorf("expected %q, got %q", "true", got)
	}
	if got := rt.ToJSON(rt.NewBool(false)); got != "false" {
		t.Errorf("expected %q, got %q", "false", got)
	}
}

func TestToJSONNil(t *testing.T) {
	t.Parallel()
	got := rt.ToJSON(rt.NewUnit())
	if got != "null" {
		t.Errorf("expected %q, got %q", "null", got)
	}
}

func TestToJSONList(t *testing.T) {
	t.Parallel()
	list := rt.NewList(rt.NewInt(1), rt.NewString("two"), rt.NewBool(true))
	got := rt.ToJSON(list)
	expected := `[1,"two",true]`
	if got != expected {
		t.Errorf("expected %q, got %q", expected, got)
	}
}

func TestToJSONMap(t *testing.T) {
	t.Parallel()
	m := rt.NewMap(map[string]rt.Value{
		"name": rt.NewString("Tama"),
		"age":  rt.NewInt(3),
	})
	got := rt.ToJSON(m)
	// Keys are sorted alphabetically
	expected := `{"age":3,"name":"Tama"}`
	if got != expected {
		t.Errorf("expected %q, got %q", expected, got)
	}
}

func TestToJSONNestedMapList(t *testing.T) {
	t.Parallel()
	m := rt.NewMap(map[string]rt.Value{
		"cats": rt.NewList(
			rt.NewString("Tama"),
			rt.NewString("Tyako"),
		),
		"count": rt.NewInt(2),
	})
	got := rt.ToJSON(m)
	expected := `{"cats":["Tama","Tyako"],"count":2}`
	if got != expected {
		t.Errorf("expected %q, got %q", expected, got)
	}
}

func TestAsIntSuccess(t *testing.T) {
	t.Parallel()
	got := rt.AsInt(rt.NewInt(42))
	if got != 42 {
		t.Errorf("expected 42, got %d", got)
	}
}

func TestTryAsIntFailure(t *testing.T) {
	t.Parallel()
	_, f := rt.TryAsInt(rt.NewString("hello"))
	if f == nil {
		t.Fatal("expected Failure, got nil")
	}
	if !strings.Contains(f.Message, "error:") || !strings.Contains(f.Message, "expected int") {
		t.Errorf("unexpected message: %q", f.Message)
	}
}

func TestAsIntMismatchPanics(t *testing.T) {
	t.Parallel()
	// AsInt is a defect on a type mismatch (including Failure input) so failures
	// don't silently turn into zero values.
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected panic on type mismatch")
		}
		v, ok := rt.AsViolation(r)
		if !ok || !strings.Contains(v.Message, "expected int") {
			t.Errorf("unexpected panic value: %v", r)
		}
	}()
	rt.AsInt(rt.NewString("hello"))
}

func TestAsIntFailurePanics(t *testing.T) {
	t.Parallel()
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected panic on Failure input")
		}
		v, ok := rt.AsViolation(r)
		if !ok || !strings.Contains(v.Message, "boom") {
			t.Errorf("expected Failure message in panic, got %v", r)
		}
	}()
	rt.AsInt(&rt.Failure{Message: "error: boom"})
}

func TestAsFloatSuccess(t *testing.T) {
	t.Parallel()
	got := rt.AsFloat(rt.NewFloat(3.14))
	if got != 3.14 {
		t.Errorf("expected 3.14, got %g", got)
	}
}

func TestAsStringSuccess(t *testing.T) {
	t.Parallel()
	got := rt.AsString(rt.NewString("hello"))
	if got != "hello" {
		t.Errorf("expected hello, got %s", got)
	}
}

func TestAsBoolSuccess(t *testing.T) {
	t.Parallel()
	got := rt.AsBool(rt.NewBool(true))
	if got != true {
		t.Errorf("expected true, got %t", got)
	}
}

func TestToJSONUnsupportedType(t *testing.T) {
	t.Parallel()
	// Unsupported types now serialize to a JSON-encoded error message
	// instead of panicking. This keeps ToJSON total over Value.
	fn := rt.NewFunc("test", func(args ...rt.Value) rt.Value { return rt.NewUnit() })
	got := rt.ToJSON(fn)
	if !strings.Contains(got, "error:") || !strings.Contains(got, "Func") {
		t.Errorf("expected a JSON-quoted error about Func, got %q", got)
	}
}

// A Dict has no order of its own, so it is shown in one worked out from its
// keys — the only order that is the same twice.
func TestADictIsShownTheSameWayTwice(t *testing.T) {
	t.Parallel()
	made := func() string {
		return rt.NewMap(map[string]rt.Value{
			"e": rt.NewInt(5), "a": rt.NewInt(1), "d": rt.NewInt(4),
			"b": rt.NewInt(2), "c": rt.NewInt(3),
		}).String()
	}

	first := made()
	if first != "{a: 1, b: 2, c: 3, d: 4, e: 5}" {
		t.Errorf("got %s, want the keys in order", first)
	}
	for range 20 {
		if got := made(); got != first {
			t.Fatalf("got %s then %s, want the same both times", first, got)
		}
	}
}
