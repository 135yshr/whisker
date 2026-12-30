/-
The models of the functions of Go's strings, unicode/utf8 and strconv that
`verify` models, and of the functions of the runtime the string and
conversion builtins call, with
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
import Whisker.Index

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

/-- strings.Repeat on a target whose longest string is most bytes: Go panics
on a longer result, which takes no memory to ask for. -/
def strings.RepeatWithin (most : Nat) (s : Bytes) (k : Int64) : Except Defect Bytes :=
  if k < 0 then .error .panic
  else if s.length * k.toInt.toNat > most then .error .panic
  else if s.isEmpty then pure []
  else pure (List.replicate k.toInt.toNat s).flatten

/-- Within maxAlloc of a 64-bit target, 2^48 bytes. -/
def strings.Repeat (s : Bytes) (k : Int64) : Except Defect Bytes := strings.RepeatWithin (2 ^ 48) s k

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

/- strconv, and the runtime's parseInt, toUInt and toInt. -/

/-- The decimal text of a natural number, as strconv writes it. -/
def strconv.utoa (n : Nat) : Bytes :=
  if n < 10 then [UInt8.ofNat (48 + n)] else strconv.utoa (n / 10) ++ [UInt8.ofNat (48 + n % 10)]
termination_by n
decreasing_by omega

def strconv.itoa (n : Int) : Bytes := if n < 0 then 45 :: strconv.utoa (-n).toNat else strconv.utoa n.toNat

def strconv.Itoa (i : Int64) : Bytes := strconv.itoa i.toInt

/-- strconv.FormatInt in base 10, the one base read. -/
def strconv.FormatInt (i : Int64) : Bytes := strconv.itoa i.toInt

/-- strconv.FormatUint in base 10. -/
def strconv.FormatUint (i : UInt64) : Bytes := strconv.utoa i.toNat

def strconv.FormatBool (b : Bool) : Bytes := if b then "true".toUTF8.toList else "false".toUTF8.toList

def strconv.hex (n : Nat) : UInt8 := UInt8.ofNat (if n < 10 then 48 + n else 87 + n)

/-- What strconv.Quote writes of a rune it has decoded. strconv.IsPrint is
defined as unicode.IsPrint is. -/
def strconv.quoteRune (r : Int32) : Bytes :=
  if r = 34 || r = 92 then [92, UInt8.ofNat r.toInt.toNat]
  else if unicode.IsPrint r then utf8.encode r
  else if r = 7 then [92, 97]
  else if r = 8 then [92, 98]
  else if r = 12 then [92, 102]
  else if r = 10 then [92, 110]
  else if r = 13 then [92, 114]
  else if r = 9 then [92, 116]
  else if r = 11 then [92, 118]
  else
    let c := r.toInt.toNat
    let h (k : Nat) := strconv.hex (c / 16 ^ k % 16)
    if c < 32 || c = 127 then [92, 120, h 1, h 0]
    else if c < 0x10000 then [92, 117, h 3, h 2, h 1, h 0]
    else [92, 85, h 7, h 6, h 5, h 4, h 3, h 2, h 1, h 0]

/-- strconv.Quote of a piece of a string as utf8.pieces gives it: a byte that
starts no valid sequence, U+FFFD of one byte, is written \x and its value. -/
def strconv.quotePiece (p : Int32 × Bytes) : Bytes :=
  if p.1 = 0xFFFD && p.2.length = 1 then
    [92, 120, strconv.hex ((p.2.getD 0 0).toNat / 16), strconv.hex ((p.2.getD 0 0).toNat % 16)]
  else strconv.quoteRune p.1

def strconv.Quote (s : Bytes) : Bytes := 34 :: (utf8.pieces s).flatMap strconv.quotePiece ++ [34]

/-- The digits of s read after the number acc, as strconv.ParseUint reads
them: left to right, `.error true` at the first that takes the number past
most, and `.error false` at the first byte that is no digit. -/
def strconv.scan (most : Nat) : Nat → Bytes → Except Bool Nat
  | acc, [] => .ok acc
  | acc, c :: s =>
    if c < 48 || 57 < c then .error false
    else if acc * 10 + (c.toNat - 48) > most then .error true
    else strconv.scan most (acc * 10 + (c.toNat - 48)) s

def strconv.parseNat (most : Nat) (s : Bytes) : Except Bool Nat :=
  if s.isEmpty then .error false else strconv.scan most 0 s

/-- Whether s begins with -, and s without the + or - it begins with. -/
def strconv.sign : Bytes → Bool × Bytes
  | [] => (false, [])
  | c :: s => if c = 43 then (false, s) else if c = 45 then (true, s) else (false, c :: s)

/-- strconv.ParseInt of s in base 10 into an integer of bits bits: the value
Go gives, on failure too, and none where it parses, else whether it is out of
range. -/
def strconv.parseInt (bits : Nat) (s : Bytes) : Int × Option Bool :=
  let neg := (strconv.sign s).1
  let half := 2 ^ (bits - 1)
  match strconv.parseNat (2 ^ bits - 1) (strconv.sign s).2 with
  | .error false => (0, some false)
  | .error true => (if neg then -(half : Int) else (half : Int) - 1, some true)
  | .ok u =>
    if neg then (if u > half then (-(half : Int), some true) else (-(u : Int), none))
    else (if u ≥ half then ((half : Int) - 1, some true) else ((u : Int), none))

/-- The message of the *strconv.NumError a failed parse gives. -/
def strconv.message (func : String) (s : Bytes) (range : Bool) : Bytes :=
  ("strconv." ++ func ++ ": parsing ").toUTF8.toList ++ strconv.Quote s ++
    (if range then ": value out of range" else ": invalid syntax").toUTF8.toList

/-- What a parse gives: the value, and ok, Go's nil, or what err makes of
whether it is out of range and the message. -/
def strconv.parsed {α ε : Type} (ok : ε) (err : Bool → Bytes → ε) (func : String) (s : Bytes) (v : α) :
    Option Bool → α × ε
  | none => (v, ok)
  | some range => (v, err range (strconv.message func s range))

def strconv.Atoi {ε : Type} (ok : ε) (err : Bool → Bytes → ε) (s : Bytes) : Int64 × ε :=
  strconv.parsed ok err "Atoi" s (Int64.ofInt (strconv.parseInt 64 s).1) (strconv.parseInt 64 s).2

/-- strconv.ParseInt in base 10 and the bit size bits, the size of int where
Go writes 0. -/
def strconv.ParseInt {ε : Type} (ok : ε) (err : Bool → Bytes → ε) (bits : Nat) (s : Bytes) : Int64 × ε :=
  strconv.parsed ok err "ParseInt" s (Int64.ofInt (strconv.parseInt bits s).1) (strconv.parseInt bits s).2

def strconv.ParseUint {ε : Type} (ok : ε) (err : Bool → Bytes → ε) (bits : Nat) (s : Bytes) : UInt64 × ε :=
  match strconv.parseNat (2 ^ bits - 1) s with
  | .ok u => (UInt64.ofNat u, ok)
  | .error range =>
    strconv.parsed ok err "ParseUint" s (UInt64.ofNat (if range then 2 ^ bits - 1 else 0)) (some range)

def strconv.ParseBool {ε : Type} (ok : ε) (err : Bool → Bytes → ε) (s : Bytes) : Bool × ε :=
  if ["1", "t", "T", "TRUE", "true", "True"].any (fun w => s == w.toUTF8.toList) then (true, ok)
  else if ["0", "f", "F", "FALSE", "false", "False"].any (fun w => s == w.toUTF8.toList) then (false, ok)
  else strconv.parsed ok err "ParseBool" s false (some false)

/-- The runtime's parseInt: strconv.ParseInt of the text without the spaces
around it, in base 10 and 64 bits. -/
def rt.ParseInt (s : Bytes) : Option Int :=
  match (strconv.parseInt 64 (strings.TrimSpace s)).2 with
  | none => some (strconv.parseInt 64 (strings.TrimSpace s)).1
  | some _ => none

def rt.ToUInt (n : Int) : Option Nat := if n < 0 then none else some n.toNat

def rt.UIntToInt (n : Nat) : Option Int := if n > 9223372036854775807 then none else some (n : Int)

/-- The number the decimal digits of s write. -/
def strconv.value (s : Bytes) : Nat := s.foldl (fun a c => a * 10 + (c.toNat - 48)) 0

def strconv.isDigit (c : UInt8) : Bool := 48 ≤ c && c ≤ 57

theorem strconv.scan_append (most : Nat) : ∀ (a b : Bytes) (acc : Nat),
    strconv.scan most acc (a ++ b) = (strconv.scan most acc a).bind (fun x => strconv.scan most x b)
  | [], b, acc => rfl
  | c :: a, b, acc => by
    simp only [List.cons_append, strconv.scan]
    split
    · rfl
    · split
      · rfl
      · exact strconv.scan_append most a b _

theorem strconv.utoa_ne_nil (n : Nat) : strconv.utoa n ≠ [] := by
  unfold strconv.utoa; split <;> simp

theorem strconv.digit_byte (d : Nat) (h : d < 10) :
    ¬ (UInt8.ofNat (48 + d) < 48 || 57 < UInt8.ofNat (48 + d)) = true ∧ (UInt8.ofNat (48 + d)).toNat = 48 + d := by
  have : d = 0 ∨ d = 1 ∨ d = 2 ∨ d = 3 ∨ d = 4 ∨ d = 5 ∨ d = 6 ∨ d = 7 ∨ d = 8 ∨ d = 9 := by omega
  rcases this with h | h | h | h | h | h | h | h | h | h <;> subst h <;> decide

