package leanexport_test

import (
	"strings"
	"testing"
)

// An `if` with an `else` is written where a value is wanted, as verify reads
// it: in a binding, in an arm of a match, as an operand and as an argument
// (#269). One whose branches cannot stop is a term, and its function returns
// its value as before.
func TestAnIfThatIsAValueIsWritten(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn bindIf(x Int) Int
  ensures result >= 0
{
  y := if x > 0 { x } else { 0 }
  y
}
fn matchIf(o Option[Int]) Int
  ensures result >= 0
{
  match o {
    Some(n) => if n > 0 { n } else { 0 },
    None => 0
  }
}
fn literalArm(k Int, x Int) Int {
  match k {
    0 => if x > 0 { x } else { 0 },
    _ => 7
  }
}
fn rangeArm(k Int, x Int) Int {
  match k {
    0..9 => if x > 0 { x } else { 0 },
    _ => 7
  }
}
fn elseIf(x Int) Int {
  y := if x > 10 { 2 } else if x > 0 { 1 } else { 0 }
  y
}
fn id(x Int) Int { x }
fn argument(x Int) Int { id(if x > 0 { x } else { 0 }) }
fn operand(x Int) Bool { (if x > 0 { 1 } else { 0 }) == x }
fn text(b Bool) String {
  s := if b { "yes" } else { "no" }
  s
}
`,
		"def bindIf (x : Int) : Int :=\n  let y : Int := if x > 0 then x else 0\n  y\n",
		"| Option.some n => (if n > 0 then n else 0)\n",
		"def elseIf (x : Int) : Int :=\n",
		"def argument (x : Int) : Int := id (if x > 0 then x else 0)\n",
	)
	leanEvals(t, r.Source,
		[2]string{"bindIf 5", "5"}, [2]string{"bindIf (-5)", "0"},
		[2]string{"matchIf (some 5)", "5"}, [2]string{"matchIf (some (-5))", "0"}, [2]string{"matchIf none", "0"},
		[2]string{"literalArm 0 5", "5"}, [2]string{"literalArm 0 (-5)", "0"}, [2]string{"literalArm 1 5", "7"},
		[2]string{"rangeArm 9 5", "5"}, [2]string{"rangeArm 9 (-5)", "0"}, [2]string{"rangeArm 10 5", "7"},
		[2]string{"elseIf 11", "2"}, [2]string{"elseIf 10", "1"}, [2]string{"elseIf 0", "0"},
		[2]string{"argument 5", "5"}, [2]string{"argument (-5)", "0"},
		[2]string{"operand 1", "true"}, [2]string{"operand 0", "true"}, [2]string{"operand (-1)", "false"},
		[2]string{"text true", "[121, 101, 115]"}, [2]string{"text false", "[110, 111]"},
	)
}

// The theorems of the functions of #269 have proofs, one whose branch divides
// included: the condition is a hypothesis of its branch.
func TestTheTheoremOfAnIfThatIsAValueHasAProof(t *testing.T) {
	t.Parallel()
	r := export(t, `fn bindIf(x Int) Int
  ensures result >= 0
{
  y := if x > 0 { x } else { 0 }
  y
}
fn matchIf(o Option[Int]) Int
  ensures result >= 0
{
  match o {
    Some(n) => if n > 0 { n } else { 0 },
    None => 0
  }
}
fn divides(x Int, y Int) Int
  ensures result == result
{
  q := if y > 0 { x / y } else { 0 }
  q
}
`, withTheorems)
	proved(t, r.Source, "bindIf_ensures_1", "simp only [bindIf]\nsplit <;> omega")
	proved(t, r.Source, "matchIf_ensures_1", "unfold matchIf\nsplit\n· split <;> omega\n· omega")
	proved(t, r.Source, "divides_ensures_1", "by_cases h : y > 0\n"+
		"· have h0 : y ≠ 0 := by omega\n  have h1 : y ≠ -1 := by omega\n  simp [divides, h, h0, h1, bind, Except.bind, pure, Except.pure]\n"+
		"· simp [divides, h, bind, Except.bind, pure, Except.pure]")
}

// What stops in a branch stops only where that branch is taken, and what
// stops in the condition stops before either.
func TestABranchStopsOnlyWhereItIsTaken(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn bindDiv(x Int, y Int) Int {
  q := if y > 0 { x / y } else { 0 }
  q
}
fn otherDiv(x Int, y Int) Int {
  q := if x > 0 { 0 } else { x / y }
  q
}
fn armDiv(o Option[Int], y Int) Int {
  match o {
    Some(n) => if n > 0 { n / y } else { 0 },
    None => 7
  }
}
fn operand(x Int) Int { x + (if x > 0 { x * 2 } else { 0 }) }
fn condition(x Int, y Int) Int {
  q := if x / y > 0 { 1 } else { 2 }
  q
}
fn nth(xs List[Int], i Int) Int {
  v := if i < len(xs) { xs[i] } else { -1 }
  v
}
fn elseIf(x Int, y Int) Int {
  q := if x > 10 { 1 } else if x > 0 { x / y } else { 0 }
  q
}
fn first(x Int, y Int) Int { x / y + (if y > 0 { 1 } else { y - 1 }) }
`,
		"def bindDiv (x : Int) (y : Int) : Except Whisker.Defect Int := do\n",
	)
	leanEvals(t, r.Source,
		[2]string{"bindDiv 6 3", "Except.ok 2"}, [2]string{"bindDiv 6 0", "Except.ok 0"},
		[2]string{"otherDiv 6 0", "Except.ok 0"}, [2]string{"otherDiv (-6) 0", "Except.error (Whisker.Defect.divByZero)"},
		[2]string{"armDiv (some 4) 0", "Except.error (Whisker.Defect.divByZero)"}, [2]string{"armDiv (some 4) 2", "Except.ok 2"},
		[2]string{"armDiv (some 0) 0", "Except.ok 0"}, [2]string{"armDiv none 0", "Except.ok 7"},
		[2]string{"operand (2 ^ 62)", "Except.error (Whisker.Defect.overflow)"}, [2]string{"operand (-2 ^ 63)", "Except.ok (-9223372036854775808)"},
		[2]string{"operand 3", "Except.ok 9"},
		[2]string{"condition 1 0", "Except.error (Whisker.Defect.divByZero)"}, [2]string{"condition 4 2", "Except.ok 1"},
		[2]string{"nth [5] 0", "Except.ok 5"}, [2]string{"nth [5] 1", "Except.ok (-1)"}, [2]string{"nth [5] (-1)", "Except.error (Whisker.Defect.index)"},
		[2]string{"elseIf 11 0", "Except.ok 1"}, [2]string{"elseIf 5 0", "Except.error (Whisker.Defect.divByZero)"}, [2]string{"elseIf 0 0", "Except.ok 0"},
		[2]string{"first 1 0", "Except.error (Whisker.Defect.divByZero)"}, [2]string{"first (-3) (-2 ^ 63)", "Except.error (Whisker.Defect.overflow)"},
	)
}

