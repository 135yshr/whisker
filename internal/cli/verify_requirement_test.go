package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/whisker"
)

// A clause verify disproves is reported by its requirement ID, then the clause.
func TestVerifyNamesTheRequirementIDOfTheClauseItBreaks(t *testing.T) {
	t.Parallel()
	needZ3(t)
	wsk := "fn half(x Int) Int\n  requires \"HALF-1\": x >= 0 && x < 1000\n  ensures \"HALF-2\": result * 2 == x\n{\n  x / 2\n}\n"
	out, code := verifyFile(t, dialect.Whisker, wsk)
	if code != 1 || !strings.Contains(out, "breaks: HALF-2 (ensures result * 2 == x)\n") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// funcsOf parses src and answers its top-level functions, in order.
func funcsOf(t *testing.T, src string) []*ast.FuncStmt {
	t.Helper()
	prog, errs := whisker.Parse(src, "f.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	var order []*ast.FuncStmt
	for _, s := range prog.Stmts {
		if fn, ok := s.(*ast.FuncStmt); ok {
			order = append(order, fn)
		}
	}
	return order
}

func TestWithRequirementID(t *testing.T) {
	t.Parallel()
	fn := funcsOf(t, `fn f(x Int) Int
  requires "F-1": x > 0
  ensures "F-2": result > x
  ensures result >= x
{
  x + 1
}
`)[0]
	for in, want := range map[string]string{
		"ensures result > x":      "F-2 (ensures result > x)",
		"requires x > 0":          "F-1 (requires x > 0)",
		"ensures result >= x":     "ensures result >= x",
		"x + 1 does not overflow": "x + 1 does not overflow",
	} {
		if got := withRequirementID(fn, nil, in); got != want {
			t.Errorf("withRequirementID(%q) = %q, want %q", in, got, want)
		}
	}
}

// An ID with a line break or another control character in it is written with
// its escapes, so that it cannot split the line verify reports.
func TestWithRequirementIDEscapesControlCharacters(t *testing.T) {
	t.Parallel()
	fn := funcsOf(t, "fn f(x Int) Int\n  ensures \"F\\n2\\t\": result > x\n{\n  x + 1\n}\n")[0]
	want := `F\n2\t (ensures result > x)`
	if got := withRequirementID(fn, nil, "ensures result > x"); got != want {
		t.Errorf("withRequirementID = %q, want %q", got, want)
	}
}

// Two clauses that read alike, as two matches do (both are written …), name
// no ID: which of them broke is not known, and a wrong ID is worse than none.
func TestWithRequirementIDNamesNoIDOfTwoClausesThatReadAlike(t *testing.T) {
	t.Parallel()
	fn := funcsOf(t, `fn f(x Int) Bool
  ensures "F-1": match x { 0 => result, _ => true }
  ensures "F-2": match x { 1 => result, _ => true }
  ensures "F-3": result == (x > 0)
  ensures result == (x > 0)
{
  x > 0
}
`)[0]
	for in, want := range map[string]string{
		"ensures …":               "ensures …",
		"ensures result == x > 0": "ensures result == x > 0",
	} {
		if got := withRequirementID(fn, nil, in); got != want {
			t.Errorf("withRequirementID(%q) = %q, want %q", in, got, want)
		}
	}
}

// A call that does not satisfy a callee's requires names the ID of that
// requires, and keeps the call it is about.
func TestWithRequirementIDNamesTheCalleesRequires(t *testing.T) {
	t.Parallel()
	order := funcsOf(t, `fn pos(x Int) Int
  requires "POS-1": x > 0
  requires x < 100
{
  x
}

fn twin(x Int) Int
  requires "TWIN-1": x > 0
  requires "TWIN-2": x > 0
{
  x
}

fn f(x Int) Int
  requires "F-1": x > 0
{
  pos(x) + twin(x)
}
`)
	f := order[2]
	for in, want := range map[string]string{
		"the call pos(x) satisfies requires x > 0 of pos":   "POS-1 (the call pos(x) satisfies requires x > 0 of pos)",
		"contract violated: pos requires x > 0":             "POS-1 (contract violated: pos requires x > 0)",
		"the call pos(x) satisfies requires x < 100 of pos": "the call pos(x) satisfies requires x < 100 of pos",
		"the call twin(x) satisfies requires x > 0 of twin": "the call twin(x) satisfies requires x > 0 of twin",
		"the call g(x) satisfies requires x > 0 of g":       "the call g(x) satisfies requires x > 0 of g",
		"contract violated: g requires x > 0":               "contract violated: g requires x > 0",
	} {
		if got := withRequirementID(f, order, in); got != want {
			t.Errorf("withRequirementID(%q) = %q, want %q", in, got, want)
		}
	}
}

// verify names the ID of the requires a call breaks, in the caller's report.
func TestVerifyNamesTheRequirementIDOfACalleesRequires(t *testing.T) {
	t.Parallel()
	needZ3(t)
	wsk := "fn pos(x Int) Int\n  requires \"POS-1\": x > 0\n{\n  x\n}\n\nfn f(x Int) Int\n  requires x > -5 && x < 5\n{\n  pos(x)\n}\n"
	out, code := verifyFile(t, dialect.Whisker, wsk)
	if code != 1 || !strings.Contains(out, "breaks: POS-1 (the call pos(x) satisfies requires x > 0 of pos)\n") {
		t.Errorf("code %d:\n%s", code, out)
	}
}
