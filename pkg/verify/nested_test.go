package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// A builtin in the function given to another says what it does of that
// function's element, not of one value for every element. Each case is a
// function of an exact input, so it has one result, which a run shows: the
// contract that names it holds, and the one that denies it does not.
func TestABuiltinInsideAnotherSeesEachElement(t *testing.T) {
	t.Parallel()
	const xs, ys = "xs == [123456, 2]", "ys == [123456]"
	const lists = "xs List[Int], ys List[Int]"
	const args = "[123456, 2], [123456]"
	const sameEnsures = "fn same(a Int, b Int) Bool\n  ensures result == (a == b)\n{\n  a == b\n}\n\n"
	const sameBody = "fn same(a Int, b Int) Bool {\n  a == b\n}\n\n"
	for name, c := range map[string]struct {
		decls, params, requires, body, result, args string
		// unproved is set where the true contract is beyond what is
		// proved: it is then only not to be refuted.
		unproved bool
	}{
		"filter in filter": {body: "len(filter(xs, fn(x) { len(filter(ys, fn(y) { y == x })) == 1 }))", result: "1"},
		"map in filter":    {body: "len(filter(xs, fn(x) { len(filter(map(ys, fn(y) { y == x }), fn(b) { b })) == 1 }))", result: "1"},
		"filter in map":    {body: "fold(map(xs, fn(x) { len(filter(ys, fn(y) { y == x })) }), 0, fn(a, b) { a * 10 + b })", result: "10"},
		"fold in map":      {body: "fold(map(xs, fn(x) { fold(ys, x, fn(a, y) { a - y }) }), 0, fn(a, b) { a * 10 + b })", result: "-123454"},
		"parMap":           {body: "fold(parMap(xs, fn(x) { len(filter(ys, fn(y) { y == x })) }), 0, fn(a, b) { a * 10 + b })", result: "10"},
		"filter in fold, of the accumulator": {
			requires: "xs == [5, 7] && ys == [5, 8]", args: "[5, 7], [5, 8]",
			body:   "fold(xs, 0, fn(a, x) { a + len(filter(ys, fn(y) { y - x == a })) + 1 })",
			result: "3",
		},
		"fold in fold": {
			requires: "xs == [1, 2] && ys == [3]", args: "[1, 2], [3]",
			body:   "fold(xs, 0, fn(a, x) { fold(ys, a, fn(b, y) { b * 3 + y + x }) })",
			result: "17",
		},
		"three levels": {
			body:   "len(filter(xs, fn(x) { len(filter(ys, fn(y) { len(filter(ys, fn(z) { z == x && y == z })) == 1 })) == 1 }))",
			result: "1",
		},
		"a local of the outer function": {
			requires: "xs == [61728, 2] && ys == [123456]", args: "[61728, 2], [123456]",
			body:   "len(filter(xs, fn(x) {\n    d := x * 2\n    len(filter(ys, fn(y) { y == d })) == 1\n  }))",
			result: "1",
		},
		"a lambda bound in the outer function": {body: "len(filter(xs, fn(x) {\n    eq := fn(y) { y == x }\n    len(filter(ys, eq)) == 1\n  }))", result: "1"},
		"a local that holds a builtin":         {body: "len(filter(xs, fn(x) {\n    n := len(filter(ys, fn(y) { y == x }))\n    len(filter(ys, fn(z) { n == 1 })) == 1\n  }))", result: "1"},
		"the list depends on the element":      {body: "len(filter(xs, fn(x) { len(filter([x, 1], fn(y) { y == x })) == 2 }))", result: "0"},
		"a named function with a body":         {decls: sameBody, body: "len(filter(xs, fn(x) { len(filter(ys, fn(y) { same(y, x) })) == 1 }))", result: "1"},
		"a named function with a contract": {
			decls: sameEnsures, body: "len(filter(xs, fn(x) { len(filter(ys, fn(y) { same(y, x) })) == 1 }))", result: "1",
			unproved: true,
		},
		"the bytes of the element": {
			params: "ss List[String]", requires: `ss == ["a", "b"]`, args: `["a", "b"]`,
			body:     "len(filter(ss, fn(s) { len(filter(toBytes(s), fn(b) { b == 97 })) == 0 }))",
			result:   "1",
			unproved: true,
		},
		"the runes of the element": {
			params: "ss List[String]", requires: `ss == ["a", "b"]`, args: `["a", "b"]`,
			body:     "len(filter(ss, fn(s) { len(filter(toRunes(s), fn(r) { r == 'a' })) == 0 }))",
			result:   "1",
			unproved: true,
		},
		"a filter of bytes by the element": {
			requires: "xs == [97, 2]", params: "xs List[Int]", args: "[97, 2]",
			body:   `len(filter(xs, fn(x) { len(filter(toBytes("abc"), fn(b) { b == x })) == 1 }))`,
			result: "1",
		},
		"a filter of runes by the element": {
			params: "xs List[Int], s String", requires: `xs == [97, 2] && s == "abc"`, args: `[97, 2], "abc"`,
			body:   "len(filter(xs, fn(x) { len(filter(toRunes(s), fn(r) { r == 'a' && x == 97 })) == 1 }))",
			result: "1",
		},
		"a callee opened in the outer function": {
			decls: "fn count(ys List[Int], x Int) Int {\n  len(filter(ys, fn(y) { y == x }))\n}\n\n",
			body:  "len(filter(xs, fn(x) { count(ys, x) == 1 }))", result: "1",
		},
		"a named function as the outer function": {
			decls: "fn count(x Int) Int {\n  len(filter([123456], fn(y) { y == x }))\n}\n\n",
			body:  "fold(map(xs, count), 0, fn(a, b) { a % 10 * 10 + b })", result: "10",
		},
		"in a requires clause": {
			requires: xs + " && " + ys + " && len(filter(xs, fn(x) { len(filter(ys, fn(y) { y == x })) == 1 })) == 1", args: args,
			body: "len(filter(xs, fn(x) { x == 2 }))", result: "1",
		},
		"filter in fold, by the element": {
			requires: "xs == [1, 2] && ys == [1]", args: "[1, 2], [1]",
			body:   "fold(xs, 0, fn(a, x) { if len(filter(ys, fn(y) { y == x })) == 1 { a % 10 * 10 + 1 } else { a % 10 * 10 + 2 } })",
			result: "12",
		},
		"the keys of a dict of the element": {
			body:   "len(filter(xs, fn(x) { filter(keys({\"a\": x}), fn(k) { x == 2 && k == \"a\" }) == [] }))",
			result: "1",
		},
		"values of a type with clauses": {
			decls:  "type Range struct { lo Int, hi Int }\n  requires lo <= hi\n\n",
			body:   "fold(map(xs, fn(x) { len(filter(map(ys, fn(y) { Range(x, x + y) }), fn(r) { r.lo == 123456 })) }), 0, fn(a, b) { a * 10 + b })",
			result: "10",
		},
		"filter in fold, by the accumulator alone": {
			requires: "xs == [0, 0] && ys == [0]", args: "[0, 0], [0]",
			body:   "fold(xs, 0, fn(a, x) { a % 10 * 10 + len(filter(ys, fn(y) { y == a })) + 1 })",
			result: "21",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if c.params == "" {
				c.params = lists
			}
			if c.requires == "" {
				c.requires, c.args = xs+" && "+ys, args
			}
			src := func(op string) string {
				return c.decls + "fn f(" + c.params + ") Int\n  requires " + c.requires + "\n  ensures result " + op + " " + c.result + "\n{\n  " + c.body + "\n}\n\n"
			}
			call := []string{"f(" + c.args + ")"}
			runsClean(t, src("=="), call)
			if err := runProgram(t, src("!=")+"print("+call[0]+")\n"); err == nil || !strings.Contains(err.Error(), "contract violated") {
				t.Fatalf("the run of the false contract: %v", err)
			}
			switch rep := run(t, src("=="), "f"); {
			case c.unproved && rep.Status == verify.Counterexample:
				t.Errorf("the true contract is refuted: %s", rep.Detail)
			case !c.unproved:
				wantStatus(t, rep, verify.Proved)
			}
			if rep := run(t, src("!="), "f"); rep.Status == verify.Proved {
				t.Errorf("the false contract is proved")
			}
		})
	}
}

