/-
The words Lean gives a meaning of its own in a file that imports Whisker's
library, one a line, for TestEveryKeywordOfLeanIsSorted: its tokens, and the
words that start a command, a tactic or a term. A command is marked so.
-/
import Lean
open Lean Parser

unsafe def main (paths : List String) : IO Unit := do
  initSearchPath (← findSysroot) (paths.map System.FilePath.mk)
  enableInitializersExecution
  let env ← importModules #[{module := `Init}, {module := `Whisker}, {module := `Whisker.Std}] {} (loadExts := true)
  for t in (getTokenTable env).values do
    IO.println s!"token {t}"
  for (name, cat) in (parserExtension.getState env).categories.toList do
    if [`command, `term, `tactic, `conv, `doElem, `grind].contains name then
      for (first, _) in cat.tables.leadingTable.toList do
        IO.println s!"{name} {first.toString (escape := false)}"
