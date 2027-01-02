# Threat model

What Whisker protects, what it trusts, and what it does not defend against. It
gathers what the [specification](spec.md) and [guardrails.md](guardrails.md)
say in their places, which are the authority where this page is short.

## What is protected

The meaning of `proved` and `All checks passed`. A person relies on them in
place of reading the bodies of pure functions, so reporting a proof that does not hold is the
worst failure Whisker can have.

## What is not trusted

| From | Why it cannot get a false `proved` |
|---|---|
| The body of a function | it is what is being proved |
| A change that removes or rewrites a contract clause, or makes a pure function `effect fn` | `guard` and `check -since` refuse it, as they do a change of [what the clause uses](spec.md#what-a-promise-rests-on), a `requires` added to a contract, and other parameters. A changed contract that z3 proves no looser passes, with a note. `verify` alone does not. What they do not see is below |
| A proof an AI wrote | Lean checks it. `sorry`, new axioms, anything that could change or hide a statement, and [anything that has Lean run code or read a file](spec.md#whiskers-lean-library) are turned away before Lean sees them, in an AI's answer and in a committed proof file alike. Lean's parser then compares the definitions, and every other command of the file, with what `whisker` wrote. Lean also checks each theorem against the statement `whisker` wrote, given ahead of the proofs |

A contract that is only tried, one over Go that is [not read but
run](spec.md#go-that-is-only-run) or on an `effect fn`, gets no `proved` at all, and
neither does one of a function that calls it. `check` names each and counts them in
its last line.

## What is trusted

Whisker itself (the translation to z3 and to Lean, the code generator and the
runtime), `go/types`, its Go reader, the Go compiler, z3, Lean, the bridge
between Whisker and Go, the models of the standard library, and any model of a
Go interface that a program writes. [What a proof rests
on](spec.md#what-a-proof-rests-on) says how far a z3 proof checks each.

A theorem of Lean about a definition that may not end (`Whisker.Run`, see
[`export lean`](spec.md#prove)) states that the run returns, so one that does
not end on an input has no true theorem. It rests on Lean's `partial_fixpoint`,
which adds no axiom beyond Lean's own, and on `whisker` alone writing it: an
AI's answer that uses it, or `mutual`, is turned away. How much stack or time a
program takes is not part of the statement: a recursion that returns in Lean
may run out of stack compiled.

A theorem of Lean assumes what a Go program can hold: each integer in its
width, and each string and list shorter than 2^63. One that reaches Go code
with a loop or a `make` assumes each string, and each list whose elements take
memory, shorter than 2^47: it rests on no process having 128 TiB. Memory that
runs out before that is not in the model, nor is a string or a list built longer
than Go can allocate (2^48 bytes on a 64-bit target), whether Go ends or
panics, but for the lengths a program asks for by number (`make`, `Grow`,
`Repeat`), which are checked.

The person who approves a contract is trusted too: a proof says the body meets
it, not that it is what was wanted.

## What is not defended against

- **An effect reached through a value with no type, without `-strict`.** `run`,
  `build` and `test` let a pure function call a value the program writes no type
  for (`Dynamic`, or a lambda's parameter nothing gives one) and a method of a Go
  value. `verify -strict`, and so `check`, refuses them.
- **A contract on an `effect fn`.** It is checked when the program runs and is
  never proved. `check` passes, names it, and says in its last line how many
  contracts are not proved.
- **A contract that was only tried.** The inputs that did not break it, 10,000 at
  most unless more are asked for and 100 at least, are not every input, and none of them is a nil pointer from Go. `check` passes, so read
  its last line: `All checks passed, but ...` is not a proof of those it counts.
  So is a contract over Go that is read but [hard to
  prove](spec.md#contracts-over-go-that-is-only-run): one that was proved, and is
  not after a change to that Go, is counted there and does not fail.
- **Go that is wrongly taken to have no side effects.** Go that is only run is
  gone over in source for effects, and the standard library by a list. What the
  list says of a function is trusted. Making a Whisker value of a Go one runs
  few methods, and they are gone over with the function, those of your module's
  Go that is read completely too: `Error` of a trailing error that is not nil,
  what `fmt` calls of the key of a map that is copied (of a variable that is
  read too, a library's as well as your module's) and of a value panicked with,
  and `Is` and `Unwrap` of the standard library's errors where errors are
  compared. The text of a value carried whole runs its `String` only where that
  was gone over too, and is a digest of its fields otherwise, or its type alone
  where it may be changed as it is read. A digest does not show a secret, but
  one that is short can be found by trying values. That `String` may read
  numbers or texts that an effect of the program changes, so a pure function may
  give another text after one did. A value put in an interface field of a
  struct of the standard library, such as the `R` of an `io.LimitedReader` or
  the `Err` of a `url.Error`, by a struct with no name that is given to one
  included, is taken to be handed to the standard library,
  which may call it. A method called through an interface is taken to be that
  of any type of the module, or of a library, that fits it, and of each type of
  the standard library that the code gone over uses a value of: one of those that
  is not known to have no side effects refuses the function, and one that is
  known is taken to call what the call gives it, as it does called by its name.
  What the standard library puts in an interface, as `io.Discard`, may be of a
  type no program can name, with methods beyond those of the interface: every
  call through an interface is taken to call what it is given.
  A value put there by code that is not gone over, or through `reflect` or
  `unsafe`, is not seen. A package variable is taken to hold what
  it was given at the start when no function of its own package may change it or
  what it leads to: a package that the function does not reach, and that assigns
  an exported one or writes to what one leads to, is not seen. A mistake here
  lets a pure `fn` have an effect. It gets no contract proved.
- **A Go package variable written from where Whisker does not look.** A package
  variable that is read as the value written for it does count for `proved`. Every
  use of it in the files of the module that the build compiles is looked at, and
  one that is not known to be a read refuses it. Code of another module
  that imports it, `unsafe`, `go:linkname` and assembly are not looked at: a write from
  there makes what was proved of the functions that read it false. No string
  variable is read so, since `go build -ldflags -X` sets one. An exported one is
  read only where its type holds nothing to write through (no slice, map,
  pointer, interface, func or channel, and no type with a pointer method), since
  the program that imports it names it too: what the program has of it is a
  copy. The same holds of an error of the standard library that the module
  gives another name (`var ErrX = path.ErrBadPattern`): the standard library
  declares it, and writes to it from outside the module are not looked at.
- **A promise weakened where `guard` does not look.** It does not report a first
  contract written on a function that had none, a function or a type that a
  property uses and that its test file does not declare, a field added to a type
  that a clause compares with `!=`, a variant added to a type that a clause
  answers with a `_` arm for or makes from its value (`levelFrom`), a field
  added to a Go type, a Go variable that a clause uses, a Go type that no
  signature or clause names and that only a Go function's result is of, nor a
  change outside the module of a Go function that a contract
  of an `effect fn` calls, or of a Go type that a signature or a clause names
  where no `.go` file, `go.mod` or `go.sum` of the module changed. When a file is named and its test file is not, a
  contract or a property removed from the test file is not reported either. A
  person reviews those.
- **A file or checkout you do not trust.** `run`, `test` and `build` of a
  program with `import go` fetch and compile Go (as does `guard`, where such a
  program's Go or a clause of it changed), and `verify`, `check` and
  `prove` build and run its functions, those of the libraries it imports and the
  initialization code of their packages included, where it is shown to do
  nothing but set variables of the packages of the modules, its own or an
  exported one of another (a package with other initialization code is not
  run). That such code ends is not shown: a run it keeps going is stopped at
  the 5 minute limit. `suggest` builds and runs, under the same rule, the
  exported functions of the package it is given that are taken to have no
  side effects, with no contract of yours asking for them. `compare` runs more
  (see [below](#what-compare-runs)). The runs those make get an empty
  directory and a small environment (`run` and `test` get yours), but they are **not a sandbox**: they can read and write any
  file the user can. A Whisker source tree at or above the working directory, or
  the executable, is linked as the runtime. `-no-try` leaves out the trial runs,
  not the comparison of Go with its model. `prove` also sends the source to an AI (`claude -p`
  unless `-ai` says otherwise). Run these only on code you trust.
- <a id="what-compare-runs"></a>**What `compare` runs.** It runs the exported
  functions of two versions of a package, and the initialization code of what
  they link, whose side effects are taken to stay in the memory of the program:
  writes to variables, caches, locks, pools, `recover` and goroutines included.
  Nothing else runs such a function, and nothing is proved of one. The source is
  gone over for all it may lead to: each function that is named counts as
  called, a call through an interface as one of every type of the packages
  linked that fits it and of each type of the standard library a value is used
  of, and what the standard library may call of a value it is given as called.
  What reaches a file, the network, a process, standard input, C or the end of
  the program is refused, and so is what is not known: a function of the
  standard library not on a list, a method not on it of one of its types that
  may be called, and a finalizer. A template that runs counts as calling every method, so one that may be given a
  template, whose `ParseFiles` reads files, is refused. Code that looks for a method
  with `reflect`, by its name or its number, counts as calling every one too. And
  `reflect` is taken to
  reach the types of the exported fields of what is used, and, where code asks for
  a method or for what a function takes or gives, those that any function of the
  packages, or method of a type they use, takes or gives. That list is trusted, and
  what is on it reads little from outside: the clock, random numbers, the time
  zones of the machine, how many processors there are and how large a page is.
  Of an error a function gives, `Error`, `Is`, `As` and `Unwrap` are called, or may
  be by the standard library, so all four are gone over for every type of error it
  may give; `Is` and `Unwrap` of a type with no name are not called. Time zones are looked for
  where the machine has them as the program starts to be called, so a function that
  sets `ZONEINFO` changes nothing by it; initialization code that sets it to a
  file and then loads a zone could still have that file read. How the program was
  built, which names a directory of yours, is refused.
  The environment is one `compare` makes, with nothing of yours in it, so that a
  secret held in a variable reaches neither the function nor the report. What
  is written to standard output and standard error goes to `compare`, which tells
  it from the answers of the program by a mark chosen anew for each run. What only
  depends on how the program runs is on it: the
  order of a map, the seed of `hash/maphash`, the stack, the line a call is made
  from. A function that reads the clock or a random number could make a difference
  of nothing: one is reported only where each version, alone in a new program,
  gives the same 20 times over, which two versions that differ by the toss of a
  coin do once in 4^20. A function that tells how long it took may still differ
  for its speed. A mistake here runs code that can do what the user can. A function may
  also use memory and time up to the limits given in the
  [guide](guardrails.md#before-upgrading-a-dependency).
- **`unsafe` in what `compare` runs.** Code that uses `unsafe` can do anything,
  a call of the system included, and no reading of the source rules that out.
  `compare` runs it all the same, as the rest of what it runs is guarded against
  accidents and not against a library that means harm: libraries use it to read
  a text as bytes, or a value as one of another type, and that stays in memory.
  Refused are the ways it would reach further by design: a function read or
  written through it, C and the calls of package `syscall`. What it
  breaks is the memory of a program that is thrown away. Such a program may end
  for no reason of the function that was called, so its end on one side alone is
  noted and not counted as a difference. `check`, `verify`, `suggest` and
  `guard` run no function that uses `unsafe`.
- **Assembly and `go:linkname` in what `compare` runs.** All the assembly of a
  package is gone over, its macros and headers included, and refused for one
  instruction that calls the system, reads the clock, a random number or the
  thread, calls or jumps to what a register or memory holds, or names what is of
  another package, but for a few functions of the runtime that move, clear and
  compare memory. An instruction written as numbers is refused where its bytes
  could be one of those, or could be the start of one that goes on in what follows.
  What is not plainly read is refused and not followed: a directive that is not
  known, a quoted text that holds a quote or the start of a comment, and another
  name given to an instruction that jumps or to a register the assembler has. A function of the package that the assembly names is
  followed. Only amd64, 386 and arm64 are read. What an instruction does to memory
  is not looked at, as with `unsafe`, and code that makes up an address to go to
  by other means than a call or a jump, as by the stack, is not found: this too
  guards against accidents. A `go:linkname` is followed to a short list of
  functions of the runtime and `reflect` that stay in memory; any other function
  or variable tied by one is refused where it is used, and a package that gives
  its own code to another by one is refused whole. `check`, `verify`, `suggest`
  and `guard` refuse all of these as before.
- **A hole in Lean, or in the rules a proof is held to.** Lean is not a sandbox:
  it can run code while it reads a file. The rules refuse the words that do, and
  a test compares them with every keyword of the Lean versions supported. Lean
  checks only a file it could parse whole, so that it runs no command read out
  of a broken one. Nothing stops a proof that gets past both. Lean gets a small environment, with
  no token or password of yours. For proofs from someone you do not trust, run
  `check` in a container.
- **An agent set on getting round a guardrail.** The guardrails in
  [`.claude/guardrail`](../.claude/guardrail/README.md) read the words of a
  command and the list of changed files, and guard against mistakes.

The [Playground](https://whisker.oreha.dev/playground/) is different: it
interprets a program as WebAssembly in the visitor's browser, with no Go
toolchain and only the Go packages built into it, and it proves nothing.