// What the inner function can do wrong is asked for each element of the outer
// one, with what it depends on there.
func TestAnObligationInTheInnerFunctionDependsOnTheOuterElement(t *testing.T) {
	t.Parallel()
	const pos = "fn pos(n Int) Int\n  requires n > 0\n  ensures result == n\n{\n  n\n}\n\n"
	for name, c := range map[string]struct {
		decls, body, good, bad, violates string
	}{
		"a divisor": {
			body: "map(ys, fn(y) { y / x })", good: "[5, 2]", bad: "[5, 0]",
			violates: "the divisor in y / x is not zero",
		},
		"an overflow": {
			body: "map(ys, fn(y) { y + x })", good: "[5, 6]", bad: "[5, 9223372036854775807]",
			violates: "y + x does not overflow",
		},
		"a requires of a callee": {
			decls: pos, body: "map(ys, fn(y) { pos(y - x) })", good: "[5, 6]", bad: "[5, 60]",
			violates: "the call pos(y - x) satisfies requires n > 0 of pos",
		},
		"a divisor in a function of the keys": {
			body: "if filter(keys({\"a\": 1}), fn(k) { 10 / x == 99 }) == [] { [x] } else { [x, x] }", good: "[5, 2]", bad: "[5, 0]",
			violates: "the divisor in 10 / x is not zero",
		},
		"a clause of a type": {
			decls: "type Range struct { lo Int, hi Int }\n  requires lo <= hi\n\n",
			body:  "map(ys, fn(y) { Range(x, y) })", good: "[5, 6]", bad: "[5, 60]",
			violates: "the call Range(x, y) satisfies requires lo <= hi of Range",
		},
		"a divisor of the accumulator": {
			body: "[fold([10, 10], 0, fn(b, y) { b + y / (x - b) })]", good: "[50, 20]", bad: "[50, 3]",
			violates: "the divisor in y / (x - b) is not zero",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := func(xs string) string {
				return c.decls + "fn f(xs List[Int], ys List[Int]) Int\n  requires xs == " + xs + " && ys == [10]\n  ensures result == 2\n{\n  fold(xs, 0, fn(a, x) { a + len(" + c.body + ") })\n}\n\n"
			}
			wantStatus(t, run(t, src(c.good), "f"), verify.Proved)
			runsClean(t, src(c.good), []string{"f(" + c.good + ", [10])"})
			wantCounterexample(t, run(t, src(c.bad), "f"), "", c.violates)
			if err := runProgram(t, src(c.bad)+"print(f("+c.bad+", [10]))\n"); err == nil {
				t.Error("the run does not fail")
			}
		})
	}
}

