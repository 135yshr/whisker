/-
The defects: where a Whisker program stops. A definition that can stop gives
`Except Whisker.Defect α`, `.error` with the defect where the program stops and
`.ok` with its value where it returns.
-/

namespace Whisker

/-- Where a program stops: a division by zero, an overflow, an index out of
range, a nil pointer, a negative shift, a Go panic, or the `requires` of a
called function that does not hold. -/
inductive Defect where
  | divByZero
  | overflow
  | index
  | nil
  | shift
  | panic
  | contract
  deriving Repr, DecidableEq

end Whisker
