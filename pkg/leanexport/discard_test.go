package leanexport_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

// A value discarded with `_` binds nothing, so it is not written as a Lean
// binding.
func TestDiscardingAValueBindsNothing(t *testing.T) {
	t.Parallel()
	src := "fn f(x Int) Int\n  ensures result > x\n{\n  _ := x * 2\n  _ := x + 1\n  x + 1\n}\n"
	r := export(t, src, leanexport.Options{})
	if len(r.Exported) != 1 {
		t.Fatalf("exported %v, skipped %v", r.Exported, r.Skipped)
	}
	if strings.Contains(r.Source, "let _") || strings.Contains(r.Source, "let __") {
		t.Errorf("the discard was written as a binding:\n%s", r.Source)
	}
}
