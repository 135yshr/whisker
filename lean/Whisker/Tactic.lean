/-
The tactic `whisker`, for the goals `export lean` writes.
-/

import Whisker.Dict
import Whisker.List

namespace Whisker

/-- `whisker_norm` writes the goal and every hypothesis in plain arithmetic:
`Except`'s `do` is worked out, `&&`, `||`, `!` and `==` of `Bool` become `∧`,
`∨`, `¬` and `=`, a program's `filter(...) == []` becomes what it says of each
element, and each of Go's fixed-width integers becomes the `Int` or `Nat` it
stands for, with the wrap-around of its arithmetic as `%`. `whisker_norm
[lemmas]` unfolds the definitions given and rewrites with the lemmas given
too, ahead of Go's integers. It never fails. -/
syntax (name := whisker_norm_tactic) "whisker_norm" (" [" Lean.Parser.Tactic.simpLemma,* "]")? : tactic

/-- `whisker` closes a goal about the definitions `export lean` writes: after
`whisker_norm`, `omega`, then `grind` with the range of each of Go's
fixed-width integers, decide what is left: the range checks of `Int` and
`UInt`, the arithmetic of Go's fixed-width integers, `if`, `match` and the
`Except` a definition gives. `whisker [lemmas]` unfolds the definitions given
and rewrites with the lemmas given first. -/
syntax (name := whisker_tactic) "whisker" (" [" Lean.Parser.Tactic.simpLemma,* "]")? : tactic

macro_rules
  | `(tactic| whisker_norm) => `(tactic| whisker_norm [id_eq])
  | `(tactic| whisker_norm [$args,*]) => `(tactic| (
    -- What a definition does, and its comparisons in plain arithmetic.
    try simp only [$args,*,
      bind, Except.bind, pure, Except.pure, Functor.map, Except.map,
      Bool.and_eq_true, Bool.or_eq_true, Bool.not_eq_true', Bool.not_eq_false',
      decide_eq_true_eq, decide_eq_false_iff_not, beq_iff_eq, bne_iff_ne, ne_eq,
      Bool.or_eq_false_iff, Bool.and_eq_false_iff, beq_eq_false_iff_ne,
      ↓ Whisker.filter_beq_nil_eq_false_iff_exists, Whisker.filter_eq_nil_iff_forall,
      List.forall_mem_map, Whisker.exists_mem_map_iff,
      Whisker.Dict.get_empty, Whisker.Dict.get_put_self, Whisker.Dict.get_remove_self,
      Whisker.Dict.get_put, Whisker.Dict.get_remove,
      Int8.lt_iff_toInt_lt, Int8.le_iff_toInt_le, ← Int8.toInt_inj,
      Int16.lt_iff_toInt_lt, Int16.le_iff_toInt_le, ← Int16.toInt_inj,
      Int32.lt_iff_toInt_lt, Int32.le_iff_toInt_le, ← Int32.toInt_inj,
      Int64.lt_iff_toInt_lt, Int64.le_iff_toInt_le, ← Int64.toInt_inj,
      UInt8.lt_iff_toNat_lt, UInt8.le_iff_toNat_le, ← UInt8.toNat_inj,
      UInt16.lt_iff_toNat_lt, UInt16.le_iff_toNat_le, ← UInt16.toNat_inj,
      UInt32.lt_iff_toNat_lt, UInt32.le_iff_toNat_le, ← UInt32.toNat_inj,
      UInt64.lt_iff_toNat_lt, UInt64.le_iff_toNat_le, ← UInt64.toNat_inj,
      Int8.toInt_add, Int8.toInt_sub, Int8.toInt_mul, Int8.toInt_neg,
      Int16.toInt_add, Int16.toInt_sub, Int16.toInt_mul, Int16.toInt_neg,
      Int32.toInt_add, Int32.toInt_sub, Int32.toInt_mul, Int32.toInt_neg,
      Int64.toInt_add, Int64.toInt_sub, Int64.toInt_mul, Int64.toInt_neg,
      UInt8.toNat_add, UInt8.toNat_sub, UInt8.toNat_mul, UInt8.toNat_div, UInt8.toNat_mod,
      UInt16.toNat_add, UInt16.toNat_sub, UInt16.toNat_mul, UInt16.toNat_div, UInt16.toNat_mod,
      UInt32.toNat_add, UInt32.toNat_sub, UInt32.toNat_mul, UInt32.toNat_div, UInt32.toNat_mod,
      UInt64.toNat_add, UInt64.toNat_sub, UInt64.toNat_mul, UInt64.toNat_div, UInt64.toNat_mod,
      apply_ite Int8.toInt, apply_ite Int16.toInt, apply_ite Int32.toInt, apply_ite Int64.toInt,
      apply_ite UInt8.toNat, apply_ite UInt16.toNat, apply_ite UInt32.toNat, apply_ite UInt64.toNat,
      ite_true, ite_false] at *
    -- Go's integers made of Whisker's, and its literals.
    try simp only [
      Int8.toInt_ofInt, Int8.toInt_ofNat, Int8.toInt_ofNat',
      Int16.toInt_ofInt, Int16.toInt_ofNat, Int16.toInt_ofNat',
      Int32.toInt_ofInt, Int32.toInt_ofNat, Int32.toInt_ofNat',
      Int64.toInt_ofInt, Int64.toInt_ofNat, Int64.toInt_ofNat',
      UInt8.toNat_ofNat, UInt8.toNat_ofNat', UInt16.toNat_ofNat, UInt16.toNat_ofNat',
      UInt32.toNat_ofNat, UInt32.toNat_ofNat', UInt64.toNat_ofNat, UInt64.toNat_ofNat',
      Int8.size, Int16.size, Int32.size, Int64.size, Int.cast_ofNat_Int, Int.reduceBmod,
      Int.reduceMod, Int.reducePow, Nat.reducePow, Nat.reduceMod, Int.reduceAdd, Int.reduceSub,
      Int.reduceNeg, Nat.reduceAdd, Nat.reduceSub, Int.reduceLT, Nat.reduceLT,
      ite_true, ite_false] at *
    -- The wrap-around, as omega reads it.
    try simp only [Int.bmod_def, Int.reduceMod, Int.reduceAdd, Int.reduceSub, Int.reduceDiv] at *))

macro_rules
  | `(tactic| whisker) => `(tactic| whisker [id_eq])
  | `(tactic| whisker [$args,*]) => `(tactic| (
    whisker_norm [$args,*]
    all_goals first
      | omega
      | grind [Int8.le_toInt, Int8.toInt_lt, Int16.le_toInt, Int16.toInt_lt,
          Int32.le_toInt, Int32.toInt_lt, Int64.le_toInt, Int64.toInt_lt,
          UInt8.toNat_lt, UInt16.toNat_lt, UInt32.toNat_lt, UInt64.toNat_lt]))

end Whisker