// A block that gives a value, a branch or an arm, has bindings of its own,
// which are in scope in it and nowhere after it.
func TestABlockThatIsAValueHasItsOwnBindings(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn plain(x Int, y Int) Int {
  z := if x > 0 {
    m := y
    (a, b) := (m, 1)
    _ := b
    a
  } else { 0 }
  z
}
fn stops(x Int, y Int) Int {
  z := if x > 0 {
    m := x / y
    n := m * 2
    n
  } else { y }
  z
}
fn arm(o Option[Int]) Int {
  match o {
    Some(n) => {
      m := n / 2
      m
    },
    None => 0
  }
}
fn shadows(x Int) Int {
  y := if x > 0 {
    x := 1
    x
  } else { 0 }
  x / 2 + y
}
fn shadowsAndStops(x Int, d Int) Int {
  y := if x > 0 {
    x := 7 / d
    x
  } else { 0 }
  if x > 100 { y } else { x }
}
`)
	leanEvals(t, r.Source,
		[2]string{"plain 1 5", "5"}, [2]string{"plain 0 5", "0"},
		[2]string{"stops 6 3", "Except.ok 4"}, [2]string{"stops 6 0", "Except.error (Whisker.Defect.divByZero)"}, [2]string{"stops 0 0", "Except.ok 0"},
		[2]string{"arm (some 9)", "4"}, [2]string{"arm none", "0"},
		[2]string{"shadows 8", "Except.ok 5"},
		[2]string{"shadowsAndStops 200 2", "Except.ok 3"}, [2]string{"shadowsAndStops 50 2", "Except.ok 50"},
		[2]string{"shadowsAndStops 50 0", "Except.error (Whisker.Defect.divByZero)"},
	)
}

// A call in a branch is of a function that can stop, or that has a requires,
// or is of the function itself.
func TestACallInABranchIsWritten(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn half(n Int) Int
  requires n > 0
{ n / 2 }
fn guarded(n Int) Int {
  h := if n > 0 { half(n) } else { 0 }
  h
}
fn unguarded(n Int) Int {
  h := if n < 0 { 0 } else { half(n) }
  h
}
fn positives(xs List[Int]) Int {
  match xs {
    [] => 0,
    [h, ..t] => positives(t) + (if h > 0 { 1 } else { 0 })
  }
}
fn sumPositive(xs List[Int]) Int {
  match xs {
    [] => 0,
    [h, ..t] => if h > 0 { h + sumPositive(t) } else { sumPositive(t) }
  }
}
`)
	leanEvals(t, r.Source,
		[2]string{"guarded 4", "Except.ok 2"}, [2]string{"guarded 0", "Except.ok 0"},
		[2]string{"unguarded 0", "Except.error (Whisker.Defect.contract)"}, [2]string{"unguarded (-1)", "Except.ok 0"},
		[2]string{"positives [1, -2, 3]", "Except.ok 2"}, [2]string{"sumPositive [1, -2, 3]", "Except.ok 4"},
	)
}

