package checker_test

import (
	"strings"
	"testing"
)

const callbackDecls = `fn size(s String) Int { len(s) }
fn inc(n Int) Int { n + 1 }
fn half(x Float) Float { x / 2.0 }
fn big(n UInt) Int { 1 }
fn show(x Dynamic) Int { 1 }
fn id[T](x T) T { x }
fn same[T comparable](x T) Bool { x == x }
fn add(a Int, b Int) Int { a + b }
fn label(a Int, b String) Int { a }
fn word(a Int, b Int) String { "w" }
fn second[A, B](a A, b B) B { b }
fn total(ns List[Int]) Int { len(ns) }
fn words(ss List[String]) Int { len(ss) }
fn apply(g fn(String) Int) Int { g("a") }
fn maybe(o Option[String]) Int { 1 }
fn pair(p (Int, String)) Int { 1 }
fn pos(n Int) Int
  requires n > 0
{ n }
type UserId Int
fn user(u UserId) Int { 1 }
type Name struct { text String }
type Entry struct { id Int, text String }
type Box[T comparable] struct { value T }
type Token struct {
  Word(text String)
  Stop
}
`

// sideBySide is a call of a builtin with a callback, and the call written out
// that it is to agree with: both accepted, or both refused.
type sideBySide struct {
	name    string
	builtin string
	direct  string
	// want is what the one error about the builtin's call says; "" means the
	// program is accepted.
	want string
}

func runSideBySide(t *testing.T, cases []sideBySide) {
	t.Helper()
	for _, tc := range cases {
		for _, strict := range []bool{false, true} {
			mode := "loose"
			if strict {
				mode = "strict"
			}
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				t.Parallel()
				got := strictErrs(t, callbackDecls+tc.builtin+"\n", strict, nil)
				direct := strictErrs(t, callbackDecls+tc.direct+"\n", strict, nil)
				if tc.want == "" {
					if got != "" || direct != "" {
						t.Errorf("unexpected errors:\nbuiltin: %s\ndirect: %s", got, direct)
					}
					return
				}
				if !strings.Contains(got, tc.want) || strings.Count(got, "\n") != 1 {
					t.Errorf("errors = %q, want the one containing %q", got, tc.want)
				}
				if direct == "" {
					t.Errorf("the call written out is accepted: %s", tc.direct)
				}
			})
		}
	}
}

