package leanexport_test

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/whisker"
)

var update = flag.Bool("update", false, "update golden files")

// export parses and checks a program, and exports it.
func export(t *testing.T, src string, opts leanexport.Options) *leanexport.Result {
	t.Helper()
	prog, errs := whisker.Parse(src, "p.wsk")
	if len(errs) > 0 {
		t.Fatalf("parse: %v", errs)
	}
	info, cerrs := checker.New().Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	return leanexport.Export(prog, info, opts)
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".lean")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs from its golden file:\n%s\nwant:\n%s", name, got, want)
	}
}

// An addition of Ints is checked against the 64-bit range, which it may
// leave.
func TestAddChecksTheRange(t *testing.T) {
	t.Parallel()
	r := export(t, "fn add(a Int, b Int) Int { a + b }\n", leanexport.Options{})
	if !strings.Contains(r.Source, "def add (a : Int) (b : Int) : Except Whisker.Defect Int := do\n  if a + b < -2 ^ 63 || a + b >= 2 ^ 63 then .error .overflow\n  pure (a + b)\n") {
		t.Errorf("got:\n%s", r.Source)
	}
	golden(t, "add", r.Source)
}

func TestIfElseWithLet(t *testing.T) {
	t.Parallel()
	r := export(t, `fn classify(x Int) Int {
  if x < 0 {
    -1
  } else {
    y := x * 2
    if y > 100 {
      2
    } else {
      1
    }
  }
}
`, leanexport.Options{})
	golden(t, "classify", r.Source)
}

func TestMatchIsALeanMatch(t *testing.T) {
	t.Parallel()
	r := export(t, `fn name(n Int) Int {
  match n {
    0 => 10,
    1 => 20,
    _ => 30
  }
}
fn size(n Int) Int {
  match n {
    1..9 => 1,
    _ if n < 0 => 0,
    _ => 2
  }
}
`, leanexport.Options{})
	if !strings.Contains(r.Source, "match n with\n") {
		t.Errorf("a literal match should be a match:\n%s", r.Source)
	}
	golden(t, "match", r.Source)
}

func TestRecursionAndMutualRecursion(t *testing.T) {
	t.Parallel()
	r := export(t, `fn fact(n Int) Int {
  if n <= 1 { 1 } else { n * fact(n - 1) }
}
fn even(n Int) Bool {
  if n == 0 { true } else { odd(n - 1) }
}
fn odd(n Int) Bool {
  if n == 0 { false } else { even(n - 1) }
}
`, leanexport.Options{})
	if !strings.Contains(r.Source, "supply the termination proof on the Lean side") {
		t.Errorf("a recursive file says termination is Lean's to show:\n%s", r.Source)
	}
	if strings.Count(r.Source, "mutual\n") != 1 || !strings.Contains(r.Source, "end\n") {
		t.Errorf("even and odd are one mutual block:\n%s", r.Source)
	}
	golden(t, "recursion", r.Source)
}

func TestCalleesComeFirst(t *testing.T) {
	t.Parallel()
	r := export(t, `fn top(x Int) Int { mid(x) + 1 }
fn mid(x Int) Int { low(x) + 1 }
fn low(x Int) Int { x }
`, leanexport.Options{})
	i, j, k := strings.Index(r.Source, "def low"), strings.Index(r.Source, "def mid"), strings.Index(r.Source, "def top")
	if i < 0 || j < 0 || k < 0 || i >= j || j >= k {
		t.Errorf("a callee is defined before its caller:\n%s", r.Source)
	}
}

func TestWhatCannotBeExportedSaysWhy(t *testing.T) {
	t.Parallel()
	r := export(t, `fn show(n Int) Int {
  t := toString(n)
  n
}
fn lst(xs List) Int { 1 }
fn dict(m Dict) Int { 1 }
fn callsShow(n Int) Int { show(n) }
fn fine(n Int) Int { n }
`, leanexport.Options{})
	reasons := map[string]string{}
	for _, s := range r.Skipped {
		reasons[s.Func] = s.Reason
	}
	for name, want := range map[string]string{"show": "builtin", "lst": "list", "dict": "dict", "callsShow": "cannot be exported"} {
		if !strings.Contains(reasons[name], want) {
			t.Errorf("%s: reason %q should mention %q", name, reasons[name], want)
		}
	}
	if len(r.Exported) != 1 || r.Exported[0] != "fine" {
		t.Errorf("exported %v", r.Exported)
	}
}

func TestLeanReservedWordsAreQuoted(t *testing.T) {
	t.Parallel()
	r := export(t, "fn def(fun Int) Int { fun + 1 }\n", leanexport.Options{})
	if !strings.Contains(r.Source, "def «def» («fun» : Int) : Except Whisker.Defect Int := do\n  if «fun» + 1 < -2 ^ 63 || «fun» + 1 >= 2 ^ 63 then .error .overflow\n  pure («fun» + 1)") {
		t.Errorf("reserved names are quoted:\n%s", r.Source)
	}
	if !strings.Contains(r.Source, "«fun»") || !strings.Contains(r.Source, "«def»") {
		t.Errorf("got:\n%s", r.Source)
	}
}

func TestADivisionThatCanStopIsAnExceptAndSaidInTheHeader(t *testing.T) {
	t.Parallel()
	r := export(t, "fn half(n Int, d Int) Int { n / d }\n", leanexport.Options{})
	head, _, _ := strings.Cut(r.Source, "namespace")
	if !strings.Contains(head, "Except") || !strings.Contains(r.Source, "if d == 0 then .error .divByZero") {
		t.Errorf("the division should stop with .error, and the header say so:\n%s", r.Source)
	}
	if none := export(t, "fn id(n Int) Int { n / 2 }\n", leanexport.Options{}); strings.Contains(none.Source, "Except") {
		t.Errorf("nothing stops, so nothing is said:\n%s", none.Source)
	}
}

// The name the match subject is bound to must not be one the function uses.
func TestAMatchBinderDoesNotShadowTheFunctionsNames(t *testing.T) {
	t.Parallel()
	r := export(t, "fn f(__s Int, n Int) Int {\n  match n {\n    1..9 => __s,\n    _ => 0\n  }\n}\n", leanexport.Options{})
	if !strings.Contains(r.Source, "let __s_ := n") || !strings.Contains(r.Source, "then __s else") {
		t.Errorf("the binder should be __s_ and the parameter __s left alone:\n%s", r.Source)
	}
}
