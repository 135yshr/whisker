package rt_test

import (
	"math"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

func TestIndexList(t *testing.T) {
	lst := rt.NewList(rt.NewInt(10), rt.NewInt(20), rt.NewInt(30))

	tests := []struct {
		name  string
		index int64
		want  string
	}{
		{"first", 0, "10"},
		{"middle", 1, "20"},
		{"last", 2, "30"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := defectAsFailure(func() rt.Value { return rt.Index(lst, rt.NewInt(tt.index)) })
			if got.String() != tt.want {
				t.Errorf("expected %q, got %q", tt.want, got.String())
			}
		})
	}
}

func TestIndexListOutOfRange(t *testing.T) {
	lst := rt.NewList(rt.NewInt(10))

	for _, index := range []int64{-1, 1, 99} {
		got := defectAsFailure(func() rt.Value { return rt.Index(lst, rt.NewInt(index)) })
		f, ok := got.(*rt.Failure)
		if !ok {
			t.Fatalf("index %d: expected a Failure, got %T", index, got)
		}
		if !strings.Contains(f.Message, "out of range") {
			t.Errorf("index %d: expected an out-of-range message, got %q", index, f.Message)
		}
	}
}

// int is 32 bits on wasm, which backs the playground, so an index beyond its
// range must be rejected rather than silently truncated into a valid one.
func TestIndexListRejectsOutOfIntRange(t *testing.T) {
	lst := rt.NewList(rt.NewInt(10), rt.NewInt(20))

	for _, index := range []int64{math.MaxInt32 + 1, math.MaxInt64, math.MinInt64} {
		got := defectAsFailure(func() rt.Value { return rt.Index(lst, rt.NewInt(index)) })
		if _, ok := got.(*rt.Failure); !ok {
			t.Errorf("index %d: expected a Failure, got %s", index, got.String())
		}
	}
}

func TestIndexMap(t *testing.T) {
	m := rt.NewMap(map[string]rt.Value{
		"name": rt.NewString("Nyantyu"),
		"age":  rt.NewInt(3),
	})

	if got := rt.Index(m, rt.NewString("name")); got.String() != "Nyantyu" {
		t.Errorf("expected %q, got %q", "Nyantyu", got.String())
	}
	if got := rt.Index(m, rt.NewString("age")); got.String() != "3" {
		t.Errorf("expected %q, got %q", "3", got.String())
	}
}

// A missing key is a defect, as an index out of range is; get is how a program
// asks whether a key is there.
func TestIndexMapMissingKeyIsADefect(t *testing.T) {
	m := rt.NewMap(map[string]rt.Value{"name": rt.NewString("Nyantyu")})

	got := defectAsFailure(func() rt.Value { return rt.Index(m, rt.NewString("collar")) })
	if _, ok := got.(*rt.Failure); !ok {
		t.Fatalf("expected a defect, got %s", got.String())
	}
}

func TestIndexWrongKeyType(t *testing.T) {
	tests := []struct {
		name      string
		container rt.Value
		key       rt.Value
	}{
		{"list with string key", rt.NewList(rt.NewInt(1)), rt.NewString("a")},
		{"map with int key", rt.NewMap(map[string]rt.Value{"a": rt.NewInt(1)}), rt.NewInt(0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := defectAsFailure(func() rt.Value { return rt.Index(tt.container, tt.key) })
			if _, ok := got.(*rt.Failure); !ok {
				t.Errorf("expected a Failure, got %T (%s)", got, got.String())
			}
		})
	}
}

// Indexing something that is not a container is a defect.
func TestIndexUnindexable(t *testing.T) {
	tests := []struct {
		name      string
		container rt.Value
	}{
		{"int", rt.NewInt(1)},
		{"string", rt.NewString("hi")},
		{"nil value", rt.NewUnit()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := defectAsFailure(func() rt.Value { return rt.Index(tt.container, rt.NewInt(0)) })
			f, ok := got.(*rt.Failure)
			if !ok {
				t.Fatalf("expected a Failure, got %T", got)
			}
			if !strings.Contains(f.Message, "cannot index") {
				t.Errorf("expected a 'cannot index' message, got %q", f.Message)
			}
		})
	}
}
