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

// codeErr is an error of a named string type whose message is not its text.
type codeErr string

func (c codeErr) Error() string { return "error: " + string(c) }

// A Go error of a named string type returned as an error is held by
// HeldError like any other, and is its message where Go takes any value; a
// value of that type read as itself is handed on as itself.
func TestAHeldErrorOfANamedStringTypeIsItsMessage(t *testing.T) {
	if got, err := toAny(HeldError(codeErr("bad"))); err != nil || got != "error: bad" {
		t.Errorf("toAny of a held error: %#v, %v; want its message", got, err)
	}
	read := &String{Val: "bad", origin: origin{codeErr("bad")}}
	if got, err := toAny(read); err != nil || got != codeErr("bad") {
		t.Errorf("toAny of a value read as itself: %#v, %v; want codeErr(\"bad\")", got, err)
	}
}
