package codegen_test

import (
	"strings"
	"testing"
)

// A self tail call that is the value of an if branch, which is the body of the
// function, is still a loop.
func TestTailCallInTheBranchOfAnIfValueBecomesALoop(t *testing.T) {
	code := generateTyped(t, `fn count(n Int, acc Int) Int {
  if n == 0 { acc } else { count(n - 1, acc + 1) }
}`)
	for _, want := range []string{"func count(__tail_n int64, __tail_acc int64) int64 {", "__meow_tail:", "continue __meow_tail"} {
		if !strings.Contains(code, want) {
			t.Errorf("expected %q in:\n%s", want, code)
		}
	}
}

// An if used as a value is a function literal called where it stands; one of a
// native type is written natively, so nothing is boxed on the way.
func TestAnIfValueOfANativeTypeIsANativeFunctionLiteral(t *testing.T) {
	code := generateTyped(t, `fn pick(c Bool, a Int) Int {
  x := if c { a } else { 0 }
  x + 1
}`)
	if !strings.Contains(code, "func() int64 {") {
		t.Errorf("expected a literal returning int64 in:\n%s", code)
	}
	if strings.Contains(code, "IsTruthy") {
		t.Errorf("a bool condition needs no truthiness check:\n%s", code)
	}
}

func TestAnIfValueOfANonNativeTypeIsBoxed(t *testing.T) {
	code := generateTyped(t, `x := if true { [1] } else { [2] }
print(x)`)
	if !strings.Contains(code, "func() meow.Value {") {
		t.Errorf("expected a literal returning meow.Value in:\n%s", code)
	}
}
