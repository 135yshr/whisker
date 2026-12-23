package verify_test

import (
	"errors"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/verify"
)

// mustTranslate translates fn and fails on an error.
func mustTranslate(t *testing.T, src, fn string) *verify.Verification {
	t.Helper()
	v, err := translate(t, src, fn)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// wantScript checks that every obligation's script holds each of parts.
func wantScript(t *testing.T, v *verify.Verification, parts ...string) {
	t.Helper()
	s := script(v)
	for _, p := range parts {
		if !strings.Contains(s, p) {
			t.Errorf("want %q in:\n%s", p, s)
		}
	}
}

// solverTime is the time a test gives the solver for each obligation. A
// proof here takes a second or two on an idle machine; the rest is room for
// the tests that run in parallel, and for the other packages, which share
// the machine. More time changes no verdict a test checks, only how long a
// solver may take to reach it.
const solverTime = 60 * time.Second

// solveWith runs the verification through z3 when it is installed, and skips
// otherwise.
func solveWith(t *testing.T, v *verify.Verification) verify.Report {
	t.Helper()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	rep, err := verify.Run(v, z3, solverTime)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

const orderSrc = `fn order(a Int, b Int) (Int, Int)
  ensures result == (a, b) || result == (b, a)
{
  if a <= b {
    (a, b)
  } else {
    (b, a)
  }
}
`

// A tuple is its elements, one symbol each: the returned tuple is defined
// element by element, and two tuples are equal when their elements are.
func TestATupleIsItsElements(t *testing.T) {
	parallelUnlessUpdating(t)
	v := mustTranslate(t, orderSrc, "order")
	wantScript(t, v,
		"(set-logic QF_BV)",
		"(define-fun result.0 () (_ BitVec 64) (ite (bvsle a b) a b))",
		"(define-fun result.1 () (_ BitVec 64) (ite (bvsle a b) b a))",
		"(not (or (and (= result.0 a) (= result.1 b)) (and (= result.0 b) (= result.1 a))))",
	)
	golden(t, "order", script(v))
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("order should be proved: %+v", rep)
	}
}

const pickSrc = `fn pick(p (Int, Bool)) Int
  requires p != (0, true)
  ensures match p { (n, flag) => if flag { result == n && result != 0 } else { result == 0 } }
{
  (n, flag) := p
  if flag {
    n
  } else {
    0
  }
}
`

// A tuple parameter is a symbol per element, a tuple binding names them, and a
// tuple pattern names them. (The pattern names the Bool and branches on it: a
// Bool literal inside a tuple pattern matches anything in Whisker today.)
func TestATupleParameterBindingAndPattern(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, pickSrc, "pick")
	wantScript(t, v,
		"(declare-const p.0 (_ BitVec 64))",
		"(declare-const p.1 Bool)",
		"(assert (not (and (= p.0 (_ bv0 64)) (= p.1 true))))",
	)
	if len(v.Params) != 2 || v.Params[0].Name != "p" || v.Params[1].Name != "p" {
		t.Errorf("params %+v", v.Params)
	}
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("pick should be proved: %+v", rep)
	}
}

// A counterexample puts a tuple parameter back together.
func TestACounterexampleShowsATupleWhole(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn pick(p (Int, Bool)) Int
  ensures result != 0
{
  (n, flag) := p
  if flag {
    n
  } else {
    1
  }
}
`, "pick")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || !regexp.MustCompile(`^p = \(0, true\)$`).MatchString(rep.Detail) {
		t.Errorf("want p = (0, true), got %+v", rep)
	}
}

// A list is an algebraic datatype; a list pattern tests its constructors and
// names what it takes off with the selectors. The arms cover every list, as the
// checker made sure, so the last is what is left when the others do not match.
//
// A call of the function itself on the rest of a list it takes apart is
// replaced by its own contract, as any call is: the list is shorter, so this is
// a proof by induction on its length.
func TestAListPatternAndRecursionOnTheRest(t *testing.T) {
	parallelUnlessUpdating(t)
	src := "fn max0(xs List[Int]) Int\n  ensures result >= 0\n{\n  match xs {\n    [] => 0,\n    [x, ..rest] => larger(x, max0(rest))\n  }\n}\n\nfn larger(a Int, b Int) Int\n  ensures result >= a && result >= b\n{\n  if a > b { a } else { b }\n}\n"
	v := mustTranslate(t, src, "max0")
	wantScript(t, v,
		"(set-logic ALL)",
		"(declare-datatypes ((List_bv64 0)) (((nil_List_bv64) (cons_List_bv64 (hd_List_bv64 (_ BitVec 64)) (tl_List_bv64 List_bv64)))))",
		"(declare-const xs List_bv64)",
		"(define-fun max0_xs_1 () List_bv64 (tl_List_bv64 xs))",
		"(ite ((_ is nil_List_bv64) xs) (_ bv0 64) (larger_result_1 (hd_List_bv64 xs) (max0_result_1 (tl_List_bv64 xs))))",
	)
	if len(v.Calls) != 1 || v.Calls[0] != "larger" {
		t.Errorf("calls %v: the function's own contract is not a callee's", v.Calls)
	}
	golden(t, "max0", script(v))
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("max0 should be proved: %+v", rep)
	}
}

// A pattern of an exact length tests that the list ends there, and patterns
// nest.
func TestListPatternsOfEachShape(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn two(xs List[Int]) Int
  ensures result >= 0
{
  match xs {
    [a, b] if a >= 0 && b >= 0 => a * 0 + 1,
    [0, .._] => 2,
    _ => 0
  }
}
`, "two")
	wantScript(t, v,
		"((_ is cons_List_bv64) xs)",
		"((_ is cons_List_bv64) (tl_List_bv64 xs))",
		"((_ is nil_List_bv64) (tl_List_bv64 (tl_List_bv64 xs)))",
		"(bvsge (hd_List_bv64 xs) (_ bv0 64))",
		"(= (hd_List_bv64 xs) (_ bv0 64))",
	)
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("two should be proved: %+v", rep)
	}
}

