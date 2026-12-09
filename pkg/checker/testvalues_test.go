package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/whisker"
)

// Each mistake with test and describe is one error that says what to write.
func TestTestValueMistakes(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"not bound", "test(\"x\", fn() { assert(true) })\n", "this Test is never used: bind it, as name := test(...)"},
		{"a list at the top", "xs := [test(\"x\", fn() { assert(true) })]\n", `xs is a List of tests, which is not run: group them, as xs := describe("...", ...)`},
		{"unknown name", "a := test(\"{nope}\", fn() { assert(true) })\n", "unknown name {nope} in test name"},
		{"a lone }", "a := test(\"a}\", fn() { assert(true) })\n", "a } in a test name is written }}"},
		{"an open {", "a := test(\"{x\", fn() { assert(true) })\n", "a { in a test name opens {name}"},
		{"a number in braces", "a := test(\"{1}\", fn() { assert(true) })\n", "{1} in a test name: write the name of a binding"},
		{"empty braces", "a := test(\"{}\", fn() { assert(true) })\n", "{} in a test name"},
		{"empty name", "a := test(\"\", fn() { assert(true) })\n", "the name of a test is empty"},
		{"a name that is not a String", "a := test(1, fn() { assert(true) })\n", "the name of a test is a String, got Int"},
		{"a body that takes something", "a := test(\"x\", fn(n) { assert(true) })\n", "the body of a test takes nothing, but this function takes 1 argument(s)"},
		{"a body that is not a function", "a := test(\"x\", 1)\n", "the body of a test is a function that takes nothing"},
		{"a body that gives a value", "a := test(\"x\", fn() {\n  assert(true)\n  1\n})\n", "the body of a test gives nothing back, but this one ends with Int"},
		{"describe of what is not tests", "a := describe(\"g\", [1, 2])\n", "describe groups a List of tests, got List[Int]"},
		{"a function in braces", "fn twice(n Int) Int { n * 2 }\na := test(\"{twice}\", fn() { assert(true) })\n", "{twice} in a test name is a function; a name shows a value"},
		{"a list taken apart at the top", "(xs, n) := ([test(\"x\", fn() { assert(true) })], 1)\n", `xs is a List of tests, which is not run: group them, as xs := describe("...", ...)`},
		{"Test takes no type arguments", "a Test[Int] := test(\"x\", fn() { assert(true) })\n", "Test is not a generic type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := testFileErrs(t, dialect.Whisker, tt.src)
			if !strings.Contains(got, tt.want) {
				t.Errorf("errors %q, want %q", got, tt.want)
			}
		})
	}
}

// What is written as the tests should be has no error.
func TestTestValuesThatAreRight(t *testing.T) {
	srcs := map[string]string{
		"one test":                    "a := test(\"x\", fn() { assert(true) })\n",
		"a name in sight":             "pins := 3\na := test(\"{pins} pins and {{braces}}\", fn() { assertEq(pins, 3) })\n",
		"map and describe":            "a := describe(\"g\", map([(1, 2), (2, 4)], fn(c) {\n  (n, want) := c\n  test(\"{n} is {want}\", fn() { assertEq(n * 2, want) })\n}))\n",
		"a function that makes tests": "fn cases() List[Test] {\n  [test(\"x\", fn() { assert(true) })]\n}\na := describe(\"g\", cases())\n",
		"a typed binding":             "a Test := test(\"x\", fn() { assert(true) })\n",
		"discarded":                   "_ := test(\"x\", fn() { assert(false) })\n",
		"a name built":                "n := 1\na := test(\"case \" + toString(n), fn() { assert(true) })\n",
		"? in the body":               "a := test(\"x\", fn() {\n  n := parseInt(\"1\")?\n  assertEq(n, 1)\n})\n",
		"test shadowed":               "test := 1\nprint(test)\n",
	}
	for name, src := range srcs {
		t.Run(name, func(t *testing.T) {
			if got := testFileErrs(t, dialect.Whisker, src); got != "" {
				t.Errorf("errors %q, want none", got)
			}
		})
	}
}

// test and describe are for test files, called or named.
func TestTestIsOnlyForATestFile(t *testing.T) {
	srcs := map[string]string{
		"called":         "a := test(\"x\", fn() { assert(true) })\n",
		"named":          "maker := test\n",
		"describe named": "group := describe\n",
	}
	for name, src := range srcs {
		t.Run(name, func(t *testing.T) {
			prog, perrs := whisker.Parse(src, "p.wsk")
			if len(perrs) > 0 {
				t.Fatal(perrs)
			}
			_, errs := checker.NewWithDialect(dialect.Whisker).Check(prog)
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), "makes a test, and is only for a test file") {
				t.Errorf("errors %v, want one refusing it outside a test file", errs)
			}
		})
	}
}

// Outside a test file, a binding of its own named test is no builtin.
func TestTestShadowedOutsideATestFile(t *testing.T) {
	prog, perrs := whisker.Parse("test := 1\nprint(test)\n", "p.wsk")
	if len(perrs) > 0 {
		t.Fatal(perrs)
	}
	if _, errs := checker.NewWithDialect(dialect.Whisker).Check(prog); len(errs) != 0 {
		t.Errorf("errors %v, want none", errs)
	}
}
