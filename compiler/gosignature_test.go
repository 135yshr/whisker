package compiler

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"strings"
	"testing"
	"time"
)

// signatures type-checks source, a package of Go, and writes each function of it
// as signatures are compared.
func signatures(t *testing.T, source string) func(name string) string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "lib.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	conf := gotypes.Config{Importer: importer.Default()}
	pkg, err := conf.Check("example.com/lib", fset, []*ast.File{file}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return func(name string) string {
		sig := pkg.Scope().Lookup(name).(*gotypes.Func).Signature()
		w := typeWriter{}
		var constraints []string
		for i := range sig.TypeParams().Len() {
			constraints = append(constraints, w.typ(sig.TypeParams().At(i).Constraint()))
		}
		return strings.Join(constraints, ", ") + " " + w.signature(sig)
	}
}

func TestTypesThatAreIdenticalAreWrittenAlike(t *testing.T) {
	t.Parallel()
	of := signatures(t, `package lib

type A = string
type B = string

func EmbedA(struct{ A })     {}
func EmbedB(struct{ B })     {}
func Field(struct{ A A })    {}
func One[E ~int | ~string]() {}
func Two[E ~string | ~int]() {}
`)
	for _, differ := range [][2]string{{"EmbedA", "EmbedB"}, {"EmbedA", "Field"}} {
		if x := of(differ[0]); x == of(differ[1]) {
			t.Errorf("%s and %s are both written %q", differ[0], differ[1], x)
		}
	}
	if x, y := of("One"), of("Two"); x != y {
		t.Errorf("the terms of a union in another order: %q and %q", x, y)
	}
}

// An interface reached by many ways is written once. It is made here, as the
// type checker of Go itself takes as long over one written in a source.
func TestAnInterfaceEmbeddedOftenIsWrittenInTime(t *testing.T) {
	t.Parallel()
	union := gotypes.NewUnion([]*gotypes.Term{gotypes.NewTerm(true, gotypes.Typ[gotypes.Int])})
	a := gotypes.NewInterfaceType(nil, []gotypes.Type{union})
	b := gotypes.NewInterfaceType(nil, []gotypes.Type{union})
	for range 40 {
		a, b = gotypes.NewInterfaceType(nil, []gotypes.Type{a, b}), gotypes.NewInterfaceType(nil, []gotypes.Type{a, b})
	}
	done := make(chan string, 1)
	go func() { done <- typeWriter{}.typ(a) }()
	select {
	case got := <-done:
		if got != "interface{~int}" {
			t.Errorf("written %q", got)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("not written in 20s")
	}
}
