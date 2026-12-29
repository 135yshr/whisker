# Whisker: what it is for

This page says what Whisker is trying to be, for whoever decides whether a
change belongs. The [README](../README.md) introduces the language to a user,
and the [specification](spec.md) says how it behaves.

## The product

A plain-spoken, purely functional language that transpiles to Go. You write what
a function promises next to the function, and `whisker check` proves that
promise of a pure function for every input, where it can translate it. A Go library is imported and checked as it is: where its Go cannot be
translated, the promise is tried on many inputs and said to be not proved. A contract is short to read, so a person can review the
promises of code an AI agent wrote and leave the bodies to the machine.

## What matters now

**Formal verification that gives the same answer wherever it is run.** Other
features come after these two hold:

1. The same code gets the same result from `verify` and `prove`, however loaded
   the machine is and however often it is run.
2. A scheduled CI run shows when a result or the time it takes gets worse.

Neither is shown to hold yet. The [verification watch](verification-watch.md)
runs daily to show where they do not.

## What it is not

- A way to get third-party code into the runtime: it uses the standard library
  only, and a program that needs more says `import go`.
- A proof that a contract is the right one. A person decides that.
