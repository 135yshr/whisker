/-
The models of the functions of Go's strings and unicode/utf8 that `verify`
models, and of the functions of the runtime the string builtins call, with
their lemmas: what an exported file that calls one imports, beside the models
of unicode in Whisker.Unicode.

Each is written over bytes, Whisker.Bytes, as Go runs it, following the
solver's models of verify (see pkg/verify/stdstrings.go, utf8.go and
strbuiltins.go) case for case: a string is read a rune at a time as Go's
range over it reads it, a byte that starts no valid sequence U+FFFD of one
byte (utf8.rest), and read backwards as utf8.DecodeLastRuneInString reads
it where Go does (utf8.decodeLast); where Go takes a shortcut for ASCII,
the shortcut gives what the general way does, and only the general way is
written. A model is named as Go names the function (strings.Index), and a
helper with a name that starts with a lower-case letter, which no exported
Go function has; the models of the runtime are named after its functions
(rt.IndexOf).

A model of a function that panics gives an Except, .error .panic where Go
panics (strings.Repeat), and every other model its value. Each model is
compared with Go on strings that are not valid UTF-8, empty strings and
separators, and matches that overlap (TestTheModelsAreGos in
pkg/leanexport).
-/

import Whisker.Defect
import Whisker.Bytes
import Whisker.Unicode

namespace Whisker

def utf8.cont (b : UInt8) : Bool := 0x80 ≤ b && b ≤ 0xBF

def utf8.second (c b : UInt8) : Bool :=
  if c = 0xE0 then 0xA0 ≤ b && b ≤ 0xBF
  else if c = 0xED then 0x80 ≤ b && b ≤ 0x9F
  else if c = 0xF0 then 0x90 ≤ b && b ≤ 0xBF
  else if c = 0xF4 then 0x80 ≤ b && b ≤ 0x8F
  else utf8.cont b

def utf8.rest (c : UInt8) (s : Bytes) : Int32 × Nat :=
  let bad : Int32 × Nat := (0xFFFD, 0)
  let x (b : UInt8) : Nat := b.toNat % 64
  if c < 0x80 then (Int32.ofNat c.toNat, 0)
  else if 0xC2 ≤ c && c ≤ 0xDF then
    match s with
    | b1 :: _ => if utf8.cont b1 then (Int32.ofNat ((c.toNat % 32) * 64 + x b1), 1) else bad
    | [] => bad
  else if 0xE0 ≤ c && c ≤ 0xEF then
    match s with
    | b1 :: b2 :: _ =>
      if utf8.second c b1 && utf8.cont b2 then (Int32.ofNat ((c.toNat % 16) * 4096 + x b1 * 64 + x b2), 2) else bad
    | _ => bad
  else if 0xF0 ≤ c && c ≤ 0xF4 then
    match s with
    | b1 :: b2 :: b3 :: _ =>
      if utf8.second c b1 && utf8.cont b2 && utf8.cont b3 then
        (Int32.ofNat ((c.toNat % 8) * 262144 + x b1 * 4096 + x b2 * 64 + x b3), 3)
      else bad
    | _ => bad
  else bad

def utf8.decode : Bytes → Int32 × Nat
  | [] => (0xFFFD, 0)
  | c :: s => ((utf8.rest c s).1, (utf8.rest c s).2 + 1)

def utf8.pieces : Bytes → List (Int32 × Bytes)
  | [] => []
  | c :: s => ((utf8.rest c s).1, c :: s.take (utf8.rest c s).2) :: utf8.pieces (s.drop (utf8.rest c s).2)
termination_by l => l.length
decreasing_by simp only [List.length_drop, List.length_cons]; omega

def utf8.chunks : Bytes → List Bytes
  | [] => []
  | c :: s => (c :: s.take (utf8.rest c s).2) :: utf8.chunks (s.drop (utf8.rest c s).2)
termination_by l => l.length
decreasing_by simp only [List.length_drop, List.length_cons]; omega

def utf8.runes (s : Bytes) : List Int32 := (utf8.pieces s).map Prod.fst

