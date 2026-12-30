package leanprove

import (
	"regexp"
	"slices"

	leanlib "github.com/135yshr/whisker/lean"
)

// The prompt's guide to proving a loop, given for a file that has one (see
// loops). It is the same advice as docs/proving-loops.md, in the form of the
// prompt: the AI writes theorems and proofs in sections, and no definition.
// Whatever it recommends must be taken by refuse, and its example by Lean
// (see guide_test.go).

// loopDefinition is the name of the definition export lean writes for a loop.
var loopDefinition = regexp.MustCompile(`\.loop\d+$`)

// loops says whether the file has a definition of a loop, or one of the type
// Run, and imports the library whose lemmas the guide names.
func (f *File) loops() bool {
	return slices.Contains(f.Imports, leanlib.Module) &&
		(len(f.Run) > 0 || slices.ContainsFunc(f.Defs, loopDefinition.MatchString))
}

// loopGuide is the guide for the file: what it says of the lemmas of a module
// is there only when the file imports it.
func (f *File) loopGuide() string {
	s := loopRecipe
	if slices.Contains(f.Imports, leanlib.StdModule) {
		s += loopStdLemmas
	}
	if slices.Contains(f.Imports, leanlib.RunModule) {
		s += "\nAn example, of a definition of the file, which you do not write:\n\n```lean\n" +
			guideDefinitions + "```\n\nand an answer that proves its contract:\n\n" + guideAnswer +
			"\n" + loopTraps
	}
	return s + "\n"
}

const loopRecipe = `How to prove a loop. Each loop of a function is a definition of its own, f.loop1, f.loop2, and so on,
which calls itself. A proof of a contract does not unfold a loop: give each loop a theorem of its own in
the lemmas section, ahead of the ones that use it, and use that theorem.
1. State it for any state of the loop, not only the first one, under an invariant: the range of each index
   (0 ≤ i.toInt ∧ i.toInt ≤ s.length), lengths below 2 ^ 63, what a string or a byte still is. What it
   concludes must say what the caller needs: what is returned is no longer than the input, and so on.
2. For a definition of the type Run, state Run.Ends (f.loop1 s i) Q, which says that it ends, does not stop
   and gives a value Q holds of. For any other loop, state f.loop1 s i = .ok v of the value v, or
   ∃ v, f.loop1 s i = .ok v ∧ Q v.
3. Prove it by a theorem that calls itself on the state of the recursive call, with termination_by a Nat
   that falls at each call (s.length, s.length - i.toInt.toNat, str.length + pat.length); put the fact that
   it falls in the context (have falls : ... < ...) ahead of the call, and where Lean still cannot show it,
   or runs out of depth, end the theorem with decreasing_by exact falls. For a loop with one state value, Run.Ends.loop f I μ Q step x hx does the same.
4. Unfold the loop once, with unfold f.loop1 or rw [f.loop1], and follow the code: split at each if and
   match; refine Run.Ends.check h ?_ at each Run.check (h : the condition = false); apply
   Run.Ends.bind (the theorem of what is called), then intro v hv; exact Run.Ends.pure h where it returns;
   Run.Ends.mono h (fun v hv => ...) to weaken what a theorem gives.
   Where split runs out of steps, refine Run.Ends.ite (fun h => ?_) (fun h => ?_) shows each branch under its
   side of the condition; in a goal that is not a Run.Ends, by_cases h : c, then rw [if_pos h] and rw [if_neg h].
Loops or functions that call each other: a mutual block is refused. Where the caller only calls the loop
and returns, first prove that the caller ends if the loop does (theorem caller_of_loop ... (h : Run.Ends
(f.loop1 x) Q) : Run.Ends (f x) Q'), then let the loop's theorem use it on its recursive call:
exact caller_of_loop _ (f_loop1 smaller ...). Otherwise state both at once, as a conjunction over every
state whose measure is n, and prove it by induction on n (induction n using Nat.strongRecOn).

In the proof file, each part stands between two marker lines, -- whisker: lemmas, -- whisker: termination
<definition> or -- whisker: proof <theorem>, and -- whisker: end, without which -check does not read it.
whisker writes them around the sections of your reply: write none yourself.
Lemmas of the library for this (the file is in namespace Whisker):
- Run.Ends.pure, bind, check, mono, ite, lift, and Run.Ends.loop.
- slice_ok i n (0 ≤ i) (i ≤ n) and index_ok i n (0 ≤ i) (i < n): the check of a slice bound or an index is false.
- i64_len s h : (Int64.ofNat s.length).toInt = s.length for h : s.length < 2^63; i64_ofNat n h;
  i64_add a b lo hi and i64_sub a b lo hi: toInt of a + b and a - b where it does not overflow. Compare
  Int64 by Int64.lt_iff_toInt_lt and Int64.le_iff_toInt_le, and literals by Int64.reduceToInt.
- i64_succ k : Int64.ofNat k + 1 = Int64.ofNat (k + 1); i64_len_eq l h k : (Int64.ofNat l.length == k) =
  decide ((l.length : Int) = k.toInt) for h : l.length < 2^63, of a list's len compared with a number.
- getElem!_take_of_lt, getElem!_drop', getElem!_zero_cons, eq_cons_getElem!.
`

