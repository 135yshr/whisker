package leanexport_test

import (
	"strings"
	"testing"
)

// [AC1] A Whisker Int is Lean's Int, the integers, and a theorem about one
// assumes it is in the 64-bit range, as a Whisker Int always is.
func TestAnIntParameterIsAnIntInTheSixtyFourBitRange(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn same(x Int) Int\n  requires x > 0\n  ensures result >= x\n{\n  x\n}\n",
		"def same (x : Int) : Int := x\n",
		"theorem same_ensures_1 (x : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) (h1 : x > 0) : same x >= x := by sorry\n",
	)
}

// [AC1] An Int inside a tuple or a list is in the range too, and a UInt beside
// it below 2^64.
func TestAnIntInsideAParameterIsInTheRange(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn first(p (Int, UInt), xs List[Int]) Bool\n  ensures result == result\n{\n  true\n}\n",
		"(p_range : (-2 ^ 63 ≤ p.1 ∧ p.1 < 2 ^ 63) ∧ p.2 < 2 ^ 64)",
		"(xs_range : xs.length < 2 ^ 63 ∧ ∀ e ∈ xs, -2 ^ 63 ≤ e ∧ e < 2 ^ 63)",
	)
}

// [AC2] Each +, -, * and unary - of Ints whose result can leave the 64-bit
// range gives .error .overflow there.
func TestIntArithmeticThatLeavesTheRangeOverflows(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn add(a Int, b Int) Int { a + b }\n\nfn sub(a Int, b Int) Int { a - b }\n\nfn mul(a Int, b Int) Int { a * b }\n\nfn neg(a Int) Int { -a }\n",
		"def add (a : Int) (b : Int) : Except Whisker.Defect Int := do\n  if a + b < -2 ^ 63 || a + b >= 2 ^ 63 then .error .overflow\n  pure (a + b)\n",
		"def sub (a : Int) (b : Int) : Except Whisker.Defect Int := do\n  if a - b < -2 ^ 63 || a - b >= 2 ^ 63 then .error .overflow\n  pure (a - b)\n",
		"def mul (a : Int) (b : Int) : Except Whisker.Defect Int := do\n  if a * b < -2 ^ 63 || a * b >= 2 ^ 63 then .error .overflow\n  pure (a * b)\n",
		"def neg (a : Int) : Except Whisker.Defect Int := do\n  if a == -2 ^ 63 then .error .overflow\n  pure (-a)\n",
	)
}

// [AC2] [AC3] A division or remainder of Ints truncates toward zero as Go's
// does, and the smallest Int divided by -1 overflows, as verify asks: for /
// and % alike, though Go's % gives 0 there, as the program stops. By the
// literal -1, only the smallest Int is asked about.
func TestIntDivisionTruncatesAndOverflowsOnTheSmallestByMinusOne(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn quot(a Int, b Int) Int { a / b }\n\nfn rem(a Int, b Int) Int { a % b }\n\n"+
		"fn negate(a Int) Int { a / -1 }\n\nfn remNeg(a Int) Int { a % -1 }\n",
		"def quot (a : Int) (b : Int) : Except Whisker.Defect Int := do\n  if b == 0 then .error .divByZero\n  if a == -2 ^ 63 && b == -1 then .error .overflow\n  pure (Int.tdiv a b)\n",
		"def rem (a : Int) (b : Int) : Except Whisker.Defect Int := do\n  if b == 0 then .error .divByZero\n  if a == -2 ^ 63 && b == -1 then .error .overflow\n  pure (Int.tmod a b)\n",
		"def negate (a : Int) : Except Whisker.Defect Int := do\n  if a == -2 ^ 63 then .error .overflow\n  pure (Int.tdiv a (-1))\n",
		"def remNeg (a : Int) : Except Whisker.Defect Int := do\n  if a == -2 ^ 63 then .error .overflow\n  pure (Int.tmod a (-1))\n",
	)
	// What Lean computes is what Go computes: -7 / 2 is -3 and -7 % 2 is -1,
	// where Lean's own / and % give -4 and 1.
	leanTakesWhole(t, strings.Replace(r.Source, "\nend Whisker\n",
		"\nexample : quot (-7) 2 = .ok (-3) := rfl\n"+
			"example : rem (-7) 2 = .ok (-1) := rfl\n"+
			"example : quot (-2 ^ 63) (-1) = .error .overflow := rfl\n"+
			"example : rem (-2 ^ 63) (-1) = .error .overflow := rfl\n"+
			"example : negate 7 = .ok (-7) := rfl\n"+
			"example : negate (-2 ^ 63) = .error .overflow := rfl\n"+
			"example : remNeg (-7) = .ok 0 := rfl\n"+
			"example : remNeg (-2 ^ 63) = .error .overflow := rfl\n"+
			"\nend Whisker\n", 1))
}