def utf8.encode (r : Int32) : Bytes :=
  let err : Bytes := [0xEF, 0xBF, 0xBD]
  let b (n : Nat) : UInt8 := UInt8.ofNat n
  if r < 0 then err
  else
    let c := r.toInt.toNat
    if c < 0x80 then [b c]
    else if c < 0x800 then [b (0xC0 + c / 64), b (0x80 + c % 64)]
    else if 0xD800 ≤ c && c ≤ 0xDFFF then err
    else if c < 0x10000 then [b (0xE0 + c / 4096), b (0x80 + c / 64 % 64), b (0x80 + c % 64)]
    else if c ≤ 0x10FFFF then [b (0xF0 + c / 262144), b (0x80 + c / 4096 % 64), b (0x80 + c / 64 % 64), b (0x80 + c % 64)]
    else err

/-- Go's string(rs) of a []rune, and runesToString: each rune's UTF-8, one
after another, U+FFFD's for one that is no code point. -/
def utf8.encodeRunes (rs : List Int32) : Bytes := (rs.map utf8.encode).flatten

def utf8.lastStart (s : Bytes) (lim : Nat) : Nat → Nat
  | 0 => 0
  | j + 1 => if j < lim then j else if s.getD j 0 &&& 0xC0 != 0x80 then j else utf8.lastStart s lim j

def utf8.decodeLast (s : Bytes) : Int32 × Nat :=
  let e := s.length
  if e = 0 then (0xFFFD, 0)
  else if s.getD (e - 1) 0 < 0x80 then (Int32.ofNat (s.getD (e - 1) 0).toNat, 1)
  else
    let start := utf8.lastStart s (e - 4) (e - 1)
    let d := utf8.decode ((s.drop start).take (e - start))
    if start + d.2 = e then d else (0xFFFD, 1)

def utf8.RuneLen (r : Int32) : Int64 :=
  if r < 0 then -1
  else if r < 0x80 then 1
  else if r < 0x800 then 2
  else if 0xD800 ≤ r && r ≤ 0xDFFF then -1
  else if r < 0x10000 then 3
  else if r ≤ 0x10FFFF then 4
  else -1

def utf8.ValidRune (r : Int32) : Bool := (0 ≤ r && r < 0xD800) || (0xDFFF < r && r ≤ 0x10FFFF)

def utf8.RuneStart (b : UInt8) : Bool := b &&& 0xC0 != 0x80

def utf8.ValidString : Bytes → Bool
  | [] => true
  | c :: s => !((utf8.rest c s).2 = 0 && (utf8.rest c s).1 = 0xFFFD) && utf8.ValidString (s.drop (utf8.rest c s).2)
termination_by l => l.length
decreasing_by simp only [List.length_drop, List.length_cons]; omega

def utf8.RuneCountInString (s : Bytes) : Int64 := Int64.ofNat (utf8.chunks s).length

def utf8.FullRuneInString : Bytes → Bool
  | [] => false
  | c :: s =>
    let size := if 0xC2 ≤ c && c ≤ 0xDF then 2 else if 0xE0 ≤ c && c ≤ 0xEF then 3 else if 0xF0 ≤ c && c ≤ 0xF4 then 4 else 1
    s.length + 1 ≥ size || (match s with
      | b1 :: rest => !utf8.second c b1 || (match rest with | b2 :: _ => !utf8.cont b2 | [] => false)
      | [] => false)

def utf8.DecodeRuneInString (s : Bytes) : Int32 × Int64 := ((utf8.decode s).1, Int64.ofNat (utf8.decode s).2)

def utf8.DecodeLastRuneInString (s : Bytes) : Int32 × Int64 := ((utf8.decodeLast s).1, Int64.ofNat (utf8.decodeLast s).2)

/-- The runtime's intToRune: the Rune of the code point n, none where n is no
code point (negative, a surrogate, or above 0x10FFFF). -/
def rt.IntToRune (n : Int) : Option Int32 :=
  if n < 0 || n > 0x10FFFF || (0xD800 ≤ n && n ≤ 0xDFFF) then none else some (Int32.ofInt n)

