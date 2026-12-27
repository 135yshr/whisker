/-
Reads the Lean files named, and runs nothing they say: for each, a line with
the name of the file and the commands Lean reads in it, or its errors as Lean
prints them, and status 1 when one has an error.

Lean goes on after a text it cannot parse, at the next place where a command
may start, be it inside a word or a comment, and runs what it finds there. A
proof held to rules on its words could still say a command that way. So
whisker has Lean check a file only once it parses whole: then a command is
where it is seen to be. See readable in run.go.

After --exported and a file, the file as whisker wrote it with no proof in it,
each file named must also be that file, command for command, but for the proofs
(see unlike). Two commands that are the same syntax, after the same commands,
mean the same to Lean.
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

/-- The clause at the end of a definition, when a proof supplies one, says why
its recursion ends, and does not choose what it means: a fixpoint clause
would give a function that never returns a value. -/
def isTerminationProof (stx : Syntax) : Bool :=
  !stx[0].getArgs.any fun c => c.isOfKind ``Termination.partialFixpoint
    || c.isOfKind ``Termination.coinductiveFixpoint || c.isOfKind ``Termination.inductiveFixpoint

/-- Whether stx is `by sorry`, which whisker writes where a proof goes. -/
def isSorry (stx : Syntax) : Bool :=
  words stx == #["by", "sorry"]
where
  words : Syntax → Array String
    | .atom _ val => #[val]
    | .ident _ _ val _ => #[toString val]
    | .node _ _ args => args.flatMap words
    | .missing => #[]

/-- Whether stx is what whisker wrote, exported, with nothing but a proof
added: a termination proof under a definition that has none, or a proof in
place of the sorry of a theorem. -/
partial def sameButProofs (exported stx : Syntax) : Bool :=
  if exported.isOfKind ``Termination.suffix && exported.getArgs.all (·.getNumArgs == 0) then
    stx.isOfKind ``Termination.suffix && isTerminationProof stx
  else if exported.isOfKind ``Command.theorem && isSorry exported[3][1] then
    -- theorem, its name, its statement, and := with the proof, a termination
    -- proof and the definitions of a where, of which there are none.
    stx.isOfKind ``Command.theorem && (List.range 3).all (fun i => exported[i] == stx[i])
      && stx[3].isOfKind ``Command.declValSimple && isTerminationProof stx[3][2] && exported[3][3] == stx[3][3]
  else match exported, stx with
    | .node _ kind args, .node _ kind' args' => kind == kind' && args.isEqv args' sameButProofs
    | _, _ => exported == stx

def isDeclared (kind : Name) (stx : Syntax) : Bool :=
  stx.isOfKind ``Command.declaration && stx[1].isOfKind kind

/-- The first of cmds that whisker did not write and no proof may add, by its
index. The lemmas, theorems and the comments of a module alone, are all in one
place: after the statements
whisker gives ahead of them (see stated in check.go), the last axioms of the
file, or ahead of its first theorem when it has none. -/
def unlike (exported cmds : Array Syntax) : Option Nat := Id.run do
  let mut place := (exported.findIdx? (isDeclared ``Command.theorem)).getD exported.size
  for h : i in [0:exported.size] do
    if isDeclared ``Command.axiom exported[i] then place := i + 1
  let lemmas := cmds.size - exported.size
  for h : i in [0:cmds.size] do
    let ok :=
      if place ≤ i && i < place + lemmas then
        isDeclared ``Command.theorem cmds[i] || cmds[i].isOfKind ``Command.moduleDoc
      else
        match exported[if i < place then i else i - lemmas]? with
        | some e => sameButProofs e cmds[i]
        | none => false
    unless ok do return some i
  if cmds.size < exported.size then return some cmds.size
  return none

partial def commands (ictx : InputContext) (env : Environment) (s : ModuleParserState) (msgs : MessageLog)
    (out : Array Syntax) : Array Syntax × MessageLog :=
  let (stx, s, msgs) := parseCommand ictx { env, options := {} } s msgs
  if isTerminalCommand stx then (out, msgs)
  else
    let msgs := match firstRefused stx with
      | none => msgs
      | some r => msgs.add
        { fileName := ictx.fileName, pos := ictx.fileMap.toPosition (r.getPos?.getD 0),
          data := s!"{r.getKind.getString!} may not be used in a proof here" }
    commands ictx env s msgs (out.push stx)

unsafe def main (args : List String) : IO UInt32 := do
  -- The folder of the Lean that runs this, not of one on the PATH.
  initSearchPath ((← IO.appDir) / "..")
  let envs ← IO.mkRef ([] : List (String × Environment))
  let read (path : String) : IO (InputContext × Array Syntax × MessageLog) := do
    let ictx := mkInputContext (← IO.FS.readFile path) path
    let (header, s, msgs) ← parseHeader ictx
    let imports := Elab.headerToImports header
    let key := toString (imports.map toString)
    let env ← match (← envs.get).lookup key with
      | some env => pure env
      | none =>
        enableInitializersExecution
        let env ← importModules imports {} (loadExts := true)
        envs.modify ((key, env) :: ·)
        pure env
    let (cmds, msgs) := commands ictx env s msgs #[]
    -- The imports are the first of the commands.
    return (ictx, #[header.raw] ++ cmds, msgs)
  let (exportedAt, paths) := match args with
    | "--exported" :: path :: paths => (some path, paths)
    | paths => (none, paths)
  let mut exported := none
  let mut status : UInt32 := 0
  for path in paths do
    let (ictx, cmds, msgs) ← read path
    let mut msgs := msgs
    -- The exported file is read only for a file that parses: an error in what
    -- whisker wrote is in both, and is said where it is in the proof file.
    unless msgs.hasErrors do
      if let (none, some file) := (exported, exportedAt) then
        let (_, wrote, errors) ← read file
        exported := some (if errors.hasErrors then #[] else wrote)
      if let some i := exported.bind (unlike · cmds) then
        msgs := msgs.add
          { fileName := path, pos := ictx.fileMap.toPosition ((cmds[i]?.bind (·.getPos?)).getD ictx.endPos),
            data := "this is not what whisker wrote here: a proof may not change, add or leave out a definition, a statement or a command" }
    if msgs.hasErrors then
      status := 1
      for m in msgs.toList do IO.print (← m.toString)
    else IO.println s!"{path}: {" ".intercalate (cmds.toList.drop 1 |>.map describe)}"
  return status