// What a builtin passes to its callback has to be what the callback takes, as
// an argument of a call written out has (#277).
func TestCallbackParameterTypes(t *testing.T) {
	t.Parallel()
	const notString = "Argument 1 of size, which map calls: expected String but got Int"
	runSideBySide(t, []sideBySide{
		{name: "map", builtin: "print(map([1], size))", direct: "print(size(1))", want: notString},
		{name: "a pipe", builtin: "print([1] |> map(size))", direct: "print(1 |> size)", want: "expected String but got Int"},
		{name: "parMap", builtin: "print(parMap([1], size))", direct: "print(size(1))", want: "which parMap calls"},
		{name: "filter", builtin: "print(filter([1], fn(s String) { true }))", direct: "print(size(1))",
			want: "Argument 1 of the function, which filter calls: expected String but got Int"},
		{name: "find", builtin: "print(find([1], fn(s String) { true }))", direct: "print(size(1))", want: "which find calls"},
		{name: "flatMap", builtin: "print(flatMap([1], fn(s String) { [s] }))", direct: "print(size(1))", want: "which flatMap calls"},
		{name: "each", builtin: "each([1], fn(s String) { print(s) })", direct: "print(size(1))", want: "which each calls"},
		{name: "a lambda", builtin: "print(map([1], fn(s String) { len(s) }))", direct: "print((fn(s String) { len(s) })(1))",
			want: "Argument 1 of the function, which map calls: expected String but got Int"},
		{name: "a binding", builtin: "g := size\nprint(map([1], g))", direct: "g := size\nprint(g(1))", want: "Argument 1 of g, which map calls"},
		{name: "a parameter", builtin: "fn f(g fn(String) Int) List[Int] { map([1], g) }", direct: "fn f(g fn(String) Int) Int { g(1) }",
			want: "Argument 1 of g, which map calls: expected String but got Int"},
		{name: "a partial application", builtin: "print(map([1], label(2)))", direct: "print(label(2)(1))",
			want: "Argument 1 of the function, which map calls: expected String but got Int"},
		{name: "a composition", builtin: "print(map([1], size >> inc))", direct: "print((size >> inc)(1))",
			want: "Argument 1 of the function, which map calls: expected String but got Int"},
		{name: "a constructor applied in part", builtin: "mk := Entry\nprint(map([2], mk(0)))", direct: "mk := Entry\nprint(mk(0)(2))",
			want: "Argument 1 of the function, which map calls: expected String but got Int"},
		{name: "contracts", builtin: "print(map([\"a\"], pos))", direct: "print(pos(\"a\"))",
			want: "Argument 1 of pos, which map calls: expected Int but got String"},
		{name: "a struct", builtin: "print(map([1], Name))", direct: "print(Name(1))",
			want: "Argument 1 of Name, which map calls: expected String but got Int"},
		{name: "a variant", builtin: "print(map([1], Word))", direct: "print(Word(1))", want: "Argument 1 of Word, which map calls"},
		{name: "a new type", builtin: "print(map([\"a\"], UserId))", direct: "print(UserId(\"a\"))",
			want: "Argument 1 of UserId, which map calls: expected Int but got String"},
		{name: "a generic struct's constraint", builtin: "print(map([inc], Box))", direct: "print(Box(inc))",
			want: "Box, which map calls: T must be comparable"},
		{name: "a generic constraint", builtin: "print(map([inc], same))", direct: "print(same(inc))",
			want: "same, which map calls: T must be comparable"},
		{name: "a generic parameter", builtin: "print(map([1], words))", direct: "print(words(1))",
			want: "expected List[String] but got Int"},
		{name: "a type parameter", builtin: "fn f[T](xs List[T]) List[Int] { map(xs, size) }", direct: "fn f[T](x T) Int { size(x) }",
			want: "expected String but got T"},

		{name: "an Int where a UInt is wanted", builtin: "print(map([1], big))", direct: "print(big(1))",
			want: "expected UInt but got Int"},
		{name: "an Int where a Float is wanted", builtin: "print(map([1], half))", direct: "print(half(1))",
			want: "expected Float but got Int"},
		{name: "an Int for a new type", builtin: "print(map([1], user))", direct: "print(user(1))",
			want: "expected UserId but got Int"},
		{name: "a new type for its underlying type", builtin: "print(map([UserId(1)], inc))", direct: "print(inc(UserId(1)))",
			want: "expected Int but got UserId"},
		{name: "inside a list", builtin: "print(map([[1]], words))", direct: "print(words([1]))",
			want: "expected List[String] but got List[Int]"},
		{name: "inside a tuple", builtin: "print(map([(1, 2)], pair))", direct: "print(pair((1, 2)))",
			want: "expected (Int, String) but got (Int, Int)"},
		{name: "inside an option", builtin: "print(map([Some(1)], maybe))", direct: "print(maybe(Some(1)))",
			want: "expected Option[String] but got Option[Int]"},
		{name: "inside a function type", builtin: "print(map([inc], apply))", direct: "print(apply(inc))",
			want: "expected fn(String) Int but got fn(Int) Int"},

		{name: "fold, an element", builtin: "print(fold([\"a\"], 0, add))", direct: "print(add(0, \"a\"))",
			want: "Argument 2 of add, which fold calls: expected Int but got String"},
		{name: "fold, the start value", builtin: "print(fold([1], \"\", add))", direct: "print(add(\"\", 1))",
			want: "Argument 1 of add, which fold calls: expected Int but got String"},
		{name: "fold, what comes back", builtin: "print(fold([1], 0, word))", direct: "print(word(word(0, 1), 1))",
			want: "Argument 1 of word, which fold calls: expected Int but got String, which it answered the time before"},
		{name: "fold, what a lambda answers", builtin: "print(fold([1], 0, fn(a Int, n Int) { \"s\" }))",
			direct: "print(add(\"s\", 1))", want: "which it answered the time before"},

		{name: "a decoder", builtin: "print(decodeMap(size, asInt))", direct: "print(size(1))",
			want: "Argument 1 of size, which decodeMap calls: expected String but got Int"},
		{name: "a decoder of several", builtin: "print(decodeMap2(add, asInt, asString))", direct: "print(add(1, \"a\"))",
			want: "Argument 2 of add, which decodeMap2 calls: expected Int but got String"},
		{name: "a decoder that goes on", builtin: "print(decodeAndThen(fn(s String) { asInt }, asInt))", direct: "print(size(1))",
			want: "which decodeAndThen calls: expected String but got Int"},

		{name: "a builtin that reads text", builtin: "print(map([1], parseInt))", direct: "print(parseInt(1))",
			want: "Argument 1 of parseInt, which map calls: parseInt takes a String, but it is given Int"},
		{name: "a builtin that converts", builtin: "print(map([\"a\"], toFloat))", direct: "print(toFloat(\"a\"))",
			want: "toFloat takes an Int or a UInt, but it is given String"},
		{name: "a builtin that asserts", builtin: "each([1], assert)", direct: "assert(1)",
			want: "assert takes a Bool, but it is given Int"},
		{name: "a builtin that takes one type", builtin: "print(map([1], upper))", direct: "print(upper(1))",
			want: "Argument 1 of upper, which map calls: upper takes a String, but it is given Int"},
	})
}

