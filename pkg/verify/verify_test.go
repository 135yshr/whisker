package verify_test

import (
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

var update = flag.Bool("update", false, "update golden files")

// translate parses and checks a program, and translates one
// of its functions.
func translate(t *testing.T, src, fn string) (*verify.Verification, error) {
	t.Helper()
	prog, errs := whisker.Parse(src, "p.wsk")
	if len(errs) > 0 {
		t.Fatalf("parse: %v", errs)
	}
	info, cerrs := checker.New().Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FuncStmt); ok && f.Name == fn {
			return verify.Translate(prog, info, f)
		}
	}
	t.Fatalf("no function %s", fn)
	return nil, nil
}

func script(v *verify.Verification) string {
	var b strings.Builder
	for _, o := range v.Obligations {
		b.WriteString(o.Script + "\n")
	}
	return b.String()
}

// parallelUnlessUpdating marks a test that compares with a golden file as
// parallel, except under -update: the test then writes the file, which
// TestZ3ReadsEveryGoldenScript reads, so it stays serial and writes it
// before the parallel tests start.
func parallelUnlessUpdating(t *testing.T) {
	t.Helper()
	if !*update {
		t.Parallel()
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".smt2")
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

const absWhisker = `fn abs(x Int) Int
  requires x > -9223372036854775807
  ensures result >= 0
{
  if x < 0 { -x } else { x }
}
`

func TestAbsAsksWhetherRequiresAndNotEnsuresIsSatisfiable(t *testing.T) {
	parallelUnlessUpdating(t)
	v, err := translate(t, absWhisker, "abs")
	if err != nil {
		t.Fatal(err)
	}
	// The ensures, and that -x does not overflow, which the requires makes so.
	if len(v.Obligations) != 2 || v.Obligations[0].Kind != "ensures" || v.Obligations[1].Kind != "overflow" {
		t.Fatalf("obligations: %+v", v.Obligations)
	}
	golden(t, "abs", script(v))
}

func TestEveryPathIsAnIte(t *testing.T) {
	parallelUnlessUpdating(t)
	v, err := translate(t, `fn sign(x Int) Int
  ensures result >= -1
  ensures result <= 1
{
  if x < 0 {
    -1
  } else {
    match x {
      0 => 0,
      _ => 1,
    }
  }
}
`, "sign")
	if err != nil {
		t.Fatal(err)
	}
	s := script(v)
	if strings.Count(s, "(ite ") < 2*len(v.Obligations) {
		t.Errorf("want both the if and the match as ite:\n%s", s)
	}
	golden(t, "sign", s)
}

func TestACalleesContractReplacesItsBody(t *testing.T) {
	parallelUnlessUpdating(t)
	v, err := translate(t, `fn half(n Int) Int
  requires n >= 0
  ensures result >= 0
  ensures result <= n
{
  n / 2
}
fn quarter(n Int) Int
  requires n >= 0
  ensures result <= n
{
  half(half(n))
}
`, "quarter")
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, o := range v.Obligations {
		kinds = append(kinds, o.Kind)
	}
	// one ensures, and the two calls of half each have a requires to prove
	if strings.Join(kinds, ",") != "ensures,call,call" {
		t.Errorf("obligations: %v", kinds)
	}
	s := script(v)
	if strings.Contains(s, "bvsdiv") {
		t.Errorf("half's body must not be expanded:\n%s", s)
	}
	if !strings.Contains(s, "(=> ") {
		t.Errorf("half's ensures should be assumed of what it returns:\n%s", s)
	}
	golden(t, "quarter", s)
}

func TestDivisionAddsANonZeroDivisorObligation(t *testing.T) {
	t.Parallel()
	v, err := translate(t, "fn f(a Int, b Int) Int\n  ensures result == a / b\n{\n  a / b\n}\n", "f")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, o := range v.Obligations {
		if o.Kind == "divisor" {
			found = strings.Contains(o.Script, "(= b (_ bv0 64))")
		}
	}
	if !found {
		t.Errorf("no divisor obligation: %+v", v.Obligations)
	}
}

func TestADivisionBehindAGuardOnlyCountsWhereItIsReached(t *testing.T) {
	t.Parallel()
	v, err := translate(t, "fn f(a Int, b Int) Int\n  ensures result >= 0 || result < 0\n{\n  if b == 0 { 0 } else { a / b }\n}\n", "f")
	if err != nil {
		t.Fatal(err)
	}
	divisors := 0
	for _, o := range v.Obligations {
		if o.Kind != "divisor" {
			continue
		}
		divisors++
		if !strings.Contains(o.Script, "(not (= b (_ bv0 64)))") {
			t.Errorf("the divisor obligation should carry the guard b != 0:\n%s", o.Script)
		}
	}
	if divisors != 1 {
		t.Errorf("want exactly one divisor obligation, got %d", divisors)
	}
}

func TestWhatIsOutOfScopeSaysWhy(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ src, why string }{
		"builtin":      {"fn f(n Int) Int\n  ensures result >= 0\n{\n  t := toString(n)\n  n\n}\n", "builtin"},
		"recursion":    {"fn f(n Int) Int\n  requires n >= 0\n  ensures result >= 0\n{\n  if n == 0 { 0 } else { f(n) }\n}\n", "recursion"},
		"float list":   {"fn f(xs List[Float]) Int\n  ensures result >= 0\n{\n  1\n}\n", "Float"},
		"float tuples": {"fn f(xs List[(Int, Float)]) Int\n  ensures result >= 0\n{\n  1\n}\n", "a list of Floats"},
		"float field":  {"type P struct { x Float }\nfn f(p P) Int\n  ensures result >= 0\n{\n  1\n}\n", "a Float is not something a field can hold"},
		"float option": {"fn f(o Option[Float]) Int\n  ensures result >= 0\n{\n  1\n}\n", "a Float is not something a field can hold"},
		"list":         {"fn f(xs List) Int\n  ensures result >= 0\n{\n  1\n}\n", "list"},
		"effect":       {"effect fn f(x Int) Int\n  ensures result >= 0\n{\n  x\n}\n", "not a pure function"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v, err := translate(t, tc.src, "f")
			var u *verify.Unsupported
			if !errors.As(err, &u) {
				t.Fatalf("want Unsupported, got %v (%v)", err, v)
			}
			if v != nil || !strings.Contains(u.Reason, tc.why) {
				t.Errorf("reason %q should mention %q", u.Reason, tc.why)
			}
		})
	}
}