// [AC3] A division by a literal other than 0 and -1 can neither divide by
// zero nor overflow: it is written as a value.
func TestIntDivisionByALiteralCannotStop(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn half(n Int) Int { n / 2 }\n\nfn odd(n Int) Bool { n % 2 != 0 }\n",
		"def half (n : Int) : Int := Int.tdiv n 2\n",
		"def odd (n : Int) : Bool := Int.tmod n 2 != 0\n",
	)
	if strings.Contains(r.Source, "Except") {
		t.Errorf("nothing here can stop:\n%s", r.Source)
	}
}

// [AC4] A UInt is a Nat below 2^64: its sum and product overflow above that,
// and a difference whose right side is the larger overflows below 0.
func TestUIntArithmeticOverflows(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn add(a UInt, b UInt) UInt { a + b }\n\nfn sub(a UInt, b UInt) UInt\n  requires b <= a\n  ensures result <= a\n{\n  a - b\n}\n\nfn mul(a UInt, b UInt) UInt { a * b }\n",
		"def add (a : Nat) (b : Nat) : Except Whisker.Defect Nat := do\n  if a + b >= 2 ^ 64 then .error .overflow\n  pure (a + b)\n",
		"def sub (a : Nat) (b : Nat) : Except Whisker.Defect Nat := do\n  if b > a then .error .overflow\n  pure (a - b)\n",
		"def mul (a : Nat) (b : Nat) : Except Whisker.Defect Nat := do\n  if a * b >= 2 ^ 64 then .error .overflow\n  pure (a * b)\n",
		"theorem sub_ensures_1 (a : Nat) (b : Nat) (a_lt : a < 2 ^ 64) (b_lt : b < 2 ^ 64) (h1 : b <= a) : match sub a b with | .ok result => (result <= a) | .error _ => False := by sorry\n",
	)
}

// [AC6] A negative literal is a constant: it adds no check.
func TestANegativeLiteralAddsNoCheck(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn low() Int { -5 }\n\nfn below(x Int) Bool { x < -5 }\n",
		"def low : Int := (-5)\n",
		"def below (x : Int) : Bool := x < (-5)\n",
	)
	if strings.Contains(r.Source, "Except") {
		t.Errorf("nothing here can stop:\n%s", r.Source)
	}
}

// Arithmetic on literals alone is still Int arithmetic, which Lean would read
// as Nat's unless told: 1 - 2 is -1, not 0.
func TestArithmeticOnLiteralsIsIntArithmetic(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn f() Int { 1 - 2 }\n",
		"if (1 : Int) - 2 < -2 ^ 63 || (1 : Int) - 2 >= 2 ^ 63 then .error .overflow\n  pure ((1 : Int) - 2)\n",
	)
	leanTakesWhole(t, strings.Replace(r.Source, "\nend Whisker\n", "\nexample : f = .ok (-1) := rfl\n\nend Whisker\n", 1))
}

// An overflow in a clause stops the clause, as a division by zero does: it is
// worked out in Except.
func TestAClauseThatCanOverflowIsWorkedOutInExcept(t *testing.T) {
	t.Parallel()
	wantsWhisker(t, "fn same(x Int) Int\n  requires x + 1 > 0\n  ensures result == x\n{\n  x\n}\n",
		"(h1 : ((if x + 1 < -2 ^ 63 || x + 1 >= 2 ^ 63 then .error .overflow else pure (x + 1 > 0)) : Except Whisker.Defect Bool) = .ok true)",
	)
}

// [AC5] A Whisker Int handed to a narrower Go integer gives .error .overflow
// where it does not fit, as the program stops there, and what comes back is
// the same number.
func TestAnIntHandedToANarrowerGoIntegerOverflowsWhereItDoesNotFit(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"func Clamp(x, lo, hi int32) int32 {\n\tif x < lo {\n\t\treturn lo\n\t}\n\tif x > hi {\n\t\treturn hi\n\t}\n\treturn x\n}\n\n"+
			"func Low(x uint8) uint8 {\n\treturn x\n}\n\nfunc Wide(x int64) int64 {\n\treturn x\n}\n",
		"fn clamp(x Int) Int { lib.clamp(x, 10, 20) }\n\nfn low(x Int) Int { lib.low(x) }\n\nfn wide(x Int) Int { lib.wide(x) }\n")
	wants(t, r,
		"def clamp (x : Int) : Except Whisker.Defect Int := do\n  if x < -2 ^ 31 || x >= 2 ^ 31 then .error .overflow\n  pure (lib.Clamp (Int32.ofInt x) 10 20).toInt\n",
		"def low (x : Int) : Except Whisker.Defect Int := do\n  if x < 0 || x >= 2 ^ 8 then .error .overflow\n  pure (Int.ofNat (lib.Low (UInt8.ofNat x.toNat)).toNat)\n",
		"def wide (x : Int) : Int := (lib.Wide (Int64.ofInt x)).toInt\n",
	)
}
