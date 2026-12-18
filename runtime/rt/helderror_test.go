package rt

import (
	"errors"
	"fmt"
	"testing"
)

// A Go error held from Go reads as its message, is the error where Go wants
// one (ErrorIs follows errors.Is, wrapping included), and is its message
// where Go takes any value.
func TestAHeldErrorIsItsMessageAndItsError(t *testing.T) {
	a, b := errors.New("bad"), errors.New("bad")
	wrapped := fmt.Errorf("wrapped: %w", b)
	va, vb, vw := HeldError(a), HeldError(b), HeldError(wrapped)
	if va.String() != "bad" || !Equal(va, vb).(*Bool).Val {
		t.Errorf("a held error reads as its message: %v, %v", va, vb)
	}
	for _, c := range []struct {
		v, target Value
		want      bool
	}{{va, va, true}, {va, vb, false}, {vw, vb, true}, {vw, va, false}, {NewString("bad"), va, false}} {
		if got := ErrorIs(c.v, c.target).(*Bool).Val; got != c.want {
			t.Errorf("ErrorIs(%v, %v) = %v, want %v", c.v, c.target, got, c.want)
		}
	}
	if got, err := toAny(va); err != nil || got != "bad" {
		t.Errorf("toAny of a held error: %#v, %v; want its message", got, err)
	}
}
