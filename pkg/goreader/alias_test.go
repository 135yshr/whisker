package goreader_test

import (
	"strings"
	"testing"
)

// An alias of a struct is the struct: a struct that holds itself through an
// alias is refused like one that names itself, rather than read without end.
func TestAStructThatHoldsItselfThroughAnAliasIsNotRead(t *testing.T) {
	_, rej := lib(t, "type S struct{ Next *A }\n\ntype A = S\n\nfunc F(s S) int { return 0 }").Read(libPath, "F")
	if rej == nil || !strings.Contains(rej.Error(), "a struct that holds itself is not read") {
		t.Fatalf("got %v", rej)
	}
}

// An alias and the struct it names are one Go type, so they have one Key.
func TestAnAliasOfAStructHasTheStructsKey(t *testing.T) {
	f := mustRead(t, lib(t, "type S struct{ X int }\n\ntype A = S\n\ntype T struct{ X int }\n\nfunc F(a A, s S, u T) int { return a.X + s.X + u.X }"), "F")
	a, s, u := f.Params[0].Type, f.Params[1].Type, f.Params[2].Type
	if a.Key != s.Key {
		t.Errorf("the alias has the key %q, the struct %q", a.Key, s.Key)
	}
	if u.Key == s.Key {
		t.Errorf("two defined types share the key %q", u.Key)
	}
}

// A pointer type that points to itself is no pointer to a struct: it is
// refused, not followed without end.
func TestAPointerToItselfIsNotRead(t *testing.T) {
	_, rej := lib(t, "type P *P\n\nfunc F(p P) int { return 0 }").Read(libPath, "F")
	if rej == nil || !strings.Contains(rej.Error(), "a pointer to anything but a struct is not read") {
		t.Fatalf("got %v", rej)
	}
}

// An alias in a field of a struct with no name is the struct it names, so
// the struct has one key whichever is written; a defined type is still not
// another one.
func TestAnAliasInsideAStructWithNoNameHasTheStructsKey(t *testing.T) {
	f := mustRead(t, lib(t, "type S struct{ X int }\n\ntype A = S\n\ntype T struct{ X int }\n\nfunc F(a struct{ F A }, s struct{ F S }, u struct{ F T }) int { return a.F.X + s.F.X + u.F.X }"), "F")
	a, s, u := f.Params[0].Type, f.Params[1].Type, f.Params[2].Type
	if a.Key != s.Key {
		t.Errorf("the struct with the alias has the key %q, the one with the struct %q", a.Key, s.Key)
	}
	if u.Key == s.Key {
		t.Errorf("two structs of defined types share the key %q", u.Key)
	}
}