/-- Every byte of a number's text is a digit. -/
theorem strconv.utoa_digits (n : Nat) : ∀ c ∈ strconv.utoa n, strconv.isDigit c = true := by
  have digit : ∀ d, d < 10 → strconv.isDigit (UInt8.ofNat (48 + d)) = true := by
    intro d h
    have : d = 0 ∨ d = 1 ∨ d = 2 ∨ d = 3 ∨ d = 4 ∨ d = 5 ∨ d = 6 ∨ d = 7 ∨ d = 8 ∨ d = 9 := by omega
    rcases this with h | h | h | h | h | h | h | h | h | h <;> subst h <;> decide
  induction n using Nat.strongRecOn with
  | ind n ih =>
    intro c hc
    unfold strconv.utoa at hc
    split at hc
    · simp only [List.mem_singleton] at hc
      subst hc; exact digit n ‹_›
    · simp only [List.mem_append, List.mem_singleton] at hc
      rcases hc with hc | hc
      · exact ih (n / 10) (by omega) c hc
      · subst hc; exact digit (n % 10) (by omega)

theorem strconv.scan_utoa (most n : Nat) (h : n ≤ most) : strconv.scan most 0 (strconv.utoa n) = .ok n := by
  induction n using Nat.strongRecOn with
  | ind n ih =>
    have one : ∀ acc d, d < 10 → acc * 10 + d ≤ most →
        strconv.scan most acc [UInt8.ofNat (48 + d)] = .ok (acc * 10 + d) := by
      intro acc d hd hm
      have ⟨h1, h2⟩ := strconv.digit_byte d hd
      simp only [strconv.scan, h1, h2, Nat.add_sub_cancel_left]
      rw [if_neg (by simp), if_neg (by omega)]
    unfold strconv.utoa
    split
    · rw [one 0 n ‹_› (by omega)]
      simp
    · rw [strconv.scan_append, ih (n / 10) (by omega) (by omega)]
      show strconv.scan most (n / 10) _ = _
      rw [one (n / 10) (n % 10) (by omega) (by omega)]
      congr 1; omega

theorem strconv.parseNat_utoa (most n : Nat) (h : n ≤ most) : strconv.parseNat most (strconv.utoa n) = .ok n := by
  unfold strconv.parseNat
  rw [if_neg (by simp [List.isEmpty_iff, strconv.utoa_ne_nil])]
  exact strconv.scan_utoa most n h

theorem strconv.sign_utoa (n : Nat) : strconv.sign (strconv.utoa n) = (false, strconv.utoa n) := by
  cases h : strconv.utoa n with
  | nil => rfl
  | cons c s =>
    have hc := strconv.utoa_digits n c (by simp [h])
    simp only [strconv.isDigit, Bool.and_eq_true, decide_eq_true_eq] at hc
    have h1 : c ≠ 43 := by intro e; subst e; exact absurd hc.1 (by decide)
    have h2 : c ≠ 45 := by intro e; subst e; exact absurd hc.1 (by decide)
    simp [strconv.sign, h1, h2]

/-- The parse of a printed integer gives it back. -/
theorem strconv.parseInt_itoa (n : Int) (lo : -2 ^ 63 ≤ n) (hi : n < 2 ^ 63) :
    strconv.parseInt 64 (strconv.itoa n) = (n, none) := by
  unfold strconv.itoa strconv.parseInt
  split
  · have hs : strconv.sign (45 :: strconv.utoa (-n).toNat) = (true, strconv.utoa (-n).toNat) := by
      simp [strconv.sign]
    simp only [hs]
    rw [strconv.parseNat_utoa _ _ (by omega)]
    simp only [if_true]
    rw [if_neg (by omega)]
    simp; omega
  · simp only [strconv.sign_utoa]
    rw [strconv.parseNat_utoa _ _ (by omega)]
    simp only [Bool.false_eq_true, ite_false]
    rw [if_neg (by omega)]
    simp; omega

theorem strconv.Atoi_Itoa {ε : Type} (ok : ε) (err : Bool → Bytes → ε) (i : Int64) :
    strconv.Atoi ok err (strconv.Itoa i) = (i, ok) := by
  have h := strconv.parseInt_itoa i.toInt (Int64.le_toInt i) (Int64.toInt_lt i)
  unfold strconv.Atoi strconv.Itoa
  rw [h]
  simp [strconv.parsed]

theorem strconv.scan_ok (most : Nat) : ∀ (s : Bytes) (acc u : Nat), acc ≤ most → strconv.scan most acc s = .ok u →
    (∀ c ∈ s, strconv.isDigit c = true) ∧ u = s.foldl (fun a c => a * 10 + (c.toNat - 48)) acc ∧ u ≤ most
  | [], acc, u, ha, h => by
    simp only [strconv.scan, Except.ok.injEq] at h
    subst h; simpa using ha
  | c :: s, acc, u, ha, h => by
    simp only [strconv.scan] at h
    split at h
    · simp at h
    · next hd =>
      split at h
      · simp at h
      · have ⟨h1, h2, h3⟩ := strconv.scan_ok most s _ u (by omega) h
        refine ⟨?_, by simpa using h2, h3⟩
        intro x hx
        rcases List.mem_cons.mp hx with rfl | hx
        · simp only [Bool.or_eq_true, decide_eq_true_eq, not_or, UInt8.not_lt] at hd
          simp [strconv.isDigit, hd.1, hd.2]
        · exact h1 x hx

theorem strconv.sign_spec (s : Bytes) :
    s = (strconv.sign s).2 ∧ (strconv.sign s).1 = false ∨
    s = 43 :: (strconv.sign s).2 ∧ (strconv.sign s).1 = false ∨
    s = 45 :: (strconv.sign s).2 ∧ (strconv.sign s).1 = true := by
  cases s with
  | nil => simp [strconv.sign]
  | cons c t =>
    simp only [strconv.sign]
    split
    · next h => subst h; simp
    · split
      · next h => subst h; simp
      · simp

/-- What a parse that succeeds was given, and what it gives: one digit or
more, after at most one + or -, their number with the sign, in the range. -/
theorem strconv.parseInt_ok (bits : Nat) (s : Bytes) (v : Int) (h : strconv.parseInt bits s = (v, none)) :
    (strconv.sign s).2 ≠ [] ∧ (∀ c ∈ (strconv.sign s).2, strconv.isDigit c = true) ∧
    v = (if (strconv.sign s).1 then -(strconv.value (strconv.sign s).2 : Int) else (strconv.value (strconv.sign s).2 : Int)) ∧
    -((2 ^ (bits - 1) : Nat) : Int) ≤ v ∧ v < ((2 ^ (bits - 1) : Nat) : Int) := by
  unfold strconv.parseInt at h
  simp only [] at h
  generalize hneg : (strconv.sign s).1 = neg at h ⊢
  generalize hrest : (strconv.sign s).2 = rest at h ⊢
  generalize hhalf : 2 ^ (bits - 1) = half at h ⊢
  have hpos : 0 < half := by subst hhalf; exact Nat.two_pow_pos _
  have hcast : (2 : Int) ^ (bits - 1) = (half : Int) := by subst hhalf; simp
  split at h
  · simp at h
  · simp at h
  · next u hu =>
    unfold strconv.parseNat at hu
    split at hu
    · simp at hu
    · next hne =>
      have ⟨h1, h2, _⟩ := strconv.scan_ok _ rest 0 u (Nat.zero_le _) hu
      have h2' : u = strconv.value rest := h2
      refine ⟨by simpa [List.isEmpty_iff] using hne, h1, ?_⟩
      cases neg
      · simp only [Bool.false_eq_true, ite_false] at h ⊢
        split at h
        · simp at h
        · simp only [Prod.mk.injEq, and_true] at h; refine ⟨by omega, by omega, by omega⟩
      · simp only [ite_true] at h ⊢
        split at h
        · simp at h
        · simp only [Prod.mk.injEq, and_true] at h; refine ⟨by omega, by omega, by omega⟩

/-- Atoi gives no error only of a number: its digits, value and range. -/
theorem strconv.Atoi_ok {ε : Type} (ok : ε) (err : Bool → Bytes → ε) (hne : ∀ r m, err r m ≠ ok) (s : Bytes) (v : Int64)
    (h : strconv.Atoi ok err s = (v, ok)) :
    (strconv.sign s).2 ≠ [] ∧ (∀ c ∈ (strconv.sign s).2, strconv.isDigit c = true) ∧
    v.toInt = (if (strconv.sign s).1 then -(strconv.value (strconv.sign s).2 : Int) else (strconv.value (strconv.sign s).2 : Int)) := by
  unfold strconv.Atoi at h
  cases hp : strconv.parseInt 64 s with
  | mk x f =>
    rw [hp] at h
    cases f with
    | some r =>
      simp only [strconv.parsed, Prod.mk.injEq] at h
      exact absurd h.2 (hne _ _)
    | none =>
      simp only [strconv.parsed, Prod.mk.injEq, and_true] at h
      have ⟨h1, h2, h3, h4, h5⟩ := strconv.parseInt_ok 64 s x hp
      refine ⟨h1, h2, ?_⟩
      rw [← h3, ← h, Int64.toInt_ofInt_of_le]
      · exact Int.le_trans (by decide) h4
      · exact Int.lt_of_lt_of_le h5 (by decide)

