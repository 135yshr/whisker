package checker_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
)

// tailCallLines answers the lines of the returns recorded as self tail calls: a
// call that is the last expression of a path.
func tailCallLines(t *testing.T, src string) map[int]bool {
	t.Helper()
	info, errs := check(t, src)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	lines := map[int]bool{}
	for s := range info.TailCalls {
		lines[s.Pos().Line] = true
	}
	return lines
}

func TestSelfTailCallsAreRecorded(t *testing.T) {
	t.Parallel()
	lines := tailCallLines(t, `fn walk(n Int, acc Int) Int {
  if n == 0 { acc } else if n > 5 {
    walk(n - 2, acc)
  } else {
    walk(n - 1, acc)
  }
}`)
	for _, line := range []int{3, 5} {
		if !lines[line] {
			t.Errorf("line %d is a self tail call", line)
		}
	}
	if len(lines) != 2 {
		t.Errorf("expected 2 tail calls, got %v", lines)
	}
}

func TestOnlySelfTailCallsAreRecorded(t *testing.T) {
	t.Parallel()
	lines := tailCallLines(t, `fn other(n Int) Int { n }
fn fact(n Int) Int {
  if n <= 1 { 1 } else { n * fact(n - 1) }
}
fn callsOther(n Int) Int {
  other(n)
}
fn partial(a Int, b Int) Int {
  f := fn(x Int) { partial(x, b) }
  f(a - 1)
}
fn shadowed(n Int) Int {
  shadowed := fn(x Int) { x }
  shadowed(n)
}
fn outer(n Int) Int {
  fn outer(m Int) Int { m }
  outer(n)
}`)
	if len(lines) != 0 {
		t.Errorf("none of these is a self tail call, got lines %v", lines)
	}
}

func TestTailCallsRecordTheReturnOfTheCall(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `fn loop(n Int) Int {
  if n == 0 { 0 } else {
    loop(n - 1)
  }
}`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	for s := range info.TailCalls {
		call, ok := s.Value.(*ast.CallExpr)
		if !ok || call.Fn.(*ast.Ident).Name != "loop" {
			t.Errorf("recorded %v, which does not call loop", s.Value)
		}
	}
	if len(info.TailCalls) != 1 {
		t.Errorf("expected one tail call, got %d", len(info.TailCalls))
	}
}
