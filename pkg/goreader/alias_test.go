package goreader_test

import (
	"strings"
	"testing"
)

// An alias of a struct is the struct: a struct that holds itself through an
// alias is refused like one that names itself, rather than read without end.
func TestAStructThatHoldsItselfThroughAnAliasIsNotRead(t *testing.T) {
	t.Parallel()
	_, rej := lib(t, "type S struct{ Next *A }\n\ntype A = S\n\nfunc F(s S) int { return 0 }").Read(libPath, "F")
	if rej == nil || !strings.Contains(rej.Error(), "a struct that holds itself is not read") {
		t.Fatalf("got %v", rej)
	}
}

// An alias and the struct it names are one Go type, so they have one Key.
func TestAnAliasOfAStructHasTheStructsKey(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	_, rej := lib(t, "type P *P\n\nfunc F(p P) int { return 0 }").Read(libPath, "F")
	if rej == nil || !strings.Contains(rej.Error(), "a pointer to anything but a struct, an integer, a bool or a string is not read") {
		t.Fatalf("got %v", rej)
	}
}

// An alias in a field of a struct with no name is the struct it names, so
// the struct has one key whichever is written; a defined type is still not
// another one.
func TestAnAliasInsideAStructWithNoNameHasTheStructsKey(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "type S struct{ X int }\n\ntype A = S\n\ntype T struct{ X int }\n\nfunc F(a struct{ F A }, s struct{ F S }, u struct{ F T }) int { return a.F.X + s.F.X + u.F.X }"), "F")
	a, s, u := f.Params[0].Type, f.Params[1].Type, f.Params[2].Type
	if a.Key != s.Key {
		t.Errorf("the struct with the alias has the key %q, the one with the struct %q", a.Key, s.Key)
	}
	if u.Key == s.Key {
		t.Errorf("two structs of defined types share the key %q", u.Key)
	}
}

// Two packages that alias one struct and embed it give one Go type, as Go
// says: the struct holding it has one key whichever package's alias it
// embeds. A struct embedding the struct by its own name has a field of
// another name, so it is another type, and so is one with a field of that
// name that is not embedded.
func TestAStructEmbeddingAnAliasFromEitherPackageHasOneKey(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"base/base.go": "package base\n\ntype S struct{ X int }\n",
		"a/a.go":       "package a\n\nimport \"" + module + "/base\"\n\ntype A = base.S\n",
		"b/b.go":       "package b\n\nimport \"" + module + "/base\"\n\ntype A = base.S\n",
		"lib/lib.go": "package lib\n\nimport (\n\t\"" + module + "/a\"\n\t\"" + module + "/b\"\n\t\"" + module + "/base\"\n)\n\n" +
			"func F(x struct{ a.A }, y struct{ b.A }, z struct{ base.S }, w struct{ A base.S }) int { return x.X + y.X + z.X + w.A.X }\n",
	})
	f := mustRead(t, r, "F")
	x, y, z, w := f.Params[0].Type, f.Params[1].Type, f.Params[2].Type, f.Params[3].Type
	if x.Key != y.Key {
		t.Errorf("struct{ a.A } has the key %q, struct{ b.A } %q", x.Key, y.Key)
	}
	if z.Key == x.Key {
		t.Errorf("struct{ base.S } shares the key %q with struct{ a.A }", z.Key)
	}
	if w.Key == x.Key {
		t.Errorf("struct{ A base.S } shares the key %q with struct{ a.A }", w.Key)
	}
}

func TestAStructOfUnexportedFieldsHasAKeyForItsPackage(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"base/base.go": "package base\n\ntype S struct{ X int }\n",
		"a/a.go":       "package a\n\nimport \"" + module + "/base\"\n\ntype hidden = base.S\n\ntype T = struct{ hidden }\n\ntype U = struct{ n int }\n",
		"b/b.go":       "package b\n\nimport \"" + module + "/base\"\n\ntype hidden = base.S\n\ntype T = struct{ hidden }\n\ntype U = struct{ n int }\n",
		"lib/lib.go": "package lib\n\nimport (\n\t\"" + module + "/a\"\n\t\"" + module + "/b\"\n)\n\n" +
			"func F(x a.T, y b.T, u a.U, v b.U) int { return x.X + y.X }\n",
	})
	f := mustRead(t, r, "F")
	if x, y := f.Params[0].Type, f.Params[1].Type; x.Key == y.Key {
		t.Errorf("a.T and b.T share the key %q", x.Key)
	}
	if u, v := f.Params[2].Type, f.Params[3].Type; u.Key == v.Key {
		t.Errorf("a.U and b.U share the key %q", u.Key)
	}
}

func TestATagCannotSpellAnEmbeddedField(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"base/base.go": "package base\n\ntype S struct{ X int }\n",
		"lib/lib.go": "package lib\n\nimport \"" + module + "/base\"\n\n" +
			"func F(x struct{ base.S }, y struct{ S base.S \"\\x00embedded\\x00\" }) int { return x.X + y.S.X }\n",
	})
	f := mustRead(t, r, "F")
	if x, y := f.Params[0].Type, f.Params[1].Type; x.Key == y.Key {
		t.Errorf("an embedded field and a tagged one share the key %q", x.Key)
	}
}

// An alias inside a slice inside a struct with no name is the type it names:
// struct{ X []I } and struct{ X []int } are one type when I = int.
func TestAnAliasInsideASliceHasTheTypesKey(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "type I = int\n\ntype N int\n\nfunc F(a struct{ X []I }, b struct{ X []int }, c struct{ X []N }) int { return len(a.X) + len(b.X) + len(c.X) }"), "F")
	a, b, c := f.Params[0].Type, f.Params[1].Type, f.Params[2].Type
	if a.Key != b.Key {
		t.Errorf("the struct with the alias has the key %q, the one with int %q", a.Key, b.Key)
	}
	if c.Key == b.Key {
		t.Errorf("a slice of a defined type shares the key %q", c.Key)
	}
}