/-- ParseInt gives no error only of a number: its digits, value and range,
that of bits bits. -/
theorem strconv.ParseInt_ok {ε : Type} (ok : ε) (err : Bool → Bytes → ε) (hne : ∀ r m, err r m ≠ ok) (bits : Nat)
    (hb : bits ≤ 64) (s : Bytes) (v : Int64) (h : strconv.ParseInt ok err bits s = (v, ok)) :
    (strconv.sign s).2 ≠ [] ∧ (∀ c ∈ (strconv.sign s).2, strconv.isDigit c = true) ∧
    v.toInt = (if (strconv.sign s).1 then -(strconv.value (strconv.sign s).2 : Int) else (strconv.value (strconv.sign s).2 : Int)) ∧
    -((2 ^ (bits - 1) : Nat) : Int) ≤ v.toInt ∧ v.toInt < ((2 ^ (bits - 1) : Nat) : Int) := by
  unfold strconv.ParseInt at h
  cases hp : strconv.parseInt bits s with
  | mk x f =>
    rw [hp] at h
    cases f with
    | some r =>
      simp only [strconv.parsed, Prod.mk.injEq] at h
      exact absurd h.2 (hne _ _)
    | none =>
      simp only [strconv.parsed, Prod.mk.injEq, and_true] at h
      have ⟨h1, h2, h3, h4, h5⟩ := strconv.parseInt_ok bits s x hp
      have big : 2 ^ (bits - 1) ≤ 2 ^ 63 := Nat.pow_le_pow_right (by omega) (by omega)
      have e : v.toInt = x := by
        rw [← h, Int64.toInt_ofInt_of_le] <;> omega
      rw [e]
      exact ⟨h1, h2, h3, h4, h5⟩

/-- TrimSpace leaves a text whose first and last bytes are ASCII and no space. -/
theorem strings.TrimSpace_of_ends (s : Bytes) (c d : UInt8) (hc : s.head? = some c) (hd : s.getLast? = some d)
    (ac : c < 0x80) (ad : d < 0x80) (sc : unicode.IsSpace (Int32.ofNat c.toNat) = false)
    (sd : unicode.IsSpace (Int32.ofNat d.toNat) = false) : strings.TrimSpace s = s := by
  have left : strings.TrimLeftFunc s unicode.IsSpace = s := by
    cases s with
    | nil => simp at hc
    | cons a t =>
      simp only [List.head?_cons, Option.some.injEq] at hc
      subst hc
      have r : utf8.rest a t = (Int32.ofNat a.toNat, 0) := by
        unfold utf8.rest; simp only []; rw [if_pos ac]
      simp [strings.TrimLeftFunc, strings.posBy, r, sc]
  have right : strings.TrimRightFunc s unicode.IsSpace = s := by
    have hne : s.length ≠ 0 := by cases s <;> simp at hd ⊢
    have last : s.getD (s.length - 1) 0 = d := by
      rw [List.getLast?_eq_getElem?] at hd
      simp [List.getD_eq_getElem?_getD, hd]
    have dl : utf8.decodeLast s = (Int32.ofNat d.toNat, 1) := by
      unfold utf8.decodeLast; simp only []
      rw [if_neg hne, last, if_pos ad]
    have lb : strings.lastBy (fun r => !unicode.IsSpace r) s s.length = some (s.length - 1) := by
      unfold strings.lastBy
      rw [dif_neg hne, List.take_length, dl]
      simp [sd]
    unfold strings.TrimRightFunc
    rw [lb]
    simp only [last, if_pos ad]
    rw [show s.length - 1 + 1 = s.length by omega, List.take_length]
  unfold strings.TrimSpace strings.TrimFunc
  rw [left, right]

/-- The runtime's parseInt of a printed Int of the program gives it back. -/
theorem rt.ParseInt_itoa (n : Int) (lo : -2 ^ 63 ≤ n) (hi : n < 2 ^ 63) : rt.ParseInt (strconv.itoa n) = some n := by
  have plain : ∀ b, strconv.isDigit b = true ∨ b = 45 → b < 0x80 ∧ unicode.IsSpace (Int32.ofNat b.toNat) = false := by
    intro b h
    have : b = 45 ∨ b = 48 ∨ b = 49 ∨ b = 50 ∨ b = 51 ∨ b = 52 ∨ b = 53 ∨ b = 54 ∨ b = 55 ∨ b = 56 ∨ b = 57 := by
      rcases h with h | h
      · simp only [strconv.isDigit, Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le] at h
        simp only [← UInt8.toNat_inj, show (48 : UInt8).toNat = 48 by decide, show (57 : UInt8).toNat = 57 by decide, show (45 : UInt8).toNat = 45 by decide, show (49 : UInt8).toNat = 49 by decide, show (50 : UInt8).toNat = 50 by decide, show (51 : UInt8).toNat = 51 by decide, show (52 : UInt8).toNat = 52 by decide, show (53 : UInt8).toNat = 53 by decide, show (54 : UInt8).toNat = 54 by decide, show (55 : UInt8).toNat = 55 by decide, show (56 : UInt8).toNat = 56 by decide] at h ⊢
        omega
      · exact Or.inl h
    rcases this with h | h | h | h | h | h | h | h | h | h | h <;> subst h <;> decide
  have all : ∀ b ∈ strconv.itoa n, strconv.isDigit b = true ∨ b = 45 := by
    intro b hb
    unfold strconv.itoa at hb
    split at hb
    · rcases List.mem_cons.mp hb with h | h
      · exact Or.inr h
      · exact Or.inl (strconv.utoa_digits _ b h)
    · exact Or.inl (strconv.utoa_digits _ b hb)
  have ne : strconv.itoa n ≠ [] := by
    unfold strconv.itoa; split <;> simp [strconv.utoa_ne_nil]
  have trim : strings.TrimSpace (strconv.itoa n) = strconv.itoa n := by
    have hc := List.head?_eq_some_head ne
    have hd := List.getLast?_eq_some_getLast ne
    have pc := plain _ (all _ (List.head_mem ne))
    have pd := plain _ (all _ (List.getLast_mem ne))
    exact strings.TrimSpace_of_ends _ _ _ hc hd pc.1 pd.1 pc.2 pd.2
  unfold rt.ParseInt
  rw [trim, strconv.parseInt_itoa n lo hi]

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

/-! ## ASCII -/

theorem utf8.rest_ascii (c : UInt8) (s : Bytes) (h : c < 0x80) : utf8.rest c s = (Int32.ofNat c.toNat, 0) := by
  unfold utf8.rest; simp [h]

theorem utf8.decode_ascii (s : Bytes) (hs : 0 < s.length) (h : s[0]! < 0x80) :
    utf8.decode s = (Int32.ofNat s[0]!.toNat, 1) := by
  cases s with
  | nil => simp at hs
  | cons c t =>
    simp only [getElem!_zero_cons] at h ⊢
    simp [utf8.decode, utf8.rest_ascii c t h]

private theorem int32_ofNat_toInt (n : Nat) (h : n < 2^31) : (Int32.ofNat n).toInt = n := by
  exact Int32.toInt_ofNat_of_lt (by omega)

private theorem cont_toNat (b : UInt8) (h : utf8.cont b = true) : 128 ≤ b.toNat ∧ b.toNat ≤ 191 := by
  simpa [utf8.cont, UInt8.le_iff_toNat_le] using h

private theorem second_cont (c b : UInt8) (h : utf8.second c b = true) : utf8.cont b = true := by
  unfold utf8.second at h
  simp only [utf8.cont, Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le] at h ⊢
  repeat' split at h
  all_goals simp only [Bool.and_eq_true, decide_eq_true_eq, UInt8.reduceToNat] at h ⊢
  all_goals omega

/-- A first byte that is not ASCII gives a rune of 0x80 or more (U+FFFD where
it starts no sequence). -/
theorem utf8.rest_ge (c : UInt8) (s : Bytes) (h : ¬c < 0x80) : 0x80 ≤ (utf8.rest c s).1.toInt := by
  have hc : 128 ≤ c.toNat := by
    simp only [UInt8.lt_iff_toNat_lt, UInt8.reduceToNat] at h; omega
  have h255 := c.toNat_lt
  unfold utf8.rest; simp only [h, ite_false]
  split
  · rename_i h2
    simp only [Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, UInt8.reduceToNat] at h2
    split
    · split
      · simp only []; rw [int32_ofNat_toInt _ (by omega)]; omega
      · decide
    · decide
  · split
    · rename_i h3
      simp only [Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, UInt8.reduceToNat] at h3
      split
      · rename_i b1 b2 _
        split
        · rename_i hb
          simp only [Bool.and_eq_true] at hb
          have := cont_toNat _ hb.2
          have hb1 := cont_toNat _ (second_cont _ _ hb.1)
          simp only []; rw [int32_ofNat_toInt _ (by omega)]
          have : c.toNat = 224 → 160 ≤ b1.toNat := by
            intro e
            have ce : c = 0xE0 := UInt8.toNat_inj.mp e
            have := hb.1
            simp only [ce, utf8.second, ite_true, Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, UInt8.reduceToNat] at this
            exact this.1
          omega
        · decide
      · decide
    · split
      · rename_i h4
        simp only [Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, UInt8.reduceToNat] at h4
        split
        · rename_i b1 b2 b3 _
          split
          · rename_i hb
            simp only [Bool.and_eq_true] at hb
            have := cont_toNat _ hb.2
            have := cont_toNat _ hb.1.2
            have hb1 := cont_toNat _ (second_cont _ _ hb.1.1)
            simp only []; rw [int32_ofNat_toInt _ (by omega)]
            have : c.toNat = 240 → 144 ≤ b1.toNat := by
              intro e
              have ce : c = 0xF0 := UInt8.toNat_inj.mp e
              have := hb.1.1
              simp [ce, utf8.second, UInt8.le_iff_toNat_le] at this
              exact this.1
            omega
          · decide
        · decide
      · decide

