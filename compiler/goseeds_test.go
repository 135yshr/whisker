package compiler

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

func TestSignatureOfLeavesNamesOut(t *testing.T) {
	signatures := func(source string) map[string]string {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "p.go", source, 0)
		if err != nil {
			t.Fatal(err)
		}
		conf := types.Config{Importer: importer.Default()}
		pkg, err := conf.Check("example.com/p", fset, []*ast.File{f}, nil)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, name := range pkg.Scope().Names() {
			if fn, ok := pkg.Scope().Lookup(name).(*types.Func); ok {
				out[name] = signatureOf(fn)
			}
		}
		return out
	}
	older := signatures(`package p
func A(t int) (at int, err error) { return }
func G[T any, U comparable](x T, y U) []T { return nil }
func V(n ...int) {}
func C(x int) {}`)
	newer := signatures(`package p
func A(n int) (int, error) { return 0, nil }
func G[E any, K comparable](a E, b K) []E { return nil }
func V(m ...int) {}
func C(x []int) {}`)
	for _, name := range []string{"A", "G", "V"} {
		if older[name] != newer[name] {
			t.Errorf("%s: %q and %q differ in names alone", name, older[name], newer[name])
		}
	}
	if older["C"] == newer["C"] {
		t.Errorf("C: a changed type is not seen: %q", older["C"])
	}
	if want := "func(...int)"; older["V"] != want {
		t.Errorf("V is %q, want %q", older["V"], want)
	}
}
