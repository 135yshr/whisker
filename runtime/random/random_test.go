package random

import (
	"errors"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// stubInt pins the integer source so the assertions are about the conversion
// and the bounds, not about which value happened to come out.
func stubInt(t *testing.T, value int64) *int64 {
	t.Helper()
	original := randomInt
	t.Cleanup(func() { randomInt = original })
	var bound int64
	randomInt = func(n int64) int64 {
		bound = n
		return value
	}
	return &bound
}

// Not parallel: replaces the package's random source, which is process-wide.
func TestInt(t *testing.T) {
	bound := stubInt(t, 7)

	if got := Int(rt.NewInt(10)); got.String() != "7" {
		t.Errorf("got %q, want %q", got.String(), "7")
	}
	if *bound != 10 {
		t.Errorf("bound: got %d, want 10", *bound)
	}
}

// The bound is exclusive and must be positive: roll(0) has no valid answer.
func TestIntRejectsNonPositiveBound(t *testing.T) {
	t.Parallel()
	for _, n := range []int64{0, -1} {
		expectDefect(t, func() { Int(rt.NewInt(n)) })
	}
}

// Not parallel: replaces the package's random source, which is process-wide.
func TestFloat(t *testing.T) {
	original := randomFloat
	t.Cleanup(func() { randomFloat = original })
	randomFloat = func() float64 { return 0.25 }

	if got := Float(); got.String() != "0.25" {
		t.Errorf("got %q, want %q", got.String(), "0.25")
	}
}

// Not parallel: replaces the package's random source, which is process-wide.
func TestPick(t *testing.T) {
	bound := stubInt(t, 1)

	list := rt.NewList(rt.NewString("a"), rt.NewString("b"), rt.NewString("c"))
	if got := Pick(list); got.String() != "b" {
		t.Errorf("got %q, want %q", got.String(), "b")
	}
	if *bound != 3 {
		t.Errorf("bound: got %d, want 3", *bound)
	}
}

func TestPickRejectsEmptyList(t *testing.T) {
	t.Parallel()
	expectDefect(t, func() { Pick(rt.NewList()) })
}

// Not parallel: replaces the package's random source, which is process-wide.
func TestHex(t *testing.T) {
	original := randomBytes
	t.Cleanup(func() { randomBytes = original })
	randomBytes = func(b []byte) (int, error) {
		for i := range b {
			b[i] = 0xAB
		}
		return len(b), nil
	}

	got := Hex(rt.NewInt(4))
	if got.String() != "abababab" {
		t.Errorf("got %q, want %q", got.String(), "abababab")
	}
}

// Hex doubles the length, which callers sizing an identifier need to know.
func TestHexLengthIsTwiceTheBytes(t *testing.T) {
	t.Parallel()
	got := Hex(rt.NewInt(8))
	if len(got.String()) != 16 {
		t.Errorf("got %d characters, want 16", len(got.String()))
	}
}

func TestHexBounds(t *testing.T) {
	t.Parallel()
	for _, n := range []int64{0, -1, maxHexBytes + 1} {
		expectDefect(t, func() { Hex(rt.NewInt(n)) })
	}
}

// Not parallel: replaces the package's random source, which is process-wide.
func TestHexReportsSourceFailure(t *testing.T) {
	original := randomBytes
	t.Cleanup(func() { randomBytes = original })
	randomBytes = func([]byte) (int, error) { return 0, errors.New("entropy exhausted") }

	defer func() {
		r := recover()
		v, ok := rt.AsViolation(r)
		if !ok || v.Kind != rt.KindDefect || !strings.Contains(v.Msg(), "entropy exhausted") {
			t.Errorf("recovered %#v, want a defect naming the cause", r)
		}
	}()
	Hex(rt.NewInt(4))
	t.Error("did not end in a defect")
}

func TestArityAndTypeErrorsAreDefects(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		got  func() rt.Value
	}{
		{"roll with no argument", func() rt.Value { return Int() }},
		{"roll with a non-int", func() rt.Value { return Int(rt.NewString("ten")) }},
		{"drift with an argument", func() rt.Value { return Float(rt.NewInt(1)) }},
		{"pick with no argument", func() rt.Value { return Pick() }},
		{"pick with a non-list", func() rt.Value { return Pick(rt.NewString("abc")) }},
		{"tuft with no argument", func() rt.Value { return Hex() }},
		{"tuft with a non-int", func() rt.Value { return Hex(rt.NewString("eight")) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			expectDefect(t, func() { tt.got() })
		})
	}
}

// expectDefect fails the test unless fn ends in a defect: a call made wrongly
// is the program's mistake, which nothing can catch.
func expectDefect(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		r := recover()
		if v, ok := rt.AsViolation(r); !ok || v.Kind != rt.KindDefect {
			t.Fatalf("recovered %#v, want a defect", r)
		}
	}()
	fn()
	t.Fatal("did not end in a defect")
}