// A function that calls itself in a branch bound to a name is written; that it
// ends is left to its termination proof, as for any other.
func TestABranchThatCallsTheFunctionItself(t *testing.T) {
	t.Parallel()
	r := export(t, "fn down(n Int) Int {\n  y := if n > 0 { down(n - 1) } else { 0 }\n  y\n}\n", withTheorems)
	if len(r.Skipped) > 0 || !strings.Contains(r.Source, "let __v2 : Int ← do\n    if n > 0 then\n") {
		t.Errorf("skipped %v:\n%s", r.Skipped, r.Source)
	}
	leanAccepts(t, r.Source)
}

// A value of a Dict, whose type the checker does not know, is a branch beside
// a literal of the type of the Dict's values.
func TestABranchThatIsAValueOfADict(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn f(d Dict[Int], b Bool) Int {\n  y := if b { d[\"a\"] } else { 0 }\n  y\n}\n")
	leanEvals(t, r.Source,
		[2]string{"f Whisker.Dict.empty true", "Except.error (Whisker.Defect.index)"},
		[2]string{"f Whisker.Dict.empty false", "Except.ok 0"},
	)
}

// An `if` in a clause is written on the theorem's one line, a branch that can
// stop included, and in a lambda.
func TestAnIfInAClauseAndInALambda(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, `fn clamp(x Int) Int
  ensures result == (if x > 0 { x } else { 0 })
{
  if x > 0 { x } else { 0 }
}
fn same(x Int, y Int) Int
  requires (if y > 0 { x / y } else { 0 }) >= 0
  ensures (if y > 0 {
    q := x / y
    q
  } else { 0 }) >= 0
{ x }
fn lam(xs List[Int]) List[Int] {
  map(xs, fn(x) {
    y := if x > 0 { x } else { 0 }
    y
  })
}
`)
	leanEvals(t, r.Source, [2]string{"lam [1, -2, 3]", "[1, 0, 3]"})
}

// A block with something in it that is not written is skipped with a reason
// that says so, and no reason is of an expression written … alone.
func TestAReasonNamesTheExpression(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ src, want string }{
		"a lambda": {
			"fn f(x Int) Int {\n  g := fn(y Int) { y + x }\n  g(1)\n}\n",
			"the expression fn(y Int) { y + x } is not supported",
		},
		"a statement in a block": {
			"fn f(x Int) Int {\n  y := if x > 0 {\n    if x > 5 { _ := x / 3 }\n    x\n  } else { 0 }\n  y\n}\n",
			"a block that gives a value has an if in it whose value is not used, which is not written yet",
		},
		"a ?": {
			"fn half(n Int) Result[Int, String] { Ok(n) }\nfn f(n Int) Result[Int, String] {\n  h := half(n)?\n  Ok(h)\n}\n",
			"it uses ?, which is not written yet",
		},
		"a ? before an if": {
			"fn half(n Int) Result[Int, String] { Ok(n) }\nfn f(n Int) Result[Int, String] {\n  h := half(n)?\n  if h > 0 { Ok(h) } else { Ok(0) }\n}\n",
			"it uses ?, which is not written yet",
		},
		"branches of two types": {
			"fn f(d Dict[Int], b Bool) Bool {\n  y := if b { d[\"a\"] } else { 1u }\n  y == 1u\n}\n",
			"the branches of if b { d[\"a\"] } else { 1u } are not of one type",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := export(t, c.src, withTheorems)
			if len(r.Skipped) != 1 || !strings.Contains(r.Skipped[0].Reason, c.want) || strings.Contains(r.Skipped[0].Reason, "…") {
				t.Errorf("skipped %v, want %q", r.Skipped, c.want)
			}
		})
	}
}
