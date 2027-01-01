---
title: "A Tour of Whisker"
linkTitle: "Tour"
description: "A walk through the Whisker language: bindings, functions and effects, control flow, iteration, lists, types, integers, Result, contracts and imports."
weight: 2
---

Every example on this page is a whole program. Paste one into the [Playground](/playground/) to run it; the one under [Imports](#imports) uses `net/url`, a Go package the Playground does not have, so run it with the `whisker` command instead.

Whisker is purely functional. Everything is an expression and has a value; a function is pure unless it says otherwise; there are no loops, no reassignment, no methods and no exceptions. The sections below take these one at a time.

## Bindings

`:=` binds a name to a value. A type annotation is optional: without one, the type comes from the value, and with one it goes between the name and `:=`, in the order a parameter has it.

Types are capitalised (`Int`, `Float`, `String`, `Bool`), and names are camelCase: `userName`, not `user_name`.

```whisker
name := "Hoge"
age Int := 3
print(name, "is", age)
```

A binding cannot be rebound. To get a new value, bind a new name. (`let x = 1` and `x = 2` are not Whisker: each is a compile error that points at `:=`.)

## Functions

A named function needs a type for each parameter, and a result type when it gives a value. A function's value is its last expression, so there is no `return` to write.

```whisker
fn clamp(n Int, lo Int, hi Int) Int {
  if n < lo { lo } else if n > hi { hi } else { n }
}

fn add(a Int, b Int) Int { a + b }

fn area(w, h Float) Float { w * h }

print(clamp(15, 0, 10))
print(add(2, 3))
print(area(2.0, 4.5))
```

`if` is an expression, so both branches give a value and the whole `if` is worth the branch it takes. A block is worth its last expression, and so is a pipe that spans lines:

```whisker
fn total(xs List[Int]) Int {
  xs
    |> filter(fn(x) { x > 0 })
    |> fold(0, fn(acc, x) { acc + x })
}

print(total([3, -1, 4]))
```

A lambda is `fn` without a name. Its body is an expression, and its parameter types may be left out.

```whisker
double := fn(x) { x * 2 }
print(double(21))
```

Calling a function with fewer arguments than it takes gives back a function that waits for the rest:

```whisker
add := fn(a Int, b Int) { a + b }
add10 := add(10)
print(add10(5))
```

`>>` and `<<` join two functions into one: `f >> g` does `f` first, and `f << g` does `g` first.

```whisker
inc := fn(x Int) { x + 1 }
double := fn(x Int) { x * 2 }
print((inc >> double)(5))   // double(inc(5))
print((inc << double)(5))   // inc(double(5))
```

### Effects

A function is pure by default: it computes its result from its arguments and does nothing else. A function that prints, reads the clock or calls Go (but for the few Go functions named under [Imports](#imports)) has to say so with `effect`:

```whisker
fn greeting(name String) String { "Hello, " + name + "!" }

effect fn greet(name String) {
  print(greeting(name))
}

greet("World")
```

A pure function cannot call an `effect` function, and the error says so. The top of a program may call anything, like Go's `main`. A value that is not `Unit` and is not used is a compile error too: use it, or discard it on purpose with `_ := f()`.

## Control flow

`if` and `else` take no parentheses around the condition, and the condition has to be a `Bool`: there is no truthiness, so write `n != 0`, not `n`.

```whisker
n := 7
kind := if n % 2 == 0 {
  "even"
} else if n > 5 {
  "odd and large"
} else {
  "odd"
}
print(kind)
```

`match` picks the first arm whose pattern fits. Patterns can be values, ranges, guards and `_`. Every `match` has to cover what it is given, or it does not compile, so a number or a string needs a `_` arm.

```whisker
fn size(n Int) String {
  match n {
    0 => "none",
    1..9 => "a few",
    _ if n < 0 => "less than none",
    _ => "lots"
  }
}
print(size(0), size(4), size(-1), size(100))
```

## Iteration

There are no loops. `range(start, end)` makes the list of integers from `start` up to, but not including, `end`, and `each`, `map` and `fold` go over a list. `each` is for what a function does, so its callback may print.

```whisker
each(range(0, 3), fn(i) { print(i) })              // 0, 1, 2
each(["a", "b"], fn(c) { print(c) })               // each element
print(fold(range(1, 6), 1, fn(acc, n) { acc * n }))   // 120
```

To repeat until something is true, write a function that calls itself. A function whose last act is to call itself runs as a loop, however many turns it takes, unless it has a contract: a function with `requires` or `ensures` makes ordinary calls, so its depth is bounded.

```whisker
fn countDown(n Int, acc Int) Int {
  if n == 0 { acc } else { countDown(n - 1, acc + n) }
}

print(countDown(100000, 0))
```

A list can be taken apart in a `match`. `[]` is the empty list, and `[x, ..rest]` is a list of at least one element, with `rest` bound to the others:

```whisker
fn sum(xs List[Int], acc Int) Int {
  match xs {
    [] => acc,
    [x, ..rest] => sum(rest, acc + x)
  }
}

print(sum([1, 2, 3], 0))
```

## Lists and the pipe

`map`, `filter` and `fold` take a list first, so the pipe `|>` reads left to right: `x |> f(y)` is `f(x, y)`.

```whisker
words := ["hoge", "foo", "piyo", "fugafuga"]

long := words
  |> filter(fn(w) { len(w) > 3 })
  |> map(upper)

print(long)
print(join(long, ", "))
```

`flatMap` maps and joins, `partition` splits a list of results (see [Errors](#errors)), and `head`, `find` and `get` give an `Option`: a `Some(value)` or a `None`.

```whisker
print(head([4, 5]))
print(unwrapOr(find([1, 3], fn(x) { x % 2 == 0 }), 0))
print(flatMap([1, 2], fn(x) { [x, x * 10] }))
```

## Types

A struct groups named fields. Calling the type's name makes a value, and `{ u | field: value }` makes a copy with some fields replaced. The original does not change.

```whisker
type User struct {
  name String
  age  Int
}

u := User("Piyo", 5)
older := { u | age: 6 }
print(u.name, u.age)
print(older.name, older.age)
```

There are no methods and no interfaces. A function takes the value as its first argument, and the pipe puts it there:

```whisker
type User struct { name String, age Int }

fn show(u User) String { u.name + " (age " + toString(u.age) + ")" }

print(show(User("Hoge", 3)))
print(User("Hoge", 3) |> show)
```

A struct whose body lists variants is a sum type: a value is one of them. `match` takes it apart, and has to have an arm for every variant.

```whisker
type Shape struct {
  Circle(radius Float)
  Rect(w Float, h Float)
}

fn area(s Shape) Float {
  match s {
    Circle(r) => 3.0 * r * r,
    Rect(w, h) => w * h
  }
}

print(area(Circle(1.0)), area(Rect(2.0, 3.0)))
```

`type Name = T` is an alias, the same type as `T`. `type Name T` is a new type, distinct from `T`, whose underlying value is `.value`.

```whisker
type UserId Int
id := UserId(42)
print(id.value)
```

A tuple holds a few values of different types. It is taken apart where it is bound, or by a `match` that covers every combination:

```whisker
fn divmod(a Int, b Int) (Int, Int) { (a / b, a % b) }

(q, r) := divmod(17, 5)
print(q, r)

fn both(a Option[Int], b Option[Int]) String {
  match (a, b) {
    (Some(x), Some(y)) => "sum " + toString(x + y),
    (Some(x), None) => "only " + toString(x),
    (None, Some(y)) => "only " + toString(y),
    (None, None) => "nothing"
  }
}

print(both(Some(1), Some(2)))
print(both(None, None))
```

A type and a function can have type parameters. They are always inferred, and `comparable` and `ordered` say which operators a parameter has.

```whisker
type Pair[A, B] struct { first A, second B }

fn maxOf[T ordered](a T, b T) T { if a > b { a } else { b } }

p := Pair(1, "one")
print(p.first, p.second)
print(maxOf(3, 8), maxOf(2.5, 1.5))
```

## Integers

There are two integer types. `Int` is 64 bits, signed. `UInt` is 64 bits, unsigned, from 0 to 18446744073709551615, and its literals carry a `u` suffix: `7u`. Neither wraps around. A result that does not fit, such as `0u - 1u`, is a defect, like dividing by zero, and ends the program with exit status 3.

```whisker
x := 9223372036854775806
print(x + 1)
print(x + 2)
print("not reached")
```

`Int` and `UInt` are never mixed: `7u + 1` is a type error (`Cannot add UInt and Int`), so write `7u + 1u`. A `UInt` has no unary minus.

```whisker
print(7u + 1u)
print(18446744073709551615u / 2u)
```

There are no other numeric types. `int8`, `uint8`, `byte` and `float32` are not names of anything; writing one is an error that says to write `Int` or `Float` (or `UInt`). Seven functions convert: `parseInt` and `parseFloat` read text and give an `Option`, `toString` writes any value as text, `toFloat` widens an `Int` or a `UInt`, `truncate` drops the fraction of a `Float`, `toUInt` turns an `Int` into an `Option[UInt]` that is `None` when the number is negative, and `toInt` turns a `UInt` into an `Option[Int]` that is `None` when the number is too big.

```whisker
print(toString(42) + "!")
print(unwrapOr(parseInt("42"), 0) + 1)
print(unwrapOr(parseInt("cat"), 0))
print(toFloat(2), truncate(3.9))
print(toUInt(5), toUInt(-5))
print(toInt(7u), toInt(18446744073709551615u))
```

## Errors

A failure is a value, and `Result[T, E]` is the only way to carry one: `Ok(value)` when a function succeeds and `Err(error)` when it does not. `E` is a `String` for a message, or a type of your own. A function with nothing to give but a missing value returns an `Option[T]`: `Some(value)` or `None`.

A failure is handled where it is used. `match` takes a result apart and has to cover both variants, and `unwrapOr(r, fallback)` takes the value out or gives the fallback.

```whisker
fn divide(a Int, b Int) Result[Int, String] {
  if b == 0 { Err("division by zero") } else { Ok(a / b) }
}

print(unwrapOr(divide(9, 3), 0))
print(unwrapOr(divide(9, 0), 0))
print(match divide(9, 0) {
  Ok(n) => "got " + toString(n),
  Err(why) => "failed: " + why
})
```

`r?` passes a failure on: when `r` is an `Err`, the enclosing function stops there and gives that `Err` to its caller. It is the only way a failure passes on, so a function that wants to fail with what another function failed with says so in one character:

```whisker
fn divide(a Int, b Int) Result[Int, String] {
  if b == 0 { Err("division by zero") } else { Ok(a / b) }
}

fn halve(a Int, b Int) Result[Int, String] {
  n := divide(a, b)?
  Ok(n / 2)
}

print(halve(20, 2))
print(halve(20, 0))
```

An error can be a type of your own, with a variant for each way the call can fail. `r ? f` changes the error on the way out, and for an `Option`, which holds no error, `f` takes no arguments. `match` takes the error apart and checks that every kind is handled:

```whisker
type ParseError struct {
  Empty
  BadDigit(ch String)
}

fn parse(s String) Result[Int, ParseError] {
  if s == "" { Err(Empty) } else {
    n := parseInt(s) ? fn() { BadDigit(s) }
    Ok(n)
  }
}

fn explain(s String) String {
  match parse(s) {
    Ok(n) => "number " + toString(n),
    Err(Empty) => "empty",
    Err(BadDigit(c)) => "bad digit " + c
  }
}

print(explain("7"))
print(explain(""))
print(explain("x"))
```

`?` stops at the first failure. To see all of them, map over the inputs and `partition` the results into a tuple of the values and the errors:

```whisker
fn parseAge(s String) Result[Int, String] {
  n := parseInt(s) ? fn() { "not a number: " + s }
  if n < 0 { Err("negative: " + s) } else { Ok(n) }
}

(ages, problems) := partition(map(["3", "x", "12", "-4"], parseAge))
print(ages)
print(problems)
```

A mistake in the program itself is not an error: dividing by zero, reading past the end of a list or an overflow is a defect. Nothing handles a defect: the program stops, writes a report, and exits with status 3.

## Contracts

A named function may say what it needs (`requires`) and what it promises (`ensures`) between its signature and its body. Inside an `ensures`, `result` is the value the function gives. Every clause is checked each time the function runs.

A broken clause is not an error. It is a bug in the program: a `requires` that fails means the caller got it wrong, an `ensures` that fails means the function did. So nothing handles it. The program stops, writes a report, and exits with status 3.

```whisker
fn clamp(x Int, lo Int, hi Int) Int
  requires lo <= hi
  ensures result >= lo
  ensures result <= hi
{
  if x < lo { lo } else if x > hi { hi } else { x }
}

print(clamp(15, 0, 10))
print(clamp(1, 5, 2))
print("not reached")
```

It prints `10`, and then ends with this report:

```text
main.wsk:10:7: contract violated: clamp requires lo <= hi
  lo = 5
  hi = 2
```

The position is whose mistake it is: the call for a `requires`, the function for an `ensures`. The values are the ones the clause mentions. A test looks at a violation with `assertViolates(fn() { ... })`, which passes when the call breaks a contract and gives back the report.

A struct can have `requires` clauses too, after its body. They hold of every value of the type: the constructor and a record update check them.

```whisker
type Range struct { lo Int, hi Int }
  requires lo <= hi

r := Range(1, 5)
print(r.lo, r.hi)
print({ r | hi: 0 })
```

It prints `1 5`, and the update then stops the program, as `hi` would be below `lo`.

### Contracts or errors

A contract states what is true of a correct program. What depends on the outside world is not that: a number a user typed, the contents of a file, the answer of a server. Any of those can be wrong even when the program is correct, so each has to be a value the program can handle. Check it where it comes in and give an `Err`, and let the contract protect what is behind the check:

```whisker
fn clamp(x Int, lo Int, hi Int) Int
  requires lo <= hi
{
  if x < lo { lo } else if x > hi { hi } else { x }
}

fn clampInput(x Int, lo Int, hi Int) Result[Int, String] {
  if lo > hi { Err("lo is above hi") } else { Ok(clamp(x, lo, hi)) }
}

print(clampInput(15, 0, 10))
print(unwrapOr(clampInput(1, 5, 2), -1))
```

Validate at the entrance, protect the inside with contracts.

A contract is also something the tools can use. `whisker test` tries the contract of each pure function in the file under test on generated inputs, with no test to write. `whisker verify` asks the [z3](https://github.com/Z3Prover/z3) solver whether any input satisfies every `requires` and still breaks an `ensures`, and says `proved`, `counterexample`, `unknown`, `undecided` or `skipped` for each function. It reads integers, floats, bools and strings, lists, tuples and dicts, and structs and sum types, `Option` and `Result` among them; what it skips is listed under [Verify](/doc/spec/#verify) in the specification. A function that is `skipped` or `unknown` and has an `ensures` is also run on generated inputs, and an input that breaks the contract is reported as a `counterexample`. The contract of an `effect fn` is never proved, only checked when it runs. z3 4.13.3 or a later 4.13 has to be installed.

`whisker check` is the one command for CI or an AI agent's hook: it runs `verify -strict`, with `-since <rev>` also refuses a contract that was removed or loosened since that git revision, and checks committed Lean proofs. The [guardrails guide](/doc/guardrails/) shows how to use it. `whisker export lean` writes the pure functions as [Lean 4](https://lean-lang.org/) definitions and each `ensures` as a theorem, and `whisker prove` has an AI write the proofs, which Lean checks.

A function named `propXxx` in a test file is a property: `whisker test` runs it on generated inputs and shrinks a failing input to a small input, and `whisker verify` proves it for every input where it can. The [Quick Reference](/doc/reference/#tests) has the details.

## Imports

A program can be written in several files: `import "money"` reads `money.wsk` beside the file, and what it declares is written `money.addTax(5)`. The [specification](/doc/spec/#importing-another-file) has the rules. The Playground has one file, so this needs the `whisker` command.

`import go` reaches any Go package, by its import path. Whisker has no packages of its own: reading a file, making an HTTP request or telling the time is done with the Go package for it (`os`, `net/http`, `time`). Go's members are written with a lowercase first letter, so `strings.ToUpper` is `strings.toUpper`. The Playground can call the Go packages built into it, `strings`, `strconv`, `math`, `unicode`, `unicode/utf8`, `regexp`, `encoding/json` and `time`; a program that imports any other package, as the example below does with `net/url`, needs the `whisker` command.

A Go function whose last result is an `error` gives a `Result[T, error]`: handle it with `match`, or pass it on with `?`. Its `Err` is the Go error, and reads as its message wherever a `String` goes. A call into Go is an effect, so it is made from the top of the program or from an `effect fn`. A pure function may call most of the functions of `strings`, `unicode` and `unicode/utf8`, a Go function of your own module that Whisker can [read completely](/doc/spec/#go-functions-that-are-pure), and a Go function that it can show [only gives a result](/doc/spec/#go-that-is-only-run), whose contracts are then tried on generated inputs and not proved. In the Playground, which reads no Go, a pure function may call neither.

```whisker
import go "strings"
import go "net/url"

print(strings.toUpper("whisker"))

match url.parse("https://whisker.oreha.dev/learn/tour/") {
  Ok(u) => print(u.host),
  Err(why) => print("bad url:", why)
}
```

What a Go function returns is read as a Whisker value. A record becomes a dict-like value, and a field is read with a dot or by key: `u.host` and `u["host"]` are the same. A value with methods and nothing to read, such as a client or a connection, is held whole and the next call is made on it.

The [Standard Library](/doc/stdlib/) lists every builtin, and the [Specification](/doc/spec/) says exactly what each construct means.
