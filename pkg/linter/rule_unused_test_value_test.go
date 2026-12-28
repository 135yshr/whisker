package linter

import "testing"

// A test bound at the top level is used by the test runner, and {name} in a
// test's name reads the binding; neither is reported as unused, nor is
// another name for a test or a test a function returns.
func TestUnusedVarLeavesTestsAndTheirNamesAlone(t *testing.T) {
	t.Parallel()
	src := "pins := 3\n" +
		"one := test(\"{pins} pins\", fn() { assert(true) })\n" +
		"group := describe(\"g\", [test(\"x\", fn() { assert(true) })])\n" +
		"again := one\n" +
		"fn mk() Test {\n  test(\"made\", fn() { assert(true) })\n}\n" +
		"made := mk()\n" +
		"lam := fn() { test(\"lam\", fn() { assert(true) }) }\n" +
		"fromLam := lam()\n" +
		"block := fn() {\n  n := 1\n  test(\"block {n}\", fn() { assert(true) })\n}\n" +
		"fromBlock := block()\n" +
		"unused := 1\nprint(1)\n"
	got := findByRule(lint(t, src), "unused-var")
	if len(got) != 1 || got[0].Message != `variable "unused" is declared but never used` {
		t.Errorf("unused-var reported %v, want only unused", got)
	}
}