const loopStdLemmas = `- Runes: utf8.decode_width s (the width is at most s.length and 4, and at least 1 of a string not empty),
  utf8.DecodeRuneInString_width s, utf8.DecodeLastRuneInString_width s (0 < s.length).
- ASCII: utf8.decode_ascii, utf8.decode_lt_0x80_iff, utf8.byte_eq_of_decode (an ASCII rune was that byte),
  utf8.decodeLast_ascii_first, utf8.first_rune (Go's "the byte if it is ASCII, else decode" is the decode).
- Both ends: utf8.decode_add_decodeLast_le, utf8.decodeLast_of_decode_eq, utf8.decode_take. To read the
  first rune, trim runes off the end, then drop the first: utf8.Trimmed s t, with utf8.Trimmed.refl, .step
  (one more trim), .first (t ≠ [] keeps the first rune) and .length_le.
- utf8.runes_nil, runes_cons, runes_ascii, runes_ascii_append, runes_encode_append, runes_encodeRunes,
  decode_encode.
- The rune at an index i < s.length: utf8.runes_drop s i (the runes from i are the one decoded there, then
  those past its width, 1 or more and inside s), utf8.DecodeRuneInString_drop_ascii (s[i]! < 0x80: that
  byte, width 1), utf8.DecodeRuneInString_drop_encodeRunes p q r (a valid string, at a rune's start).
- A valid string: utf8.valid_encodeRunes s h gives rs of code points with s = utf8.encodeRunes rs; its first
  and last rune are utf8.DecodeRuneInString_encodeRunes and utf8.DecodeLastRuneInString_encodeRunes (of
  utf8.decodeLast, utf8.decodeLast_encode).
`

// guideDefinitions and guideAnswer are the guide's example.
const guideDefinitions = `def walk.loop1 (s : Bytes) (i : Int64) : Run Int64 := do
  if i.toInt < s.length then
    Run.check (decide (i.toInt < 0) || decide (i.toInt > s.length)) .index
    let (_, w) : Int32 × Int64 := utf8.DecodeRuneInString (s.drop i.toInt.toNat)
    walk.loop1 s (i + w)
  else pure i
partial_fixpoint

def walk (s : Bytes) : Run Int := do
  let i ← walk.loop1 s 0
  pure i.toInt
`

const guideAnswer = `### lemmas
theorem walk_loop1 (s : Bytes) (hs : s.length < 2^63) (i : Int64) (h0 : 0 ≤ i.toInt) (h1 : i.toInt ≤ s.length) :
    Run.Ends (walk.loop1 s i) (fun r => r.toInt = s.length) := by
  unfold walk.loop1
  split
  · rename_i hlt
    refine Run.Ends.check (slice_ok _ _ h0 h1) ?_
    -- name the pair, keeping what is known of its width
    have hw := utf8.DecodeRuneInString_width (s.drop i.toInt.toNat)
    generalize utf8.DecodeRuneInString (s.drop i.toInt.toNat) = p at hw ⊢
    obtain ⟨c, w⟩ := p
    simp only [] at hw ⊢
    obtain ⟨hw, hle, hpos⟩ := hw
    rw [List.length_drop] at hle
    have := hpos (by intro e; have := congrArg List.length e; rw [List.length_drop, List.length_nil] at this; omega)
    have e : (i + w).toInt = i.toInt + w.toInt := i64_add _ _ (by omega) (by omega)
    have falls : s.length - (i + w).toInt.toNat < s.length - i.toInt.toNat := by omega
    exact walk_loop1 s hs (i + w) (by omega) (by omega)
  · exact Run.Ends.pure (by omega)
termination_by s.length - i.toInt.toNat
decreasing_by exact falls

### proof walk_ensures_1
unfold walk
apply Run.Ends.bind (walk_loop1 s (by omega) 0 (by decide) (by simp))
intro i hi
exact Run.Ends.pure hi
`

const loopTraps = `Traps:
- let (a, b) := e in a definition is a match in the goal: name the whole expression (generalize e = p, after
  taking from it the facts you need), then obtain ⟨a, b⟩ := p and simp only [] at *.
- simp writes n.toInt.toNat as n.toNatClampNeg, and (l.drop k).length in forms of its own, which omega cannot
  read: use rw [List.length_drop]; omega, and say have : n.toNatClampNeg = n.toInt.toNat := rfl.
- omega knows nothing of Int64: go to .toInt first and give it the range. A rune is Int32
  (Int32.lt_iff_toInt_lt), a byte UInt8 (UInt8.lt_iff_toNat_lt). Do not decide anything over 2^63.
- Use the hypotheses the statement has (the requires clauses, each string shorter than 2^63, or 2^47 where
  it reaches a loop or a make of Go), and pass them to the loop's theorem, by (by omega) where it asks less.
- A loop that does not end on some input, or stops there, cannot be proved: the contract or the code is
  wrong on it.
`
