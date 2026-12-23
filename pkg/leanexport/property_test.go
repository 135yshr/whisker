package leanexport_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/whisker"
)

// checked parses and checks a program, and reports false when either refuses it.
func checked(src string) (*ast.Program, *checker.TypeInfo, bool) {
	prog, errs := whisker.Parse(src, "p.wsk")
	if len(errs) > 0 {
		return nil, nil, false
	}
	info, cerrs := checker.New().Check(prog)
	return prog, info, len(cerrs) == 0
}

// leanRuns has Lean check src followed, inside its namespace, by extra, and
// answers what it said, or skips the test when there is no lean.
func leanRuns(t *testing.T, src, extra string) (out string, ok bool) {
	t.Helper()
	lean, err := leantest.LookLean()
	if err != nil {
		t.Skip("lean is not installed")
	}
	body, found := strings.CutSuffix(src, "end Whisker\n")
	if !found {
		t.Fatalf("the file does not end its namespace Whisker:\n%s", src)
	}
	path := filepath.Join(t.TempDir(), "Export.lean")
	if err = os.WriteFile(path, []byte(body+extra+"\nend Whisker\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	said, err := exec.Command(lean, path).CombinedOutput()
	return string(said), err == nil
}

// proved has Lean take the proof in place of the sorry of the theorem name.
func proved(t *testing.T, src, name, proof string) {
	t.Helper()
	before, after, found := strings.Cut(src, "theorem "+name+" ")
	if !found {
		t.Fatalf("no theorem %s in:\n%s", name, src)
	}
	after = strings.Replace(after, ":= by sorry", ":= by\n  "+strings.ReplaceAll(proof, "\n", "\n  "), 1)
	out, ok := leanRuns(t, before+"theorem "+name+" "+after, "#print axioms "+name)
	if !ok || strings.Contains(out, "sorryAx") {
		t.Errorf("lean refuses the proof of %s:\n%s\n%s", name, out, src)
	}
}

// refuted has Lean derive False from the theorem name at the arguments at,
// which shows that what it states is false, so that no proof of it is taken.
func refuted(t *testing.T, src, name, at string) {
	t.Helper()
	// cases closes the goal only when the statement at those values comes to
	// .error = .ok.
	out, ok := leanRuns(t, src, "example : False := by\n  have h := "+name+" "+at+"\n  cases h")
	if !ok {
		t.Errorf("the statement of %s is not shown false at %s:\n%s\n%s", name, at, out, src)
	}
}

func exportProperty(t *testing.T, src string) *leanexport.Result {
	t.Helper()
	r := export(t, src, withTheorems)
	if len(r.Skipped) > 0 {
		t.Fatalf("skipped: %v", r.Skipped)
	}
	return r
}

func TestPropertyBecomesATheorem(t *testing.T) {
	t.Parallel()
	r := exportProperty(t, `fn double(x Int) Int {
  x * 2
}

fn propDouble(x Int) {
  if x >= 0 && x < 1000 {
    y := double(x)
    assert(y >= x)
    assertEq(y, x + x, "doubled")
    assertNot(y < 0)
  }
}
`)
	if len(r.Theorems) != 1 || r.Theorems[0].Name != "propDouble_holds" || !r.Theorems[0].Property {
		t.Fatalf("theorems: %+v\n%s", r.Theorems, r.Source)
	}
	if strings.Contains(r.Source, "def propDouble") {
		t.Errorf("a property is written as a definition:\n%s", r.Source)
	}
	for _, want := range []string{"theorem propDouble_holds (x : Int) (x_range : ", " = .ok () := by sorry\n", ".error .panic", ".error .overflow"} {
		if !strings.Contains(r.Source, want) {
			t.Errorf("no %q in:\n%s", want, r.Source)
		}
	}
	leanAccepts(t, r.Source)
}

func TestPropertyThatHoldsIsProved(t *testing.T) {
	t.Parallel()
	r := exportProperty(t, `fn propOrder(a Int, b Int) {
  if a < b {
    assert(b > a)
  } else {
    assert(a >= b)
  }
}
`)
	proved(t, r.Source, "propOrder_holds", `split
· rename_i h
  have : b > a := h
  simp [this] <;> rfl
· rename_i h
  have : a >= b := by omega
  simp [this] <;> rfl`)
}

func TestPropertyUnderItsPathIsProvedAndWithoutItRefuted(t *testing.T) {
	t.Parallel()
	guarded := exportProperty(t, `fn propNext(x Int) {
  if x < 10 {
    assert(x + 1 > x)
  }
}
`)
	proved(t, guarded.Source, "propNext_holds", `split
· rw [if_neg (by simp <;> omega), if_neg (by simp <;> omega)]
  rfl
· rfl`)
	// Without the path condition the largest Int overflows.
	bare := exportProperty(t, `fn propNext(x Int) {
  assert(x + 1 > x)
}
`)
	refuted(t, bare.Source, "propNext_holds", "9223372036854775807 (by decide)")
}

func TestFalsePropertyIsRefuted(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ src, at string }{
		"assert": {`fn propP(x Int) {
  assert(x != 3)
}
`, "3 (by decide)"},
		"assertEq": {`fn propP(x Int) {
  assertEq(x, 0)
}
`, "1 (by decide)"},
		"assertNot": {`fn propP(x Int) {
  assertNot(x == 3)
}
`, "3 (by decide)"},
		"division": {`fn propP(x Int) {
  y := 10 / x
  assert(true)
}
`, "0 (by decide)"},
		"discarded": {`fn propP(x Int) {
  _ := 10 % x
}
`, "0 (by decide)"},
		"message": {`fn propP(x Int) {
  assert(true, intToString(1))
  assert(x < 5 || 10 / x > 100)
}
`, "7 (by decide)"},
		"else": {`fn propP(x Int) {
  if x > 0 {
    assert(x > 0)
  } else if x < -5 {
    assert(x > -10)
  }
  assert(x < 100)
}
`, "(-20) (by decide)"},
		"requires of a callee": {`fn half(x Int) Int
  requires x >= 0
{
  x / 2
}

fn propP(x Int) {
  y := half(x)
  assert(y <= x || x < 0)
}
`, "(-1) (by decide)"},
		"requires in a lambda": {`fn pos(x Int) Int
  requires x > 0
{
  x
}

fn propP(x Int) {
  assert(len(map([x], fn(y) { pos(y) })) == 1)
}
`, "0 (by decide)"},
		"requires on the right of &&": {`fn pos(x Int) Int
  requires x > 0
{
  x
}

fn propP(x Int) {
  assert(x > 5 || pos(x) > 0 || true)
}
`, "0 (by decide)"},
		"requires in a match arm": {`fn pos(x Int) Int
  requires x > 0
{
  x
}

fn propP(x Int) {
  y := match x {
    0 => pos(x),
    _ => 1,
  }
  assert(true)
}
`, "0 (by decide)"},
		"a type of the program": {`type Point struct {
  x Int
  y Int
}

fn propP(p Point) {
  assertEq(p, Point(p.x, 0))
}
`, "(Point.mk 0 1) (by decide)"},
		"ensures of a callee": {`fn same(x Int) Int
  ensures result > 0
{
  x
}

fn propP(x Int) {
  assertEq(same(x), x)
}
`, "0 (by decide)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(c.src, `  assert(true, intToString(1))`+"\n", `  assert(true, "m")`+"\n", 1)
			r := exportProperty(t, src)
			refuted(t, r.Source, "propP_holds", c.at)
		})
	}
}

