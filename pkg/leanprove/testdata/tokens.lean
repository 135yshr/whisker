/-
How Lean's tokenizer divides each text of a file, the texts apart by a NUL,
for TestTheTokensAreLeans: a line for each text, with the bytes each token
starts and ends at. Where Lean finds no token it goes on a character later, as
it does after an error.
-/
import Lean
open Lean Parser

partial def tokens (text : String) (run : ParserFn → ParserState → ParserState) (s : ParserState)
    (out : Array String) : Array String :=
  let s := run whitespace s
  if s.hasError then out.push "error"
  else if s.pos.atEnd text then out
  else
    let start := s.pos
    let s := run (tokenFn []) s
    if s.hasError then
      tokens text run { mkParserState text with pos := start.next text } (out.push s!"!{start.byteIdx}")
    else
      let stop := (s.stxStack.back.getTailPos?.getD s.pos).byteIdx
      tokens text run s (out.push s!"{start.byteIdx}-{stop}")

unsafe def main (args : List String) : IO Unit := do
  let texts :: paths := args | throw (IO.userError "no file")
  initSearchPath (← findSysroot) (paths.map System.FilePath.mk)
  enableInitializersExecution
  let env ← importModules #[{module := `Init}, {module := `Whisker}, {module := `Whisker.Std}] {} (loadExts := true)
  let table := getTokenTable env
  for text in (← IO.FS.readFile texts).splitOn "\x00" do
    let run (p : ParserFn) := p.run (mkInputContext text "text") { env, options := {} } table
    IO.println (" ".intercalate (tokens text run (mkParserState text) #[]).toList)