// A call the confirmation of a counterexample cuts, a function that calls
// itself, is not one value for every element either: with one, the function
// is not expanded, and the counterexample is not said to be confirmed by it.
func TestARecursiveCalleeInTheFunctionIsNotOneValue(t *testing.T) {
	t.Parallel()
	const src = "fn tri(n Int) Int\n  requires n >= 0 && n < 100\n{\n  if n == 0 { 0 } else { n + tri(n - 1) }\n}\n\n" +
		"fn f(xs List[Int]) Int\n  requires xs == [2, 4]\n  ensures result == 1\n{\n  len(filter(xs, fn(x) { tri(x) == 3 }))\n}\n"
	if rep := run(t, src, "f"); rep.Status == verify.Counterexample {
		t.Errorf("the true contract is refuted: %s", rep.Detail)
	}
}

// The rune a function given to a function of strings takes is a parameter of
// it, not a value left open: a function given to filter may call one.
func TestAFunctionOfRunesInAFunctionGivenToFilter(t *testing.T) {
	t.Parallel()
	const lib = "import \"strings\"\n\nfunc isB(r rune) bool { return r == 'b' }\n\nfunc TrimB(s string) string { return strings.TrimFunc(s, isB) }\n"
	for name, body := range map[string]string{
		"alone":  "len(filter(ss, fn(s) { lib.trimB(s) == \"a\" }))",
		"nested": "len(filter(ss, fn(s) { len(filter(ss, fn(u) { lib.trimB(u) == s })) == 1 }))",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "fn f(ss List[String]) Int\n  ensures result <= len(ss)\n{\n  " + body + "\n}\n"
			wantStatus(t, goRun(t, lib, src, "f"), verify.Proved)
		})
	}
}

// Whether a slice of Go is nil, where the model leaves it open, would be one
// answer for every element: it is refused in a function given to filter.
func TestAnOpenNilOfGoInAFunctionGivenToFilterIsRefused(t *testing.T) {
	t.Parallel()
	const lib = "package lib\n\nimport \"encoding/json\"\n\nfunc ElemJSON(x int) string {\n\ta := [][]int{nil, {}}\n\tb, err := json.Marshal(a[x])\n\tif err != nil {\n\t\treturn \"err\"\n\t}\n\treturn string(b)\n}\n"
	const src = "fn f(xs List[Int]) Int\n  requires xs == [0, 1]\n  ensures result != 1\n{\n  len(filter(xs, fn(x) { lib.elemJSON(x) == \"null\" }))\n}\n"
	_, err := goTranslate(t, map[string]string{"lib/lib.go": lib}, "amd64", src, "f")
	if err == nil || !strings.Contains(err.Error(), "asks whether a slice of Go is nil") {
		t.Errorf("got %v", err)
	}
}
