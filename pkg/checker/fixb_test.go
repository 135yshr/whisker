package checker_test

import (
	"strings"
	"testing"
)

func TestAliasIsTransparentInFunctionSignatures(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `type Num = Int
fn dbl(n Num) Num {
  n * 2
}
fn mk() Num {
  5
}
a Int := mk()
b := dbl(4)
c Num := dbl(a)
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestStructConstructorChecksArgumentTypes(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `type Point struct { x Int, y Int }
p := Point("a", 2)
`)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "Field x of Point expects Int but got String") {
		t.Fatalf("want one field type error, got %v", errs)
	}
	_, errs = check(t, `type Point struct { x Int, y Int }
p := Point(1, 2)
q := fn(v) { Point(v, 2) }
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestDuplicateFunctionDeclaration(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `fn f() Int { 1 }
fn f() Int { 2 }
`)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "Function f is already declared") {
		t.Fatalf("want a duplicate function error, got %v", errs)
	}
}
