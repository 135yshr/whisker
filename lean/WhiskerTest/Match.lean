/-
A test of the lemmas about loops: a small matcher of patterns with `*` and `?`,
written as `export lean` writes a Go function, ends without a panic on every
input. It has the shape that needs the most of the library: a loop with a loop
in it, a loop that trims runes off the end of both strings, and a call of the
matcher itself from inside the loop. The two mutually recursive definitions are
proved with no `mutual` theorem, as `whisker prove` has to do it: that the
caller ends if its loop does is a lemma of its own, which the loop's theorem
uses on its recursive call.
-/

import Whisker
import Whisker.Std
import Whisker.Run

namespace Whisker

/-- Leaves one of the `*` that pat starts with. -/
def glob.stars (pat : Bytes) : Run Bytes := do
  if Int64.ofNat pat.length > 1 && pat[1]! == 42 then
    Run.check (decide (1 > pat.length)) .index
    glob.stars (pat.drop 1)
  else pure pat
partial_fixpoint

/-- Takes the last rune off both while they match, down to the `*` of pat. -/
def glob.trim (str pat : Bytes) : Run (Bool × Bytes × Bytes) := do
  if Int64.ofNat str.length > 0 && Int64.ofNat pat.length > 1 then
    let (pc, ps) : Int32 × Int64 := utf8.DecodeLastRuneInString pat
    if pc == 42 then
      pure (true, str, pat)
    else
      let (sc, ss) : Int32 × Int64 := utf8.DecodeLastRuneInString str
      if pc != 63 && pc != sc then
        pure (false, str, pat)
      else
        let hi : Int64 := Int64.ofNat str.length - ss
        Run.check (decide (hi.toInt < 0) || decide (hi.toInt > str.length)) .index
        let str : Bytes := str.take hi.toInt.toNat
        let hi : Int64 := Int64.ofNat pat.length - ps
        Run.check (decide (hi.toInt < 0) || decide (hi.toInt > pat.length)) .index
        let pat : Bytes := pat.take hi.toInt.toNat
        glob.trim str pat
  else
    pure (true, str, pat)
partial_fixpoint

mutual
def glob.matches (str pat : Bytes) : Run Bool := do
  let v : Sum Bool Bytes ← glob.loop str pat
  match v with
  | Sum.inl r => pure r
  | Sum.inr str => pure (Int64.ofNat str.length == 0)
partial_fixpoint

def glob.loop (str pat : Bytes) : Run (Sum Bool Bytes) := do
  if Int64.ofNat pat.length > 0 then
    let (pc, ps) : Int32 × Int64 := utf8.DecodeRuneInString pat
    let (sc, ss) : Int32 × Int64 := utf8.DecodeRuneInString str
    if pc == 42 then
      let pat ← glob.stars pat
      if Int64.ofNat pat.length == 1 then pure (Sum.inl true)
      else
        let (ok, str, pat) : Bool × Bytes × Bytes ← glob.trim str pat
        if !ok then pure (Sum.inl false)
        else
          Run.check (decide (1 > pat.length)) .index
          let r : Bool ← glob.matches str (pat.drop 1)
          if r then pure (Sum.inl true)
          else if Int64.ofNat str.length == 0 then pure (Sum.inl false)
          else
            Run.check (decide (ss.toInt < 0) || decide (ss.toInt > str.length)) .index
            glob.loop (str.drop ss.toInt.toNat) pat
    else if ss == 0 then pure (Sum.inl false)
    else if pc != 63 && pc != sc then pure (Sum.inl false)
    else
      Run.check (decide (ss.toInt < 0) || decide (ss.toInt > str.length)) .index
      Run.check (decide (ps.toInt < 0) || decide (ps.toInt > pat.length)) .index
      glob.loop (str.drop ss.toInt.toNat) (pat.drop ps.toInt.toNat)
  else
    pure (Sum.inr str)
partial_fixpoint
end