func TestPropertyOfContractedFunctionStatesItsContract(t *testing.T) {
	t.Parallel()
	r := exportProperty(t, `fn atMost(x Int, hi Int) Int
  requires hi >= 0
  ensures result <= hi
{
  if x > hi { hi } else { x }
}

fn propAtMost(x Int) {
  assert(atMost(x, 10) <= 10)
}
`)
	// Its requires and ensures are in the property's statement, so what
	// shows the property is what shows both.
	proved(t, r.Source, "propAtMost_holds", `simp [atMost, bind, Except.bind, pure, Except.pure]
split <;> simp_all <;> omega`)
}

func TestPropertiesThatAreNotWritten(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ src, why string }{
		"float": {`fn propP(x Float) {
  assert(x == x)
}
`, "Float"},
		"float inside": {`fn ratio(a Int) Bool {
  1.0 / 0.0 > 1.0
}

fn propP(x Int) {
  assert(ratio(x))
}
`, "Float"},
		"float field": {`type Box struct {
  v Float
}

fn propP(b Box) {
  assertEq(b, b)
}
`, "Float"},
		"contract behind a call": {`fn pos(x Int) Int
  requires x > 0
{
  x
}

fn use(x Int) Int {
  pos(x)
}

fn propP(x Int) {
  assert(use(x) == x)
}
`, "through use"},
		"contract as a value": {`fn pos(x Int) Int
  requires x > 0
{
  x
}

fn propP(xs List[Int]) {
  assert(len(map(xs, pos)) >= 0)
}
`, "as a value"},
		"two types": {`fn propP(x UInt) {
  assertEq(x, 0)
}
`, "not be of one type"},
		"match statement": {`fn propP(x Int) {
  match x {
    0 => assert(x == 0),
    _ => assert(x != 0),
  }
}
`, "match"},
		"assert in a lambda": {`fn propP(xs List[Int]) {
  ys := map(xs, fn(x) { assert(x > 0) })
}
`, ""},
		"print": {`fn propP(x Int) {
  print(x)
}
`, "print"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			prog, info, ok := checked(c.src)
			if !ok {
				t.Fatal("the checker refuses it")
			}
			r := leanexport.Export(prog, info, withTheorems)
			for _, th := range r.Theorems {
				if th.Property {
					t.Errorf("written:\n%s", r.Source)
				}
			}
			said := false
			for _, s := range r.Skipped {
				said = said || s.Func == "propP" && strings.Contains(s.Reason, c.why)
			}
			if !said {
				t.Errorf("want a skip of propP for %q, got %v", c.why, r.Skipped)
			}
		})
	}
}

