package compiler_test

import (
	"runtime"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// A recursion that fills the stack is a defect at its own line, not a crash of
// the Go runtime, and one a few million calls deep still answers. A tail call
// takes no stack however far it goes.
func TestARecursionTooDeepIsADefect(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("the stack is not read on " + runtime.GOARCH)
	}
	got := runBinary(t, `fn isEven(n Int) Bool {
  if n == 0 { true } else { isOdd(n - 1) }
}
fn isOdd(n Int) Bool {
  if n == 0 { false } else { isEven(n - 1) }
}
fn count(n Int, acc Int) Int {
  if n == 0 { acc } else { count(n - 1, acc + 1) }
}
fn down(n Int) Int {
  f := fn(m) { 1 + down(m) }
  if n == 0 { 0 } else { f(n - 1) }
}
print(isEven(1000000))
print(down(100000))
print(count(100000000, 0))
print(isEven(100000000))
`)
	want := defectOutcome{
		stdout: "true\n100000\n100000000\n",
		stderr: "prog.wsk:2:29: error: recursion too deep: the calls have filled the stack",
		status: 3,
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// So is comparing two values nested deeper than the stack holds, which the
// runtime does by a recursion of its own.
//
// The values are about twice as deep as fills the stack, and no deeper: each
// level is memory the program holds, and one that is ended for its memory says
// nothing of the stack. The two run one after the other, for the same reason.
func TestComparingAValueTooDeepIsADefect(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("the stack is not read on " + runtime.GOARCH)
	}
	for name, c := range map[string]struct{ src, line string }{
		"struct": {"type Chain struct { Link(next Chain), Stop }\n" +
			"fn build(n Int, acc Chain) Chain {\n  if n == 0 { acc } else { build(n - 1, Link(acc)) }\n}\n" +
			"c := build(4000000, Stop)\nprint(c == c)\n", "6:1"},
		"tuple": {"x := fold(range(0, 6000000), (1, 2), fn(a, i) { (a, i) })\nprint(x == x)\n", "2:1"},
	} {
		t.Run(name, func(t *testing.T) {
			got := runBinary(t, c.src)
			want := defectOutcome{
				stderr: "prog.wsk:" + c.line + ": error: recursion too deep: the calls have filled the stack",
				status: 3,
			}
			if got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

// A recursion through parMap or parallel is stopped as any other is: it does not
// start a goroutine, and so a stack, for every level.
func TestARecursionThroughAParallelCallIsADefect(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("the stack is not read on " + runtime.GOARCH)
	}
	got := runBinary(t, `fn down(n Int) Int {
  if n == 0 { 0 } else { fold(parMap([n - 1], fn(m) { down(m) }), 1, fn(a, b) { a + b }) }
}
fn both(n Int) Int {
  if n == 0 { 0 } else {
    (a, b) := parallel(fn() { both(n - 1) }, fn() { 0 })
    a + b
  }
}
print(down(1000), both(1000))
print(down(100000000))
`)
	want := defectOutcome{
		stdout: "1000 0\n",
		stderr: "prog.wsk:2:26: error: recursion too deep: the calls have filled the stack",
		status: 3,
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// The calls of a recursion that makes a parallel call on its way are noted
// across those calls. pad moves where the stack fills, as another processor's
// sizes would.
func TestTheLineOfADeepRecursionThatCallsInParallelIsTheSame(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("the stack is not read on " + runtime.GOARCH)
	}
	for _, pad := range []string{"6", "10"} {
		t.Run(pad, func(t *testing.T) {
			t.Parallel()
			got := runBinary(t, `fn b(n Int) Int { 1 + c(n) }
fn c(n Int) Int { 1 + a(n + 1) }
fn a(n Int) Int {
  (x, y) := parallel(fn() { 1 }, fn() { 2 })
  b(n) + x + y
}
fn pad(k Int) Int { if k == 0 { a(0) } else { 1 + pad(k - 1) } }
print(pad(`+pad+`))
`)
			want := defectOutcome{
				stderr: "prog.wsk:1:21: error: recursion too deep: the calls have filled the stack",
				status: 3,
			}
			if got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

// The line is one of the recursion's, on every system: a function it calls on
// its way, written above it and returning, is not named, however near the top
// of the stack it was when the stack filled.
func TestTheLineOfADeepRecursionIsNotAHelpers(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("the stack is not read on " + runtime.GOARCH)
	}
	// down calls itself through map, so each of its calls takes much of the
	// stack and there are few enough of them for each to afford sum, a recursion
	// of its own that returns.
	got := runBinary(t, `fn twice(n Int) Int { id(n) * 2 }
fn id(n Int) Int { n }
fn sum(n Int) Int { if n == 0 { 0 } else { n + sum(n - 1) } }
fn down(n Int) Int {
  x := twice(n) + sum(60)
  fold(map([n + 1], fn(m) { down(m) }), x, fn(a, b) { a + b })
}
print(down(0))
`)
	want := defectOutcome{
		stderr: "prog.wsk:6:3: error: recursion too deep: the calls have filled the stack",
		status: 3,
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
