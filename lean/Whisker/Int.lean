/-
Lemmas about the integers `export lean` writes: a Whisker `Int` is Lean's
`Int` with a range check where the program could overflow, a `UInt` a `Nat`
below `2 ^ 64`, and a Go integer has its Go width, `Int8` to `Int64` and `UInt8`
to `UInt64`, which wrap around as Go's do.
-/

namespace Whisker

/-- A range check as `export lean` writes it, `x < lo || x >= hi`, is false
exactly when `x` is in the range: an `Int`'s overflow check, with `lo` the
`-2 ^ 63` and `hi` the `2 ^ 63` of the 64-bit range, and an index's, with `lo`
`0` and `hi` the length. -/
theorem check_eq_false_iff {x lo hi : Int} :
    (decide (x < lo) || decide (x ≥ hi)) = false ↔ lo ≤ x ∧ x < hi := by
  simp only [Bool.or_eq_false_iff, decide_eq_false_iff_not]
  omega

/-- A `UInt`'s overflow check, `x >= 2 ^ 64`, is false exactly when `x` is
below `2 ^ 64`. -/
theorem nat_check_eq_false_iff {x hi : Nat} : decide (x ≥ hi) = false ↔ x < hi := by
  simp only [decide_eq_false_iff_not]
  omega

/-- A Whisker `Int` handed to Go's `int8`, in its range, is itself. -/
theorem int8_toInt_ofInt {x : Int} (h : -2 ^ 7 ≤ x ∧ x < 2 ^ 7) : (Int8.ofInt x).toInt = x :=
  Int8.toInt_ofInt_of_le h.1 h.2

/-- A Whisker `Int` handed to Go's `int16`, in its range, is itself. -/
theorem int16_toInt_ofInt {x : Int} (h : -2 ^ 15 ≤ x ∧ x < 2 ^ 15) : (Int16.ofInt x).toInt = x :=
  Int16.toInt_ofInt_of_le h.1 h.2

/-- A Whisker `Int` handed to Go's `int32`, in its range, is itself. -/
theorem int32_toInt_ofInt {x : Int} (h : -2 ^ 31 ≤ x ∧ x < 2 ^ 31) : (Int32.ofInt x).toInt = x :=
  Int32.toInt_ofInt_of_le h.1 h.2

/-- A Whisker `Int` handed to Go's `int` or `int64`, in its range, is itself. -/
theorem int64_toInt_ofInt {x : Int} (h : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) : (Int64.ofInt x).toInt = x :=
  Int64.toInt_ofInt_of_le h.1 h.2

/-- A length handed to Go's `int`, as `len` of a string or a slice is, below
`2 ^ 63`, is itself. -/
theorem int64_toInt_ofNat {n : Nat} (h : n < 2 ^ 63) : (Int64.ofNat n).toInt = n :=
  Int64.toInt_ofNat_of_lt h

/-- A Whisker `UInt` handed to Go's `uint64`, below `2 ^ 64`, is itself. -/
theorem uint64_toNat_ofNat {n : Nat} (h : n < 2 ^ 64) : (UInt64.ofNat n).toNat = n :=
  UInt64.toNat_ofNat_of_lt' h

end Whisker