def strings.index : Option Nat → Int64
  | some i => Int64.ofNat i
  | none => -1

def strings.find (sub : Bytes) : Bytes → Option Nat
  | [] => if sub.isEmpty then some 0 else none
  | c :: s => if sub.isPrefixOf (c :: s) then some 0 else (strings.find sub s).map (· + 1)

def strings.findLast (sub : Bytes) : Bytes → Option Nat
  | [] => if sub.isEmpty then some 0 else none
  | c :: s =>
    match strings.findLast sub s with
    | some i => some (i + 1)
    | none => if sub.isPrefixOf (c :: s) then some 0 else none

def strings.posBy (p : Int32 → Bool) : Bytes → Option Nat
  | [] => none
  | c :: s =>
    if p (utf8.rest c s).1 then some 0
    else (strings.posBy p (s.drop (utf8.rest c s).2)).map (· + (utf8.rest c s).2 + 1)
termination_by l => l.length
decreasing_by simp only [List.length_drop, List.length_cons]; omega

def strings.lastBy (p : Int32 → Bool) (s : Bytes) (e : Nat) : Option Nat :=
  if _he : e = 0 then none
  else
    match utf8.decodeLast (s.take e) with
    | (r, w) => if _hw : w = 0 then none else if p r then some (e - w) else strings.lastBy p s (e - w)
termination_by e
decreasing_by omega

def strings.count (sub : Bytes) : Nat → Bytes → Nat
  | 0, _ => 0
  | k + 1, s =>
    match strings.find sub s with
    | none => 0
    | some m => 1 + strings.count sub k (s.drop (m + sub.length))

def strings.Contains (s sub : Bytes) : Bool := (strings.find sub s).isSome

def strings.HasPrefix (s pre : Bytes) : Bool := pre.isPrefixOf s

def strings.HasSuffix (s suf : Bytes) : Bool := suf.isSuffixOf s

def strings.Index (s sub : Bytes) : Int64 := strings.index (strings.find sub s)

def strings.IndexByte (s : Bytes) (c : UInt8) : Int64 := strings.index (strings.find [c] s)

def strings.IndexRune (s : Bytes) (r : Int32) : Int64 :=
  if 0 ≤ r && r < 0x80 then strings.IndexByte s (UInt8.ofNat r.toInt.toNat)
  else if r = 0xFFFD then strings.index (strings.posBy (· == 0xFFFD) s)
  else if !utf8.ValidRune r then -1
  else strings.Index s (utf8.encode r)

def strings.ContainsRune (s : Bytes) (r : Int32) : Bool := strings.IndexRune s r ≥ 0

def strings.IndexAny (s chars : Bytes) : Int64 :=
  if chars.isEmpty then -1 else strings.index (strings.posBy (strings.ContainsRune chars) s)

def strings.ContainsAny (s chars : Bytes) : Bool := strings.IndexAny s chars ≥ 0

def strings.LastIndex (s sub : Bytes) : Int64 := strings.index (strings.findLast sub s)

def strings.LastIndexByte (s : Bytes) (c : UInt8) : Int64 := strings.index (strings.findLast [c] s)

def strings.LastIndexAny (s chars : Bytes) : Int64 :=
  if chars.isEmpty then -1 else strings.index (strings.lastBy (strings.ContainsRune chars) s s.length)

def strings.Count (s sub : Bytes) : Int64 :=
  if sub.isEmpty then Int64.ofNat ((utf8.chunks s).length + 1) else Int64.ofNat (strings.count sub s.length s)

def strings.Compare : Bytes → Bytes → Int64
  | [], [] => 0
  | [], _ :: _ => -1
  | _ :: _, [] => 1
  | x :: xs, y :: ys => if x < y then -1 else if y < x then 1 else strings.Compare xs ys

def strings.orbit (lo hi : Int32) : Nat → Int32 → Bool
  | 0, r => r = hi
  | k + 1, r => if r != lo && r < hi then strings.orbit lo hi k (unicode.SimpleFold r) else r = hi

