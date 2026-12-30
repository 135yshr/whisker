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
  asked at once, the answer does not depend on which ends first. How many z3 run at once is held to what
  the memory has room for, which changes only how long it takes. A limit on time is only a backstop, and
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
- **Not ending is a value.** A Go function whose Lean definition cannot be
  shown to end by itself, a loop inside a loop that only a condition ends, a
  loop whose end rests on what Lean's termination goal does not have, or a
  call in a loop of the function the loop is in, is written as a `Run`, where
  `none` is a run that does not end, and its theorem states that it returns. No
  definition is taken to end on Whisker's word.
- **What a proof rests on is written down**, in [What a proof rests
  on](spec.md#what-a-proof-rests-on). A change that trusts something new adds it
  there.
- **The AI is not trusted.** In `prove` it writes proofs only, and Lean decides.
  The statements and definitions come from the source.

### Induction over a list

z3 has no induction, so what a `fold`, a `map` or a `filter` gives of a list it
does not know was `unknown`. `verify` makes the induction itself
(`pkg/verify/induction.go`) and asks z3 its cases alone. This is reasoning a
proof rests on, so this is why it is right.

**Of a fold.** Write `a(k)` for the accumulator after the first `k` elements of
`xs`, `n` for `len(xs)` and `f` for the function given to the fold. For a claim
`I(a, k)`, z3 is asked for an input that breaks one of

1. `I(init, 0)`
2. `0 <= k < n` and `I(a, k)` give `I(f(a, x), k + 1)`, with `a`, `x` and `k`
   any values.

With neither broken, `I(a(k), k)` holds for every `k` up to `n`, by induction on
`k`: `a(0)` is `init`, and `a(k + 1)` is `f(a(k), x)` for some `x`. So
`I(fold(xs, init, f), n)` holds, and `I(a(k), k)` where the function meets an
element, which is what an overflow in it is asked with. Several claims are shown
by one induction: `I` is all of them together, and one that fails a case is
dropped and the rest are asked again, so what is left was shown with nothing but
itself assumed.

**Of a map or a filter.** What is asked, `C(xs)`, is read as a claim of any list
in place of `xs`, and z3 is asked for a list that breaks `C([])`, or `C([h, ..t])`
where `C(t)` holds. With neither broken, `C` holds of every end of `xs`, `xs`
itself among them. Claims are shown together as above.

What keeps this from proving what is not so:

- **A claim is a guess, never an assumption.** Claims come from the
  `ensures`, the calls and the assertions, and from bounds `verify` makes up. One
  that is wrong fails a case and is dropped.
- **What is shown is of the functions as the script defines them.** They wrap
  around on overflow, and so do the cases, so a claim does not rest on the run
  not having stopped. That it does not stop is an obligation of its own.
- **The cases assume what the question itself does and no more**: the same
  `requires` and the same facts met before it. What a callee promises of an
  element is said under the callee's `requires`, and the function is proved only
  if the callee is.
- **`xs` is replaced as a whole term** outside strings, and a claim with a
  quantifier or a `let` in it is not tried, so no name changes what it means. A
  `requires` on `xs` still speaks of `xs`, not of the list in its place.
- **The cases say less than the script does.** In them a recursive function has
  no definition, only what its definition says of the lists named in the case.
  Leaving something out can lose a proof, not make one.
- **It can only prove.** A case that fails, or is not decided, says nothing: the
  question is asked as it always was, so no counterexample comes from here and
  none is lost.

Each case is given a fixed part of the question's steps, and no more are asked
of one induction once eight were not decided in theirs, so the answer is the
same on any machine. Only the time limit, the backstop above, can change it, and
only to `undecided`: a case it stops shows nothing, and the question is still
asked. A function with several folds and arithmetic beyond the solver can take
some seconds longer than its question alone does.

The tests make programs at random and run what was shown of them on some
thousands of lists (`pkg/verify/induction_internal_test.go`), and hold that
contracts that are nearly right are never `proved`
(`pkg/verify/induction_test.go`).

## The implementation

- `whisker` and the runtime use the Go standard library only.
- The compiled program and the interpreter (the Playground) mean the same: a
  change to semantics goes into both. The Playground has only the Go packages built
  into it, so it refuses some Go that the compiled program calls.
- A change to the language changes its documents in the same pull request.
