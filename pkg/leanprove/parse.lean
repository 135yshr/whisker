/-
Reads the Lean files named, and runs nothing they say: for each, a line with
the name of the file and the commands Lean reads in it, or its errors as Lean
prints them, and status 1 when one has an error.

Lean goes on after a text it cannot parse, at the next place where a command
may start, be it inside a word or a comment, and runs what it finds there. A
proof held to rules on its words could still say a command that way. So
whisker has Lean check a file only once it parses whole: then a command is
where it is seen to be. See readable in run.go.
-/
import Lean
open Lean Parser

/-- What no proof file has: a definition or a command inside another, and terms
and tactics that have Lean run code, or change how it reads what follows. The
rules of refuse.go turn the words of each away before; this holds if a word got
past them. -/
def refused : List Name :=
  [``Command.in, ``Term.whereDecls, ``Term.letrec, ``Tactic.nativeDecide, ``Tactic.runTac, ``Lean.includeStr,
    ``Lean.byElab, ``Tactic.set_option, ``Tactic.open, ``Term.set_option, ``Term.open, ``Term.sorry,
    ``Tactic.tacticStop_, ``Tactic.impossible]

partial def firstRefused (stx : Syntax) : Option Syntax :=
  if refused.contains stx.getKind && !(stx.isOfKind ``Term.whereDecls && stx.getNumArgs == 0) then some stx
  else stx.getArgs.findSome? firstRefused

/-- A command in a word: a declaration is its kind and its name, with + when it
has a modifier or an attribute. -/
def describe (stx : Syntax) : String :=
  if stx.isOfKind ``Command.declaration then
    let mods := stx[0].getArgs.any (·.getNumArgs > 0)
    s!"{stx[1].getKind.getString!}:{stx[1][1][0].getId}{if mods then "+" else ""}"
  else stx.getKind.getString!

partial def commands (ictx : InputContext) (env : Environment) (s : ModuleParserState) (msgs : MessageLog)
    (out : Array String) : Array String × MessageLog :=
  let (stx, s, msgs) := parseCommand ictx { env, options := {} } s msgs
  if isTerminalCommand stx then (out, msgs)
  else
    let msgs := match firstRefused stx with
      | none => msgs
      | some r => msgs.add
        { fileName := ictx.fileName, pos := ictx.fileMap.toPosition (r.getPos?.getD 0),
          data := s!"{r.getKind.getString!} may not be used in a proof here" }
    commands ictx env s msgs (out.push (describe stx))

unsafe def main (paths : List String) : IO UInt32 := do
  -- The folder of the Lean that runs this, not of one on the PATH.
  initSearchPath ((← IO.appDir) / "..")
  let mut envs : List (String × Environment) := []
  let mut status : UInt32 := 0
  for path in paths do
    let ictx := mkInputContext (← IO.FS.readFile path) path
    let (header, s, msgs) ← parseHeader ictx
    let imports := Elab.headerToImports header
    let key := toString (imports.map toString)
    let env ← match envs.lookup key with
      | some env => pure env
      | none =>
        enableInitializersExecution
        importModules imports {} (loadExts := true)
    envs := (key, env) :: envs
    let (out, msgs) := commands ictx env s msgs #[]
    if msgs.hasErrors then
      status := 1
      for m in msgs.toList do IO.print (← m.toString)
    else IO.println s!"{path}: {" ".intercalate out.toList}"
  return status