def strings.foldEq (a b : Int32) : Bool :=
  let lo := if b < a then b else a
  let hi := if b < a then a else b
  if a = b then true
  else if hi < 0x80 then 0x41 ≤ lo && lo ≤ 0x5A && hi = lo + 0x20
  else strings.orbit lo hi 8 (unicode.SimpleFold lo)

def strings.EqualFold : Bytes → Bytes → Bool
  | [], [] => true
  | [], _ :: _ => false
  | _ :: _, [] => false
  | c :: s, d :: t =>
    strings.foldEq (utf8.rest c s).1 (utf8.rest d t).1 && strings.EqualFold (s.drop (utf8.rest c s).2) (t.drop (utf8.rest d t).2)
termination_by s => s.length
decreasing_by simp only [List.length_drop, List.length_cons]; omega

def strings.Cut (s sep : Bytes) : Bytes × Bytes × Bool :=
  match strings.find sep s with
  | some i => (s.take i, s.drop (i + sep.length), true)
  | none => (s, [], false)

def strings.CutPrefix (s pre : Bytes) : Bytes × Bool :=
  if pre.isPrefixOf s then (s.drop pre.length, true) else (s, false)

def strings.CutSuffix (s suf : Bytes) : Bytes × Bool :=
  if suf.isSuffixOf s then (s.take (s.length - suf.length), true) else (s, false)

def strings.TrimPrefix (s pre : Bytes) : Bytes := (strings.CutPrefix s pre).1

def strings.TrimSuffix (s suf : Bytes) : Bytes := (strings.CutSuffix s suf).1

def strings.trimLeftSet (chars : Bytes) : Bytes → Bytes
  | [] => []
  | c :: s =>
    if strings.ContainsRune chars (utf8.rest c s).1 then strings.trimLeftSet chars (s.drop (utf8.rest c s).2) else c :: s
termination_by l => l.length
decreasing_by simp only [List.length_drop, List.length_cons]; omega

def strings.trimRightSet (chars s : Bytes) (e : Nat) : Bytes :=
  if _he : e = 0 then []
  else
    match utf8.decodeLast (s.take e) with
    | (r, w) => if _hw : w = 0 then s.take e else if strings.ContainsRune chars r then strings.trimRightSet chars s (e - w) else s.take e
termination_by e
decreasing_by omega

def strings.Trim (s chars : Bytes) : Bytes :=
  if s.isEmpty || chars.isEmpty then s else strings.trimLeftSet chars (strings.trimRightSet chars s s.length)

def strings.TrimLeft (s chars : Bytes) : Bytes :=
  if s.isEmpty || chars.isEmpty then s else strings.trimLeftSet chars s

def strings.TrimRight (s chars : Bytes) : Bytes :=
  if s.isEmpty || chars.isEmpty then s else strings.trimRightSet chars s s.length

def strings.IndexFunc (s : Bytes) (f : Int32 → Bool) : Int64 := strings.index (strings.posBy f s)

def strings.ContainsFunc (s : Bytes) (f : Int32 → Bool) : Bool := (strings.posBy f s).isSome

def strings.LastIndexFunc (s : Bytes) (f : Int32 → Bool) : Int64 := strings.index (strings.lastBy f s s.length)

def strings.TrimLeftFunc (s : Bytes) (f : Int32 → Bool) : Bytes :=
  match strings.posBy (fun r => !f r) s with
  | some i => s.drop i
  | none => []

def strings.TrimRightFunc (s : Bytes) (f : Int32 → Bool) : Bytes :=
  match strings.lastBy (fun r => !f r) s s.length with
  | some i => s.take (if s.getD i 0 < 0x80 then i + 1 else i + (utf8.decode (s.drop i)).2)
  | none => []

def strings.TrimFunc (s : Bytes) (f : Int32 → Bool) : Bytes := strings.TrimRightFunc (strings.TrimLeftFunc s f) f

