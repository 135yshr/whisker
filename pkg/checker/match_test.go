package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/types"
)

const optionDecl = "type Option struct { Some(value), None }\n"

func TestSumStructTypes(t *testing.T) {
	info, errs := check(t, optionDecl+`
fn wrap(n Int) Option { Some(n) }
a := wrap(1)
b := None
f := Some
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	for _, name := range []string{"a", "b"} {
		st, ok := info.VarTypes[name].(types.SumType)
		if !ok || st.Name != "Option" {
			t.Errorf("%s: expected Option, got %v", name, info.VarTypes[name])
		}
	}
	ft, ok := info.VarTypes["f"].(types.FuncType)
	if !ok || len(ft.Params) != 1 || ft.Return.String() != "Option" {
		t.Errorf("f: expected a function of one argument giving Option, got %v", info.VarTypes["f"])
	}
	if _, ok := info.StructTypes["Option"]; ok {
		t.Error("a sum type has no constructor of its own")
	}
}

func TestPeekBindingsAreScopedToTheirArm(t *testing.T) {
	_, errs := check(t, optionDecl+`
fn f(o Option) Int {
  match o {
    Some(n) if n > 1 => n,
    Some(n) => n + 1,
    None => 0
  }
}
print(n)
`)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "undefined variable n") {
		t.Fatalf("expected only n undefined outside the match, got %v", errs)
	}
}

func TestPeekBindsTheFieldType(t *testing.T) {
	_, errs := check(t, `type Shape struct { Circle(r Float), Dot }
fn f(s Shape) String {
  match s { Circle(r) => r, Dot => "dot" }
}`)
	if !strings.Contains(errorsText(errs), "expected String but got Float") {
		t.Fatalf("expected the bound r to be a float, got %v", errs)
	}
}

func TestPeekExhaustiveness(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"missing variant", `print(match Some(1) { Some(x) => x })`, "does not cover None"},
		{"nested", `print(match Some(Some(1)) { Some(Some(x)) => x, None => 0 })`, "does not cover Some(None)"},
		{"guard covers nothing", `print(match Some(1) { Some(x) if x > 0 => x, None => 0 })`, "does not cover Some(_)"},
		{"known subject, no variant named", `fn f(o Option) Int { match o { 1 => 1 } }`, "does not cover Some(_)"},
		{"literal field", `print(match Some(1) { Some(0) => 0, None => 1 })`, "does not cover Some(_)"},
		{"bool literals against a known sum", `fn f(o Option) Int { match o { true => 1, false => 0 } }`, "does not cover Some(_)"},
		{"recursive sum", "type Chain struct { Link(next Chain), End }\n" + `fn f(o Chain) Int { match o { End => 0 } }`, "does not cover Link(_)"},
		{"struct in a field of unknown type", "type Point struct { x Int }\n" + `print(match Some(1) { Some(Point(_)) => 1, None => 0 })`, "does not cover Some(_)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs := check(t, optionDecl+tt.src)
			if len(errs) != 1 || !strings.Contains(errs[0].Message, tt.want) {
				t.Fatalf("expected %q, got %v", tt.want, errs)
			}
		})
	}
}

func TestPeekExhaustiveAccepted(t *testing.T) {
	for _, src := range []string{
		`print(match Some(1) { Some(x) => x, None => 0 })`,
		`print(match Some(1) { None => 0, _ => 1 })`,
		`print(match Some(Some(1)) { Some(Some(x)) => x, Some(None) => -1, None => -2 })`,
		`print(match Some(1) { Some(0) => 0, Some(n) => n, None => -1 })`,
		`print(match Some(1) { Some(x) if x > 0 => x, Some(_) => 0, None => 0 })`,
		// A match that names no variant needs a _ arm to cover what it is given.
		`print(match 3 { 1 => "one", _ => "other" })`,
		`print(match true { true => 1, false => 0 })`,
		// A sum that holds itself is covered like any other, and checking it
		// ends.
		"type Chain struct { Link(next Chain), End }\n" + `fn f(o Chain) Int { match o { _ => 0 } }`,
		"type Chain struct { Link(next Chain), End }\n" + `fn f(o Chain) Int { match o { Link(Link(_)) => 2, Link(End) => 1, End => 0 } }`,
		// A struct or a new type taken apart is covered once its fields are.
		"type Box struct { value Int }\n" + `print(match Box(2) { Box(1) => 1, Box(_) => 0 })`,
		"type Celsius Int\n" + `print(match Celsius(2) { Celsius(1) => 1, Celsius(_) => 0 })`,
	} {
		if _, errs := check(t, optionDecl+src); len(errs) > 0 {
			t.Errorf("%s: unexpected errors: %v", src, errs)
		}
	}
}

func TestPatternErrors(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"arity", `print(match Some(1) { Some(x, y) => 1, _ => 0 })`, "Some has 1 field(s) but the pattern gives 2"},
		{"other sum, known subject", "type Color struct { Red, Green }\n" + `fn f(o Option) Int { match o { Red => 0, _ => 1 } }`, "Red is a variant of Color, not of Option"},
		{"other sum, unknown subject", "type Color struct { Red, Green }\n" + `print(fn(o) { match o { Some(x) => 1, Red => 0, _ => 1 } }(None))`, "Red is a variant of Color, not of Option"},
		{"struct against a known sum", "type Box struct { value Int }\n" + `fn f(o Option) Int { match o { Box(x) => x } }`, "Box is not a variant of Option"},
		{"newtype against a known sum", "type Celsius Int\n" + `fn f(o Option) Int { match o { Celsius(x) => x, _ => 0 } }`, "Celsius is not a variant of Option"},
		{"struct beside variants, unknown subject", "type Point struct { x Int }\n" + `print(fn(o) { match o { Point(_) => 1, Some(_) => 2, None => 3 } }(None))`, "Point is not a variant of Option"},
		{"variant against a known int", "type Flag struct { Set(on Int), Unset }\n" + `fn f(o Flag) Int { match o { Set(Some(_)) => 1, _ => 0 } }`, "Some can never match a value of type Int"},
		{"variants do not cover an int field", "type Flag struct { Set(on Int), Unset }\n" + `fn f(o Flag) Int { match o { Set(Some(_)) => 1, Set(None) => 2, Unset => 0 } }`, "does not cover Set(_)"},
		{"not a constructor", `print(match 3 { Nope(x) => x, _ => 0 })`, "Nope in a pattern is not a struct, new type or variant"},
		{"bound twice", "type Pair struct { P(a, b) }\n" + `print(match P(1, 2) { P(x, x) => x })`, "x is bound twice in one pattern"},
		{"guard not bool", `print(match Some(1) { Some(x) if 5 => 1, _ => 0 })`, "Guard must be bool"},
		{"field type", "type Num struct { N(v Int) }\n" + `print(N("s"))`, "Field v of N expects Int but got String"},
		{"variant as type", `fn f(o Some) Int { 1 }`, "Some is a variant of Option, not a type"},
		{"field not in every variant", `fn f(o Option) Int { o.value }`, "None lacks it"},
		{"duplicate variant", "type Other struct { Some(x) }\n" + `print(1)`, "Type Some is already declared"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs := check(t, optionDecl+tt.src)
			found := false
			for _, e := range errs {
				if strings.Contains(e.Message, tt.want) {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected %q, got %v", tt.want, errs)
			}
		})
	}
}

func TestPureFunctionMayTakeASumApart(t *testing.T) {
	_, errs := check(t, optionDecl+`
fn get(o Option, d Int) Int {
  match o { Some(v) if v > 0 => v, _ => d }
}`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

// coversMissing reports whether msg says the match does not cover what want
// names. A missing Bool arm is named false or true; the message still says it
// in the words the checker keeps inside (hairball and yarn), so both are
// accepted.
func coversMissing(msg, want string) bool {
	canonical := strings.NewReplacer("false", "hairball", "true", "yarn").Replace(want)
	return strings.Contains(msg, want) || strings.Contains(msg, canonical)
}

// Every match has to cover what it is given, whatever it takes apart.
func TestEveryPeekIsExhaustive(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"an int", `print(match 3 { 1 => "one" })`, "does not cover every Int; add a _ arm"},
		{"a string", `print(match "a" { "a" => 1 })`, "does not cover every String; add a _ arm"},
		{"a float", `print(match 1.5 { 1.5 => 1 })`, "does not cover every Float; add a _ arm"},
		{"a range of ints", `print(match 3 { 1 .. 5 => 1, 6 .. 9 => 2 })`, "does not cover every Int; add a _ arm"},
		{"a list", `print(match [1] { [1] => 1 })`, "does not cover []"},
		{"a guarded wildcard", `print(match 3 { _ if true => 1 })`, "does not cover every Int; add a _ arm"},
		{"an unknown subject", `f := fn(x) { match x { 1 => 1 } }`, "does not cover every value; add a _ arm"},
		{"a bool missing false", `print(match true { true => 1 })`, "does not cover false"},
		{"a bool missing true", `fn f(b Bool) Int { match b { false => 1 } }`, "does not cover true"},
		{"a bool with a guard", `fn f(b Bool) Int { match b { true if true => 1, false => 0 } }`, "does not cover true"},
		{"no arms at all", `print(match 3 { })`, "does not cover every Int; add a _ arm"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs := check(t, tt.src)
			if len(errs) != 1 || !coversMissing(errs[0].Message, tt.want) {
				t.Fatalf("expected %q, got %v", tt.want, errs)
			}
		})
	}
	for _, src := range []string{
		`print(match 3 { 1 => "one", _ => "other" })`,
		`print(match "a" { _ => 1 })`,
		`f := fn(x) { match x { 1 => 1, _ => 0 } }`,
		`fn f(b Bool) Int { match b { true => 1, false => 0 } }`,
		`fn f(b Bool) Int { match b { false => 0, _ => 1 } }`,
	} {
		if _, errs := check(t, src); len(errs) > 0 {
			t.Errorf("%s: unexpected errors: %v", src, errs)
		}
	}
}

// A block arm is worth its last expression, and a function that ends in a match
// returns what each arm gives.
func TestPeekArmBlocksAndTailPeeks(t *testing.T) {
	for _, src := range []string{
		"x := match 3 { 3 => {\n y := 1\n y + 1\n }, _ => 0 }",
		"fn f(n Int, acc Int) Int {\n  match n {\n    0 => acc,\n    _ => {\n      next := acc + 1\n      f(n - 1, next)\n    }\n  }\n}",
		optionDecl + "fn g(o Option) Int {\n  match o {\n    Some(x) => x,\n    None => 0\n  }\n}",
	} {
		if _, errs := check(t, src); len(errs) > 0 {
			t.Errorf("%s: unexpected errors: %v", src, errs)
		}
	}
	for _, tt := range []struct{ src, want string }{
		{"fn f(n Int) String {\n  match n {\n    0 => \"a\",\n    _ => 1\n  }\n}", "Return type mismatch"},
		{"fn f(n Int) Int {\n  match n {\n    0 => 1\n  }\n}", "does not cover every Int"},
		{"x := match 3 { 3 => {\n y := 1\n }, _ => 0 }", ""},
	} {
		_, errs := check(t, tt.src)
		if tt.want == "" {
			continue
		}
		if len(errs) == 0 || !strings.Contains(errs[0].Message, tt.want) {
			t.Errorf("%s: expected %q, got %v", tt.src, tt.want, errs)
		}
	}
}

// There is no truthiness: where the type is known, a condition is a bool.
func TestConditionsAreBools(t *testing.T) {
	for _, tt := range []struct{ src, want string }{
		{"x := 1 && true", "Logical operator requires bool"},
		{"x := true || \"a\"", "Logical operator requires bool"},
		{"x := !\"a\"", "needs a bool"},
		{"if 1 { print(1) }", "Condition must be bool"},
		{"print(match 1 { _ if 1 => 1, _ => 0 })", "Guard must be bool"},
		{"fn id(x Int) Int { x }\nxs := filter([1, 2], id)", "needs a function that answers bool"},
	} {
		_, errs := check(t, tt.src)
		if len(errs) == 0 || !strings.Contains(errs[0].Message, tt.want) {
			t.Errorf("%s: expected %q, got %v", tt.src, tt.want, errs)
		}
	}
	for _, src := range []string{
		"x := 1 > 0 && true",
		"fn big(x Int) Bool { x > 1 }\nxs := filter([1, 2], big)",
		"f := fn(x) { !x }",
		"f := fn(x) { x || true }",
	} {
		if _, errs := check(t, src); len(errs) > 0 {
			t.Errorf("%s: unexpected errors: %v", src, errs)
		}
	}
}

// An arm that answers () does not go with arms of another type: a match that
// has no value for what it does not want answers None, an Option.
func TestPeekArmOfUnitIsNotAnyType(t *testing.T) {
	src := "x := match 9 { 1 => 5, _ => () }\nprint(x)"
	if _, errs := check(t, src); len(errs) == 0 {
		t.Error("an int arm and a unit arm are refused")
	}
	if _, errs := check(t, "x := match 9 { 1 => Some(5), _ => None }\nprint(x)"); len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, errs := check(t, "z := match 9 { 1 => 5, _ => \"s\" }"); len(errs) == 0 {
		t.Error("arms of two different types are still refused")
	}
}
