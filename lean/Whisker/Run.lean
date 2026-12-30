/-
`Run`: what a definition that may not end is written into (see `export lean`).
It is an `Except` under an `Option`, `none` where the run does not end. A
definition of `Run` that calls itself ends in `partial_fixpoint`, which needs no
proof that it ends: it is `none` where it does not. So a proof states what it
gives with `Run.Ends`, which a run that does not end never satisfies.
-/

import Whisker.Defect

namespace Whisker

/-- A run that may not end: `none` does not end, `some (.error d)` stops with
the defect `d`, and `some (.ok v)` returns `v`. -/
abbrev Run (α : Type) := ExceptT Defect Option α

/-- What an `Except` gives, as a run, which ends. -/
def Run.lift {α : Type} (x : Except Defect α) : Run α := ExceptT.mk (some x)

/-- The run stops with `d` where `cond` holds, and else goes on. -/
def Run.check (cond : Bool) (d : Defect) : Run Unit := if cond then throw d else Pure.pure ()

/-- `x` ends and returns, and what it returns satisfies `P`. -/
def Run.Ends {α : Type} (x : Run α) (P : α → Prop) : Prop := ∃ v, x.run = some (.ok v) ∧ P v

/-- A value returned ends. -/
theorem Run.Ends.pure {α : Type} {P : α → Prop} {v : α} (h : P v) : Run.Ends (Pure.pure v : Run α) P :=
  ⟨v, rfl, h⟩

/-- What follows a run that ends is run on what it returns. -/
theorem Run.Ends.bind {α β : Type} {x : Run α} {f : α → Run β} {P : α → Prop} {Q : β → Prop}
    (hx : Run.Ends x P) (hf : ∀ v, P v → Run.Ends (f v) Q) : Run.Ends (x >>= f) Q := by
  obtain ⟨v, e, hv⟩ := hx
  obtain ⟨w, ew, hw⟩ := hf v hv
  refine ⟨w, ?_, hw⟩
  have e' : x = (some (.ok v) : Option (Except Defect α)) := e
  subst e'
  exact ew

/-- What holds of the value may be weakened: how the theorem of a loop is used
where it is called. -/
theorem Run.Ends.mono {α : Type} {x : Run α} {P Q : α → Prop} (hx : Run.Ends x P) (h : ∀ v, P v → Q v) :
    Run.Ends x Q := by
  obtain ⟨v, e, hv⟩ := hx
  exact ⟨v, e, h v hv⟩

/-- A check that does not hold is passed. -/
theorem Run.Ends.check {β : Type} {c : Bool} {d : Defect} {k : Unit → Run β} {Q : β → Prop}
    (hc : c = false) (hk : Run.Ends (k ()) Q) : Run.Ends (Run.check c d >>= k) Q := by
  subst hc
  exact hk

/-- Each branch is shown under its side of the condition. -/
theorem Run.Ends.ite {α : Type} {c : Prop} [Decidable c] {a b : Run α} {P : α → Prop}
    (ha : c → Run.Ends a P) (hb : ¬c → Run.Ends b P) : Run.Ends (if c then a else b) P := by
  split
  · exact ha ‹_›
  · exact hb ‹_›

/-- An `Except` that returns ends. -/
theorem Run.Ends.lift {α : Type} {x : Except Defect α} {P : α → Prop} {v : α} (e : x = .ok v) (h : P v) :
    Run.Ends (Run.lift x) P :=
  ⟨v, by subst e; rfl, h⟩

/-! ## Loops of Run -/

/-- Total correctness of a loop by an invariant I and a measure μ: each run from
a state with I ends with Q, given that every run from a smaller state with I
does. f is the loop, its state one value (a tuple where it has more). -/
theorem Run.Ends.loop {σ α : Type} (f : σ → Run α) (I : σ → Prop) (μ : σ → Nat) (Q : σ → α → Prop)
    (step : ∀ x, I x → (∀ y, I y → μ y < μ x → Run.Ends (f y) (Q y)) → Run.Ends (f x) (Q x))
    (x : σ) (hx : I x) : Run.Ends (f x) (Q x) := by
  induction h : μ x using Nat.strongRecOn generalizing x with
  | ind n ih =>
    subst h
    exact step x hx (fun y hy hlt => ih _ hlt y hy rfl)

end Whisker
