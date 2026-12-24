package linter

import "testing"

func TestWhatATypeClauseNamesIsUsed(t *testing.T) {
	t.Parallel()
	diags := lint(t, `fn ordered(lo Int, hi Int) Bool { lo <= hi }
limit := 10
type Range struct { lo Int, hi Int }
  requires ordered(lo, hi) && hi < limit
print(Range(1, 2))
`)
	if len(diags) != 0 {
		t.Errorf("diagnostics: %v", diags)
	}
}

func TestShadowingInATypeClauseIsReported(t *testing.T) {
	t.Parallel()
	diags := lint(t, `type B struct { x Int }
  requires (fn(len) { len > 0 })(x)
type C struct { x Int }
  requires (fn() {
    y := x
    if y > 0 {
      y := 1
      y > 0
    } else { false }
  })()
print(B(1), C(1))
`)
	for _, rule := range []string{"shadows-builtin", "shadows-outer"} {
		if got := only(diags, rule); len(got) != 1 {
			t.Errorf("%s: %v", rule, got)
		}
	}
}