// A clause is read where the function is declared: what it calls is never a
// name the property binds, under which the theorem would say less than a run.
func TestContractIsNotReadInTheScopeOfTheProperty(t *testing.T) {
	t.Parallel()
	for name, prop := range map[string]string{
		"binding":   "fn propP(x Int) {\n  allowed := true\n  assertEq(value(x), x)\n}\n",
		"parameter": "fn propP(allowed Int) {\n  assertEq(value(allowed), allowed)\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			prog, info, ok := checked(`fn allowed() Bool {
  false
}

fn value(x Int) Int
  requires allowed()
{
  x
}

` + prop)
			if !ok {
				t.Fatal("the checker refuses it")
			}
			r := leanexport.Export(prog, info, withTheorems)
			for _, th := range r.Theorems {
				if th.Property {
					t.Errorf("written:\n%s", r.Source)
				}
			}
			said := false
			for _, s := range r.Skipped {
				said = said || s.Func == "propP" && strings.Contains(s.Reason, "allowed")
			}
			if !said {
				t.Errorf("want a skip of propP that names allowed, got %v", r.Skipped)
			}
		})
	}
}

func TestPropertyOfAContractedFunctionWithNoParameters(t *testing.T) {
	t.Parallel()
	r := exportProperty(t, `fn zero() Int
  requires true
  ensures result == 0
{
  0
}

fn propZero(x Int) {
  assertEq(zero(), 0)
}
`)
	proved(t, r.Source, "propZero_holds", "simp [zero, bind, Except.bind, pure, Except.pure]")
}

// A parameter that has the name of a function with a contract is no use of it.
func TestPropertyParameterNamedAsAFunction(t *testing.T) {
	t.Parallel()
	r := exportProperty(t, `fn pos(x Int) Int
  requires x > 0
{
  x
}

fn propP(pos Int) {
  assert(pos == pos)
}
`)
	proved(t, r.Source, "propP_holds", "simp [pure, Except.pure]")
}

// The assertions of a property that another calls are in no definition, so
// the one that calls it is left out, however it calls it, and never written
// as a theorem that says less.
func TestPropertyThatCallsAPropertyIsNotWritten(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"statement": "propQ(x)",
		"binding":   "y := propQ(x)\n  assert(true)",
		"value":     "_ := map([x], propQ)\n  assert(true)",
		"branch":    "if x > 0 {\n    propQ(x)\n  }",
		"itself":    "if x > 0 {\n    propP(x - 1)\n  }",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			prog, info, ok := checked("fn propQ(x Int) {\n  assert(x != x)\n}\n\nfn propP(x Int) {\n  " + body + "\n}\n")
			if !ok {
				t.Fatal("the checker refuses it")
			}
			r := leanexport.Export(prog, info, withTheorems)
			for _, th := range r.Theorems {
				if th.Func.Name == "propP" {
					t.Errorf("written:\n%s", r.Source)
				}
			}
			said := false
			for _, s := range r.Skipped {
				said = said || s.Func == "propP" && strings.Contains(s.Reason, "it calls prop")
			}
			if !said {
				t.Errorf("want a skip of propP, got %v", r.Skipped)
			}
		})
	}
}