def strings.TrimSpace (s : Bytes) : Bytes := strings.TrimFunc s unicode.IsSpace

def strings.fields (f : Int32 → Bool) : List (Int32 × Bytes) → Bytes → List Bytes
  | [], cur => if cur.isEmpty then [] else [cur]
  | (r, c) :: rest, cur =>
    if f r then (if cur.isEmpty then strings.fields f rest [] else cur :: strings.fields f rest [])
    else strings.fields f rest (cur ++ c)

def strings.FieldsFunc (s : Bytes) (f : Int32 → Bool) : List Bytes := strings.fields f (utf8.pieces s) []

def strings.Fields (s : Bytes) : List Bytes := strings.FieldsFunc s unicode.IsSpace

def strings.explode (s : Bytes) (n : Int64) : List Bytes :=
  if n < 0 || n.toInt ≥ (utf8.chunks s).length then utf8.chunks s
  else (utf8.chunks s).take (n.toInt.toNat - 1) ++ [((utf8.chunks s).drop (n.toInt.toNat - 1)).flatten]

def strings.splitLoop (sep : Bytes) (save : Nat) : Nat → Bytes → List Bytes
  | 0, s => [s]
  | k + 1, s =>
    match strings.find sep s with
    | none => [s]
    | some m => s.take (m + save) :: strings.splitLoop sep save k (s.drop (m + sep.length))

def strings.genSplit (s sep : Bytes) (save : Nat) (n : Int64) : List Bytes :=
  if n = 0 then []
  else if sep.isEmpty then strings.explode s n
  else strings.splitLoop sep save (min (if n < 0 then strings.count sep s.length s + 1 else n.toInt.toNat) (s.length + 1) - 1) s

def strings.Split (s sep : Bytes) : List Bytes := strings.genSplit s sep 0 (-1)

def strings.SplitAfter (s sep : Bytes) : List Bytes := strings.genSplit s sep sep.length (-1)

def strings.SplitN (s sep : Bytes) (n : Int64) : List Bytes := strings.genSplit s sep 0 n

def strings.SplitAfterN (s sep : Bytes) (n : Int64) : List Bytes := strings.genSplit s sep sep.length n

def strings.Join : List Bytes → Bytes → Bytes
  | [], _ => []
  | [x], _ => x
  | x :: xs, sep => x ++ sep ++ strings.Join xs sep

def strings.Repeat (s : Bytes) (k : Int64) : Except Defect Bytes :=
  if k < 0 then .error .panic
  else if s.length * k.toInt.toNat ≥ 2 ^ 63 then .error .panic
  else if s.isEmpty then pure []
  else pure (List.replicate k.toInt.toNat s).flatten

def strings.replaceLoop (old new : Bytes) : Nat → Bool → Bytes → Bytes
  | 0, _, s => s
  | k + 1, first, s =>
    let j := if old.isEmpty then (if first then 0 else (utf8.decode s).2) else (strings.find old s).getD 0
    s.take j ++ new ++ strings.replaceLoop old new k false (s.drop (j + old.length))

def strings.Replace (s old new : Bytes) (n : Int64) : Bytes :=
  let m := (strings.Count s old).toInt.toNat
  if old == new || n = 0 || m = 0 then s
  else strings.replaceLoop old new (if n < 0 || m < n.toInt then m else n.toInt.toNat) true s

def strings.ReplaceAll (s old new : Bytes) : Bytes := strings.Replace s old new (-1)

def strings.Map (f : Int32 → Int32) (s : Bytes) : Bytes :=
  ((utf8.runes s).map fun r => if f r < 0 then [] else utf8.encode (f r)).flatten

def strings.ToUpper (s : Bytes) : Bytes := strings.Map unicode.ToUpper s

def strings.ToLower (s : Bytes) : Bytes := strings.Map unicode.ToLower s

def strings.ToTitle (s : Bytes) : Bytes := strings.Map unicode.ToTitle s