// With z3 on the path, every script written here has to be one it accepts, and
// the verdicts have to be the right ones.
func TestZ3AcceptsTheScripts(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	cases := []struct {
		name, src, fn string
		// want is what z3 says of each kind of obligation. Where -x
		// overflows the ensures is not asked, so the overflow is what breaks.
		want map[string]string
	}{
		{"abs holds", absWhisker, "abs", map[string]string{"ensures": "unsat", "overflow": "unsat"}},
		{"abs without its requires overflows at the minimum",
			"fn abs(x Int) Int\n  ensures result >= 0\n{\n  if x < 0 { -x } else { x }\n}\n", "abs",
			map[string]string{"ensures": "unsat", "overflow": "sat"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			v, err := translate(t, tc.src, tc.fn)
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range v.Obligations {
				cmd := exec.Command(z3, "-in")
				cmd.Stdin = strings.NewReader(o.Script)
				out, err := cmd.CombinedOutput()
				if err != nil && !strings.Contains(string(out), "sat") {
					t.Fatalf("z3 refused the script: %v\n%s\n%s", err, out, o.Script)
				}
				if got := strings.TrimSpace(string(out)); got != tc.want[o.Kind] {
					t.Errorf("z3 says %q, want %q for %s\n%s", got, tc.want[o.Kind], o.Description, o.Script)
				}
			}
		})
	}
}

// A run stops on a Float divided by zero as it does on an Int, so the divisor is
// asked about, and what comes after the division assumes that it was not zero.
// The arithmetic is the solver's, rounded to nearest even.
func TestFloatDivisionAsksWhetherItsDivisorIsZero(t *testing.T) {
	t.Parallel()
	v, err := translate(t, "fn f(x Float, y Float) Float\n  ensures result == result\n{\n  x / y\n}\n", "f")
	if err != nil {
		t.Fatal(err)
	}
	byKind := map[string]verify.Obligation{}
	for _, o := range v.Obligations {
		byKind[o.Kind] = o
	}
	if len(v.Obligations) != 2 || byKind["divisor"].Description != "the divisor in x / y is not zero" {
		t.Fatalf("want a divisor and an ensures obligation, got %v", v.Obligations)
	}
	const notZero = "(not (fp.isZero y))"
	if s := byKind["divisor"].Script; !strings.Contains(s, "(fp.isZero y)") || strings.Contains(s, notZero) {
		t.Errorf("the divisor's script does not ask about a zero, or assumes there is none:\n%s", s)
	}
	if s := byKind["ensures"].Script; !strings.Contains(s, "(fp.div RNE x y)") || !strings.Contains(s, "fp.eq") || !strings.Contains(s, notZero) {
		t.Errorf("the script of the ensures lacks the division, IEEE equality or the assumption:\n%s", s)
	}
}

// A literal other than zero, negated or not, asks nothing; 0.0 and -0.0 do.
func TestFloatDivisionByALiteral(t *testing.T) {
	t.Parallel()
	for divisor, asks := range map[string]bool{"2.0": false, "-2.0": false, "0.0": true, "-0.0": true} {
		v, err := translate(t, "fn f(x Float) Bool\n  ensures result || !result\n{\n  x / "+divisor+" > 1.0\n}\n", "f")
		if err != nil {
			t.Fatalf("%s: %v", divisor, err)
		}
		got := slices.ContainsFunc(v.Obligations, func(o verify.Obligation) bool { return o.Kind == "divisor" })
		if got != asks {
			t.Errorf("x / %s: asks about the divisor: %v, want %v", divisor, got, asks)
		}
	}
}
