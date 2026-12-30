/-
For TestEveryWordOfLeanIsWrittenAsAName: each line of the file named is a word,
how it is written as the name of a definition or a field, and how as the name
of a variable, a tab between them. A word is printed when Lean does not take
what is written in one of the places the export writes a name.
-/
import Lean
open Lean Elab

def snippets (n v : String) : List String :=
  [ s!"def k ({v} : Nat) : Nat := {v}",
    s!"def k (n : Nat) : Nat :=\n  let {v} : Nat := n\n  {v}",
    s!"theorem k ({v} : Nat) : {v} = {v} := by rfl",
    s!"def k (p : Nat × Nat) : Nat :=\n  match p with\n  | ({v}, _) => {v}",
    s!"def k (n : Nat) : Except Nat Nat := do\n  let {v} : Nat ← pure n\n  pure {v}",
    s!"structure K where\n  {n} : Nat\ndef k (s : K) : Nat := s.{n}",
    s!"def {n} : Nat := 1\ndef k : Nat := {n} + 0" ]

unsafe def main (args : List String) : IO Unit := do
  let [words] := args | throw (IO.userError "words")
  initSearchPath (← findSysroot)
  enableInitializersExecution
  let env ← importModules #[{module := `Init}, {module := `Whisker}, {module := `Whisker.Std}] {} (loadExts := true)
  for line in (← IO.FS.lines words) do
    let [word, n, v] := line.splitOn "\t" | throw (IO.userError line)
    for s in snippets n v do
      let (_, messages) ← Elab.process ("namespace Whisker\n" ++ s ++ "\n") env {}
      if messages.hasErrors then
        IO.println word
        break
