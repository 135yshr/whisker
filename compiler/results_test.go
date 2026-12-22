package compiler_test

import (
	"strings"
	"testing"
)

// A result is a value: it can sit in a variable, a list or an argument, and it
// is read where it is used. Both backends treat it so.
func TestAResultIsAValueHandledWhereItIsUsed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		src    string
		stdout string
	}{
		{`fn half(n Int) Result[Int, String] {
  if n % 2 == 1 { Err("odd") } else { Ok(n / 2) }
}
r := half(3)
xs := [half(2), half(3), half(4)]
print(unwrapOr(r, -1))
print(unwrapOr(xs[0], -1), unwrapOr(xs[1], -1), unwrapOr(xs[2], -1))
print(len(xs))
print(map([2, 3, 4], half))
show := fn(x) { print(unwrapOr(x, 0)) }
show(half(5))
show(half(6))
`, "-1\n1 -1 2\n3\n[Ok(1), Err(odd), Ok(2)]\n0\n3\n"},
	}
	for _, tt := range tests {
		for name, run := range map[string]func(*testing.T, string) defectOutcome{"compiled": runBinary, "interpreted": runInterp} {
			got := run(t, tt.src)
			if got.status != 0 || got.stdout != tt.stdout {
				t.Errorf("%s: status %d, stdout %q, want %q (stderr %q)", name, got.status, got.stdout, tt.stdout, got.stderr)
			}
		}
	}
}

// A `?` in the middle of a statement hands the Err on at that point: what is
// written before it has run, in order, and what is written after it has not.
func TestATryInTheMiddleOfAStatementKeepsTheOrderOfEvaluation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		src    string
		stdout string
	}{
		{`effect fn ok(n Int) Result[Int, String] {
  print("ok")
  if n < 0 { Err("neg") } else { Ok(n) }
}
effect fn say(s String) String {
  print(s)
  s
}
effect fn g(n Int) Result[String, String] {
  Ok(say("first") + toString(ok(n)?) + say("last"))
}
print(unwrapOr(g(1), "failed"))
print(unwrapOr(g(-1), "failed"))
`, "first\nok\nlast\nfirst1last\nfirst\nok\nfailed\n"},
	}
	for _, tt := range tests {
		for name, run := range map[string]func(*testing.T, string) defectOutcome{"compiled": runBinary, "interpreted": runInterp} {
			got := run(t, tt.src)
			if got.status != 0 || got.stdout != tt.stdout {
				t.Errorf("%s: status %d, stdout %q, want %q (stderr %q)", name, got.status, got.stdout, tt.stdout, got.stderr)
			}
		}
	}
}

// A `?` among a call's arguments runs after the arguments before it are
// worked out and before the call, and an Err in it ends the caller with that Err.
func TestATryInACallsArgumentsKeepsOrder(t *testing.T) {
	t.Parallel()
	src := `fn f(n Int) Result[Int, String] {
  if n < 0 { Err("neg") } else { Ok(n) }
}
type Box struct { v Int }
fn plus(b Box, k Int) Int { b.v + k }
effect fn mk() Box {
  print("mk")
  Box(1)
}
effect fn t(n Int) Result[Int, String] {
  Ok(plus(mk(), f(n)?))
}
print(unwrapOr(t(2), -1))
print(unwrapOr(t(-2), -1))
`
	for name, run := range map[string]func(*testing.T, string) defectOutcome{"compiled": runBinary, "interpreted": runInterp} {
		got := run(t, src)
		if got.status != 0 || got.stdout != "mk\n3\nmk\n-1\n" {
			t.Errorf("%s: status %d, stdout %q, stderr %q", name, got.status, got.stdout, got.stderr)
		}
	}
}

// An index out of range is a defect on both backends;
// nothing can catch it.
func TestIndexMisuseIsADefect(t *testing.T) {
	t.Parallel()
	tests := []struct {
		src  string
		want string
	}{
		{"xs := [1, 2]\nprint(xs[5])\n", "error: Index 5 out of range"},
	}
	for _, tt := range tests {
		for name, run := range map[string]func(*testing.T, string) defectOutcome{"compiled": runBinary, "interpreted": runInterp} {
			got := run(t, tt.src)
			if got.status != 3 || got.stdout != "" || !strings.Contains(got.stderr, tt.want) {
				t.Errorf("%s %q: status %d, stdout %q, stderr %q", name, tt.src, got.status, got.stdout, got.stderr)
			}
		}
	}
}

// A fully typed function that binds a Result keeps it until it is read.
func TestATypedFunctionKeepsABoundResultUntilItIsHandled(t *testing.T) {
	t.Parallel()
	src := `fn f(n Int) Result[Int, String] {
  if n < 0 { Err("neg") } else { Ok(n) }
}
fn g(n Int) Int {
  r := f(n)
  unwrapOr(r, -1)
}
fn h(n Int) Result[Int, String] {
  r := f(n)
  Ok(r? + 1)
}
print(g(2))
print(g(-2))
print(unwrapOr(h(2), 0))
print(unwrapOr(h(-2), 0))
`
	for name, run := range map[string]func(*testing.T, string) defectOutcome{"compiled": runBinary, "interpreted": runInterp} {
		got := run(t, src)
		if got.status != 0 || got.stdout != "2\n-1\n3\n0\n" {
			t.Errorf("%s: status %d, stdout %q, stderr %q", name, got.status, got.stdout, got.stderr)
		}
	}
}
