package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/types"
)

const optionDecls = `type Option[T] struct {
  Some(value T)
  None
}
type Pair[A, B] struct { first A, second B }
fn id[T](x T) T { x }
fn mapOption[A, B](o Option[A], f fn(A) B) Option[B] {
  match o {
    Some(x) => Some(f(x)),
    None => None
  }
}
fn unwrapOr[T](o Option[T], default T) T {
  match o {
    Some(x) => x,
    None => default
  }
}
`

func TestGenericInference(t *testing.T) {
	t.Parallel()
	info, errs := check(t, optionDecls+`a := id(1)
b := id("s")
c := Some(1)
d := Pair(1, "x")
e := mapOption(Some(1), fn(x) { x + 1 })
f := mapOption(Some(1), fn(x) { toString(x) })
g := unwrapOr(Some(2.5), 0.5)
h := map([1, 2], fn(x) { x * 2 })
i := map([1, 2], fn(x) { toString(x) })
j := fold([1, 2], 0.5, fn(acc, x) { acc + 1.5 })
k := head(["a"])
l := filter([1, 2], fn(x) { x > 1 })
m := None
n := id(head([]))
o := Some(Some(1))
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	want := map[string]string{
		"a": "int", "b": "string", "c": "Option[int]", "d": "Pair[int, string]",
		"e": "Option[int]", "f": "Option[string]", "g": "float",
		"h": "List[int]", "i": "List[string]", "j": "float", "k": "Option[string]",
		"l": "List[int]", "m": "Option[any]", "n": "Option[any]", "o": "Option[Option[int]]",
	}
	for name, w := range want {
		if got := info.VarTypes[name].String(); got != w {
			t.Errorf("%s: got %s, want %s", name, got, w)
		}
	}
}

func TestGenericPatternBindsTheArgument(t *testing.T) {
	t.Parallel()
	_, errs := check(t, optionDecls+`fn f(o Option[Int]) String {
  match o {
    Some(n) => n + 1,
    None => 0
  }
}`)
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "expected String but got Int") {
		t.Fatalf("got %v", errs)
	}
	_, errs = check(t, optionDecls+`fn f(o Option[Int]) Int {
  match o {
    Some(n) => n + 1,
    None => 0
  }
}`)
	if len(errs) > 0 {
		t.Fatalf("unexpected: %v", errs)
	}
}

func TestGenericExhaustiveness(t *testing.T) {
	t.Parallel()
	_, errs := check(t, optionDecls+`fn f(o Option[Int]) Int {
  match o {
    Some(n) => n
  }
}`)
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "None") {
		t.Fatalf("expected a missing None, got %v", errs)
	}
}

func TestGenericErrors(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, src, want string }{
		{"no operators", "fn f[T](a T, b T) Bool { a == b }", "cannot use == on T"},
		{"unconstrained order", "fn f[T](a T, b T) Bool { a < b }", "[T ordered]"},
		{"comparable is not ordered", "fn f[T comparable](a T, b T) Bool { a < b }", "[T ordered]"},
		{"no arithmetic", "fn f[T ordered](a T, b T) T { a + b }", "cannot use + on T"},
		{"ordered ok on ordered", "fn f[T ordered](a T, b T) Bool { a >= b }\nprint(f(1, 2))", ""},
		{"comparable ok", "fn f[T comparable](a T, b T) Bool { a != b }\nprint(f(\"a\", \"b\"))", ""},
		{"conflicting arguments", "fn f[T](a T, b T) T { a }\nprint(f(1, \"a\"))", "Argument 2: expected Int but got String"},
		{"constraint not met", "fn f[T ordered](a T, b T) T { a }\nprint(f([1], [2]))", "T must be ordered"},
		{"list mismatch", "xs List[String] := [1, 2]", "declared as List[String] but assigned List[Int]"},
		{"generic mismatch", "type Box[T] struct { v T }\nb Box[Int] := Box(\"s\")", "declared as Box[Int] but assigned Box[String]"},
		{"argument count", "type Box[T] struct { v T }\nb Box[Int, Int] := Box(1)", "Box takes 1 type argument(s) but 2 are given"},
		{"not generic", "b Int[String] := 1", "int is not a generic type"},
		{"opaque body", "fn f[T](a T) Int { a }", "expected Int"},
		{"lambda param typed", "fn ap[A](a A, f fn(A) A) A { f(a) }\nprint(ap(1, fn(s) { s + \"x\" }))", "Cannot add Int and String"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var errs []string
			_, cerrs := check(t, tt.src)
			for _, e := range cerrs {
				errs = append(errs, e.Message)
			}
			joined := strings.Join(errs, "\n")
			if tt.want == "" {
				if joined != "" {
					t.Fatalf("unexpected: %s", joined)
				}
				return
			}
			if !strings.Contains(joined, tt.want) {
				t.Fatalf("got %q, want it to contain %q", joined, tt.want)
			}
		})
	}
}

func TestGradualFallbackIsNeverAnError(t *testing.T) {
	t.Parallel()
	_, errs := check(t, optionDecls+`a := id(head([]))
b Int := id(1)
c := unwrapOr(None, 5)
d := mapOption(None, fn(x) { x })
e List[Int] := map([], fn(x) { x })
f Option[Int] := None
g List := [1, 2]
h List[Int] := g
i := id(g)
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected: %v", errs)
	}
}

func TestGenericAliasExpands(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `type Pred[T] = fn(T) Bool
fn keep[T](xs List[T], ok Pred[T]) List[T] { filter(xs, ok) }
a := keep([1, 2, 3], fn(n) { n > 1 })
b Pred[Int] := fn(n) { n > 1 }
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected: %v", errs)
	}
	if got := info.VarTypes["a"].String(); got != "List[int]" {
		t.Errorf("a: %s", got)
	}
}

func TestErasedTypesReachTheBackEnds(t *testing.T) {
	t.Parallel()
	info, errs := check(t, optionDecls+`x := id(1)`)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	ft := info.FuncTypes["id"]
	if len(ft.TypeParams) != 1 {
		t.Fatalf("id has no type parameters: %+v", ft)
	}
	for expr, ty := range info.ExprTypes {
		if types.HasVar(ty) {
			t.Errorf("%T still has an unerased type variable: %s", expr, ty)
		}
	}
}
