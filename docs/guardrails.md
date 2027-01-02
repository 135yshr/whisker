# Guardrails

Whisker can serve as a guardrail in two places:

- **Code an AI writes.** A person reviews only the declarations of a change, and
  the machine refuses everything it cannot show to be sound.
- **Actions an AI agent takes.** An agent's writes go through a pure function
  whose contract is proved for every input, so a write the rules do not allow
  is never made.

Both rest on the same tools: contracts (`requires` and `ensures`), pure
functions, and `whisker check`.

## Reviewing code an AI writes

### The idea

A person reviews only the declarations:

- which functions are pure, meaning they are not `effect fn`. A pure function
  computes a value and does nothing else;
- each function's contract: the `requires` clauses it asks of its callers and
  the `ensures` clauses it promises about its result;
- the Go packages the program imports with `import go`, which is how it reaches
  anything outside itself.

The machine checks the rest, the bodies included. It is fail-closed: it accepts
a change only when it can show the change is sound, and it refuses what it
cannot show. A check that cannot reach a decision is a failure, not a pass.

### The commands

| Command | What it checks | Refuses |
|---|---|---|
| `whisker verify -strict [files]` | Each pure function is proved with the z3 solver. A function with a contract: no input that meets its `requires` breaks its `ensures`. A function with no contract: its divisions hold, and the `requires` of the functions it calls hold. `-strict` also checks purity strictly. | a counterexample (confirmed by a run in Go when it goes through Go); a function z3 could not decide; a function whose `requires` no input meets, or a type whose clauses no value meets; a Go function read whose model differs from Go on one of 100 inputs; a function with a contract that cannot be translated, so it is not proved (but for one over [Go that is only run](spec.md#go-that-is-only-run) or some [read Go it cannot prove](spec.md#go-that-is-only-run), which is tried on generated inputs and reported as `not proved`); a pure function that calls a value of unknown type or a method of a Go value that is not read |
| `whisker guard -since <rev> [-steps n] [-timeout d] [files]` | Each file's declarations are compared with the ones it had at a git revision. | a `requires` or `ensures` clause removed or rewritten; a `requires` added to a function that had a contract, unless z3 proves it asks no more; something a clause uses changed (a function, a binding, a type, a Go function), or the order or types of the parameters it is about (see [What a promise rests on](spec.md#what-a-promise-rests-on)); a pure function made `effect fn`; a function with a contract removed (a rename that keeps the contract is information, see below); a Go import added; where the module's Go changed, a Go function the proofs read that is no longer pure, or that depends on a Go package it did not; the proof file `foo.lean` of a `foo.wsk` that still has a contract removed |
| `whisker check [-since <rev>] [-steps n] [-timeout d] [-no-try] [-no-lean] [-allow-empty] [files]` | Runs `verify -strict`, then `guard -since` when `-since` is given, on the same files, then `prove -check foo.lean foo.wsk` for each `foo.wsk` with a proof file `foo.lean` beside it. Each always runs, so every problem is shown. With no files, it refuses once, or passes with `-allow-empty`. | whatever `verify` or `guard` refuses; a proof Lean does not take, or a theorem with no proof in the proof file; a proof file with no Lean on the `PATH` (unless `-no-lean`, which skips the Lean proofs and says so); no files (unless `-allow-empty`); the exit status is 1 |

A contract that no input can use shows nothing. When no input meets a
function's `requires`, such as `x > 10` with `x < 5`, `verify` does not report
it as `proved`. It reports it as `unknown` and names the clauses, so `check`
fails. A type whose clauses no value meets is `unknown` in the same way. When z3
cannot tell whether an input exists, the function stays `proved`.

`verify` needs [z3](https://github.com/Z3Prover/z3) 4.13.3 or a later 4.13 on the
`PATH`. Without it, or with another version, `verify` and `check` fail and say
how to install it. A file with a proof file
needs [Lean 4](https://lean-lang.org) too: without it `check` fails and says
so, since a proof nobody checked is not a pass; `-no-lean` skips the Lean
proofs on a machine that has none, and says so.

A file with `import go` needs more: `verify` and `check` read the types of its Go
packages as a build does, so they need the Go toolchain too, and may use the
network to fetch the modules the program imports. They fetch modules the way a build does (through the module proxy, so over the network) and compile the packages the program imports, so running them on a `.wsk` file you do not trust does what a build does. When the packages cannot be
read (no network, a module that is not found, a package that does not compile,
even one the program uses nothing of) the command fails and says why; it does not go on without them.

`verify` and `check` also build and run a function they do not prove, with
none of the top level's effects, to try its contract on generated inputs, so
they need the Go toolchain for that too, and running them on a file you do not
trust runs its functions. `-no-try` leaves those runs out, and then a file with
no `import go` builds and runs nothing. A proof that rests on Go's Unicode
tables (one through `upper` or `lower`, say) still asks the Go toolchain which
version of Unicode it has (`go env GOROOT`), which runs none of the file's
code. It does not leave out the runs
that go with Go: a Go function a proof reads is run on generated inputs to
compare it with what the proof takes it to do, and a counterexample through Go
is run to confirm it. So `-no-try` is not a way to check a file with
`import go` you do not trust without running its code.

### An example

Save this as `abs.wsk` and commit it:

```whisker
fn abs(x Int) Int
  requires x > -9223372036854775807
  ensures result >= 0
{
  if x < 0 { 0 - x } else { x }
}
```

```text
$ whisker check abs.wsk
proved: abs
All checks passed
```

The proof says the body meets the `ensures` for every input the `requires`
allows. It does not say the contract is the right one. Whether `result >= 0` is
the promise you want is for the reviewer to decide.

Without the `requires` line the proof fails, because negating the smallest
`Int` does not give an `Int`: the program would stop there with an overflow.

```text
$ whisker check abs.wsk
counterexample: abs (x = -9223372036854775808)
  at: abs.wsk:1
  breaks: 0 - x does not overflow
error: check refused this change
```

Now suppose a change removes the `ensures` line instead:

```text
$ whisker check -since HEAD abs.wsk
proved: abs
abs.wsk: abs: ensures removed or changed: result >= 0
error: guard found declarations that were loosened since HEAD, a person should review them
error: check refused this change
```

`verify` passes, because a function with no `ensures` has nothing left to
break. `guard` is what catches the removal. The same check refuses a pure
function made effectful (`abs.wsk: abs: was pure, now effect`) and a Go import
added (`abs.wsk: go import added: "os"`).

### What a review reads

For a change, a person reads:

1. the `guard` lines. Each one is a loosening and needs a reason, a Go
   function the proofs read that is no longer pure, or depends on a new Go
   package, and something a clause uses that changed, included: `a.wsk: small
   changed, which is used by the contract of clamp` asks whether `clamp` still
   promises what it did. A `contract
   tightened` line is information: it was proved that the new contract asks no
   more and promises no less. So is a `renamed to` line, and a `requirement
   ID changed`, `added` or `removed, the clause kept` line: a clause that names
   its requirement (`ensures "PASSWORD-2": result`) is compared by its
   expression, and the ID only names it;
2. the `fn` lines of new or changed functions, to see whether they are `effect fn`;
3. the `requires` and `ensures` clauses of new or changed functions, to see
   whether they are the promises wanted;
4. the `import go` lines;
5. that the proof file `foo.lean` beside each `foo.wsk` that has one is still
   there. Its proofs need no review: `check` has Lean check them again on each
   run, with the statements and definitions written from the source, so only
   what is between its `-- whisker:` markers is taken from it. A `guard` line
   `foo.wsk: proof file foo.lean removed` is a loosening. A `check -since` line
   `foo.lean: clamp_ensures_1 reads Go lib.Clamp, which changed since HEAD~1`
   is information: it names a theorem whose Go changed, which Lean has taken
   again (or refused, which fails `check`).

A pure function may call a Go function of the program's own module when Whisker
reads all of it (no writes to slices or maps from outside or that are shared, no range over a map, floating point, a package variable that something writes or an exported one that holds a slice, a map or a pointer, calls
outside the module or a dot import, a `strings.Builder` or `bytes.Buffer` used as anything but the function's own, among other things: the list is in the
[language specification](spec.md#go-functions-that-are-pure)). A contract over
such a function is proved where verify can (some of what is read is tried on
generated inputs instead, as the spec says). A Go function that is not read, of this module or of
any other, may still be called from a pure `fn` when it is shown to [do nothing
but give a result](spec.md#go-that-is-only-run): its contracts are tried on
generated inputs and reported as `not proved`, and `check` passes them, counting
them in its last line. That is a guardrail on the Go too. A change that gives
such a function a side effect, by assigning a table it looks up for example
(ranging over a map counts as one, since its order differs from run to run),
makes the Whisker that calls it from a pure `fn` fail to compile, and the error
shows the Go file, the line and the reason. A change that only makes it
unreadable, by using floating point for example, turns `proved` into `not
proved`, which `check -since` refuses.

Of the standard library, a pure `fn` calls only `strings`, `unicode` and
`unicode/utf8` directly, which verify has models of. In the module's Go, more is
read: of `regexp`, Go that matches with a constant pattern (see the
[spec](spec.md#regexp)), of `encoding/json`, `Marshal`, `MarshalIndent`,
`Unmarshal` and `Valid` of the types the spec lists (see
[`encoding/json`](spec.md#encodingjson)), and of `time`, its calendar (see
[Rules about dates and times](#rules-about-dates-and-times)). `whisker
transpile` reads the module the same way, so it agrees with `run` and `check`.

So guardrails can be added to existing Go without touching it: write a `.wsk`
file in the module that imports the package, and a pure `fn` with a contract
that calls the Go function. `verify` and `check` expand the call into what the
Go function does (everything it calls too, with Go's wrapping arithmetic), so
the theorem is proved of the Go code itself, and no `.go` file is written:

```whisker
import go "example.com/app/calc"

fn biggest(a Int, b Int) Int
  ensures result >= a && result >= b
{
  calc.max(a, b)
}
```

```text
proved: biggest
  reads Go: calc.Max (calc/calc.go:4)
```

Each report lists the Go functions the proof read, so a review sees which Go a
theorem covers. A counterexample names the Go file and line: of a division by
zero, a negative shift count or a reachable `panic`, of a Whisker number too big
for a narrower Go parameter, or, for a broken `ensures`, of the Go `return` the
input went through. A Go change that breaks the theorem then fails `check` with
that line; one that makes the function unreadable or gives it a side effect is
met as above.

The proof is of what Whisker takes the Go to do, so `verify` checks that against
Go itself, twice:

- each Go function a proof reads is run compiled and in its model on 100 inputs,
  the edges of each type first. When they differ, the proof is `unknown` and the
  report shows the smallest input, the Go function with its file and line, and
  the seed, so `whisker verify -seed n` repeats it:
  `differs from Go: calc.Max (calc/calc.go:4) on a = 11, b = 0: Go returns 110,
  the model returns 11 (seed 5)`;
- a counterexample is reported only once the Whisker function, built as `whisker
  run` builds it without the effects of the file's top level, breaks on that
  input in Go too, and the line `confirmed by a run:` says how. When the run
  does not break, the function is `unknown`, which fails `check` as well.

So a `proved` line does not rest on a model that is wrong about the Go, and a
counterexample is one a person can run.

Neither run means to do more than call the functions. A package the run links,
of the module or of a module it requires, whose `func init`, or a package-level
variable computed by a call, would run when a program starts is not run at all
(an error value made by `errors.New` or by `fmt.Errorf` of literals, and a
pattern made by `regexp.MustCompile`, are the calls it lets through, since they
touch nothing but the value they make):
the proof or the counterexample is `unknown`, naming the package, the file and
the line, since verify never read that code. Only the standard library and the
Whisker runtime the compiler chose are left to Go, not a runtime the module's
`go.mod` replaces. Both runs are in an empty temporary directory, with only `PATH`,
`TMPDIR`, `SYSTEMROOT` when it is set, and a `HOME` of their own in the
environment, so no secret held in a variable reaches them.

That is not a sandbox: the runs can read and write any file the user can. The
runtime the compiler chose is the Whisker source tree it finds at or above the
working directory or its own executable, or, with none, the release it requires,
and that runtime's initialization code runs. Run `verify` and `check` only in a
checkout you trust.

### Adding guardrails to existing Go

The whole of it, for a Go module that has no Whisker yet:

1. **Write the theorems next to the Go.** Put a `.wsk` file anywhere under the
   directory of the module's `go.mod`, `import go` the package, and write a
   pure `fn` with a contract for each rule, calling the Go function. Nothing in
   the module changes, and no `.go` file is written.

   ```whisker
   import go "example.com/app/password"

   fn allUsable(s String) Bool { filter(toBytes(s), fn(b) { b < 0x21 || b > 0x7e }) == [] }

   fn rejectsUnusable(s String) Bool
     requires !allUsable(s)
     ensures result
   {
     match password.newPassword(s) {
       Ok(p) => false
       Err(e) => e == password.errInvalidCharacter
     }
   }
   ```

   A Go function whose last result is an `error` gives a `Result`; its `Err` is
   the Go error, and `e == pkg.errX` asks whether it is that sentinel error, as
   `errors.Is` does, so two sentinels with the same message are told apart.
2. **Prove them.** `whisker verify -strict file.wsk` proves each one of the Go
   code itself, and lists under each the Go functions it read (`reads Go:
   password.NewPassword (password/password.go:12)`). A Go function that cannot be
   read, and is not shown to only give a result, is a compile error with the Go
   file, the line and the reason: change the Go so that it can be read, or leave
   that rule to tests. One that is only run is reported as `not proved`, after
   being tried on generated inputs. A counterexample is confirmed by a run of
   the Go before it is reported.
3. **Review what is promised.** A person reads the contracts and the `reads
   Go` lines: what is promised, and of which Go.
4. **Gate every change.** Run `whisker check -since origin/main ./...` in CI,
   and `whisker check -allow-empty -since HEAD ./...` as an agent hook (see
   [Setting it up](#setting-it-up)). Every theorem is proved again on each
   run, against the Go as it is, so a change to the Go alone is checked: one
   that breaks a theorem is a counterexample, one that gives a function a side
   effect a compile error, and one that only makes it unreadable leaves the
   theorem `not proved`. `guard` compares the `.wsk` files
   with the revision, and also those whose module's Go changed, reading the
   Go of the revision too: a Go function the proofs read that is no longer
   pure, or that depends on a Go package it did not, is a line to review, as
   an `import go` added is:

   ```text
   main.wsk: compared because the Go of its module changed since origin/main (password/password.go)
   main.wsk: Go password.NewPassword, which the proofs read, depends on the Go package "strings" now, and did not at origin/main (as a Go import added)
   ```

   A theorem proved in Lean is gated the same way. Write its proofs beside
   the file with `whisker prove main.wsk -o main.lean` and commit both: each
   `check` then runs `whisker prove -check main.lean main.wsk`, with no AI, so
   a change to the Go a Lean theorem reads is checked by Lean too, and
   `check -since` names each theorem whose definitions changed:

   ```text
   main.lean: clamp_ensures_1 reads Go lib.Clamp, which changed since origin/main
   proved by main.lean: clamp_ensures_1
   ```

   A proof Lean no longer takes fails `check` with what Lean said, and so does
   a theorem `main.lean` has no proof of, as of an `ensures` added: `whisker
   prove main.wsk -o main.lean` asks the AI for those and keeps the others.
   A property (`propXxx`) is a theorem of the same kind, that no input fails
   it. A proof in Lean does not stand in for z3's: `check` runs both, and
   fails on a contract or a property that z3 leaves `unknown` or `skipped`,
   whatever Lean took. To gate one that only Lean proves, run `whisker prove
   -check main.lean main.wsk` on its own. Some properties are not written for
   Lean, each named with why, among them those of a program that imports Go;
   see the spec, "Proving properties".
5. **Know what a proof rests on.** `go/types`, Whisker's Go reader, z3, the Go
   compiler, the bridge between Whisker and Go, and the models of `strings`,
   `unicode`, `unicode/utf8`, `regexp`, `encoding/json` and `time` are
   trusted. The reader and the models are compared with Go, the reader on each
   run and the models by Whisker's tests; the
   [specification](spec.md#what-a-proof-rests-on) lists what each covers.

## Candidate contracts for a Go library

A library you use has no contracts to read. `whisker suggest` writes some from
the types of its functions, tries each on generated inputs, and shows you what
to judge. Run it in a module that requires the package:

```bash
whisker suggest golang.org/x/mod/semver                 # every function
whisker suggest golang.org/x/mod/semver Canonical       # these alone
whisker suggest -write semver.wsk golang.org/x/mod/semver Canonical
```

Each claim is a function of its own with a contract, so that one that breaks
hides no other:

- the call never stops with an error (an input it never ends on breaks no
  claim: the output says how many did not end);
- text with nothing to do comes back as it is: ASCII lowercase letters, digits,
  letters of any language, lowercase letters with combining marks or with
  characters of no width; where there is one number, only what fits in it;
- the characters that are not ASCII space come back in order, no character
  appears that was not given, and no `-`, `_`, space or `.` is left;
- where a function is given one text, a text that does not start in upper case,
  with `-`, `_` or `.`, or with a space gives none that does, and the same of how
  it ends, but for a piece cut out of the text;
- the result, and each of its lines, is no longer than the number given, a
  number that comes back is not negative and is no more than twice the length of
  the text, and a character of no width has no width;
- where a function is given one text and gives a text or a number, the result is
  the same with a character of no width before or after the text, with `-` and
  `_` changed for one another, and in upper or lower case; a function that
  measures a width also gives the same with a combining mark, a variation
  selector or a joiner after it. Where that does not hold of all text, it is
  tried on ASCII, on letters with combining marks and on letters, and only the
  widest to be looked at or held is shown;
- two functions that are named as each other's reverse, as `Encode` and
  `Decode` or `Parse` and `String` are, give back what the other was given, and
  a parser reads a number written as text as that number;
- a function named as another is with `String`, `InString` or `Bytes` after it
  answers as that one does, `RuneX` as `StringX` does of one character, and a
  validator accepts what the functions that take the same text do;
- a comparison, `Less`, `Before` or `Compare` among its names, is an order:
  nothing comes before itself, not both ways round, and it carries over. Where
  the values are made from text, the others are the first with one part added,
  dropped or replaced, so that they are close to one another.

A claim of two functions is shown when either of them is asked for.

Methods are claimed of values the package makes itself: a function such as
`Parse` or `New` that gives the type, alone or with an error, is given generated
arguments, and the inputs it refuses are left aside. `Version.LessThan` asks
for one method. A type no such function makes has its methods left out, and the
output says so. So is a function whose Go name has an underscore, which
Whisker cannot write. A claim of a function named as a test or a property is,
`PropName` say, has `claim` before its name.

The inputs hold the characters that code which reads text treats apart, numbers
near limits, the short texts the package's source and tests name, alone and with
a tail, and numbers joined as in a version. These are `suggest`'s own: `whisker
check` makes its inputs as it always has, so it may not break a claim that
`suggest` did.

A claim that no input broke, on at least 100 that meet its `requires`, is shown
as held, in a line, but where a claim that held says more. One that some broke,
5% or fewer, is to be looked at, those fewest broke first: it is a bug, or a
thing the library does not promise, and you decide which. A call that stops is
shown however often it does. Of the inputs that broke a claim, the first 200 are
made small and grouped by their shape, the sorts of characters they hold and the
size of their numbers, and the smallest of up to three shapes is shown with its
share. The other claims are counted. **Nothing is proved.**

`-code` with the name of a function gives the code of the claims that held too,
and `-write` puts every claim's in a file. Keep the claims you mean and run
`whisker check`. It proves each claim, counts as tried and not proved one over
Go it cannot prove, or refuses it: a proof of Go that is read can take long,
find an input that the run did not, as one with bytes that are no character, or
answer `unknown`, which `check` refuses too. Delete a claim it refuses, or keep
it as a property in a `_test.wsk` file, where it is tried and not proved.

Checking is much slower than suggesting. A claim the solver cannot decide
takes it about a minute on a 4-core machine, and a file for ten functions can
hold sixty claims, so `check` can run for half an hour. Keep the claims you
mean, a few at a time, rather than the whole file.

Only a function that is shown to have no side effects, as [for a pure
`fn`](spec.md#go-that-is-only-run), is run, and the output says which were left
out and why. Of the standard library that is what `verify` models. Functions
that take a function, an interface, a map, or a struct no function of the
package makes, are not tried. None is where a package it links has
initialization code that does more than set variables: the error says what of it
is not accepted, and where.

The same code gives the same output on every run where the steps a run may make
are what end it, since those are the same everywhere. Two things end a run that
are not. The clock, after 5 minutes: only your module's Go counts steps, so a
call that hangs in a library it requires ends by the clock, and so can one of
your own that spends long in few steps, as in making large amounts of memory;
its claims are said to be `undecided by the time limit`. And memory: a run that
holds more than 2 GiB, garbage not yet collected included, is ended and its
claim is said not to have been tried, so near that size the answer can differ
from one machine to another. Nothing limits the time of the whole command: each
function that ends by the clock takes its 5 minutes.

`-write` puts in a new file the claims that held, those the inputs of `whisker
check` try without breaking them, and the others as comments. Those inputs are
made from the seed `check` uses, whatever `-seed` says. It never writes over a
file.

## Before upgrading a dependency

A new version of a library can give other results without saying so.
`whisker compare` runs the exported functions of two versions on the same
inputs and shows where they differ. It needs no contract and no z3, and may be
run in any directory:

```bash
whisker compare golang.org/x/mod/semver v0.20.0 v0.30.0             # every function
whisker compare golang.org/x/mod/semver v0.20.0 latest Canonical    # this one alone
```

Each function is one of these:

- **differs**: how many of the inputs give something else, and for each way
  they do (other values, an error, a panic or no end in one version alone, and
  so on) the smallest input found with what each version gives. A function that
  may reach outside the program in one version alone differs too, and is not run.
- **differs only after earlier calls**: some inputs give something else, but none
  of those tried does as the only call of a program. What a function keeps
  from call to call, such as a cache, does this. It is told only where the same
  calls made again give the same again, twice; else nothing is said of those
  inputs.
- **same on N inputs**: none of those inputs showed a difference. This does not
  say that there is none.
- **the same code**: the Go a call runs, and the other modules it is built with,
  are the same in both, so it is not run.
- **not compared**, with why: it may reach outside the program (with the function
  and the line that may), it leaves a goroutine running, it takes a value that
  cannot be made, its type changed, it does not give the same each time, or
  nothing it gives can be told apart.

Functions that one version alone has are listed. The exit status is 0 when no
difference was found, 1 when some function differs, be it only after earlier
calls, and 2 when nothing could be
compared, as when the functions you name are in one version alone. Where one
version alone does not end some call within its time (as a deadlock does) or
asks for more memory than it may, nothing is said of that input, the report says
which version and how, and if no difference was found the exit status is 2, not
0. A difference is not a bug by itself: an upgrade is meant to change
some things, and you decide which of these you expected.

Unlike `check` and `suggest`, `compare` also runs functions that have side
effects, where these stay in the memory of the program: a package variable that
is written, a cache, a lock or an atomic, a pooled buffer, `recover`, goroutines
that end, an argument that is changed, and initialization code that fills
tables. It does so in a program made for this alone and thrown away. What may
reach a file, the network or a process, what reads standard input, what waits
for a time, what may end the program, and what cannot be told is not run. One
package that does so as the program starts keeps every function that would link
it from being run. A time in the local zone is one in UTC.

Some of what a function reaches is given to it, or taken from it, by `compare`:

- **The environment** is one of its own, the same for both versions and on every
  machine: `HOME=/home/user`, `LANG=C.UTF-8`, `TERM=xterm` and a few more. No
  variable of yours is in it. A function may read and set them.
- **What it writes** to standard output and to standard error is a part of what
  a call does: a call that writes something else differs, and the report shows
  what. Addresses are left out, and so are times of the clock where the function
  may read it. What a package writes as the program starts is not compared.
- **The clock and random numbers** may be read. A function that gives something
  else each time is then not compared, and the report says where it may read
  one. A difference of any other is shown only where each version gave the same
  20 times over, and a note says so. One thing can still mislead: a function that
  tells how long it took, in units coarse enough to be the same each time, differs
  where one version is slower.

Assembly for amd64, 386 and arm64 is run where nothing in it calls the system or
other code, and a function tied by `go:linkname` where it is one of the runtime
known to stay in memory. A function that uses `unsafe` to read or make a value is
run too (see [what that risks](threat-model.md#what-compare-runs)). Where the
program then ends in one version alone, that is noted and not counted as a
difference.

Each function starts in a program that has called nothing. What it gives for its
first 100 inputs is asked again of another program, and one that gives something
else then, as where it depends on the order of a map or of goroutines, is not
compared. What the methods of a value show, and what a value of the library keeps
to itself, as when it was made, are left out of this: the first has its own test,
below, and the second is not compared. Each difference shown was seen 5 times (3 where a call does not end, and
20 where the clock or a random number may be read),
each time as the only call of a new program of each version.

Values are compared, not their text: a number that is not a number is the same
as itself, and the exported fields of a struct are compared one by one (a field
that one version alone has is noted and left out). Of what a function gives as
an `error` it is compared that there is one, and which of the exported error
variables `errors.Is` says it is, and which exported error types are in its
chain. Those asked of are the ones both versions have, of the package and of
what it imports. An error that says other words and is the same in this is not a
difference. What a function gives beside the error is compared too; a type of
the library that has an `Error` method is a value like any other. What a value keeps to itself is not
compared for its own sake: where two values of a type of the library hold
different things inside, the exported methods of the type that give something
and take nothing, or plain values, are called on both (those that may be run and
whose code is the same in both versions, at most 8, in the order of their
names), and the values differ where one of them shows it
(`a *Eag whose Low() gives "a"`) or their `String` says other things. A method
that changed shows nothing here: it is compared by itself.
Where none does, as when one version remembers what the other works out again,
it is noted and not counted. A value of a type of the standard library or of
another module that keeps its state to itself is the same where both lay it out
alike and it holds the same, and otherwise is compared by what its `String`
says, where that is shown to have no side effect. A `*strings.Reader`, a
`*bytes.Reader`, a `*bytes.Buffer` and a `*strings.Builder` are compared by what
they hold that is left to read.

What is seen and not counted as a difference is noted: another message of an
error or a panic, nil where the other version gives an empty slice or map, 0
where it gives -0, fields kept to themselves beside exported ones that differ,
two values that say the same and hold something else, and, in what a function
that uses the memory of the program gives, the address of a variable or a
function, a stack, and the line of the code it says it is at. A `time.Time`, a
`*url.URL` and the other values of the standard library that write themselves as
text are shown and compared by that text.

The results of a call are read before any method is asked about them. A method
asked afterwards, `String` among them, is believed only where asking it again
gives the same: one that follows the order of a map, panics on one side alone,
does not end within a second or leaves a goroutine running is left out, and
decides nothing. So is one that shows something else when the whole call is made
again in a new program, as one that tells when the value was made: this is asked
where a function first differs. An address that such a method gives is left out
of what it says. After a call that asked for more than 64 MiB of memory no method is
asked, since how long one takes on so much is for the machine to say. After one that does not end or leaves something running, both
programs are started again and no more is asked for that function. A method that
starts a goroutine or sends or receives on a channel is not asked at all, nor
called before or after the function compared.

The names of parameters, results and type parameters are not part of a
function's type: one whose types are unchanged is compared.

What a function is given is made by the type of each parameter. Numbers, texts
and `Bool`s are generated; a slice, an array, a map or a pointer holds values
made the same way; an empty interface is given plain values, lists and maps of
them; `error`, `io.Reader`, `io.Writer` and `fmt.Stringer` are given values of
the standard library's kind, as `time.Time`, `*url.URL`, `*regexp.Regexp` and
`*big.Int` are; a parameter that repeats (`...T`) is given none, one or a few; a function parameter is given a function with no side effects
that decides what it gives by what it is given. A value of a type of the library
is made by the library's own functions (up to 3 of them), and field by field
where all its fields are exported, which gives values no function of the library
may make: the report shows how each was made, so you can tell whether a program
of yours could have. The zero value of an exported type that keeps its state to
itself is tried too, since a caller can write it. An interface of the standard
library that the above does not name is also given that package's own types
which are written in numbers and texts, as `color.RGBA` is for `color.Color`. A type parameter is given a type such as `string` or `int`
that satisfies its constraint; one whose constraint asks for methods is not
tried. A method is not called on nil. Where a parameter cannot be made, the
report names it and says why. The receiver, and each pointer, slice or map
given, in an exported field of a struct or in an array too, is looked at after the
call, one that returned an error as well, and what is left in it is compared too.
A method that differs only in that its receiver cannot be made in one version is
told under the function that makes it. `-show 3` shows up to 3 inputs for each
way of differing; kinds are told apart also by the shape of the input and of the
result, so that the ones shown first differ from one another. Where only what a
call leaves in what it was given differs, that is shown last.

A method of a pointer may be called after up to 3 calls of other methods of its
receiver that change it, the same calls in both versions and only of methods
whose code is the same in both, written as a chain:
`NewList().Add("a").Join()`. A method that gives nothing is followed by the
methods that take nothing and give something (`after which Len() gives 1`), of
those whose code is the same in both. A method whose code changed is compared by
itself, with what it leaves in its receiver.

A run of a whole package is bounded: once 10 minutes have passed (or what
`-timeout` says), no further function is run, and each one left is told as not
compared. An interrupt writes what was found before it, and which function was being
compared.

How much state is reached by earlier calls is limited. Each function starts in a
program that has called nothing and is called there with its inputs one after
another, so what a package keeps in a variable builds up over them; a receiver
is made anew for each input, with at most 3 calls before the one compared. A call
of such a function that has to be made again, as with more steps where one version
did not end, is made again in both versions, in new programs after the same calls,
so that a version that does not end only after earlier calls is still told, as a
difference after other calls. Where neither ends, the input is counted among those
nothing is said of, and the report says so. A function whose calls are made again
very often is then called on in new programs, which hold less of what the calls
before kept. A
difference that needs a longer history, a particular one, or calls of several
functions in turn is not found.

**The tests and documents of the module are read for inputs**, of both
versions: what its `_test.go` files call the function with, the rows of their
table tests, and the Go blocks of its README. They are parsed, and never run. What a test
gives `json.Unmarshal` is given to the `UnmarshalJSON` it calls.
A fix usually comes with a test of the case it fixes, so this finds differences
that no generated input reaches, and it says more of what the authors meant to
change than of what they changed by mistake. About a third of the inputs are
these as they are written (while there are unused ones), a third are these
changed (a piece deleted, put in, moved or repeated, two joined, a number next
to another), and a third are generated. An input shown says where it comes from,
as `[from the module's tests (parse_test.go) at v1.2.0]` or `[changed from one
in the module's README.md at v1.1.0]`; one that says nothing was generated.

The inputs are built as those of [`suggest`](#candidate-contracts-for-a-go-library),
on the texts and numbers both versions name, with numbers of every size
and runes that are no character, which Go takes as any other. Also tried are
numbers at and past the widths they are read into (in texts and as `*big.Int`),
small negative ones that round to zero, the texts that the source of one version
names and the other does not, times in zones of their own, and texts of many
lines of which a few are changed. A number
parameter is also given the package's constants of its type, alone and OR'd
together; a text is now and then made of the characters the code compares with,
one after another; and now and then values are set by one another, as an index
within a text, one text cut from another, numbers near one another, a repeated
item, or positions that rise from one item of a list to the next. Each function is
run on 10,000 of them (`-prop-count`), and the same command gives the same
output (`-seed` makes other inputs). A function has the steps a trial of
`suggest` has, so one that takes long is run on fewer. A call that runs out of
them, or of stack, in one version alone is made again with 20 times as many
steps and 8 times the stack: a slower function is not one that does not end. One that
asks for more memory than a call may before it is out of these is told as one that
does not end within them, as a loop without end that makes values is, though
a much slower one could too.
One that neither version ends is made again with 20 times the steps too, up to 3
that still do not end, and counts where both end then.
Only the Go of the library counts steps: what goes on elsewhere for 10 seconds is
left aside, and so is a call that asks for more than 2 GiB of memory in all, be it
that it lets go of most of it at once: that is the same on every machine, as how much
it holds at a time is not. The 10 seconds are not, so where they ended a call the
report gives no counts (`differs on some inputs`), shows no input that differed
only after it unless there is none before, and calls the first that
one version alone did not end again, alone and after the calls before it: the report
says where it did not end only after those, or ended this time. Near that limit the answer can
still differ from one machine to another. A function is run no more once 3 calls took
those 10 seconds, and once a minute went by so in all, a call has 1 second. An interrupt removes what the command made.

Each version is read on its own, at the versions of other modules that it asks
for itself: the `go.mod` of your module is not read, so what your build would
choose for those may differ.

## Gating what an agent does

An agent that talks to customers and writes to a database can be wrong about the
rules, and wrong differently on each try. The rules should not depend on it.
Split the work:

- **The facts** come from the database and the conversation. An `effect fn`
  reads them.
- **The rules** are pure functions. Each says exactly what it answers in an
  `ensures result == …` clause, so that a caller can rely on all of it.
- **The gate** is a pure function that decides whether a write is allowed. Its
  `ensures` clauses are the policy, written so a person can read them.
  `whisker verify` proves them for every input, once, when the code is checked.
- **The write** is an `effect fn` that writes only when the gate allows it, and
  otherwise answers with what is missing. It is the only tool the agent is
  given, so the agent's judgement decides what to ask for, never what is done.

### An example

A referral is approved only for a customer whose identity is verified, and no
customer may have more than two referrals in seven days. Dates are day numbers,
and `-1` stands for no referral.

The rules take the facts as they come and have no `requires`: a `requires` says
what a correct caller never passes, and facts read from the world are not
something the program can promise. A fact that can be wrong is checked where it
is read, with a `Result`, as [Contracts or errors](spec.md#contracts-or-errors)
describes: `approveReferral` refuses a negative `today` before it asks the gate.

```whisker
// The rules: pure functions, each with a contract that says exactly what it answers.

// Whether day d is one of the seven days that end today.
fn inWindow(d Int, today Int) Bool
  ensures result == (d >= 0 && d <= today && d > today - 7)
{
  d >= 0 && d <= today && d > today - 7
}

// Whether the customer's two newest referrals both fall in the last seven days.
fn limitReached(newest Int, second Int, today Int) Bool
  ensures result == (inWindow(newest, today) && inWindow(second, today))
{
  inWindow(newest, today) && inWindow(second, today)
}

// The gate. Its ensures clauses are the policy a person reviews.
fn canApprove(verified Bool, newest Int, second Int, today Int) Bool
  ensures !result || verified
  ensures !result || !limitReached(newest, second, today)
{
  verified && !limitReached(newest, second, today)
}

// What the agent is told is missing when the gate says no.
fn missingFacts(verified Bool, newest Int, second Int, today Int) List[String] {
  a := if verified { [] } else { ["the customer's identity is not verified"] }
  if limitReached(newest, second, today) { append(a, "two referrals in the last 7 days already") } else { a }
}

// The only way to write: the tool the agent is given.
effect fn approveReferral(verified Bool, newest Int, second Int, today Int) Result[String, List[String]] {
  // A fact from outside is checked where it comes in, not by a contract.
  if today < 0 {
    Err(["today is not a day number"])
  } else if canApprove(verified, newest, second, today) {
    print("write: referral approved")
    Ok("approved")
  } else {
    Err(missingFacts(verified, newest, second, today))
  }
}

print(approveReferral(true, 100, 98, 101))
print(approveReferral(true, 100, 90, 101))
print(approveReferral(false, -1, -1, 101))
print(approveReferral(true, 100, 98, -5))
```

```text
$ whisker run referral.wsk
Err([two referrals in the last 7 days already])
write: referral approved
Ok(approved)
Err([the customer's identity is not verified])
Err([today is not a day number])

$ whisker check referral.wsk
proved: inWindow
proved: limitReached
proved: canApprove
skipped: missingFacts (the type of the list [] is not known)
All checks passed
```

`missingFacts` has no contract, so a skip does not fail the check: it only
shapes the message the agent gets back. Break the gate, say by writing `||` for
`&&`, and the check refuses it with an input that gets a write through:

```text
counterexample: canApprove (verified = false, newest = 0, second = 0, today = -1)
  at: referral.wsk:18
  breaks: ensures !result || verified
error: check refused this change
```

Run `whisker check -since` on the gate in CI too (see [Setting it up](#setting-it-up)),
so that a change that removes or rewrites a clause of the policy is shown to a
person rather than merged.

### Writing rules the solver can prove

- **Give each rule an exact contract when callers rely on its value.** A call
  of a function with a contract is replaced by that contract, not its body, so a
  caller knows of the result only what its `ensures` says. (A function with no
  contract at all, which does not call itself, is expanded into its body
  instead, up to 200 bodies in one function; past that a call promises
  nothing.) Two calls with equal arguments
  are the same value, so a caller that calls a rule in its body and again in its
  `ensures` needs no more than a partial contract, but one that must prove
  something the contract does not say needs the rest: `ensures result == …` says
  all of it.
- **Bound a count by the length of the list.** A count over a list proves
  `result >= 0` only when it also promises `result <= len(dates)`; without that
  bound, the `+ 1` on a count it knows nothing more about can overflow, and
  `verify` does not prove it: it reports the function as `unknown`. A date is tested against `0` first, so that
  `today - 7` is reached only where it cannot overflow:

  ```whisker
  fn countRecent(dates List[Int], today Int) Int
    ensures result >= 0
    ensures result <= len(dates)
  {
    match dates {
      [] => 0
      [d, ..rest] => countRecent(rest, today) + (if d >= 0 && d <= today && d > today - 7 { 1 } else { 0 })
    }
  }
  ```

- **Compare strings; count with numbers.** `verify` translates a string
  parameter, a literal, a top-level binding of one, `==`, `!=`, `+` and a
  `match` on string literals, so a rule such as `status == "active"` is proved.
  A string is a sequence of bytes there, as it is in the program, so `len` of a
  string (its bytes) and `toBytes(s)` (the list of the bytes of `s`; the first
  four are known one by one) are translated too, and a proof holds for
  every string, valid UTF-8 or not. So are `toRunes`, `upper`, `lower`,
  `trim`, `replace`, `pad`, `contains`, `indexOf`, `split`, `join` and `slice`,
  as the runtime runs them, and so are `parseInt` and the `toString` of an
  `Int`, a `Bool` or a `String`; `parseFloat` is not. A proof about a parsed
  number is often more than the solver decides: turn a parsed value into a
  number where the facts are read.
- **Count characters as Whisker does, bytes as Go does.** Go's
  `strings.Index(s, sub)` is the offset of the match in bytes; Whisker's
  `indexOf(s, sub)` is the number of characters (runes) before it, so that it
  can be handed to `slice`. On ASCII the two agree, and they part on the first
  character of more than one byte: `strings.Index("é!", "!")` is 2,
  `indexOf("é!", "!")` is 1. A rule that compares a position Go found with one
  Whisker found has to say which it counts, `len(toRunes(…))` of what comes
  before for characters, `len(…)` for bytes. `verify` models Go's `strings`,
  `unicode` and `unicode/utf8` itself, byte for byte (see the
  [spec](spec.md#strings-unicode-and-unicodeutf8)), so a theorem that mixes the
  two is proved or refuted as the programs run.

### What a proof about strings rests on

A proof that reads Go's `strings`, `unicode` or `unicode/utf8`, matches with
`regexp`, writes or reads JSON with `encoding/json`, or uses a builtin of
strings, rests on more than the Go you wrote:

- **The models.** `verify` does not read these packages; it has a model of each
  function, compared with Go's function on strings with invalid UTF-8, empty
  strings and separators, overlapping matches and letters whose case changes
  their length, and, for `unicode`, on every rune. A `regexp` pattern is
  parsed as Go parses it, and each way a match is translated is compared with
  `regexp` on strings made from patterns, those strings broken, and invalid
  UTF-8.
- **The lemmas.** What the solver would find only by induction it is told:
  trimming twice is trimming once, mapping case twice is mapping it once,
  trimming spaces and mapping case can be done in either order, a string is
  trimmed when neither end is a space, and joining what `split` gave gives the
  string back; a string a pattern anchored at both ends matches is left as it
  is by a case mapping that leaves each rune of the pattern's classes, when no
  class holds U+FFFD (an invalid byte matches U+FFFD, and a case mapping
  writes it as the three bytes of U+FFFD). Each is
  checked of Go's functions, on many strings and on every rune where it rests
  on one.
- **JSON.** A proof through `encoding/json` rests on its model, which is
  Go 1.27's `encoding/json` as it runs by default, on `encoding/json/v2`;
  built with `GOEXPERIMENT=nojsonv2`, Go's error messages differ. The model
  is compared with Go on JSON texts valid and broken and on each type of the
  tests, and the lemmas a round trip rests on are proved, each type's before
  the obligations and the model's by induction in verify's tests, but one:
  that `utf8.ValidString` of a string is the model's validity of its bytes is
  assumed, and checked by a test on sample strings.
- **The version of Unicode.** A proof that classifies or maps runes holds of a
  Go whose `unicode.Version` is the one the models were made from; with another
  Go toolchain, the proof is `unknown` and says both versions.

Something these packages do that is not modeled (`strings.NewReplacer`,
`strings.Lines`, `unicode.SpecialCase`, a `strings.Builder` that is handed on,
a pattern made as
the program runs, `FindString`) cannot be read.
A contract over Go that does one of these is `not proved`, tried on generated
inputs, when the Go is shown to [only give a result](spec.md#go-that-is-only-run);
otherwise the function that calls it is not pure, and `whisker check` refuses
the theorem.

### Rules about dates and times

A rule about dates is proved against Go's `time`, modeled as Go computes it
(see the [spec](spec.md#time)): adding a year, a month or a duration,
comparing two times, the year, month, day and weekday of a time, in UTC or in
a fixed zone. What reads the clock, `time.Now` and `time.Since` among them,
gives an answer that changes from one run to the next, so it is an effect: a Go
function that calls it is not pure, a pure `fn` cannot call it, and nothing is
proved about it. Write the function to take the current time as a parameter
instead, and call it with `time.Now()` from an `effect fn`:

```go
// IsActive reports whether a membership that expires at expiresAt is
// active at now.
func IsActive(expiresAt, now time.Time) bool { return now.Before(expiresAt) }
```

```whisker
fn activeUntilItExpires(sec Int, nsec Int, d Int) Bool
  requires sec >= -62135596800 && sec < 253402300800 && nsec >= 0 && nsec < 1000000000
  requires d > -1000000000000000000 && d < 1000000000000000000
  ensures result
{
  expires := member.expiresAt(member.at(sec, nsec))
  member.isActive(expires, member.shift(expires, d)) == (d < 0)
}
```

Such a function is read and proved for every `now`. A `time.Time` reaches
Whisker as a `String`; the theorem makes its times with Go (`member.at`, a
`time.Unix(sec, nsec).UTC()`), since a String Whisker wrote itself would reach
Go through `time.Parse`, which is not modeled. A time in a named zone
(`time.LoadLocation`), formatting and parsing are not modeled, and are refused
with their reason, as other unread Go is.

### What the proof does not cover

- **Reading the facts.** That the database query returns the two newest
  referrals, or that the agent understood the customer, is outside the proof.
  Test it as you would any other code that reaches the world.
- **Whether the policy is the right one.** The proof says the gate keeps its
  `ensures`. A person decides whether those clauses are the rules wanted.

## What it does not catch yet

- **The contract of an `effect fn` is not proved.** It is checked when the
  function runs. `check` passes, names each (`not proved: show (an effect fn:
  its contract is checked only when it runs)`), and its last line counts them:
  `All checks passed, but 1 contract is not proved: ...`. Move what has to be
  proved into a pure function that the `effect fn` calls.
- **A contract over Go that is only run is not proved.** It is tried on
  generated inputs, and `check` passes it when none breaks it, naming it as `not
  proved`.
- **A first contract is not compared with none.** A `requires` written on a
  function that had no contract is not reported by `guard`: a person reads the
  clauses of new and changed functions.
- **A property and the code it tests are told apart by their files.** `guard`
  reports a change to what a property uses only when its test file declares it.
- **A function without a contract has no result proved.** Under `-strict` its
  divisions and the `requires` of the functions it calls are proved, but nothing
  is shown about its result, since there is no `ensures`. If it is outside what
  can be translated, it is reported as skipped and does not fail the check.
  A function that calls it is not proved, though: it rests on code that was not
  checked, so it is reported as skipped too, and fails the check when it has a
  contract. (Where no input meets its `requires`, it is `unknown` instead, which
  fails the check as well.)
- **`guard` tells a tighter contract from a looser one only for simple
  clauses.** When a function's clauses changed and z3 is installed, `guard`
  asks it whether the new `requires` is implied by the old (it asks no more of
  callers) and whether the old `requires` with the new `ensures` implies the old
  `ensures` (it promises no less). When both are proved, it prints
  `a.wsk: clamp: contract tightened: ...`, which does not fail the check. When
  either is not proved, or a clause calls a function, divides, does arithmetic
  whose overflow is an obligation, or uses a type `verify` does not translate,
  or the parameters changed, or z3 is missing, the clauses are compared as text
  and a rewritten clause is reported whether it is stronger or weaker. A person
  decides on each line, so some reports are harmless.
- **`guard` follows a rename only when it is unambiguous.** When a function with
  a contract is gone and exactly one function that did not exist before, in the
  same file, has the same parameters (names and types, in order), result and
  `effect` marker, and either the same clauses as text or a contract proved no
  looser as above, `guard` prints `a.wsk: clamp: renamed to clampLow`, which does
  not fail the check. If that function's contract is looser it is reported as
  `renamed to clampLow, and its contract was loosened`. When several new
  functions match, or none does, or a function inside another is renamed, the
  report is `removed, it had a contract`.
- **`guard` follows a move to another file only when it is unambiguous.** A
  function with a contract that is gone from one file and new in exactly one
  other, under the same name, is printed as `order.wsk: total: moved to
  billing.wsk`, which does not fail the check, and what its contract uses is
  compared there. The other file has to be one it is compared with: named, or
  imported. When the function was renamed too, or two files have it now, the
  report is `removed, it had a contract`.
- **`verify` skips what it cannot translate:** recursion other than on a part a
  pattern took off a parameter (the rest of a list, a field of a tree) or by
  a measure `verify` finds, such as an integer that
  falls or rises at every call (functions that call each other are proved
  together only when they share such a parameter), floats inside lists, fields or dicts,
  tuples inside fields or dicts, the length or keys of a
  dict, comparing dicts or values that hold one, dicts inside the elements of
  lists, inside the values of other dicts or in a type that contains itself, a
  type with no finite value, and builtins other than
  `len`, `map`, `parMap`, `filter`, `fold`, `append`, `reverse`, `get`, `put`,
  `remove`, `unwrapOr`, `toUInt`, `toInt`, the builtins of strings listed [above](#writing-rules-the-solver-can-prove),
  `runesToString`, `runeToInt` and `intToRune`. Without `-strict`, a
  skip leaves the exit status alone. With `-strict`, which `check` uses, a skipped
  function with a contract is a failure, so a file with one does not pass; a
  skipped function with no contract is only reported. A skipped function with an
  `ensures` is run on 100 generated inputs as well, and one an input breaks is a
  counterexample `found by a run on generated inputs`; one none breaks is still
  not proved, and says what was tried. A run is not a proof: it finds an input
  that breaks the contract, or does not, among the ones it drew, and it takes
  what the functions it calls promise on trust. For those functions,
  `whisker export lean` writes the function out for a proof in Lean.
- **A counterexample may be unknown.** When an input breaks a contract only
  through what a callee promises, `verify` solves again with the input fixed and
  the callee's body in place of its contract, and reports a counterexample when
  the contract still breaks. A callee that calls itself is opened only as deep
  as the input is long, and one that cannot be translated cannot be put in
  place: where that is not enough, the answer stays unknown. The
  function is then run on that input, and on generated inputs, and a run that
  breaks the contract makes it a counterexample. Unknown fails the check.
- **Overflow is proved only for what is translated.** Each `+`, `-`, `*`,
  `-x`, and signed `/` and `%` in a function that is verified is a question of
  its own, and a function that can overflow is a counterexample until it has a `requires` that rules it
  out (or tests the operands first). Arithmetic outside what `verify` translates
  is skipped like the rest of it.
- **With no arguments, subdirectories are read too.** `verify` and `check` read
  `./...`, the `.wsk` files of the directory they run in and of every
  subdirectory. Pass `.` to read only the current directory.

## Setting it up

Install `whisker` with Homebrew (`brew install 135yshr/tap/whisker`) or with
`go install github.com/135yshr/whisker/cmd/whisker@latest`, and z3 4.13.3
with `pip install z3-solver==4.13.3.0`, or from
[its release](https://github.com/Z3Prover/z3/releases/tag/z3-4.13.3).
Whisker takes 4.13.3 or a later 4.13 and refuses the others, and a package manager's is often one of
them.

### In CI

Run `check` on each pull request, comparing with the base branch. The job needs
the history, so `fetch-depth` must be `0`:

```yaml
name: guardrails
on: pull_request

jobs:
  check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v5
        with:
          fetch-depth: 0
      - uses: actions/setup-go@v6
        with:
          go-version: "1.27"
      - name: Install z3 4.13.3
        run: |
          python3 -m venv "$RUNNER_TEMP/z3"
          "$RUNNER_TEMP/z3/bin/pip" install z3-solver==4.13.3.0
          mkdir "$RUNNER_TEMP/z3-bin"
          ln -s "$RUNNER_TEMP/z3/bin/z3" "$RUNNER_TEMP/z3-bin/z3"
          echo "$RUNNER_TEMP/z3-bin" >> "$GITHUB_PATH"
      - name: Install whisker
        run: go install github.com/135yshr/whisker/cmd/whisker@latest
      - name: Check
        run: whisker check -since origin/main ./...
```

To pin a version, write it in place of `latest` (`@v0.64.0`). The translation
of `if` values, `len` and the second solve of a counterexample that rests on a
callee are in v0.64.0 and later.

### As an agent hook

In `.claude/settings.json`, run `check` when the agent stops. It compares the
working tree with `HEAD`, so changes not yet committed are checked too:

```json
{
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "whisker check -allow-empty -since HEAD ./... || exit 2"
          }
        ]
      }
    ]
  }
}
```

`|| exit 2` turns a refusal into status 2, which Claude Code passes back to the
agent as the reason to continue. Without it, the refusal only shows the person.

`whisker` must be on the `PATH` where the hook runs. The hook can go in a
user-level settings file, since it works in a project with no `.wsk` files too:
`-allow-empty` makes a directory with none a pass with a note. Without it,
`check` refuses such a directory (`error: No .wsk files found`, once), which is
the right result in CI, where an empty set usually means a wrong path.