func TestCallbackTypesThatFit(t *testing.T) {
	t.Parallel()
	fine := func(name, builtin, direct string) sideBySide {
		return sideBySide{name: name, builtin: builtin, direct: direct}
	}
	runSideBySide(t, []sideBySide{
		fine("the type it takes", "print(map([\"a\"], size))", "print(size(\"a\"))"),
		fine("a parameter of any type", "print(map([1], show))", "print(show(1))"),
		fine("elements of no known type", "fn f(xs List[Dynamic]) List[Int] { map(xs, size) }", "fn f(x Dynamic) Int { size(x) }"),
		fine("a list of no known type", "fn f(xs Dynamic) List[Int] { map(xs, size) }", "fn f(x Dynamic) Int { size(x) }"),
		fine("an empty list", "print(map([], size))", "print(total([]))"),
		fine("a mixed list", "fn f(x Dynamic) List[Int] { map([x, x], size) }", "fn f(x Dynamic) Int { size(x) }"),
		fine("an empty list as an element", "print(map([[]], words))", "print(words([]))"),
		fine("a generic function", "print(map([1], id))", "print(id(1))"),
		fine("a generic constraint", "print(map([1], same))", "print(same(1))"),
		fine("a generic struct", "print(map([1], Box))", "print(Box(1))"),
		fine("a variant of any type", "print(map([1], Some))", "print(Some(1))"),
		fine("a builtin that takes anything", "print(map([1], toString))", "print(toString(1))"),
		fine("a builtin that converts", "print(map([1], toFloat))", "print(toFloat(1))"),
		fine("a lambda with no written type", "print(map([1], fn(x) { x + 1 }))", "print((fn(x) { x })(1))"),
		fine("an accumulator with no written type", "print(fold([1.5], 0, fn(a, x) { x }))", "print((fn(a, x) { x })(0, 1.5))"),
		fine("fold", "print(fold([1], 0, add))", "print(add(add(0, 1), 1))"),
		fine("fold with a generic function", "print(fold([\"a\"], 0, second))", "print(second(second(0, \"a\"), \"a\"))"),
		fine("fold from an empty list", "print(fold([1], [], fn(a List[Int], n Int) { append(a, n) }))", "print(total([]))"),
		fine("a decoder", "print(decodeMap(size, asString))", "print(size(\"a\"))"),
		fine("a decoder's constructor", "print(decodeMap(Name, field(\"text\", asString)))", "print(Name(\"a\"))"),
	})
}

// The error stands at the callback.
func TestCallbackTypeErrorPosition(t *testing.T) {
	t.Parallel()
	got := strictErrs(t, "fn size(s String) Int { len(s) }\nprint(map([1], size))\n", false, nil)
	if want := "t.wsk:2:16: "; !strings.HasPrefix(got, want) {
		t.Errorf("errors = %q, want one at %q", got, want)
	}
}