// A list literal is built from its constructors, and two lists are equal as
// values.
func TestAListLiteral(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn wrap(x Int) List[Int]
  ensures result != []
  ensures result == [x]
{
  [x]
}
`, "wrap")
	wantScript(t, v,
		"(define-fun result () List_bv64 (cons_List_bv64 x nil_List_bv64))",
		"(not (not (= result nil_List_bv64)))",
		"(not (= result (cons_List_bv64 x nil_List_bv64)))",
	)
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("wrap should be proved: %+v", rep)
	}
}

// A counterexample shows a list parameter as a list.
func TestACounterexampleShowsAList(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn first(xs List[Int]) Int
  ensures result > 0
{
  match xs {
    [] => 1,
    [x, .._] => x
  }
}
`, "first")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || !regexp.MustCompile(`^xs = \[-?\d+(, -?\d+)*\]$`).MatchString(rep.Detail) {
		t.Errorf("want xs = [n, ...], got %+v", rep)
	}
}

// Recursion is replaced by the function's contract only where the list is
// shorter: the rest a list pattern took at least one element off the same
// parameter. Anything else is refused, as before.
func TestRecursionThatIsNotOnTheRestIsRefused(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"same list":   "fn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  match xs {\n    [] => 0,\n    [_, .._] => f(xs)\n  }\n}\n",
		"no element":  "fn f(xs List[Int]) Int\n  ensures result >= 0\n{\n  match xs {\n    [..rest] => 0\n  }\n}\nfn g(xs List[Int]) Int\n  ensures result >= 0\n{\n  match xs {\n    [] => 0,\n    [..rest] => g(rest)\n  }\n}\n",
		"other param": "fn f(xs List[Int], ys List[Int]) Int\n  ensures result >= 0\n{\n  match xs {\n    [] => 0,\n    [_, ..rest] => f(ys, rest)\n  }\n}\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fn := "f"
			if name == "no element" {
				fn = "g"
			}
			_, err := translate(t, src, fn)
			var u *verify.Unsupported
			if !errors.As(err, &u) || !strings.Contains(u.Reason, "recursion") {
				t.Errorf("want recursion refused, got %v", err)
			}
		})
	}
}

// A list of tuples is a list datatype whose element is a tuple datatype; a
// pattern takes the tuple apart with the field selectors.
func TestAListOfTuples(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn total(xs List[(Int, Int)]) Int
  ensures result >= 0
{
  0
}
`, "total")
	wantScript(t, v,
		"(declare-datatypes ((Tup2_bv64_bv64 0)) (((mk_Tup2_bv64_bv64 (f0_Tup2_bv64_bv64 (_ BitVec 64)) (f1_Tup2_bv64_bv64 (_ BitVec 64))))))",
		"(declare-datatypes ((List_Tup2_bv64_bv64 0)) (((nil_List_Tup2_bv64_bv64) (cons_List_Tup2_bv64_bv64 (hd_List_Tup2_bv64_bv64 Tup2_bv64_bv64) (tl_List_Tup2_bv64_bv64 List_Tup2_bv64_bv64)))))",
		"(declare-const xs List_Tup2_bv64_bv64)",
	)
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("total should be proved: %+v", rep)
	}
}

// Recursion over a list of pairs, summing the second elements, with a rule on
// the elements as the precondition.
func TestSumOverAListOfTuples(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn total(xs List[(Int, Int)]) Int
  requires len(xs) <= 1000
  ensures result >= 0 && result <= 100 * len(xs)
{
  match xs {
    [] => 0,
    [(d, a), ..rest] => if a >= 0 && a <= 100 { a + total(rest) } else { total(rest) }
  }
}
`, "total")
	wantScript(t, v, "(f1_Tup2_bv64_bv64 (hd_List_Tup2_bv64_bv64 xs))")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("total should be proved: %+v", rep)
	}
}

// A list of tuples is built from tuples and has a length.
func TestAListOfTuplesLiteralAndLen(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn pairs(a Int, b Int) List[(Int, Int)]
  ensures len(result) == 2
  ensures result == [(a, b), (b, a)]
{
  [(a, b), (b, a)]
}
`, "pairs")
	wantScript(t, v, "(cons_List_Tup2_bv64_bv64 (mk_Tup2_bv64_bv64 a b)")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Errorf("pairs should be proved: %+v", rep)
	}
}

// A counterexample shows each tuple of the list.
func TestACounterexampleShowsAListOfTuples(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, `fn total(xs List[(Int, Bool)]) Int
  ensures result >= 0
{
  match xs {
    [] => 0,
    [(a, flag), ..rest] => if flag { a } else { 0 }
  }
}
`, "total")
	rep := solveWith(t, v)
	if rep.Status != verify.Counterexample || !regexp.MustCompile(`^xs = \[\(-\d+, true\)(, \(-?\d+, (true|false)\))*\]$`).MatchString(rep.Detail) {
		t.Errorf("want xs = [(n, true), ...], got %+v", rep)
	}
}
