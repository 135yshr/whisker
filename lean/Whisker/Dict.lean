/-
A `Dict` of Whisker, as `export lean` writes `Dict[V]`: keyed by a string's
bytes.

It is an association list, not a function `Bytes → Option α` and not a
quotient: `whisker prove` writes a dict into Lean and reads one back to compare
it with the program, which a function cannot be read back from. `get` answers
the first entry with the key, `put` is the pair in front of the entries with
another key, and `remove` the entries with another key. So the laws of get, put
and remove below hold of every `Dict`, with no invariant to carry.

A theorem quantifies over every `Dict`, and so over lists no program's dict is,
with a key twice or in any order. `get`, `put`, `remove` and `v ∈ d` are all
that reads one, and none tells an entry that an earlier one hides from no entry
at all: such a list behaves as the dict of its first entries, which a program
can hold, so it makes no theorem true or false that the program's dicts do not.
There is no `==` of dicts, on which a program stops, and so no `DecidableEq` or
`BEq` here.
-/

import Whisker.Bytes

namespace Whisker

/-- A dict: the entries, a key and its value each. -/
structure Dict (α : Type) where
  entries : List (Bytes × α)
  deriving Repr

namespace Dict

variable {α : Type}

/-- The dict with nothing in it, a program's `{}`. -/
def empty : Dict α := ⟨[]⟩

/-- A program's `get(d, k)`: the value under the key, the first entry's. -/
def get (d : Dict α) (k : Bytes) : Option α := d.entries.lookup k

/-- A program's `remove(d, k)`: the entries with another key. -/
def remove (d : Dict α) (k : Bytes) : Dict α := ⟨d.entries.filter fun e => !(e.1 == k)⟩

/-- A program's `put(d, k, v)`: the pair in front of the entries with another
key. -/
def put (d : Dict α) (k : Bytes) (v : α) : Dict α := ⟨(k, v) :: (d.remove k).entries⟩

/-- `v ∈ d`: some key of `d` has the value `v`. A theorem bounds what a dict
holds with it, `∀ v ∈ d, ...`. -/
instance instMembership : Membership α (Dict α) := ⟨fun d v => ∃ k, d.get k = some v⟩

theorem mem_iff_get {d : Dict α} {v : α} : v ∈ d ↔ ∃ k, d.get k = some v := Iff.rfl

/-- What `get` answers is in the dict. -/
theorem mem_of_get {d : Dict α} {k : Bytes} {v : α} (h : d.get k = some v) : v ∈ d := ⟨k, h⟩

@[simp] theorem get_empty (k : Bytes) : (empty : Dict α).get k = none := rfl

/-- The first entry of a list with a key, among those `remove k` keeps. -/
private theorem lookup_filter (l : List (Bytes × α)) (k k' : Bytes) :
    (l.filter fun e => !(e.1 == k)).lookup k' = if k' = k then none else l.lookup k' := by
  induction l with
  | nil => simp
  | cons e l ih =>
    obtain ⟨k₀, v⟩ := e
    cases h : k₀ == k
    · have hne : k₀ ≠ k := by simpa using h
      rw [List.filter_cons_of_pos (by simp [h]), List.lookup_cons, List.lookup_cons, ih]
      cases h' : k' == k₀
      · rfl
      · have : k' = k₀ := by simpa using h'
        simp [this, hne]
    · have heq : k₀ = k := by simpa using h
      rw [List.filter_cons_of_neg (by simp [h]), ih, List.lookup_cons]
      by_cases h' : k' = k
      · simp [h']
      · have : (k' == k₀) = false := by simpa [heq] using h'
        simp [h', this]

theorem get_remove (d : Dict α) (k k' : Bytes) :
    (d.remove k).get k' = if k' = k then none else d.get k' :=
  lookup_filter d.entries k k'

@[simp] theorem get_remove_self (d : Dict α) (k : Bytes) : (d.remove k).get k = none := by
  simp [get_remove]

theorem get_remove_of_ne (d : Dict α) {k k' : Bytes} (hne : k' ≠ k) :
    (d.remove k).get k' = d.get k' := by
  simp [get_remove, hne]

@[simp] theorem get_put_self (d : Dict α) (k : Bytes) (v : α) : (d.put k v).get k = some v := by
  simp [put, get]

theorem get_put_of_ne (d : Dict α) {k k' : Bytes} (v : α) (hne : k' ≠ k) :
    (d.put k v).get k' = d.get k' := by
  have hb : (k' == k) = false := by simpa using hne
  have : (d.put k v).get k' = (d.remove k).get k' := by simp [put, get, List.lookup_cons, hb]
  rw [this, get_remove_of_ne d hne]

theorem get_put (d : Dict α) (k k' : Bytes) (v : α) :
    (d.put k v).get k' = if k' = k then some v else d.get k' := by
  split
  · next h => rw [h, get_put_self]
  · next h => exact get_put_of_ne d v h

/-- The dict with nothing in it holds no value. -/
@[simp] theorem not_mem_empty (v : α) : ¬ v ∈ (empty : Dict α) := by
  rintro ⟨k, h⟩
  simp at h

/-- A value of `d.put k x` is `x` or one of `d`'s. -/
theorem mem_put {d : Dict α} {k : Bytes} {x v : α} (h : v ∈ d.put k x) : v = x ∨ v ∈ d := by
  obtain ⟨k', h⟩ := h
  rw [get_put] at h
  split at h
  · exact .inl (Option.some.inj h).symm
  · exact .inr ⟨k', h⟩

/-- A value of `d.remove k` is one of `d`'s. -/
theorem mem_of_mem_remove {d : Dict α} {k : Bytes} {v : α} (h : v ∈ d.remove k) : v ∈ d := by
  obtain ⟨k', h⟩ := h
  rw [get_remove] at h
  split at h
  · cases h
  · exact ⟨k', h⟩

end Dict

end Whisker
