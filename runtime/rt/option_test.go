package rt

import "testing"

func TestGetAsksForAKeyAsAnOption(t *testing.T) {
	t.Parallel()
	m := NewMap(map[string]Value{"a": NewInt(1)})
	if got := Get(m, NewString("a")).String(); got != "Some(1)" {
		t.Errorf("a key that is there gave %q", got)
	}
	if got := Get(m, NewString("b")).String(); got != "None" {
		t.Errorf("a key that is not gave %q", got)
	}
}

func TestPutAndRemoveAnswerANewDict(t *testing.T) {
	t.Parallel()
	m := NewMap(map[string]Value{"a": NewInt(1), "b": NewInt(2)})
	for want, got := range map[string]Value{
		"{a: 1, b: 2, c: 3}": Put(m, NewString("c"), NewInt(3)),
		"{a: 9, b: 2}":       Put(m, NewString("a"), NewInt(9)),
		"{b: 2}":             Remove(m, NewString("a")),
		"{a: 1, b: 2}":       Remove(m, NewString("z")),
		"{k: 1}":             Put(NewMap(nil), NewString("k"), NewInt(1)),
		"{}":                 Remove(NewMap(nil), NewString("k")),
	} {
		if got.String() != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	if m.String() != "{a: 1, b: 2}" {
		t.Errorf("the dict given was changed: %s", m)
	}
}

func TestUnitIsWrittenAsParentheses(t *testing.T) {
	t.Parallel()
	u := NewUnit()
	if u.String() != "()" || u.Type() != "Unit" {
		t.Errorf("unit is %q of type %q", u.String(), u.Type())
	}
}
