# Design principles

What a change to Whisker is held to. The language itself is in the
[specification](spec.md), and the record of how it came to be in
[functional-redesign.md](functional-redesign.md).

## The language

- **One way to do a thing.** Never add a second way to do something the language
  already does.
- **Pure unless it says otherwise.** An effect is written `effect fn`, and a
  pure function cannot call one.
- **Failure is a value**, a `Result` or an `Option`. A defect, such as an
  overflow or a broken contract, stops the program and nothing catches it.
- **No loops and no reassignment.** Iteration is recursion and higher-order
  functions.
- **Plain words.** Keywords are lowercase English, builtins camelCase, types
  PascalCase, and no name has an underscore.

## Verification

- **Fail closed.** What cannot be shown is not reported as proved: it is
  `unknown`, `skipped` or a counterexample, and `check` fails on it for a pure
  function with a contract, one declared inside another included. A contract that
  rests on Go that is not read passes `check` when a run on many inputs does not
  break it, and is never called proved: a library that is used as it is can then
  be checked at all, and a run finds what it breaks. The contract of an
  `effect fn` is not proved either, and what is not proved is said: `verify` names
  each, and `check` counts them where it says that all passed.
- **The machine is not part of the answer.** What z3 is given is steps, which it
  counts itself, not time, and so is what a run of the program is given; the
  inputs a run is tried on are the same each time, and where several solvers are
  asked at once, the answer does not depend on which ends first. A limit on time is only a backstop, and
  running into it is said on its own (`undecided`), never as a proof or as one
  that failed.
- **A promise is more than its words.** What a clause uses is part of what it
  promises, so `guard` compares that too, and a change it cannot judge is
  reported for a person, not passed.
- **A model is held to what it models.** Go that a proof reads is run against
  what the proof takes it to do, and a counterexample through Go is reported
  only when a run breaks on it too. The models of the standard library are
  compared by Whisker's tests. A [model of your own Go
  interface](spec.md#a-model-of-a-go-interface) is the exception: it is taken as
  written, and a Go function that takes the interface is not run against what the
  proof takes it to do.
- **A model leaves out by refusing**, never by assuming.
- **What a proof rests on is written down**, in [What a proof rests
  on](spec.md#what-a-proof-rests-on). A change that trusts something new adds it
  there.
- **The AI is not trusted.** In `prove` it writes proofs only, and Lean decides.
  The statements and definitions come from the source.

## The implementation

- `whisker` and the runtime use the Go standard library only.
- The compiled program and the interpreter (the Playground) mean the same: a
  change to semantics goes into both. The Playground has only the Go packages built
  into it, so it refuses some Go that the compiled program calls.
- A change to the language changes its documents in the same pull request.