def strings.valid (rep : Bytes) : Bool → Bytes → Bytes
  | _, [] => []
  | inv, c :: s =>
    if c < 0x80 then c :: strings.valid rep false s
    else if (utf8.rest c s).2 = 0 then (if inv then [] else rep) ++ strings.valid rep true s
    else (c :: s.take (utf8.rest c s).2) ++ strings.valid rep false (s.drop (utf8.rest c s).2)
termination_by _ l => l.length
decreasing_by all_goals simp only [List.length_drop, List.length_cons]; omega

def strings.ToValidUTF8 (s rep : Bytes) : Bytes := strings.valid rep false s

def strings.Clone (s : Bytes) : Bytes := s

def rt.IndexOf (s sub : Bytes) : Int :=
  match strings.find sub s with
  | some i => ((utf8.chunks (s.take i)).length : Int)
  | none => -1

def rt.clamp (i n : Int) : Int :=
  let j := if i < 0 then i + n else i
  if j < 0 then 0 else if j > n then n else j

def rt.Slice (s : Bytes) (i j : Int) : Bytes :=
  let rs := utf8.runes s
  let a := rt.clamp i rs.length
  let b := rt.clamp j rs.length
  if a ≥ b then [] else (((rs.drop a.toNat).take (b - a).toNat).map utf8.encode).flatten

def rt.Pad (s : Bytes) (n : Int) : Bytes :=
  let missing := (n.natAbs : Int) - (utf8.chunks s).length
  if missing ≤ 0 then s
  else if n ≥ 0 then s ++ List.replicate missing.toNat 32
  else List.replicate missing.toNat 32 ++ s

theorem strings.find_spec (sub : Bytes) : ∀ (s : Bytes) (m : Nat), strings.find sub s = some m → s = s.take m ++ sub ++ s.drop (m + sub.length)
  | [], m, h => by
    simp only [strings.find] at h
    split at h <;> simp_all
  | c :: s, m, h => by
    simp only [strings.find] at h
    split at h
    · next hp =>
      simp only [Option.some.injEq] at h
      subst h
      obtain ⟨t, ht⟩ := List.isPrefixOf_iff_prefix.mp hp
      simp [← ht]
    · cases hm : strings.find sub s with
      | none => simp [hm] at h
      | some m' =>
        simp [hm] at h
        subst h
        have := strings.find_spec sub s m' hm
        simp only [List.take_succ_cons, List.cons_append, Nat.add_right_comm, List.drop_succ_cons]
        exact congrArg _ this

theorem strings.splitLoop_ne_nil (sep : Bytes) (save : Nat) : ∀ k s, strings.splitLoop sep save k s ≠ []
  | 0, s => by simp [strings.splitLoop]
  | k + 1, s => by
    simp only [strings.splitLoop]
    split <;> simp

theorem strings.Join_cons (x : Bytes) (xs : List Bytes) (sep : Bytes) (h : xs ≠ []) :
    strings.Join (x :: xs) sep = x ++ sep ++ strings.Join xs sep := by
  cases xs with
  | nil => contradiction
  | cons y ys => simp [strings.Join]

theorem strings.Join_splitLoop (sep : Bytes) : ∀ k s, strings.Join (strings.splitLoop sep 0 k s) sep = s
  | 0, s => by simp [strings.splitLoop, strings.Join]
  | k + 1, s => by
    simp only [strings.splitLoop]
    split
    · simp [strings.Join]
    · next m hm =>
      rw [strings.Join_cons _ _ _ (strings.splitLoop_ne_nil _ _ _ _), strings.Join_splitLoop sep k]
      simpa using (strings.find_spec sep s m hm).symm

theorem strings.Join_nil : ∀ xs : List Bytes, strings.Join xs [] = xs.flatten
  | [] => rfl
  | [x] => by simp [strings.Join]
  | x :: y :: ys => by
    rw [strings.Join_cons _ _ _ (by simp), strings.Join_nil (y :: ys)]
    simp

