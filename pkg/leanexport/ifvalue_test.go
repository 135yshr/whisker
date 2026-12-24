package leanexport_test

import (
	"slices"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

func TestAnIfBoundToANameIsATerm(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `fn bindIf(x Int) Int
  ensures result >= 0
{
  y := if x > 0 { x } else { 0 }
  y
}
`, "def bindIf (x : Int) : Int :=\n  let y : Int := if x > 0 then x else 0\n  y\n",
		"theorem bindIf_ensures_1")
}

func TestAnIfInAMatchArmIsATerm(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `fn matchIf(o Option[Int]) Int
  ensures result >= 0
{
  match o {
    Some(n) => if n > 0 { n } else { 0 },
    None => 0
  }
}
`, "(if n > 0 then n else 0)", "theorem matchIf_ensures_1")
}

func TestAnElseIfChainIsWritten(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn sign(x Int) Int {
  y := if x > 0 { 1 } else if x < 0 { -1 } else { 0 }
  y
}
`, "let y : Int := if x > 0 then 1 else if x < 0 then (-1) else 0\n")
	leanEvals(t, r.Source, [2]string{"sign 5", "1"}, [2]string{"sign (-5)", "-1"}, [2]string{"sign 0", "0"})
}

func TestAnIfAsAnOperandOrAnArgumentIsWritten(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn id(x Int) Int { x }

fn operand(c Bool) Int {
  (if c { 1 } else { 2 }) / 2
}

fn argument(c Bool) Int {
  id(if c { 3 } else { 4 })
}

fn subject(c Bool) Int {
  match if c { 0 - 1 } else { 1 } {
    1 => 10,
    _ => 20
  }
}

fn numerals(c Bool) Bool {
  (if c { 1 } else { 2 }) == 1
}
`, "((if c then 1 else 2) : Int)", "id ((if c then 3 else 4) : Int)")
	leanEvals(t, r.Source, [2]string{"argument false", "4"}, [2]string{"numerals true", "true"})
}

// A branch's defect is given only where the branch is taken.
func TestABranchThatCanStopStopsOnlyWhereItIsTaken(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn safe(a Int, b Int) Int {
  y := if b != 0 { a % b } else { 0 }
  y
}

fn arm(o Option[Int], d Int) Int {
  match o {
    Some(n) => if d == 0 { n } else { n / d },
    None => 0
  }
}
`, "  let __v1 : Int ← do\n    if b != 0 then\n      do\n        if b == 0 then .error .divByZero\n",
		"    else\n      pure 0\n  let y : Int := __v1\n")
	leanEvals(t, r.Source,
		[2]string{"safe 7 0", "Except.ok 0"},
		[2]string{"safe 7 2", "Except.ok 1"},
		[2]string{"arm (some 6) 0", "Except.ok 6"},
		[2]string{"arm (some 6) 2", "Except.ok 3"})
}

func TestABranchWithBindingsIsWritten(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn pure(x Int) Int {
  y := if x > 0 {
    z := x
    w := match z { 1 => 2, _ => z }
    w
  } else {
    0
  }
  y
}

fn stopping(x Int, d Int) Int {
  y := if d > 0 {
    q := x / d
    _ := x % d
    (a, b) := (q, d)
    a + b
  } else {
    0
  }
  y
}

fn unused(x Int) Int {
  (if x > 0 {
    z := x
    z
  } else {
    0
  }) / 1
}
`)
	leanEvals(t, r.Source,
		[2]string{"«pure» 3", "3"},
		[2]string{"«pure» 1", "2"},
		[2]string{"stopping 6 2", "Except.ok 5"},
		[2]string{"stopping 6 0", "Except.ok 0"})
}

func TestAnIfInAContractIsWritten(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, `fn abs(x Int) Int
  ensures result == (if x < 0 {
    m := 0 - x
    m
  } else {
    x
  })
  ensures (if x > 0 { x } else { 0 }) >= 0
  ensures (if x > 0 {
    n := x
    n
  } else {
    0
  }) >= 0
{
  if x < 0 { 0 - x } else { x }
}

fn quotient(x Int, d Int) Int
  requires (if d > 0 {
    q := x / d
    q >= 0
  } else {
    false
  })
  ensures result >= 0
{ x }
`, "theorem abs_ensures_1", "theorem abs_ensures_2", "let n : Int := x; n else 0", "theorem quotient_ensures_1")
}

// No reason names an expression as `…` alone.
func TestAReasonNamesTheKindOfAnExpression(t *testing.T) {
	t.Parallel()
	r := export(t, `fn block(o Option[Int]) Int {
  match o {
    Some(n) => {
      m := n
      m
    },
    None => 0
  }
}

fn statement(x Int) Int {
  y := if x > 0 {
    if x > 1 { _ := x }
    x
  } else {
    0
  }
  y
}

fn guarded(x Int, d Int) Int {
  match x {
    _ if (if d > 0 { x / d > 0 } else { false }) => 1,
    _ => 0
  }
}
`, leanexport.Options{})
	want := []string{
		"block (the expression (a block) is not supported)",
		"statement (an if with a branch that has a statement other than a binding before its value is not written yet)",
		"guarded (a guard that is an if can stop, which is not written)",
	}
	if got := lines(r); !slices.Equal(got, want) {
		t.Errorf("skipped %q, want %q", got, want)
	}
}

// A function that calls itself in a branch of an if that is a value ends as it
// does where the if is at the end of the body.
func TestARecursiveCallInABranchOfAnIfIsWritten(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn count(n UInt) UInt {
  (if n > 0u { count(n - 1u) } else { 0u }) % 7u
}
`)
	leanTakesWhole(t, r.Source)
}
