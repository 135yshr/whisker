/-
Every declaration of Whisker's library rests on Lean's own axioms alone, as
`#print axioms` says of each: `propext`, `Classical.choice` and `Quot.sound`.
`whisker prove` takes a proof only on those, so a lemma of the library that
rested on another, `Lean.ofReduceBool` of `native_decide` or `bv_decide` among
them, would leave every proof that uses it refused.
-/

import Whisker
import Whisker.Std
import Whisker.Run
import Lean

open Lean in
#eval show CoreM Unit from do
  let env ← getEnv
  let allowed := [``propext, ``Classical.choice, ``Quot.sound]
  let mut checked : Nat := 0
  for mod in env.header.moduleNames, data in env.header.moduleData do
    unless (`Whisker).isPrefixOf mod do continue
    for n in data.constNames do
      for a in ← collectAxioms n do
        unless allowed.contains a do
          throwError "{n} rests on the axiom {a}"
      checked := checked + 1
  if checked < 10 then
    throwError "only {checked} declarations of Whisker's library were checked"
