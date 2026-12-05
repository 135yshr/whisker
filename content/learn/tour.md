---
title: "A Tour of Whisker"
linkTitle: "Tour"
description: "A walk through the Whisker language: bindings, functions, control flow, lists, types, sized integers, errors, contracts and imports."
weight: 2
---

Every example on this page is a whole program. Paste one into the [Playground](/playground/) to run it; the one under [Imports](#imports) uses a Go package, so run it with the `whisker` command instead.

## Bindings

`:=` binds a name to a value. A type annotation is optional: without one, the type comes from the value, and with one it goes between the name and `:=`, in the order a parameter has it.

```whisker
name := "Hoge"
age int := 3
print(name, "is", age)
```

A binding cannot be rebound. To get a new value, bind a new name. (`let x = 1` is not Whisker: it is a compile error that points at `x := 1`.)

## Functions

A named function needs a type for each parameter, and a result type when it returns a value. `return` hands the result back.

```whisker
fn clamp(n int, lo int, hi int) int {
  if n < lo {
    return lo
  }
  if n > hi {
    return hi
  }
  return n
}

print(clamp(15, 0, 10))
```

When the body is a single expression, `return` can be left out: the expression is the result. It has to be one expression, not one line, so a pipe that spans lines counts too.

```whisker
fn add(a int, b int) int { a + b }

fn area(w, h float) float { w * h }

fn total(xs list) int {
  xs
    |> filter(fn(x) { x > 0 })
    |> reduce(0, fn(acc, x) { acc + x })
}

print(add(2, 3))
print(area(2.0, 4.5))
print(total([3, -1, 4]))
```

A function without a result type returns nothing, even if its body is one expression.

A lambda is `fn` without a name. Its body is an expression, and its parameter types may be left out.

```whisker
double := fn(x) { x * 2 }
print(double(21))
```

Calling a function with fewer arguments than it takes gives back a function that waits for the rest:

```whisker
add := fn(a int, b int) { a + b }
add10 := add(10)
print(add10(5))
```

## Control flow

`if` and `else` take no parentheses around the condition.

```whisker
n := 7
if n % 2 == 0 {
  print("even")
} else if n > 5 {
  print("odd and large")
} else {
  print("odd")
}
```

`for` is the only loop. It counts, walks a range, a list or a dict, or repeats while a condition holds.

```whisker
for i in 3 { print(i) }            // 0, 1, 2
for i in 1..3 { print(i) }         // 1, 2, 3
for c in ["a", "b"] { print(c) }   // each element
for i, c in ["a", "b"] { print(i, c) }
for {
  print("once")
  break
}
```

`match` picks the first arm whose pattern fits. Patterns can be values, ranges, guards and `_`.

```whisker
fn size(n int) string {
  return match n {
    0 => "none",
    1..9 => "a few",
    _ if n < 0 => "less than none",
    _ => "lots"
  }
}
print(size(0), size(4), size(-1), size(100))
```

## Lists and the pipe

`map`, `filter` and `reduce` take a list first, so the pipe `|>` reads left to right: `x |> f(y)` is `f(x, y)`.

```whisker
words := ["hoge", "foo", "piyo", "fugafuga"]

long := words
  |> filter(fn(w) { len(w) > 3 })
  |> map(fn(w) { upper(w) })

print(long)
print(join(long, ", "))
```

## Types

A struct groups named fields. Calling the type's name makes a value.

```whisker
type User struct {
  name string
  age  int
}

u := User("Piyo", 5)
print(u.name, u.age)
```

Methods are functions with a receiver. An interface lists methods; a type satisfies it by having them.

```whisker
type Showable interface {
  show() string
}

type User struct { name string }

fn (u User) show() string { "user " + u.name }

print(User("Hoge").show())
```

A struct whose body lists variants is a sum type: a value is one of them. `match` takes it apart.

```whisker
type Shape struct {
  Circle(radius float)
  Rect(w float, h float)
}

fn area(s Shape) float {
  return match s {
    Circle(r) => 3.0 * r * r,
    Rect(w, h) => w * h
  }
}

print(area(Circle(1.0)), area(Rect(2.0, 3.0)))
```

`type Name = T` is an alias, the same type as `T`. `type Name T` is a new type, distinct from `T`, whose underlying value is `.value`.

```whisker
type UserId int
id := UserId(42)
print(id.value)
```

## Sized integers

`int` is 64 bits. Whisker also has every size Go has: `int8`, `int16`, `int32`, `int64`, `uint`, `uint8`, `uint16`, `uint32`, `uint64`, with `byte` for `uint8`, `rune` for `int32`, and `float32`.

They behave as in Go. Arithmetic wraps around, and converting to a smaller type keeps the low bits:

```whisker
b uint8 := 250
print(b + 10)          // 4

big := 1000
print(uint8(big))      // 232
print(int16(big) * 40) // -25536
```

Two different integer types never meet in one operation; convert one of them. A literal that does not fit its type is a compile error.

```whisker
small uint8 := 200
wide uint32 := 70000
print(uint32(small) + wide)
```

## Errors

A failure is a value. A function that can fail says so in its result type: `int | error` is an `int` when it succeeds and an error when it fails. It fails with `return err(...)`, and the caller gets that error back as the result of the call. Nothing passes a failure on by itself: the caller handles it with `catch`, or passes it on with `?`.

`catch` handles a failure. `x catch fallback` is `x`, or `fallback` when `x` fails. `x catch err { ... }` runs the block with the error, and the block's last expression is the value.

```whisker
fn divide(a int, b int) int | error {
  if b == 0 {
    return err("division by zero")
  }
  return a / b
}

print(divide(9, 3) catch 0)
print(divide(9, 0) catch 0)
print(divide(9, 0) catch err {
  print("caught:", err)
  -1
})
```

`catch` takes everything on its left, so `x |> b() catch 0` is `0` when `b()` fails: it handles the whole pipe. A failure that `x` itself holds is not handled by it, because `b` would receive the failure as an argument and that is refused; pass it on or handle it first (`x? |> b()`). A handler block ends the expression: to go on with its result, put it in parentheses.

`x?` is `x` when it succeeds, and when it fails the enclosing function stops there and returns that failure to its caller. It is the only way a failure passes on, so a function that wants to fail with what another function failed with says so in one character:

```whisker
fn divide(a int, b int) int | error {
  if b == 0 {
    return err("division by zero")
  }
  return a / b
}

fn halve(a int, b int) int | error {
  return divide(a, b)? / 2
}

print(halve(20, 2) catch 0)
print(halve(20, 0) catch 0)
```

`err` can carry a value of a type you defined. A handler takes it apart with `match`, and a `_` arm is required, because an error the runtime raises has no constructor to match:

```whisker
type ParseError struct {
  Empty
  BadDigit(ch string)
}

fn parse(s string) int | error {
  if s == "" { return err(Empty) }
  if s == "x" { return err(BadDigit(s)) }
  return len(s)
}

print(parse("x") catch err {
  match err {
    BadDigit(c) => 0 - len(c),
    Empty => 0,
    _ => -99
  }
})
```

The right of `|` is always `error`, whatever kind of failure the function makes: `int | ParseError` is a compile error. The kind is for `match` to tell. `error` alone as the result is a function that returns nothing and may fail.

`err(...)` can be left out for a type that says how it reads as an error, with a method `message() string`. A value of such a type is returned as it is, and it fails the function. A type without `message()` has to go through `err(...)`, so that a mistyped `return` does not turn into a failure by accident:

```whisker
type ParseError struct {
  Empty
  BadDigit(ch string)
}

fn (e ParseError) message() string {
  return match e {
    Empty => "empty input",
    BadDigit(c) => "bad digit " + c
  }
}

fn parse(s string) int | error {
  if s == "" { return Empty }
  if s == "x" { return BadDigit(s) }
  return len(s)
}

print(parse("") catch e { e.message() })
print(parse("x") catch e { e.message() })
print(parse("abc") catch 0)
```

A failure is not something to ignore: using one as a number, a condition or an argument is a bug in the program, and so is dividing by zero or reading past the end of a list. These are defects. Nothing catches a defect: the program stops, writes a report, and exits with status 3.

## Contracts

A named function may say what it needs (`requires`) and what it promises (`ensures`) between its signature and its body. Inside an `ensures`, `result` is the value the function returns. Every clause is checked each time the function runs.

A broken clause is not an error. It is a bug in the program: a `requires` that fails means the caller got it wrong, an `ensures` that fails means the function did. So nothing catches it. The program stops, writes a report, and exits with status 3.

```whisker
pure fn clamp(x int, lo int, hi int) int
  requires lo <= hi
  ensures result >= lo
  ensures result <= hi
{
  if x < lo { return lo }
  if x > hi { return hi }
  return x
}

print(clamp(15, 0, 10))
print(clamp(1, 5, 2))
print("not reached")
```

It prints `10`, and then ends with this report:

```text
main.wsk:12:7: contract violated: clamp requires lo <= hi
  lo = 5
  hi = 2
```

The position is whose mistake it is: the call for a `requires`, the function for an `ensures`. The values are the ones the clause mentions. A test looks at a violation with `assert_violates(fn() { ... })`, which passes when the call breaks a contract and gives back the report.

### Contracts or errors

A contract states what is true of a correct program. What depends on the outside world is not that: a number a user typed, the contents of a file, the answer of a server. A correct program meets all of those going wrong, so each has to be a value the program can handle. Check it where it comes in with `return err(...)`, and let the contract protect what is behind the check:

```whisker
fn clamp(x int, lo int, hi int) int
  requires lo <= hi
{
  if x < lo { return lo }
  if x > hi { return hi }
  return x
}

fn clamp_input(x int, lo int, hi int) int | error {
  if lo > hi { return err("lo is above hi") }
  return clamp(x, lo, hi)
}

print(clamp_input(15, 0, 10))
print(clamp_input(1, 5, 2) catch "the range is wrong")
```

Validate at the entrance, protect the inside with contracts.

A contract is also something the tools can use. `whisker test` tries the contract of each `pure fn` in the file under test on generated inputs, with no test to write. `whisker verify` asks the [z3](https://github.com/Z3Prover/z3) solver whether any input satisfies every `requires` and still breaks an `ensures`, and says `proved`, `counterexample`, `unknown` or `skipped` for each function; it reads integers and bools, and z3 has to be installed. `whisker export lean` writes the pure functions as [Lean 4](https://lean-lang.org/) definitions and each `ensures` as a theorem to prove there.

A function named `prop_…` in a test file is a property: `whisker test` runs it on generated inputs and shrinks a failing input to a small input. The [Quick Reference](/doc/reference/#contracts) has the details.

## Imports

`import go` reaches any Go package, by its import path. Whisker has no packages of its own: reading a file, making an HTTP request or telling the time is done with the Go package for it (`os`, `net/http`, `time`). Programs that import a Go package need the `whisker` command; the Playground runs only the language itself.

```whisker
import go "strings"
import go "net/url"

print(strings.ToUpper("whisker"))

u := url.Parse("https://whisker.oreha.dev/learn/tour/")
print(u.host)
```

What a Go function returns is read as a Whisker value. A record becomes a basket, and a field is read with a dot or by key: `u.host` and `u["host"]` are the same. A value with methods and nothing to read, such as a client or a connection, is held whole and the next call is made on it.

The [Standard Library](/doc/stdlib/) lists every builtin, and the [Specification](/doc/spec/) says exactly what each construct means.
