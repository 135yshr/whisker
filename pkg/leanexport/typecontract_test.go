package leanexport_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

// A structure written without its type's requires clauses would have values
// the program cannot make, so neither it nor a function using it is written.
func TestATypeWithClausesIsNotWritten(t *testing.T) {
	t.Parallel()
	r := export(t, `type Range struct { lo Int, hi Int }
  requires lo <= hi

fn width(r Range) Int
  ensures result >= 0
{ r.hi - r.lo }

fn made(a Int) Int
  ensures result == a
{ Range(2, 1).lo }
`, leanexport.Options{Theorems: true})
	if strings.Contains(r.Source, "structure Range") || len(r.Exported) > 0 {
		t.Errorf("exported %v:\n%s", r.Exported, r.Source)
	}
	if len(r.Skipped) != 2 {
		t.Fatalf("skipped: %v", r.Skipped)
	}
	for _, s := range r.Skipped {
		if !strings.Contains(s.Reason, "it has requires clauses, which export lean does not read yet") {
			t.Errorf("%s: %s", s.Func, s.Reason)
		}
	}
}