theorem utf8.decode_lt_0x80_iff (s : Bytes) (hs : 0 < s.length) :
    (utf8.decode s).1 < 0x80 ↔ s[0]! < 0x80 := by
  cases s with
  | nil => simp at hs
  | cons c t =>
    simp only [getElem!_zero_cons, utf8.decode]
    by_cases h : c < 0x80
    · simp only [utf8.rest_ascii c t h, h, iff_true]
      have : c.toNat < 128 := by simpa [UInt8.lt_iff_toNat_lt] using h
      rw [Int32.lt_iff_toInt_lt, int32_ofNat_toInt _ (by omega)]
      simp; omega
    · have := utf8.rest_ge c t h
      simp only [h, iff_false, Int32.lt_iff_toInt_lt, Int32.reduceToInt]; omega

/-- The first rune as Go code reads it by hand: the byte where it is ASCII, else decoded. -/
theorem utf8.first_rune (s : Bytes) (hs : 0 < s.length) :
    (if Int32.ofNat s[0]!.toNat > 127 then utf8.DecodeRuneInString s else (Int32.ofNat s[0]!.toNat, 1))
      = ((utf8.decode s).1, Int64.ofNat (utf8.decode s).2) := by
  split
  · rfl
  · rename_i h
    have hb := s[0]!.toNat_lt
    have : s[0]! < 0x80 := by
      rw [UInt8.lt_iff_toNat_lt]
      rw [gt_iff_lt, Int32.lt_iff_toInt_lt, Int32.toInt_ofNat_of_lt (by omega)] at h
      simp at h ⊢; omega
    rw [utf8.decode_ascii s hs this]; rfl

/-- An ASCII rune was read from that byte. -/
theorem utf8.byte_eq_of_decode (s : Bytes) (hs : 0 < s.length) (b : UInt8) (hb : b < 0x80)
    (h : (utf8.decode s).1 = Int32.ofNat b.toNat) : s[0]! = b := by
  have hb' : b.toNat < 128 := by simpa [UInt8.lt_iff_toNat_lt] using hb
  have h1 : s[0]! < 0x80 := by
    apply (utf8.decode_lt_0x80_iff s hs).mp
    rw [h, Int32.lt_iff_toInt_lt, int32_ofNat_toInt _ (by omega)]
    simp; omega
  have h2 : s[0]!.toNat < 128 := by simpa [UInt8.lt_iff_toNat_lt] using h1
  rw [utf8.decode_ascii s hs h1] at h
  have := congrArg Int32.toInt h
  simp only [] at this
  rw [int32_ofNat_toInt _ (by omega), int32_ofNat_toInt _ (by omega)] at this
  exact UInt8.toNat_inj.mp (by omega)

/-! ## The last rune does not cut into the first -/

/-- A sequence of more than one byte does not start with a continuation byte. -/
private theorem rest_lead (c : UInt8) (s : Bytes) (h : 1 ≤ (utf8.rest c s).2) : c &&& 0xC0 ≠ 0x80 := by
  have hc : 0xC2 ≤ c.toNat := by
    unfold utf8.rest at h; simp only [] at h
    repeat' split at h
    all_goals first
      | (simp at h; done)
      | (simp_all [UInt8.le_iff_toNat_le]; done)
      | (simp_all [UInt8.le_iff_toNat_le]; omega)
  set_option maxRecDepth 100000 in
  have key : ∀ n : Fin 256, 0xC2 ≤ n.val → UInt8.ofNat n.val &&& 0xC0 ≠ 0x80 := by decide
  have := key ⟨c.toNat, c.toNat_lt⟩ hc
  simpa using this

/-- A byte of a sequence after its first is a continuation byte. -/
private theorem rest_tail (c : UInt8) (s : Bytes) (i : Nat) (h : i < (utf8.rest c s).2) :
    utf8.cont (s.getD i 0) = true := by
  unfold utf8.rest at h; simp only [] at h
  repeat' split at h
  all_goals try (simp at h; done)
  · rename_i hb
    have : i = 0 := by simp at h; omega
    subst this; simpa using hb
  · rename_i hb
    simp only [Bool.and_eq_true] at hb
    have : i = 0 ∨ i = 1 := by simp at h; omega
    rcases this with rfl | rfl
    · simpa using second_cont _ _ hb.1
    · simpa using hb.2
  · rename_i hb
    simp only [Bool.and_eq_true] at hb
    have : i = 0 ∨ i = 1 ∨ i = 2 := by simp at h; omega
    rcases this with rfl | rfl | rfl
    · simpa using second_cont _ _ hb.1.1
    · simpa using hb.1.2
    · simpa using hb.2

private theorem cont_and (b : UInt8) (h : utf8.cont b = true) : b &&& 0xC0 = 0x80 := by
  have hb := cont_toNat b h
  set_option maxRecDepth 100000 in
  have key : ∀ n : Fin 256, 128 ≤ n.val → n.val ≤ 191 → UInt8.ofNat n.val &&& 0xC0 = 0x80 := by decide
  have := key ⟨b.toNat, b.toNat_lt⟩ hb.1 hb.2
  simpa using this

/-- Where s holds more than one rune, its last rune starts after its first one
ends. True of any bytes, valid UTF-8 or not. -/
theorem utf8.decode_add_decodeLast_le (s : Bytes) (h : (utf8.decode s).2 < s.length) :
    (utf8.decode s).2 + (utf8.decodeLast s).2 ≤ s.length := by
  unfold utf8.decodeLast; simp only []
  split
  · omega
  · split
    · simp; omega
    · split
      · rename_i he
        have hst := utf8.lastStart_le s (s.length - 4) (s.length - 1)
        generalize utf8.lastStart s (s.length - 4) (s.length - 1) = st at *
        have e1 : (s.drop st).take (s.length - st) = s.drop st := by
          apply List.take_of_length_le; simp
        rw [e1] at he ⊢
        -- one byte, or a sequence that starts with a lead byte
        cases hd : s.drop st with
        | nil => simp at hd; omega
        | cons c t =>
          rw [hd] at he
          have hc1 : (utf8.decode (c :: t)).2 = (utf8.rest c t).2 + 1 := rfl
          by_cases hw : (utf8.rest c t).2 = 0
          · omega
          · have hlead := rest_lead c t (by omega)
            cases s with
            | nil => simp at h
            | cons a u =>
              have ha1 : (utf8.decode (a :: u)).2 = (utf8.rest a u).2 + 1 := rfl
              rw [hc1] at he ⊢
              rw [ha1] at h ⊢
              rcases Nat.eq_zero_or_pos st with h0 | h0
              · exfalso
                subst h0
                simp at hd
                obtain ⟨rfl, rfl⟩ := hd
                simp at he h; omega
              · by_cases hlt : (utf8.rest a u).2 + 1 ≤ st
                · omega
                · exfalso
                  have hc := rest_tail a u (st - 1) (by omega)
                  have : u.getD (st - 1) 0 = c := by
                    have h1 : (a :: u)[st]? = some c := by
                      rw [← List.head?_drop, hd]; rfl
                    have h2 : (a :: u)[st]? = u[st - 1]? := by
                      cases st with
                      | zero => omega
                      | succ n => simp
                    rw [List.getD_eq_getElem?_getD, ← h2, h1]; rfl
                  rw [this] at hc
                  exact hlead (cont_and c hc)
      · have := (utf8.decode_width s).2.2 (by intro e; subst e; simp at h)
        simp; omega

/-- Where s is one rune, DecodeLastRune takes all of it. -/
theorem utf8.decodeLast_of_decode_eq (s : Bytes) (h : (utf8.decode s).2 = s.length) :
    (utf8.decodeLast s).2 = s.length := by
  cases s with
  | nil => simp [utf8.decodeLast]
  | cons c t =>
    simp only [utf8.decode, List.length_cons, Nat.add_right_cancel_iff] at h
    have h3 := utf8.rest_le_three c t
    unfold utf8.decodeLast; simp only [List.length_cons, Nat.add_one_ne_zero, ite_false, Nat.add_sub_cancel]
    split
    · rename_i ha
      cases ht : t.length with
      | zero => rfl
      | succ n =>
        exfalso
        have hc := rest_tail c t n (by omega)
        have := cont_toNat _ hc
        rw [ht] at ha
        simp only [List.getD_cons_succ, UInt8.lt_iff_toNat_lt, UInt8.reduceToNat] at ha
        omega
    · have hs : utf8.lastStart (c :: t) (t.length + 1 - 4) t.length = 0 := by
        have l0 : t.length + 1 - 4 = 0 := by omega
        rw [l0]
        have : ∀ j, j ≤ t.length → utf8.lastStart (c :: t) 0 j = 0 := by
          intro j
          induction j with
          | zero => simp [utf8.lastStart]
          | succ j ih =>
            intro hj
            cases j with
            | zero => simp [utf8.lastStart]
            | succ k =>
              have hc := cont_and _ (rest_tail c t k (by omega))
              have : utf8.lastStart (c :: t) 0 (k + 1 + 1) = utf8.lastStart (c :: t) 0 (k + 1) := by
                rw [utf8.lastStart]
                simp only [Nat.not_lt_zero, ite_false, List.getD_cons_succ, hc, bne_self_eq_false, Bool.false_eq_true]
              rw [this]; exact ih (by omega)
        exact this _ (Nat.le_refl _)
      rw [hs]
      simp [utf8.decode, h]

