# Threat model

What Whisker protects, what it trusts, and what it does not defend against. It
gathers what the [specification](spec.md) and [guardrails.md](guardrails.md)
say in their places, which are the authority where this page is short.

## What is protected

The meaning of `proved` and `All checks passed`. A person relies on them in
place of reading function bodies, so reporting a proof that does not hold is the
worst failure Whisker can have.

## What is not trusted

| From | Why it cannot get a false `proved` |
|---|---|
| The body of a function | it is what is being proved |
| A change that drops or loosens a promise | `guard` and `check -since` refuse it. `verify` alone does not |
| A proof an AI wrote | Lean checks it. `sorry`, new axioms and anything that could change a statement are turned away |

## What is trusted

`go/types`, Whisker's Go reader, the Go compiler, z3, Lean, the bridge
between Whisker and Go, the models of the standard library, and any model of a
Go interface that a program writes. [What a proof rests
on](spec.md#what-a-proof-rests-on) says how far each is checked.

The person who approves a contract is trusted too: a proof says the body meets
it, not that it is what was wanted.

## What is not defended against

- **A file or checkout you do not trust.** `run`, `test` and `build` of a
  program with `import go` fetch and compile Go, and `verify`, `check` and
  `prove` build and run its functions. The runs get an empty directory and a
  small environment, but they are **not a sandbox**: they can read and write any
  file the user can. A Whisker source tree at or above the working directory, or
  the executable, is linked as the runtime. `-no-try` leaves out the trial runs,
  not the comparison of Go with its model. Run these only on code you trust.
- **An agent set on getting round a guardrail.** The guardrails in
  [`.claude/guardrail`](../.claude/guardrail/README.md) read the words of a
  command and guard against mistakes.

The [Playground](https://whisker.oreha.dev/playground/) is different: it
interprets a program as WebAssembly in the visitor's browser, with no Go
toolchain and only the Go packages built into it, and it proves nothing.