theorem glob.stars_ends (pat : Bytes) (h : pat.length < 2^63) (hp : 0 < pat.length) (h0 : pat[0]! = 42) :
    Run.Ends (glob.stars pat) (fun r => 0 < r.length ∧ r.length ≤ pat.length ∧ r[0]! = 42) := by
  unfold glob.stars
  split
  · rename_i hc
    simp only [Bool.and_eq_true, decide_eq_true_eq, gt_iff_lt, Int64.lt_iff_toInt_lt, i64_len _ h,
      Int64.reduceToInt, beq_iff_eq] at hc
    have h1 : (pat.drop 1)[0]! = 42 := by rw [getElem!_drop']; exact hc.2
    have hl : (pat.drop 1).length = pat.length - 1 := by simp
    refine Run.Ends.check (by rw [decide_eq_false_iff_not]; omega) ?_
    refine Run.Ends.mono (glob.stars_ends (pat.drop 1) (by omega) (by omega) h1) ?_
    rintro v ⟨a, b, c⟩
    exact ⟨a, by omega, c⟩
  · exact Run.Ends.pure ⟨hp, Nat.le_refl _, h0⟩
termination_by pat.length
decreasing_by simp; omega

/-- str only loses runes off its end, and pat keeps its `*`. -/
theorem glob.trim_ends (str0 str pat : Bytes) (ht : utf8.Trimmed str0 str) (hs : str.length < 2^63)
    (h : pat.length < 2^63) (hp : 0 < pat.length) (h0 : pat[0]! = 42) :
    Run.Ends (glob.trim str pat)
      (fun r => utf8.Trimmed str0 r.2.1 ∧ r.2.1.length ≤ str.length ∧ r.2.2.length ≤ pat.length ∧ 0 < r.2.2.length) := by
  unfold glob.trim
  split
  · rename_i hc
    simp only [Bool.and_eq_true, decide_eq_true_eq, gt_iff_lt, Int64.lt_iff_toInt_lt, i64_len _ h, i64_len _ hs,
      Int64.reduceToInt] at hc
    have hw := utf8.DecodeLastRuneInString_width pat (by omega)
    have hws := utf8.DecodeLastRuneInString_width str (by omega)
    have hwa := utf8.decodeLast_ascii_first pat (by omega) (by rw [h0]; decide)
    have hstep := ht.step
    generalize utf8.DecodeLastRuneInString pat = p at hw ⊢
    generalize utf8.DecodeLastRuneInString str = q at hws ⊢
    obtain ⟨pc, ps⟩ := p
    obtain ⟨sc, ss⟩ := q
    simp only [] at hw hws ⊢
    split
    · exact Run.Ends.pure ⟨ht, Nat.le_refl _, Nat.le_refl _, hp⟩
    · split
      · exact Run.Ends.pure ⟨ht, Nat.le_refl _, Nat.le_refl _, hp⟩
      · have e1 : (Int64.ofNat str.length - ss).toInt = str.length - (utf8.decodeLast str).2 := by
          rw [i64_sub] <;> simp only [i64_len _ hs, hws.1] <;> omega
        have e2 : (Int64.ofNat pat.length - ps).toInt = pat.length - (utf8.decodeLast pat).2 := by
          rw [i64_sub] <;> simp only [i64_len _ h, hw.1] <;> omega
        simp only [e1, e2]
        refine Run.Ends.check (slice_ok _ _ (by omega) (by omega))
          (Run.Ends.check (slice_ok _ _ (by omega) (by omega)) ?_)
        have n1 : ((str.length : Int) - (utf8.decodeLast str).2).toNat = str.length - (utf8.decodeLast str).2 := by omega
        have n2 : ((pat.length : Int) - (utf8.decodeLast pat).2).toNat = pat.length - (utf8.decodeLast pat).2 := by omega
        rw [n1, n2]
        have l1 : (str.take (str.length - (utf8.decodeLast str).2)).length < str.length := by
          rw [List.length_take]; omega
        have l2 : (pat.take (pat.length - (utf8.decodeLast pat).2)).length ≤ pat.length := by
          rw [List.length_take]; omega
        have l3 : 0 < (pat.take (pat.length - (utf8.decodeLast pat).2)).length := by
          rw [List.length_take]; omega
        have l4 : (pat.take (pat.length - (utf8.decodeLast pat).2))[0]! = 42 := by
          rw [getElem!_take_of_lt _ _ _ (by omega)]; exact h0
        refine Run.Ends.mono (glob.trim_ends str0 _ _ hstep (by omega) (by omega) l3 l4) ?_
        rintro r ⟨a, b, c, d⟩
        exact ⟨a, by omega, by omega, d⟩
  · exact Run.Ends.pure ⟨ht, Nat.le_refl _, Nat.le_refl _, hp⟩
termination_by str.length
decreasing_by exact l1

/-- The matcher ends if its loop does: what takes the place of a `mutual`. -/
theorem glob.matches_of_loop (str pat : Bytes) (h : Run.Ends (glob.loop str pat) (fun _ => True)) :
    Run.Ends (glob.matches str pat) (fun _ => True) := by
  unfold glob.matches
  apply Run.Ends.bind h
  intro v _
  split <;> exact Run.Ends.pure trivial

theorem glob.loop_ends (str pat : Bytes) (hs : str.length < 2^63) (h : pat.length < 2^63) :
    Run.Ends (glob.loop str pat) (fun _ => True) := by
  unfold glob.loop
  split
  · rename_i hc
    have hp : 0 < pat.length := by simpa [Int64.lt_iff_toInt_lt, i64_len _ h] using hc
    have hstar : (utf8.DecodeRuneInString pat).1 = 42 → pat[0]! = 42 :=
      utf8.byte_eq_of_decode pat hp 42 (by decide)
    have hwp := utf8.DecodeRuneInString_width pat
    have hws := utf8.DecodeRuneInString_width str
    generalize utf8.DecodeRuneInString pat = p at hstar hwp ⊢
    generalize utf8.DecodeRuneInString str = q at hws ⊢
    obtain ⟨pc, ps⟩ := p
    obtain ⟨sc, ss⟩ := q
    simp only [] at hstar hwp hws ⊢
    have hps := hwp.2.2 (by intro e; simp [e] at hp)
    -- a rune was read from str unless it is empty
    have nz : ¬ (ss == 0) = true → 1 ≤ ss.toInt ∧ ss.toInt ≤ str.length := by
      intro hz
      by_cases he : str = []
      · exfalso
        have : ss.toInt = 0 := by rw [hws.1, he]; rfl
        have : ss = 0 := Int64.toInt_inj.mp (by simpa using this)
        simp [this] at hz
      · have := hws.2.2 he
        omega
    split
    · rename_i h42
      apply Run.Ends.bind (glob.stars_ends pat h hp (hstar (by simpa using h42)))
      rintro pat' ⟨hp', hl', h0'⟩
      split
      · exact Run.Ends.pure trivial
      · apply Run.Ends.bind (glob.trim_ends str str pat' (utf8.Trimmed.refl str) hs (by omega) hp' h0')
        rintro ⟨ok, str', pat''⟩ ⟨ht, hls, hl'', hp''⟩
        simp only [] at ht hls hl'' hp'' ⊢
        split
        · exact Run.Ends.pure trivial
        · have hd : (pat''.drop 1).length < pat.length := by rw [List.length_drop]; omega
          refine Run.Ends.check (by rw [decide_eq_false_iff_not]; omega) ?_
          have : str'.length + (pat''.length - 1) < str.length + pat.length := by omega
          apply Run.Ends.bind (glob.matches_of_loop _ _ (glob.loop_ends str' (pat''.drop 1) (by omega) (by omega)))
          intro r _
          split
          · exact Run.Ends.pure trivial
          split
          · exact Run.Ends.pure trivial
          · rename_i hne
            have hne' : str' ≠ [] := by rintro rfl; simp at hne
            have hlen : 0 < str'.length := List.length_pos_iff.mpr hne'
            -- ss was read off str before trim, which left that rune whole
            have hfirst := (ht.first hne').2
            have hne0 : str ≠ [] := by intro e; rw [e, List.length_nil] at hls; omega
            have h1 := hws.2.2 hne0
            have e := hws.1
            refine Run.Ends.check (slice_ok _ _ (by omega) (by omega)) ?_
            -- simp would write toNat in a form omega cannot read
            generalize hk : ss.toInt.toNat = k
            have : 1 ≤ k := by omega
            have : (str'.drop k).length + pat''.length < str.length + pat.length := by rw [List.length_drop]; omega
            have : (str'.drop k).length < 2 ^ 63 := by rw [List.length_drop]; omega
            exact glob.loop_ends _ _ (by omega) (by omega)
    · split
      · exact Run.Ends.pure trivial
      · rename_i hz
        have := nz hz
        split
        · exact Run.Ends.pure trivial
        · refine Run.Ends.check (slice_ok _ _ (by omega) this.2)
            (Run.Ends.check (slice_ok _ _ (by omega) (by omega)) ?_)
          generalize hk : ss.toInt.toNat = k
          generalize hj : ps.toInt.toNat = j
          have : 1 ≤ k := by omega
          have : (str.drop k).length + (pat.drop j).length < str.length + pat.length := by
            rw [List.length_drop, List.length_drop]; omega
          have : (str.drop k).length < 2 ^ 63 := by rw [List.length_drop]; omega
          have : (pat.drop j).length < 2 ^ 63 := by rw [List.length_drop]; omega
          exact glob.loop_ends _ _ (by omega) (by omega)
  · exact Run.Ends.pure trivial
termination_by str.length + pat.length
decreasing_by
  all_goals simp only [List.length_drop] at *
  all_goals omega

/-- The matcher ends and returns, on every pattern and string Go can hold. -/
theorem glob.matches_ends (str pat : Bytes) (hs : str.length < 2^63) (h : pat.length < 2^63) :
    Run.Ends (glob.matches str pat) (fun _ => True) :=
  glob.matches_of_loop _ _ (glob.loop_ends str pat hs h)

-- and it matches as a matcher does: a*c? takes abbbcd, and not abbbc
/-- info: true -/
#guard_msgs in
#eval match (glob.matches "abbbcd".toUTF8.toList "a*c?".toUTF8.toList).run with
  | some (.ok b) => b
  | _ => false
/-- info: false -/
#guard_msgs in
#eval match (glob.matches "abbbc".toUTF8.toList "a*c?".toUTF8.toList).run with
  | some (.ok b) => b
  | _ => true

end Whisker