theorem utf8.flatten_chunks : ∀ s : Bytes, (utf8.chunks s).flatten = s
  | [] => by simp [utf8.chunks]
  | c :: s => by
    rw [utf8.chunks]
    simp only [List.flatten_cons, List.cons_append, List.cons.injEq, true_and]
    rw [utf8.flatten_chunks (s.drop _)]
    exact List.take_append_drop _ _
termination_by s => s.length
decreasing_by simp only [List.length_drop, List.length_cons]; omega

theorem strings.Join_Split (s sep : Bytes) : strings.Join (strings.Split s sep) sep = s := by
  unfold strings.Split strings.genSplit
  simp only [show ((-1 : Int64) = 0) = False by decide, ite_false]
  split
  · next h =>
    simp only [List.isEmpty_iff] at h
    subst h
    simp [strings.explode, strings.Join_nil, utf8.flatten_chunks]
  · exact strings.Join_splitLoop sep _ s

theorem utf8.rest_le (c : UInt8) (s : Bytes) : (utf8.rest c s).2 ≤ s.length := by
  unfold utf8.rest; simp only []
  repeat' split
  all_goals simp_all <;> omega

theorem utf8.rest_le_three (c : UInt8) (s : Bytes) : (utf8.rest c s).2 ≤ 3 := by
  unfold utf8.rest; simp only []
  repeat' split
  all_goals simp_all

/-- What utf8.decode takes of a string is at most 4 bytes and no more than it
has, and at least one of a string that has any. -/
theorem utf8.decode_width (s : Bytes) :
    (utf8.decode s).2 ≤ s.length ∧ (utf8.decode s).2 ≤ 4 ∧ (s ≠ [] → 1 ≤ (utf8.decode s).2) := by
  cases s with
  | nil => simp [utf8.decode]
  | cons c t =>
    have := utf8.rest_le c t
    have := utf8.rest_le_three c t
    simp [utf8.decode]; omega

theorem utf8.lastStart_le (s : Bytes) (lim : Nat) : ∀ e, utf8.lastStart s lim e ≤ e
  | 0 => by simp [utf8.lastStart]
  | j + 1 => by
    unfold utf8.lastStart
    repeat' split
    all_goals first | omega | (have := utf8.lastStart_le s lim j; omega)

theorem utf8.decodeLast_width (s : Bytes) (hs : 0 < s.length) :
    (utf8.decodeLast s).2 ≤ s.length ∧ 1 ≤ (utf8.decodeLast s).2 := by
  unfold utf8.decodeLast; simp only []
  have hl := utf8.lastStart_le s (s.length - 4) (s.length - 1)
  split
  · omega
  · split
    · simp; omega
    · split
      · rename_i he; constructor <;> omega
      · simp; omega

/-- A string has no more runes than bytes. -/
theorem utf8.length_runes : ∀ s : Bytes, (utf8.runes s).length ≤ s.length
  | [] => by simp [utf8.runes, utf8.pieces]
  | c :: s => by
    have ih := utf8.length_runes (s.drop (utf8.rest c s).2)
    simp only [utf8.runes, List.length_map] at ih ⊢
    rw [utf8.pieces]
    simp only [List.length_cons, List.length_drop] at ih ⊢
    omega
termination_by s => s.length
decreasing_by simp only [List.length_drop, List.length_cons]; omega

/-- A rune is written in 1 to 4 bytes. -/
theorem utf8.length_encode (r : Int32) : 1 ≤ (utf8.encode r).length ∧ (utf8.encode r).length ≤ 4 := by
  unfold utf8.encode; simp only []
  repeat' split
  all_goals simp

theorem utf8.encodeRunes_nil : utf8.encodeRunes [] = [] := rfl

theorem utf8.encodeRunes_cons (r : Int32) (rs : List Int32) :
    utf8.encodeRunes (r :: rs) = utf8.encode r ++ utf8.encodeRunes rs := by
  simp [utf8.encodeRunes]

theorem utf8.encodeRunes_append (a b : List Int32) :
    utf8.encodeRunes (a ++ b) = utf8.encodeRunes a ++ utf8.encodeRunes b := by
  simp [utf8.encodeRunes]

end Whisker
