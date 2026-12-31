/-
Lemmas for proofs about loops over a string: Go's `int` arithmetic on indices
(`Int64`), the range checks `export lean` writes ahead of an index or a slice,
and what indexing reads of a `take` or a `drop`.
-/

import Whisker.Bytes

namespace Whisker

/-! ## Go's index arithmetic (Int64) -/

theorem i64_len (s : Bytes) (h : s.length < 2^63) : (Int64.ofNat s.length).toInt = s.length :=
  Int64.toInt_ofNat_of_lt (by omega)

theorem i64_ofNat (n : Nat) (h : n < 2^63) : (Int64.ofNat n).toInt = n :=
  Int64.toInt_ofNat_of_lt (by omega)

theorem i64_add (a b : Int64) (lo : -2^63 ≤ a.toInt + b.toInt) (hi : a.toInt + b.toInt < 2^63) :
    (a + b).toInt = a.toInt + b.toInt := by
  rw [Int64.toInt_add]; exact Int.bmod_eq_of_le (by omega) (by omega)

theorem i64_sub (a b : Int64) (lo : -2^63 ≤ a.toInt - b.toInt) (hi : a.toInt - b.toInt < 2^63) :
    (a - b).toInt = a.toInt - b.toInt := by
  rw [Int64.toInt_sub]; exact Int.bmod_eq_of_le (by omega) (by omega)

/-- One past an index is the next one. -/
theorem i64_succ (k : Nat) : Int64.ofNat k + 1 = Int64.ofNat (k + 1) := by
  rw [Int64.ofNat_add]; rfl

/-- A comparison of a list's `len` with an Int64, as one of its length. -/
theorem i64_len_eq {α : Type} (l : List α) (h : l.length < 2^63) (k : Int64) :
    (Int64.ofNat l.length == k) = decide ((l.length : Int) = k.toInt) := by
  rw [Bool.eq_iff_iff]
  simp only [beq_iff_eq, decide_eq_true_eq, ← Int64.toInt_inj, Int64.toInt_ofNat_of_lt (show l.length < 2^63 by omega)]

/-- The check of a slice bound, `0 ≤ i ≤ n`, passes. -/
theorem slice_ok (i n : Int) (h0 : 0 ≤ i) (h1 : i ≤ n) : (decide (i < 0) || decide (i > n)) = false := by
  simp; omega

/-- The check of an index, `0 ≤ i < n`, passes (`>=` in the Go). -/
theorem index_ok (i n : Int) (h0 : 0 ≤ i) (h1 : i < n) : (decide (i < 0) || decide (i ≥ n)) = false := by
  simp; omega

/-! ## Indexing against take and drop -/

theorem getElem!_take_of_lt (s : Bytes) (n i : Nat) (h : i < n) : (s.take n)[i]! = s[i]! := by
  simp [List.getElem!_eq_getElem?_getD, h]

theorem getElem!_drop' (s : Bytes) (n i : Nat) : (s.drop n)[i]! = s[n + i]! := by
  simp [List.getElem!_eq_getElem?_getD]

theorem getElem!_zero_cons (c : UInt8) (s : Bytes) : (c :: s)[0]! = c := rfl

theorem eq_cons_getElem! (s : Bytes) (h : 0 < s.length) : s = s[0]! :: s.drop 1 := by
  cases s with
  | nil => simp at h
  | cons c t => rfl

end Whisker
