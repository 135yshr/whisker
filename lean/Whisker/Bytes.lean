/-
A string of Whisker or Go is its bytes.
-/

namespace Whisker

/-- A string: its bytes, a list, which Lean's core has the most lemmas for.
Lean's `String` holds only valid UTF-8, and a string of Whisker or Go holds any
bytes, so a theorem about every `String` would leave out the strings that are
not valid UTF-8, those an attacker sends. A byte is a `UInt8`, whose type holds
its range. -/
abbrev Bytes := List UInt8

end Whisker
