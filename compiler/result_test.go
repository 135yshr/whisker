package compiler_test

import (
	"strings"
	"testing"
)

const resultPrelude = `type ParseError struct {
  Empty
  BadDigit(ch String)
}
fn parse(s String) Result[Int, String] {
  if s == "" { Err("empty") } else { Ok(1) }
}
fn strict(s String) Result[Int, ParseError] {
  if s == "" { Err(Empty) } else if s == "x" { Err(BadDigit("x")) } else { Ok(2) }
}
fn show(e ParseError) String {
  match e { Empty => "empty", BadDigit(c) => c }
}
`

// A function that may fail returns a Result, an ordinary value; ? hands an Err
// on and binds the rest of the block to an Ok. All of it runs the same
// compiled and interpreted.
func TestAFunctionThatMayFailBehavesTheSameCompiledAndInterpreted(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		body    string
		output  string
		failure string
	}{
		{"flows to the caller", "fn f(s String) Result[Int, String] {\n  Ok(parse(s)? + 1)\n}\nprint(unwrapOr(f(\"a\"), 0))\nprint(unwrapOr(f(\"\"), 0))\n", "2\n0\n", ""},
		{"flows out unhandled", "fn f(s String) Result[Int, String] {\n  Ok(parse(s)? + 1)\n}\nprint(f(\"\")?)\n", "", "error: empty"},
		{"a typed binding with a default", "n Int := unwrapOr(parse(\"\"), 7)\nprint(n)\n", "7\n", ""},
		{
			"the Result is a value until it is read",
			"fn f(s String) Result[Int, String] {\n  r := parse(s)\n  r\n}\nprint(f(\"a\"))\nprint(f(\"\"))\n",
			"Ok(1)\nErr(empty)\n", "",
		},
		{
			"an error of its own type",
			"print(match strict(\"\") { Ok(n) => \"ok\", Err(e) => show(e) })\n" +
				"print(match strict(\"x\") { Ok(n) => \"ok\", Err(e) => show(e) })\n" +
				"print(match strict(\"a\") { Ok(n) => \"ok\", Err(e) => show(e) })\n",
			"empty\nx\nok\n", "",
		},
		{
			"the error type is kept by ?",
			"fn g(s String) Result[Int, ParseError] {\n  n := strict(s)?\n  Ok(n + 1)\n}\nprint(match g(\"x\") { Ok(n) => \"ok\", Err(e) => show(e) })\nprint(match g(\"a\") { Ok(n) => toString(n), Err(e) => show(e) })\n",
			"x\n3\n", "",
		},
		{
			"a plain value of a named type",
			"fn make() ParseError {\n  Empty\n}\nprint(match make() { Empty => \"empty\", _ => \"other\" })\n",
			"empty\n", "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			src := resultPrelude + tt.body
			out, failure := runCompiled(t, src)
			iout, ifailure := runInterpreted(t, src)
			if out != iout || failure != ifailure {
				t.Errorf("compiled and interpreted disagree:\ncompiled:    %q %q\ninterpreted: %q %q", out, failure, iout, ifailure)
			}
			if out != tt.output {
				t.Errorf("output %q, want %q", out, tt.output)
			}
			if (failure == "") != (tt.failure == "") || (tt.failure != "" && !strings.Contains(failure, tt.failure)) {
				t.Errorf("failure %q, want one like %q", failure, tt.failure)
			}
		})
	}
}

// ? is a bind over the rest of the block, not a return: a self call after it is
// still a tail call and runs in constant stack.
func TestATailCallAfterATryStillRunsInConstantDepth(t *testing.T) {
	t.Parallel()
	src := `fn step(n Int) Result[Int, String] {
  if n < 0 { Err("negative") } else { Ok(n) }
}
fn count(n Int, acc Int) Result[Int, String] {
  m := step(n)?
  if m == 0 { Ok(acc) } else { count(m - 1, acc + 1) }
}
print(unwrapOr(count(3000000, 0), -1))
`
	out, failure := runCompiled(t, src)
	if failure != "" || out != "3000000\n" {
		t.Errorf("compiled: output %q failure %q", out, failure)
	}
}

// Several ? in one statement run left to right, and stop at the first Err.
func TestSeveralTriesRunLeftToRightAndStopAtTheFirstErr(t *testing.T) {
	t.Parallel()
	src := `effect fn half(n Int) Result[Int, String] {
  print("half " + toString(n))
  if n % 2 != 0 { Err("odd " + toString(n)) } else { Ok(n / 2) }
}
effect fn both(a Int, b Int) Result[Int, String] {
  Ok(half(a)? + half(b)?)
}
print(both(4, 8))
print(both(3, 8))
print(both(4, 7))
`
	want := "half 4\nhalf 8\nOk(6)\nhalf 3\nErr(odd 3)\nhalf 4\nhalf 7\nErr(odd 7)\n"
	out, failure := runCompiled(t, src)
	iout, ifailure := runInterpreted(t, src)
	if out != want || failure != "" || iout != want || ifailure != "" {
		t.Errorf("compiled %q %q, interpreted %q %q, want %q", out, failure, iout, ifailure, want)
	}
}