/-- Decoding a prefix that holds the whole first rune gives the same rune. -/
theorem utf8.decode_take (s : Bytes) (n : Nat) (h : (utf8.decode s).2 ≤ n) (hn : 0 < n) :
    utf8.decode (s.take n) = utf8.decode s := by
  cases s with
  | nil => simp
  | cons c t =>
    cases n with
    | zero => omega
    | succ m =>
      simp only [utf8.decode, Nat.add_le_add_iff_right] at h
      have key : utf8.rest c (t.take m) = utf8.rest c t := by
        have h3 := utf8.rest_le_three c t
        revert h
        match m, t with
        | 0, [] | 1, [] | 2, [] | _ + 3, [] => simp
        | 0, [a] | 1, [a] | 2, [a] | _ + 3, [a] => unfold utf8.rest; simp only [List.take_succ_cons, List.take_zero, List.take_nil] <;> (repeat' split) <;> simp_all
        | 0, [a, b] | 1, [a, b] | 2, [a, b] | _ + 3, [a, b] => unfold utf8.rest; simp only [List.take_succ_cons, List.take_zero, List.take_nil] <;> (repeat' split) <;> simp_all
        | 0, a :: b :: d :: u | 1, a :: b :: d :: u | 2, a :: b :: d :: u | _ + 3, a :: b :: d :: u =>
          unfold utf8.rest; simp only [List.take_succ_cons, List.take_zero] <;> (repeat' split) <;> simp_all
      simp only [List.take_succ_cons, utf8.decode, key]

/-- t is s with runes perhaps trimmed off its end, the first rune kept whole
unless all is gone. -/
def utf8.Trimmed (s t : Bytes) : Prop :=
  t = s.take t.length ∧ (t = [] ∨ (utf8.decode t = utf8.decode s ∧ (utf8.decode s).2 ≤ t.length))

theorem utf8.Trimmed.refl (s : Bytes) : utf8.Trimmed s s := by
  refine ⟨by simp, Or.inr ⟨rfl, (utf8.decode_width s).1⟩⟩

/-- One more `t = t[:len(t)-size]` after DecodeLastRune keeps it so. -/
theorem utf8.Trimmed.step {s t : Bytes} (h : utf8.Trimmed s t) :
    utf8.Trimmed s (t.take (t.length - (utf8.decodeLast t).2)) := by
  obtain ⟨hp, hc⟩ := h
  generalize hu : t.take (t.length - (utf8.decodeLast t).2) = u
  have hul : u.length = t.length - (utf8.decodeLast t).2 := by rw [← hu]; simp
  have hut : u = t.take u.length := by rw [hul, hu]
  have hus : u = s.take u.length := by
    have : u.length ≤ t.length := by omega
    calc u = t.take u.length := hut
      _ = (s.take t.length).take u.length := by rw [← hp]
      _ = s.take u.length := by rw [List.take_take, Nat.min_eq_left this]
  refine ⟨hus, ?_⟩
  rcases hc with rfl | ⟨hd, hle⟩
  · left; simpa using hu.symm
  · by_cases hu0 : u = []
    · exact Or.inl hu0
    right
    have hupos : 0 < u.length := by
      rcases u with _ | ⟨a, b⟩
      · exact absurd rfl hu0
      · simp
    rcases Nat.lt_or_ge (utf8.decode t).2 t.length with hlt | hge
    · have := utf8.decode_add_decodeLast_le t hlt
      rw [hd] at this
      refine ⟨?_, by omega⟩
      rw [hut, utf8.decode_take t _ (by rw [hd]; omega) hupos, hd]
    · have := utf8.decodeLast_of_decode_eq t (by have := (utf8.decode_width t).1; omega)
      omega

/-- What a loop needs that trims the end of a string whose first rune was read
before it: the string is empty, or still holds that rune. -/
theorem utf8.Trimmed.first {s t : Bytes} (h : utf8.Trimmed s t) (ht : t ≠ []) :
    utf8.decode t = utf8.decode s ∧ (utf8.decode s).2 ≤ t.length :=
  h.2.resolve_left ht

theorem utf8.Trimmed.length_le {s t : Bytes} (h : utf8.Trimmed s t) : t.length ≤ s.length := by
  have := congrArg List.length h.1
  simp at this; omega

/-! ## Widths as Go's int -/

theorem utf8.DecodeRuneInString_width (s : Bytes) :
    (utf8.DecodeRuneInString s).2.toInt = (utf8.decode s).2 ∧ (utf8.decode s).2 ≤ s.length ∧
      (s ≠ [] → 1 ≤ (utf8.decode s).2) := by
  have h := utf8.decode_width s
  exact ⟨i64_ofNat _ (by omega), h.1, h.2.2⟩

theorem utf8.DecodeLastRuneInString_width (s : Bytes) (hs : 0 < s.length) :
    (utf8.DecodeLastRuneInString s).2.toInt = (utf8.decodeLast s).2 ∧ (utf8.decodeLast s).2 ≤ s.length ∧
      1 ≤ (utf8.decodeLast s).2 := by
  have h := utf8.decodeLast_width s hs
  have : (utf8.decodeLast s).2 ≤ 4 := by
    unfold utf8.decodeLast; simp only []
    split
    · simp
    · split
      · simp
      · split
        · exact (utf8.decode_width _).2.1
        · simp
  exact ⟨i64_ofNat _ (by omega), h⟩

/-- An ASCII first byte is left by trimming the last rune. -/
theorem utf8.decodeLast_ascii_first (s : Bytes) (hs : 1 < s.length) (h0 : s[0]! < 0x80) :
    (utf8.decodeLast s).2 + 1 ≤ s.length := by
  have hd := utf8.decode_ascii s (by omega) h0
  have := utf8.decode_add_decodeLast_le s (by rw [hd]; simpa using hs)
  rw [hd] at this; simp only [] at this; omega

/-! ## utf8.runes -/

theorem utf8.runes_nil : utf8.runes [] = [] := by simp [utf8.runes, utf8.pieces]

theorem utf8.runes_cons (c : UInt8) (s : Bytes) :
    utf8.runes (c :: s) = (utf8.decode (c :: s)).1 :: utf8.runes ((c :: s).drop (utf8.decode (c :: s)).2) := by
  simp [utf8.runes, utf8.pieces, utf8.decode]

theorem utf8.runes_ascii_append (a b : Bytes) (h : ∀ c ∈ a, c < 0x80) :
    utf8.runes (a ++ b) = a.map (fun c => Int32.ofNat c.toNat) ++ utf8.runes b := by
  induction a with
  | nil => rfl
  | cons c t ih =>
    have hc := h c (by simp)
    rw [List.cons_append, utf8.runes_cons]
    simp only [utf8.decode, utf8.rest_ascii c (t ++ b) hc, Nat.zero_add, List.drop_succ_cons, List.drop_zero,
      List.map_cons, List.cons_append]
    rw [ih (fun x hx => h x (by simp [hx]))]

theorem utf8.runes_ascii (s : Bytes) (h : ∀ c ∈ s, c < 0x80) :
    utf8.runes s = s.map (fun c => Int32.ofNat c.toNat) := by
  have := utf8.runes_ascii_append s [] h
  simpa [utf8.runes_nil] using this

private theorem u8 (n : Nat) (h : n < 256) : (UInt8.ofNat n).toNat = n := by
  simp; omega

/-- A valid code point, written and then decoded, is itself, whatever follows. -/
theorem utf8.decode_encode (r : Int32) (hr : utf8.ValidRune r = true) (t : Bytes) :
    utf8.decode (utf8.encode r ++ t) = (r, (utf8.encode r).length) := by
  have hv : (0 ≤ r.toInt ∧ r.toInt < 0xD800) ∨ (0xDFFF < r.toInt ∧ r.toInt ≤ 0x10FFFF) := by
    simpa [utf8.ValidRune, Int32.lt_iff_toInt_lt, Int32.le_iff_toInt_le] using hr
  have h0 : ¬ r < 0 := by
    rw [Int32.lt_iff_toInt_lt]; simp; omega
  obtain ⟨c, hc⟩ : ∃ c : Nat, r.toInt = c := ⟨r.toInt.toNat, by omega⟩
  have hr' : r = Int32.ofNat c := by
    apply Int32.toInt_inj.mp
    rw [hc, int32_ofNat_toInt c (by omega)]
  have hs : (decide (55296 ≤ c) && decide (c ≤ 57343)) = false := by
    simp; omega
  unfold utf8.encode; simp only [h0, ite_false, hc, Int.toNat_natCast, hs, Bool.false_eq_true]
  rw [hr']
  split
  · rename_i h1
    have e : (UInt8.ofNat c).toNat = c := u8 _ (by omega)
    have : UInt8.ofNat c < 0x80 := by rw [UInt8.lt_iff_toNat_lt, e]; simpa using h1
    simp [utf8.decode, utf8.rest_ascii _ _ this, e]
  split
  · rename_i h1 h2
    have e0 : (UInt8.ofNat (192 + c / 64)).toNat = 192 + c / 64 := u8 _ (by omega)
    have e1 : (UInt8.ofNat (128 + c % 64)).toNat = 128 + c % 64 := u8 _ (by omega)
    have a : ¬ UInt8.ofNat (192 + c / 64) < 0x80 := by rw [UInt8.lt_iff_toNat_lt, e0]; simp; omega
    have b : (0xC2 ≤ UInt8.ofNat (192 + c / 64) && UInt8.ofNat (192 + c / 64) ≤ 0xDF) = true := by
      simp only [Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, e0, UInt8.reduceToNat]; omega
    have d : utf8.cont (UInt8.ofNat (128 + c % 64)) = true := by
      simp only [utf8.cont, Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, e1, UInt8.reduceToNat]; omega
    simp only [List.cons_append, List.nil_append, utf8.decode, utf8.rest, a, ite_false, b, ite_true, d, e0, e1,
      List.length_cons, List.length_nil, Prod.mk.injEq]
    refine ⟨congrArg _ (by omega), trivial⟩
  split
  · rename_i h1 h2 h3
    have e0 : (UInt8.ofNat (224 + c / 4096)).toNat = 224 + c / 4096 := u8 _ (by omega)
    have e1 : (UInt8.ofNat (128 + c / 64 % 64)).toNat = 128 + c / 64 % 64 := u8 _ (by omega)
    have e2 : (UInt8.ofNat (128 + c % 64)).toNat = 128 + c % 64 := u8 _ (by omega)
    have a : ¬ UInt8.ofNat (224 + c / 4096) < 0x80 := by rw [UInt8.lt_iff_toNat_lt, e0]; simp; omega
    have b : (0xC2 ≤ UInt8.ofNat (224 + c / 4096) && UInt8.ofNat (224 + c / 4096) ≤ 0xDF) = false := by
      simp only [Bool.and_eq_false_iff, decide_eq_false_iff_not, UInt8.le_iff_toNat_le, e0, UInt8.reduceToNat]; omega
    have b' : (0xE0 ≤ UInt8.ofNat (224 + c / 4096) && UInt8.ofNat (224 + c / 4096) ≤ 0xEF) = true := by
      simp only [Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, e0, UInt8.reduceToNat]; omega
    have d : utf8.second (UInt8.ofNat (224 + c / 4096)) (UInt8.ofNat (128 + c / 64 % 64)) = true := by
      unfold utf8.second utf8.cont
      simp only [← UInt8.toNat_inj, UInt8.le_iff_toNat_le, e0, e1, UInt8.reduceToNat]
      repeat' split
      all_goals simp only [Bool.and_eq_true, decide_eq_true_eq]
      all_goals omega
    have f : utf8.cont (UInt8.ofNat (128 + c % 64)) = true := by
      simp only [utf8.cont, Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, e2, UInt8.reduceToNat]; omega
    simp only [List.cons_append, List.nil_append, utf8.decode, utf8.rest, a, ite_false, b, b', Bool.false_eq_true, ite_true,
      d, f, Bool.and_self, e0, e1, e2, List.length_cons, List.length_nil, Prod.mk.injEq]
    refine ⟨congrArg _ (by omega), trivial⟩
  split
  · rename_i h1 h2 h3 h4
    have e0 : (UInt8.ofNat (240 + c / 262144)).toNat = 240 + c / 262144 := u8 _ (by omega)
    have e1 : (UInt8.ofNat (128 + c / 4096 % 64)).toNat = 128 + c / 4096 % 64 := u8 _ (by omega)
    have e2 : (UInt8.ofNat (128 + c / 64 % 64)).toNat = 128 + c / 64 % 64 := u8 _ (by omega)
    have e3 : (UInt8.ofNat (128 + c % 64)).toNat = 128 + c % 64 := u8 _ (by omega)
    have a : ¬ UInt8.ofNat (240 + c / 262144) < 0x80 := by rw [UInt8.lt_iff_toNat_lt, e0]; simp; omega
    have b : (0xC2 ≤ UInt8.ofNat (240 + c / 262144) && UInt8.ofNat (240 + c / 262144) ≤ 0xDF) = false := by
      simp only [Bool.and_eq_false_iff, decide_eq_false_iff_not, UInt8.le_iff_toNat_le, e0, UInt8.reduceToNat]; omega
    have b' : (0xE0 ≤ UInt8.ofNat (240 + c / 262144) && UInt8.ofNat (240 + c / 262144) ≤ 0xEF) = false := by
      simp only [Bool.and_eq_false_iff, decide_eq_false_iff_not, UInt8.le_iff_toNat_le, e0, UInt8.reduceToNat]; omega
    have b'' : (0xF0 ≤ UInt8.ofNat (240 + c / 262144) && UInt8.ofNat (240 + c / 262144) ≤ 0xF4) = true := by
      simp only [Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, e0, UInt8.reduceToNat]; omega
    have d : utf8.second (UInt8.ofNat (240 + c / 262144)) (UInt8.ofNat (128 + c / 4096 % 64)) = true := by
      unfold utf8.second utf8.cont
      simp only [← UInt8.toNat_inj, UInt8.le_iff_toNat_le, e0, e1, UInt8.reduceToNat]
      repeat' split
      all_goals simp only [Bool.and_eq_true, decide_eq_true_eq]
      all_goals omega
    have f : utf8.cont (UInt8.ofNat (128 + c / 64 % 64)) = true := by
      simp only [utf8.cont, Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, e2, UInt8.reduceToNat]; omega
    have g : utf8.cont (UInt8.ofNat (128 + c % 64)) = true := by
      simp only [utf8.cont, Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, e3, UInt8.reduceToNat]; omega
    simp only [List.cons_append, List.nil_append, utf8.decode, utf8.rest, a, ite_false, b, b', b'', Bool.false_eq_true,
      ite_true, d, f, g, Bool.and_self, e0, e1, e2, e3, List.length_cons, List.length_nil, Prod.mk.injEq]
    refine ⟨congrArg _ (by omega), trivial⟩
  · omega

theorem utf8.runes_encode_append (r : Int32) (hr : utf8.ValidRune r = true) (t : Bytes) :
    utf8.runes (utf8.encode r ++ t) = r :: utf8.runes t := by
  have hd := utf8.decode_encode r hr t
  have hl := (utf8.length_encode r).1
  cases h : utf8.encode r ++ t with
  | nil => simp at h; rw [h.1] at hl; simp at hl
  | cons c u =>
    rw [utf8.runes_cons, ← h, hd]
    simp

theorem utf8.runes_encodeRunes (rs : List Int32) (h : ∀ r ∈ rs, utf8.ValidRune r = true) :
    utf8.runes (utf8.encodeRunes rs) = rs := by
  induction rs with
  | nil => simp [utf8.encodeRunes_nil, utf8.runes_nil]
  | cons r t ih =>
    rw [utf8.encodeRunes_cons, utf8.runes_encode_append r (h r (by simp)), ih (fun x hx => h x (by simp [hx]))]

/-! ## Valid strings and encodings -/

private theorem u8eq (n : Nat) (b : UInt8) (h : n = b.toNat) : UInt8.ofNat n = b := by subst h; simp

private theorem valid_ofNat (n : Nat) (h : n < 0xD800 ∨ (0xDFFF < n ∧ n ≤ 0x10FFFF)) :
    utf8.ValidRune (Int32.ofNat n) = true := by
  simp only [utf8.ValidRune, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq, Int32.lt_iff_toInt_lt,
    Int32.le_iff_toInt_le, int32_ofNat_toInt n (by omega)]
  have a : (0 : Int32).toInt = 0 := by decide
  have b : (0xD800 : Int32).toInt = 0xD800 := by decide
  have c : (0xDFFF : Int32).toInt = 0xDFFF := by decide
  have d : (0x10FFFF : Int32).toInt = 0x10FFFF := by decide
  omega

private theorem ofNat_of_valid (r : Int32) (h : utf8.ValidRune r = true) :
    ∃ n : Nat, r = Int32.ofNat n ∧ (n < 0xD800 ∨ (0xDFFF < n ∧ n ≤ 0x10FFFF)) := by
  simp only [utf8.ValidRune, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq, Int32.lt_iff_toInt_lt,
    Int32.le_iff_toInt_le] at h
  have a : (0 : Int32).toInt = 0 := by decide
  have b : (0xD800 : Int32).toInt = 0xD800 := by decide
  have c : (0xDFFF : Int32).toInt = 0xDFFF := by decide
  have d : (0x10FFFF : Int32).toInt = 0x10FFFF := by decide
  refine ⟨r.toInt.toNat, ?_, by omega⟩
  apply Int32.toInt_inj.mp
  rw [int32_ofNat_toInt _ (by omega)]; omega

private theorem encode_ofNat (n : Nat) (h : n < 0xD800 ∨ (0xDFFF < n ∧ n ≤ 0x10FFFF)) :
    utf8.encode (Int32.ofNat n) =
      if n < 0x80 then [UInt8.ofNat n]
      else if n < 0x800 then [UInt8.ofNat (0xC0 + n / 64), UInt8.ofNat (0x80 + n % 64)]
      else if n < 0x10000 then [UInt8.ofNat (0xE0 + n / 4096), UInt8.ofNat (0x80 + n / 64 % 64), UInt8.ofNat (0x80 + n % 64)]
      else [UInt8.ofNat (0xF0 + n / 262144), UInt8.ofNat (0x80 + n / 4096 % 64), UInt8.ofNat (0x80 + n / 64 % 64),
        UInt8.ofNat (0x80 + n % 64)] := by
  have a : (0 : Int32).toInt = 0 := by decide
  have h0 : ¬ Int32.ofNat n < 0 := by rw [Int32.lt_iff_toInt_lt, int32_ofNat_toInt n (by omega), a]; omega
  have hs : (decide (55296 ≤ n) && decide (n ≤ 57343)) = false := by simp; omega
  have h1 : n ≤ 1114111 := by omega
  unfold utf8.encode
  simp only [h0, ite_false, int32_ofNat_toInt n (by omega), Int.toNat_natCast, hs, Bool.false_eq_true, h1, ite_true]

private theorem second_range (c b : UInt8) (h : utf8.second c b = true) :
    0x80 ≤ b.toNat ∧ b.toNat ≤ 0xBF ∧ (c.toNat = 0xE0 → 0xA0 ≤ b.toNat) ∧ (c.toNat = 0xED → b.toNat ≤ 0x9F) ∧
      (c.toNat = 0xF0 → 0x90 ≤ b.toNat) ∧ (c.toNat = 0xF4 → b.toNat ≤ 0x8F) := by
  unfold utf8.second utf8.cont at h
  simp only [← UInt8.toNat_inj, UInt8.le_iff_toNat_le, UInt8.reduceToNat] at h
  repeat' split at h
  all_goals simp only [Bool.and_eq_true, decide_eq_true_eq] at h
  all_goals omega

/-- A rune read from bytes that encode one is a code point, and is written as
those bytes. -/
private theorem encode_rest (c : UInt8) (s : Bytes) (h : ¬((utf8.rest c s).2 = 0 ∧ (utf8.rest c s).1 = 0xFFFD)) :
    utf8.ValidRune (utf8.rest c s).1 = true ∧ utf8.encode (utf8.rest c s).1 = c :: s.take (utf8.rest c s).2 := by
  have hc := c.toNat_lt
  unfold utf8.rest at h ⊢
  simp only [] at h ⊢
  split
  · next h1 =>
    simp only [UInt8.lt_iff_toNat_lt, UInt8.reduceToNat] at h1
    refine ⟨valid_ofNat _ (by omega), ?_⟩
    rw [encode_ofNat _ (by omega), if_pos h1]
    simp
  next h1 =>
  simp only [h1, ite_false] at h
  split
  · next h2 =>
    simp only [h2, ite_true] at h
    simp only [Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, UInt8.reduceToNat] at h2
    split
    · next b1 t =>
      simp only [] at h
      split
      · next k =>
        have k := cont_toNat _ k
        refine ⟨valid_ofNat _ (by omega), ?_⟩
        rw [encode_ofNat _ (by omega), if_neg (by omega), if_pos (by omega), u8eq _ c (by omega), u8eq _ b1 (by omega)]
        simp
      · next k => simp [k] at h
    · simp at h
  next h2 =>
  simp only [h2] at h
  split
  · next h3 =>
    simp only [h3, ite_true] at h
    simp only [Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, UInt8.reduceToNat] at h3
    split
    · next b1 b2 t =>
      simp only [] at h
      split
      · next k =>
        rw [Bool.and_eq_true] at k
        have k1 := second_range _ _ k.1
        have k2 := cont_toNat _ k.2
        refine ⟨valid_ofNat _ (by omega), ?_⟩
        rw [encode_ofNat _ (by omega), if_neg (by omega), if_neg (by omega), if_pos (by omega), u8eq _ c (by omega),
          u8eq _ b1 (by omega), u8eq _ b2 (by omega)]
        simp
      · next k => simp [k] at h
    · next k => simp at h
  next h3 =>
  simp only [h3] at h
  split
  · next h4 =>
    simp only [h4, ite_true] at h
    simp only [Bool.and_eq_true, decide_eq_true_eq, UInt8.le_iff_toNat_le, UInt8.reduceToNat] at h4
    split
    · next b1 b2 b3 t =>
      simp only [] at h
      split
      · next k =>
        rw [Bool.and_eq_true, Bool.and_eq_true] at k
        have k1 := second_range _ _ k.1.1
        have k2 := cont_toNat _ k.1.2
        have k3 := cont_toNat _ k.2
        refine ⟨valid_ofNat _ (by omega), ?_⟩
        rw [encode_ofNat _ (by omega), if_neg (by omega), if_neg (by omega), if_neg (by omega), u8eq _ c (by omega),
          u8eq _ b1 (by omega), u8eq _ b2 (by omega), u8eq _ b3 (by omega)]
        simp
      · next k => simp [k] at h
    · next k => simp at h
  · next h4 => simp [h4] at h

/-- A valid string is what its runes are written as. -/
theorem utf8.valid_encodeRunes (s : Bytes) (h : utf8.ValidString s = true) :
    ∃ rs : List Int32, (∀ r ∈ rs, utf8.ValidRune r = true) ∧ s = utf8.encodeRunes rs := by
  match s with
  | [] => exact ⟨[], by simp, rfl⟩
  | c :: t =>
    rw [utf8.ValidString, Bool.and_eq_true] at h
    obtain ⟨a, b⟩ := encode_rest c t (by rintro ⟨x, y⟩; have := h.1; simp [x, y] at this)
    have falls : (t.drop (utf8.rest c t).2).length < (c :: t).length := by
      rw [List.length_drop, List.length_cons]; omega
    obtain ⟨rs, h1, h2⟩ := utf8.valid_encodeRunes (t.drop (utf8.rest c t).2) h.2
    refine ⟨(utf8.rest c t).1 :: rs, ?_, ?_⟩
    · intro r hr
      rcases List.mem_cons.mp hr with e | e
      · rw [e]; exact a
      · exact h1 r e
    · rw [utf8.encodeRunes_cons, b, ← h2]; simp
termination_by s.length
decreasing_by exact falls

/-- The first rune of an encoding, and its width. -/
theorem utf8.DecodeRuneInString_encodeRunes (r : Int32) (hr : utf8.ValidRune r = true) (t : List Int32) :
    utf8.DecodeRuneInString (utf8.encodeRunes (r :: t)) = (r, Int64.ofNat (utf8.encode r).length) := by
  unfold utf8.DecodeRuneInString; rw [utf8.encodeRunes_cons, utf8.decode_encode r hr]

private theorem cont_bits : ∀ n, n < 64 → UInt8.ofNat (0x80 + n) &&& 0xC0 = 0x80 := by decide

private theorem start_bits : ∀ n, n < 64 → UInt8.ofNat (0xC0 + n) &&& 0xC0 ≠ 0x80 := by decide

private theorem getD_append_at (a l : Bytes) (i : Nat) : (a ++ l).getD (a.length + i) 0 = l.getD i 0 := by
  rw [List.getD_eq_getElem?_getD, List.getD_eq_getElem?_getD, List.getElem?_append_right (by omega), Nat.add_sub_cancel_left]

/-- Read backwards, a text that ends with a code point ends with it. -/
theorem utf8.decodeLast_encode (a : Bytes) (r : Int32) (hr : utf8.ValidRune r = true) :
    utf8.decodeLast (a ++ utf8.encode r) = (r, (utf8.encode r).length) := by
  have hd := utf8.decode_encode r hr []
  rw [List.append_nil] at hd
  obtain ⟨n, e, hn⟩ := ofNat_of_valid r hr
  have he := encode_ofNat n hn
  rw [← e] at he
  have fin : ∀ k, (utf8.encode r).length = k →
      (((a ++ utf8.encode r).drop a.length).take (a.length + k - a.length)) = utf8.encode r := by
    intro k hk
    rw [List.drop_left, Nat.add_sub_cancel_left, ← hk, List.take_length]
  have nlt : ∀ m, m < 64 → ¬ UInt8.ofNat (0x80 + m) < 0x80 := by
    intro m hm; rw [UInt8.lt_iff_toNat_lt, u8 _ (by omega)]; show ¬ (0x80 + m < 0x80); omega
  generalize utf8.encode r = l at *
  have L : (a ++ l).length = a.length + l.length := List.length_append
  have G := getD_append_at a l
  unfold utf8.decodeLast
  dsimp only
  split at he
  · next h1 =>
    subst he
    rw [L] at *
    have g0 := G 0
    simp only [List.length_cons, List.length_nil, Nat.zero_add, Nat.add_zero, Nat.add_sub_cancel, Nat.add_eq_zero_iff] at *
    rw [g0]
    have : UInt8.ofNat n < 0x80 := by rw [UInt8.lt_iff_toNat_lt, u8 _ (by omega)]; exact h1
    simp [this, e, Nat.mod_eq_of_lt (show n < 256 by omega)]
  split at he
  · next h1 h2 =>
    subst he
    have F := fin 2 rfl
    have g0 := G 0
    have g1 := G 1
    simp only [List.getD_cons_zero, List.getD_cons_succ, Nat.add_zero] at g0 g1
    have b0 := start_bits (n / 64) (by omega)
    rw [L]
    simp only [List.length_cons, List.length_nil, Nat.zero_add, Nat.reduceAdd] at *
    rw [show a.length + 2 - 1 = a.length + 1 by omega, g1]
    rw [if_neg (by omega), if_neg (nlt _ (by omega))]
    rw [show utf8.lastStart (a ++ [UInt8.ofNat (0xC0 + n / 64), UInt8.ofNat (0x80 + n % 64)]) (a.length + 2 - 4)
        (a.length + 1) = a.length by
      unfold utf8.lastStart; rw [if_neg (by omega), g0, if_pos (by simpa using b0)]]
    rw [F, hd]; simp
  split at he
  · next h1 h2 h3 =>
    subst he
    have F := fin 3 rfl
    have g0 := G 0
    have g1 := G 1
    have g2 := G 2
    simp only [List.getD_cons_zero, List.getD_cons_succ, Nat.add_zero] at g0 g1 g2
    have b0 := start_bits (32 + n / 4096) (by omega)
    rw [← Nat.add_assoc] at b0
    have b1 := cont_bits (n / 64 % 64) (by omega)
    rw [L]
    simp only [List.length_cons, List.length_nil, Nat.zero_add, Nat.reduceAdd] at *
    rw [show a.length + 3 - 1 = a.length + 2 by omega, g2]
    rw [if_neg (by omega), if_neg (nlt _ (by omega))]
    rw [show utf8.lastStart (a ++ [UInt8.ofNat (0xE0 + n / 4096), UInt8.ofNat (0x80 + n / 64 % 64),
        UInt8.ofNat (0x80 + n % 64)]) (a.length + 3 - 4) (a.length + 2) = a.length by
      unfold utf8.lastStart; rw [if_neg (by omega), g1, if_neg (by simpa using b1)]
      unfold utf8.lastStart; rw [if_neg (by omega), g0, if_pos (by simpa using b0)]]
    rw [F, hd]; simp
  · next h1 h2 h3 =>
    subst he
    have F := fin 4 rfl
    have g0 := G 0
    have g1 := G 1
    have g2 := G 2
    have g3 := G 3
    simp only [List.getD_cons_zero, List.getD_cons_succ, Nat.add_zero] at g0 g1 g2 g3
    have b0 := start_bits (48 + n / 262144) (by omega)
    rw [← Nat.add_assoc] at b0
    have b1 := cont_bits (n / 4096 % 64) (by omega)
    have b2 := cont_bits (n / 64 % 64) (by omega)
    rw [L]
    simp only [List.length_cons, List.length_nil, Nat.zero_add, Nat.reduceAdd] at *
    rw [show a.length + 4 - 1 = a.length + 3 by omega, g3]
    rw [if_neg (by omega), if_neg (nlt _ (by omega))]
    rw [show utf8.lastStart (a ++ [UInt8.ofNat (0xF0 + n / 262144), UInt8.ofNat (0x80 + n / 4096 % 64),
        UInt8.ofNat (0x80 + n / 64 % 64), UInt8.ofNat (0x80 + n % 64)]) (a.length + 4 - 4) (a.length + 3) = a.length by
      unfold utf8.lastStart; rw [if_neg (by omega), g2, if_neg (by simpa using b2)]
      unfold utf8.lastStart; rw [if_neg (by omega), g1, if_neg (by simpa using b1)]
      unfold utf8.lastStart; rw [if_neg (by omega), g0, if_pos (by simpa using b0)]]
    rw [F, hd]; simp

/-- The last rune of an encoding, and its width. -/
theorem utf8.DecodeLastRuneInString_encodeRunes (r : Int32) (hr : utf8.ValidRune r = true) (t : List Int32) :
    utf8.DecodeLastRuneInString (utf8.encodeRunes (t ++ [r])) = (r, Int64.ofNat (utf8.encode r).length) := by
  have e : utf8.encodeRunes [r] = utf8.encode r := by simp [utf8.encodeRunes]
  unfold utf8.DecodeLastRuneInString; rw [utf8.encodeRunes_append, e, utf8.decodeLast_encode _ r hr]

/-! ## The rune at an index -/

/-- The runes from an index inside a string: the one read there, then those
past its width, which is 1 or more and ends inside the string. -/
theorem utf8.runes_drop (s : Bytes) (i : Nat) (h : i < s.length) :
    utf8.runes (s.drop i) = (utf8.decode (s.drop i)).1 :: utf8.runes (s.drop (i + (utf8.decode (s.drop i)).2)) ∧
    1 ≤ (utf8.decode (s.drop i)).2 ∧ i + (utf8.decode (s.drop i)).2 ≤ s.length := by
  have hl : (s.drop i).length = s.length - i := List.length_drop
  have ne : s.drop i ≠ [] := by
    intro e; rw [e] at hl; simp at hl; omega
  have w := utf8.decode_width (s.drop i)
  refine ⟨?_, w.2.2 ne, by have := w.1; omega⟩
  rw [← List.drop_drop]
  cases e : s.drop i with
  | nil => exact absurd e ne
  | cons c t => exact utf8.runes_cons c t

theorem utf8.DecodeRuneInString_drop_ascii (s : Bytes) (i : Nat) (h : i < s.length) (a : s[i]! < 0x80) :
    utf8.DecodeRuneInString (s.drop i) = (Int32.ofNat s[i]!.toNat, 1) := by
  have e : (s.drop i)[0]! = s[i]! := getElem!_drop' s i 0
  unfold utf8.DecodeRuneInString
  rw [utf8.decode_ascii _ (by rw [List.length_drop]; omega) (by rw [e]; exact a), e]
  rfl

/-- In a valid string, the rune that starts where those before it end. -/
theorem utf8.DecodeRuneInString_drop_encodeRunes (p q : List Int32) (r : Int32) (hr : utf8.ValidRune r = true) :
    utf8.DecodeRuneInString ((utf8.encodeRunes (p ++ r :: q)).drop (utf8.encodeRunes p).length)
      = (r, Int64.ofNat (utf8.encode r).length) := by
  rw [utf8.encodeRunes_append, List.drop_left, utf8.DecodeRuneInString_encodeRunes r hr]

/-! ## Lengths, and Join of SplitN -/

private theorem splitLoop_length (sep : Bytes) (save : Nat) : ∀ k s, (strings.splitLoop sep save k s).length ≤ k + 1
  | 0, s => by simp [strings.splitLoop]
  | k + 1, s => by
    simp only [strings.splitLoop]
    split
    · simp
    · next m _ =>
      have := splitLoop_length sep save k (s.drop (m + sep.length))
      simp only [List.length_cons]; omega

private theorem length_chunks : ∀ s : Bytes, (utf8.chunks s).length ≤ s.length
  | [] => by simp [utf8.chunks]
  | c :: s => by
    have ih := length_chunks (s.drop (utf8.rest c s).2)
    rw [utf8.chunks]
    simp only [List.length_cons, List.length_drop] at ih ⊢
    omega
termination_by s => s.length
decreasing_by simp only [List.length_drop, List.length_cons]; omega

theorem strings.SplitN_length (s sep : Bytes) (n : Int64) : (strings.SplitN s sep n).length ≤ s.length + 1 := by
  unfold strings.SplitN strings.genSplit
  split
  · simp
  split
  · have := length_chunks s
    unfold strings.explode
    split
    · omega
    · next h =>
      simp only [Bool.or_eq_true, decide_eq_true_eq, not_or] at h
      simp only [List.length_append, List.length_take, List.length_singleton]; omega
  · refine Nat.le_trans (splitLoop_length _ _ _ _) ?_
    omega

theorem strings.Split_length (s sep : Bytes) : (strings.Split s sep).length ≤ s.length + 1 :=
  strings.SplitN_length s sep (-1)

/-- SplitN gives n parts at most, for an n that is not below 0. -/
theorem strings.SplitN_length_le (s sep : Bytes) (n : Int64) (hn : 0 ≤ n.toInt) :
    (strings.SplitN s sep n).length ≤ n.toInt.toNat := by
  have z : (0 : Int64).toInt = 0 := by decide
  have lt : ¬ n < 0 := by rw [Int64.lt_iff_toInt_lt, z]; omega
  unfold strings.SplitN strings.genSplit
  split
  · simp
  next n0 =>
  have pos : 0 < n.toInt := by
    have : n.toInt ≠ 0 := fun e => n0 (Int64.toInt_inj.mp (by rw [e, z]))
    omega
  split
  · unfold strings.explode
    split
    · next h =>
      simp only [lt, decide_false, Bool.false_or, decide_eq_true_eq] at h
      omega
    · next h =>
      simp only [Bool.or_eq_true, decide_eq_true_eq, not_or] at h
      simp only [List.length_append, List.length_take, List.length_singleton]; omega
  · refine Nat.le_trans (splitLoop_length _ _ _ _) ?_
    omega

theorem strings.Join_SplitN (s sep : Bytes) (n : Int64) (hn : n ≠ 0) : strings.Join (strings.SplitN s sep n) sep = s := by
  unfold strings.SplitN strings.genSplit
  rw [if_neg hn]
  split
  · next h =>
    simp only [List.isEmpty_iff] at h
    subst h
    rw [strings.Join_nil]
    unfold strings.explode
    split
    · exact utf8.flatten_chunks s
    · rw [List.flatten_append, List.flatten_singleton, ← List.flatten_append, List.take_append_drop,
        utf8.flatten_chunks]
  · exact strings.Join_splitLoop sep _ s

theorem strings.TrimSpace_length (s : Bytes) : (strings.TrimSpace s).length ≤ s.length := by
  have right : ∀ t : Bytes, (strings.TrimRightFunc t unicode.IsSpace).length ≤ t.length := by
    intro t
    unfold strings.TrimRightFunc
    split
    · exact List.length_take_le' _ _
    · simp
  have left : (strings.TrimLeftFunc s unicode.IsSpace).length ≤ s.length := by
    unfold strings.TrimLeftFunc
    split
    · simp
    · simp
  unfold strings.TrimSpace strings.TrimFunc
  exact Nat.le_trans (right _) left

end Whisker
