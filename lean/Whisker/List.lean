/-
Lemmas about the lists `export lean` writes: a program's `filter(...) == []`,
and a list read at an index.
-/

namespace Whisker

/-- `filter` gives `[]` exactly when its test is false of every element. -/
theorem filter_eq_nil_iff_forall {α : Type _} {p : α → Bool} {l : List α} :
    List.filter p l = [] ↔ ∀ a ∈ l, p a = false := by
  simp [List.filter_eq_nil_iff]

/-- A program's `filter(...) == []`, as `export lean` writes it, is true
exactly when the test is false of every element. -/
theorem filter_beq_nil_iff_forall {α : Type _} [BEq α] [LawfulBEq α] {p : α → Bool} {l : List α} :
    (List.filter p l == []) = true ↔ ∀ a ∈ l, p a = false := by
  simp [List.filter_eq_nil_iff]

/-- A program's `filter(...) == []` is false exactly when the test is true of
some element: the one a proof that it is false takes. -/
theorem filter_beq_nil_eq_false_iff_exists {α : Type _} [BEq α] [LawfulBEq α] {p : α → Bool}
    {l : List α} : (List.filter p l == []) = false ↔ ∃ a ∈ l, p a = true := by
  rw [beq_eq_false_iff_ne, ne_eq, List.filter_eq_nil_iff]
  constructor
  · intro h
    exact Classical.byContradiction fun hn => h fun a ha hp => hn ⟨a, ha, by simpa using hp⟩
  · rintro ⟨a, ha, hp⟩ h
    exact h a ha (by simp [hp])

/-- `filter` of a `map` gives `[]` exactly when the test is false of what each
element is mapped to: a program's `filter` of a string's bytes as `Int`s. -/
theorem filter_map_eq_nil_iff_forall {α β : Type _} {p : β → Bool} {f : α → β} {l : List α} :
    List.filter p (List.map f l) = [] ↔ ∀ a ∈ l, p (f a) = false := by
  simp [List.filter_eq_nil_iff]

/-- Some element of a `map` has a property exactly when what some element of
the list is mapped to has it. -/
theorem exists_mem_map_iff {α β : Type _} {f : α → β} {l : List α} {P : β → Prop} :
    (∃ b, b ∈ List.map f l ∧ P b) ↔ ∃ a, a ∈ l ∧ P (f a) := by
  constructor
  · rintro ⟨b, hb, hp⟩
    obtain ⟨a, ha, rfl⟩ := List.mem_map.mp hb
    exact ⟨a, ha, hp⟩
  · rintro ⟨a, ha, hp⟩
    exact ⟨f a, List.mem_map.mpr ⟨a, ha, rfl⟩, hp⟩

/-- A list read at an index inside it, with `!` as `export lean` writes it,
is the element there. -/
theorem getElem!_eq_getElem {α : Type _} [Inhabited α] {l : List α} {i : Nat} (h : i < l.length) :
    l[i]! = l[i] := by
  simp [List.getElem!_eq_getElem?_getD, List.getElem?_eq_getElem h]

/-- An index `export lean` writes as an `Int`, inside the list, reads an
element of it. -/
theorem getElem!_toNat_mem {α : Type _} [Inhabited α] {l : List α} {k : Int} (h0 : 0 ≤ k)
    (h : k < l.length) : l[k.toNat]! ∈ l := by
  have hk : k.toNat < l.length := by omega
  rw [getElem!_eq_getElem hk]
  exact List.getElem_mem hk

end Whisker
