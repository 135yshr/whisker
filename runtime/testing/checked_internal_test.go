package rttesting

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// ordered is a record whose clause is lo <= hi, as a program declares one.
func ordered(name string) TypeDecl {
	return TypeDecl{
		Name: name, Type: name,
		Fields: []Field{{Name: "lo", Type: "int"}, {Name: "hi", Type: "int"}},
		Check: func(v rt.Value) {
			k := v.(*rt.Struct)
			if k.Fields["lo"].(*rt.Int).Val > k.Fields["hi"].(*rt.Int).Val {
				rt.Violated(rt.KindRequires, name, "lo <= hi", "p.wsk:1:1")
			}
		},
	}
}

// Every value generated or shrunk to meets the clauses.
func TestGeneratedRecordsMeetTheirClauses(t *testing.T) {
	t.Parallel()
	g, ok := GenOf([]TypeDecl{ordered("OrderedGen")}, "OrderedGen")
	if !ok {
		t.Fatal("no generator")
	}
	r := NewRand(1)
	met := func(v rt.Value) {
		t.Helper()
		k := v.(*rt.Struct)
		if k.Fields["lo"].(*rt.Int).Val > k.Fields["hi"].(*rt.Int).Val {
			t.Fatalf("made %s", formatValue(v))
		}
	}
	for i := range 300 {
		v := g.Generate(r, i)
		met(v)
		for _, c := range g.Shrink(v) {
			met(c)
		}
	}
}

// A call given a record no program could make is refused, as one the
// function's own requires refuses is.
func TestServeCallsRefusesAnArgumentThatBreaksItsTypesClause(t *testing.T) {
	t.Parallel()
	Declare(ordered("OrderedCall"))
	var out strings.Builder
	serveCalls(strings.NewReader("lo\t{1,2}\nlo\t{2,1}\nall\t[{1,2},{3,0}]\n"), &out, []CallTarget{
		{Name: "lo", Params: []string{"r"}, TypeNames: []string{"OrderedCall"},
			Fn: func(args ...rt.Value) rt.Value { return args[0].(*rt.Struct).Fields["lo"] }},
		{Name: "all", Params: []string{"rs"}, TypeNames: []string{"list[OrderedCall]"},
			Fn: func(...rt.Value) rt.Value { return rt.NewInt(0) }},
	})
	want := CallMark + "\tok\t1\n" + CallMark + "\trefused\n" + CallMark + "\trefused\n"
	if out.String() != want {
		t.Errorf("answered %q, want %q", out.String(), want)
	}
}
