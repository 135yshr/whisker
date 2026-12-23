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

// A definition does not check the ensures of what it calls. Where one of them
// makes a value of a type with clauses, the run can stop there, so no theorem
// says of the caller that it returns.
func TestNoTheoremOfACallerThatRunsATypeClause(t *testing.T) {
	t.Parallel()
	r := export(t, `type Range struct { lo Int, hi Int }
  requires lo <= hi

fn inRequires(n Int) Int
  requires Range(n, 0).hi == 0
  ensures result == n
{ n }

fn inEnsures(n Int) Int
  ensures Range(n, 0).hi == 0
{ n }

fn callsRequires(n Int) Int
  ensures result == n
{ inRequires(n) }

fn callsEnsures(n Int) Int
  ensures result == n
{ inEnsures(n) }

fn further(n Int) Int
  ensures result == n
{ callsRequires(n) }

fn inClause(n Int) Int
  ensures inRequires(n) == n
{ n }

fn apart(n Int) Int
  ensures result == n
{ n }
`, leanexport.Options{Theorems: true})
	if len(r.Theorems) != 1 || r.Theorems[0].Func.Name != "apart" {
		t.Fatalf("theorems: %v\n%s", r.Theorems, r.Source)
	}
	reasons := map[string]string{}
	for _, s := range r.Skipped {
		reasons[s.Func] = s.Reason
	}
	// A requires is checked where the function is called, so a caller of one
	// that cannot be written is not written itself.
	for what, want := range map[string]string{
		"callsRequires":           "it calls inRequires, whose requires cannot be written: ",
		"callsEnsures's contract": "it runs a clause that makes a value of a type with requires clauses",
		"further":                 "it calls callsRequires, which cannot be exported",
		"inClause's contract":     "its contract calls inRequires, whose requires cannot be written",
	} {
		if !strings.Contains(reasons[what], want) {
			t.Errorf("%s: %q, want %q", what, reasons[what], want)
		}
	}
}
