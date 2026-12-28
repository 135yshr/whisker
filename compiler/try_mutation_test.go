package compiler_test

import (
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// A match that is a function's value is read as a value once a mutant sits on
// it, and has to bind what a `?` in its arms was rewritten to.
func TestRunMutationTestBuildsATryInAMatchArm(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	src := writeSrc(t, "m.wsk", `fn half(n Int) Option[Int] { if n % 2 == 0 { Some(n / 2) } else { None } }
fn block(o Option[Int]) Option[Int] {
  match o {
    Some(n) => {
      h := half(n)?
      Some(h + 1)
    }
    None => None
  }
}
fn expr(o Option[Int]) Option[Int] {
  match o {
    Some(n) => Some(half(n)? + 1)
    None => None
  }
}
`)
	test := writeSrc(t, "m_test.wsk", `t := test("halves", fn() {
  assertEq(block(Some(4)), Some(3))
  assertEq(expr(Some(4)), Some(3))
})
`)
	if err := whiskerCompiler().RunMutationTest(src, []string{test}); err != nil {
		t.Fatal(err)
	}
}
