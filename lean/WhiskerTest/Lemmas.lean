-- Each lemma of the library for the facts proofs about Go loops over a string
-- keep needing, used once as such a proof states it.
import Whisker
import Whisker.Std

open Whisker

example (ok : Bool) (err : Bool → Bytes → Bool) (ne : ∀ r m, err r m ≠ ok) (s : Bytes) (v : Int64)
    (h : strconv.ParseInt ok err 32 s = (v, ok)) : -2147483648 ≤ v.toInt ∧ v.toInt < 2147483648 :=
  have p := strconv.ParseInt_ok ok err ne 32 (by decide) s v h
  ⟨p.2.2.2.1, p.2.2.2.2⟩

example (s : Bytes) (h : utf8.ValidString s = true) :
    ∃ rs : List Int32, (∀ r ∈ rs, utf8.ValidRune r = true) ∧ s = utf8.encodeRunes rs :=
  utf8.valid_encodeRunes s h

example (r : Int32) (h : utf8.ValidRune r = true) (t : List Int32) :
    utf8.DecodeRuneInString (utf8.encodeRunes (r :: t)) = (r, Int64.ofNat (utf8.encode r).length) :=
  utf8.DecodeRuneInString_encodeRunes r h t

example (r : Int32) (h : utf8.ValidRune r = true) (t : List Int32) :
    utf8.DecodeLastRuneInString (utf8.encodeRunes (t ++ [r])) = (r, Int64.ofNat (utf8.encode r).length) :=
  utf8.DecodeLastRuneInString_encodeRunes r h t

example (r : Int32) (h : utf8.ValidRune r = true) (a : Bytes) :
    utf8.decodeLast (a ++ utf8.encode r) = (r, (utf8.encode r).length) :=
  utf8.decodeLast_encode a r h

example (s : Bytes) (i : Nat) (h : i < s.length) :
    utf8.runes (s.drop i) = (utf8.decode (s.drop i)).1 :: utf8.runes (s.drop (i + (utf8.decode (s.drop i)).2)) ∧
    1 ≤ (utf8.decode (s.drop i)).2 ∧ i + (utf8.decode (s.drop i)).2 ≤ s.length :=
  utf8.runes_drop s i h

example (s : Bytes) (i : Nat) (h : i < s.length) (a : s[i]! < 0x80) :
    utf8.DecodeRuneInString (s.drop i) = (Int32.ofNat s[i]!.toNat, 1) :=
  utf8.DecodeRuneInString_drop_ascii s i h a

example (p q : List Int32) (r : Int32) (h : utf8.ValidRune r = true) :
    utf8.DecodeRuneInString ((utf8.encodeRunes (p ++ r :: q)).drop (utf8.encodeRunes p).length)
      = (r, Int64.ofNat (utf8.encode r).length) :=
  utf8.DecodeRuneInString_drop_encodeRunes p q r h

example (k : Nat) : Int64.ofNat k + 1 = Int64.ofNat (k + 1) := i64_succ k

example (l : List Bytes) (h : l.length < 2 ^ 63) (b : (Int64.ofNat l.length == 2) = true) : l.length = 2 := by
  rw [i64_len_eq l h] at b
  simp at b
  omega

example (s sep : Bytes) : (strings.Split s sep).length ≤ s.length + 1 := strings.Split_length s sep

example (s sep : Bytes) (n : Int64) : (strings.SplitN s sep n).length ≤ s.length + 1 := strings.SplitN_length s sep n

example (s sep : Bytes) : (strings.SplitN s sep 2).length ≤ 2 := strings.SplitN_length_le s sep 2 (by decide)

example (s : Bytes) : (strings.TrimSpace s).length ≤ s.length := strings.TrimSpace_length s

example (s sep : Bytes) : strings.Join (strings.SplitN s sep 2) sep = s := strings.Join_SplitN s sep 2 (by decide)

example (s : Bytes) : strings.Join (strings.SplitN s [] 3) [] = s := strings.Join_SplitN s [] 3 (by decide)
