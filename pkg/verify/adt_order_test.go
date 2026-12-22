package verify_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/verify"
)

// A struct may name a type declared after it. Its field is then the whole of
// that type, not an empty one: two Outers that differ inside are not equal.
func TestAFieldOfATypeDeclaredLaterKeepsItsFields(t *testing.T) {
	t.Parallel()
	for name, decls := range map[string]string{
		"struct later": "type Outer struct { inner Inner }\ntype Inner struct { v Int }\n",
		"struct first": "type Inner struct { v Int }\ntype Outer struct { inner Inner }\n",
		"sum later":    "type Outer struct { inner Shape }\ntype Shape struct {\n  Circle(r Int)\n  Dot\n}\n",
		"two deep":     "type Outer struct { mid Mid }\ntype Mid struct { inner Inner }\ntype Inner struct { v Int }\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := mustTranslate(t, decls+"fn same(a Outer, b Outer) Bool\n  ensures result\n{\n  a == b\n}\n", "same")
			if rep := solveWith(t, v); rep.Status != verify.Counterexample {
				t.Errorf("two Outers can differ: %v %s", rep.Status, rep.Detail)
			}
		})
	}
}

// Each type of a chain names the one before it twice. Built again at every
// reference, T40 would be 2^40 leaves; built once each, it is 41 datatypes.
func TestAChainOfTypesIsBuiltOnceEach(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("type T0 struct { n Int }\n")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&b, "type T%d struct { left T%d, right T%d }\n", i, i-1, i-1)
	}
	b.WriteString("fn same(a T40, b T40) Bool\n  ensures result == (a == b)\n{\n  a == b\n}\n")
	type read struct {
		v   *verify.Verification
		err error
	}
	done := make(chan read, 1)
	go func() {
		v, err := translate(t, b.String(), "same")
		done <- read{v, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatal(r.err)
		}
		v := r.v
		if len(v.Obligations) == 0 {
			t.Fatal("no obligation")
		}
		if n := strings.Count(v.Obligations[0].Script, "declare-datatypes"); n != 41 {
			t.Errorf("want 41 datatypes, got %d", n)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the chain was not read in 10 seconds")
	}
}

// A constructor reached through a pipe is the same constructor, and None in a
// binding that says its type takes the type from the binding.
func TestAPipedConstructorAndAnAnnotatedNoneAreRead(t *testing.T) {
	t.Parallel()
	const point = "type Point struct { x Int }\n"
	cases := []struct {
		name, src, fn string
		want          verify.Status
	}{
		{"a pipe into a constructor", point + `fn byPipe(x Int) Point
  ensures result == Point(x)
{
  x |> Point()
}
`, "byPipe", verify.Proved},
		{"a wrong promise about a piped constructor", point + `fn byPipe(x Int) Point
  ensures result == Point(x + 1)
{
  x |> Point()
}
`, "byPipe", verify.Counterexample},
		{"None in an annotated binding", `fn none(n Int) Bool
  ensures result
{
  o Option[Int] := None
  o == None
}
`, "none", verify.Proved},
		{"None in an annotated binding is not Some", `fn none(n Int) Bool
  ensures result
{
  o Option[Int] := None
  o == Some(n)
}
`, "none", verify.Counterexample},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rep := run(t, tc.src, tc.fn)
			if rep.Status != tc.want {
				t.Errorf("status %v, want %v (%s, violates %q)", rep.Status, tc.want, rep.Detail, rep.Violates)
			}
		})
	}
}

// Box[Int] and Box[UInt] share a declaration in the script, but a field of each
// keeps its own signedness, however deep it is.
func TestABoxOfIntIsNotABoxOfUInt(t *testing.T) {
	t.Parallel()
	const box = "type Box[T] struct { v T }\n"
	for name, src := range map[string]string{
		"one deep": box + `fn nonnegative(a Box[UInt], b Box[Int]) Bool
  ensures result
{
  b.v >= 0
}
`,
		"two deep": box + `fn nonnegative(a Box[Box[UInt]], b Box[Box[Int]]) Bool
  ensures result
{
  b.v.v >= 0
}
`,
		"through an alias": "type Id[T] = T\n" + box + `fn nonnegative(a Box[Id[UInt]], b Box[Id[Int]]) Bool
  ensures result
{
  b.v >= 0
}
`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rep := run(t, src, "nonnegative")
			if rep.Status != verify.Counterexample {
				t.Errorf("an Int can be negative: %v %s", rep.Status, rep.Detail)
			}
		})
	}
}

// A type that contains itself is still refused, however often it was read
// before as a part of another type.
func TestATypeThatContainsItselfIsStillRefused(t *testing.T) {
	t.Parallel()
	_, err := translate(t, "type Leaf struct { n Int }\ntype Node struct { a Leaf, b Leaf, next Node }\nfn f(x Node) Bool\n  ensures result || !result\n{\n  true\n}\n", "f")
	if err == nil || !strings.Contains(err.Error(), "contains itself") {
		t.Fatalf("want a refusal of a recursive type, got %v", err)
	}
}
