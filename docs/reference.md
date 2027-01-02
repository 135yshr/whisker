# Whisker Language Reference

A quick reference of Whisker's words, operators, types and syntax. The
specification is [spec.md](spec.md); the builtins, the tests and the Go
packages are in [stdlib.md](stdlib.md).

## Reserved Words

These eleven words cannot be used as names.

| Word | Meaning | Example |
|------|---------|---------|
| `let` | Reserved, but binds nothing: write `x := 42` | `x := 42` |
| `fn` | Function or lambda | `fn add(a Int, b Int) Int { a + b }` |
| `if` | Conditional branch | `if x > 0 { ... }` |
| `else` | Else branch | `} else { ... }` |
| `match` | Branch on a value (pattern match) | `match v { 0 => "zero", _ => "other" }` |
| `type` | Declare a type | `type Point struct { x Int, y Int }` |
| `import` | Import a file of the program, or a Go package | `import "money"`, `import go "net/http"` |

`for`, `break`, `continue` and `return` are reserved too, but only so that the compiler can refuse them: a loop is a compile error that names `map`, `filter`, `fold`, `each` and recursion instead, and `return` (removed) is one that says a function gives the value of its last expression and names `if`/`else`, `match` and `whisker fmt`.

## Contextual Keywords

Ordinary names everywhere except where this table says.

| Word | Meaning there | Example |
|------|---------------|---------|
| `struct` | After `type Name`: a struct or sum type | `type User struct { name String }` |
| `interface` | After `type Name`: retired, an error that says what to write instead | --- |
| `effect` | Before `fn`: a function that has side effects | `effect fn show(x Int) { print(x) }` |
| `requires` | After a signature or a struct's body: a [contract](#contracts) clause | `requires x > 0` |
| `ensures` | After a signature: a [contract](#contracts) clause, in which `result` is the value returned | `ensures result >= 0` |
| `go` | After `import`: a Go package | `import go "strings"` |
| `model` | At the start of a line: a [model of a Go interface](#models-of-go-interfaces) | `model counter.Counter for Tally` |
| `invariant` | At the start of a line: an [invariant of a Go loop](spec.md#an-invariant-of-a-go-loop) | `invariant lib.countPos at "lib/lib.go:5"` |
| `comparable`, `ordered` | After a type parameter's name: its constraint | `fn maxOf[T ordered](a T, b T) T { ... }` |

## Predeclared Names

Bound before the program starts, and bindable again.

| Name | Meaning |
|------|---------|
| `true`, `false` | Booleans |
| `()` | The unit value: no value to give |
| `print`, `map`, `filter`, `fold`, ... | [Built-in functions](stdlib.md) |
| `Int`, `Float`, `String`, `List`, ... | [Types](#types) |
| `Option`, `Result` and their variants `Some`, `None`, `Ok`, `Err` | The [prelude](#prelude) types, declared for every program |

## Types

| Type | Meaning | Example |
|------|---------|---------|
| `Int` | 64-bit signed integer | `x Int := 42` |
| `UInt` | 64-bit unsigned integer, written with a `u` after the digits; never mixed with `Int` or `Float` | `mask UInt := 1024u` |
| `Rune` | A Unicode code point, written between single quotes; never a surrogate when made here (a Go `rune` is carried as it is), and not an integer | `c Rune := 'a'` |
| `Float` | 64-bit floating point, the only floating-point type | `pi Float := 3.14` |
| `String` | UTF-8 string | `name String := "Hoge"` |
| `Bool` | Boolean | `ok Bool := true` |
| `Unit` | What has no value: the type of `print(...)`, of an `if` with no `else`, and of a function declared `Unit` | `effect fn log(s String) Unit { print(s) }` |
| `List`, `List[T]` | List of values, optionally of one type | `nums List[Int] := [1, 2, 3]` |
| `Dict`, `Dict[V]` | Map from string keys to values | `ages Dict[Int] := {"hoge": 3}` |
| `Dynamic` | A value whose type is not known until the program runs, such as what Go gives back for an `any`; takes no type arguments | `fn nameOf(v Dynamic) Dynamic { v["name"] }` |
| `Decoder[T]` | A decoder that reads a `Dynamic` as a `T` (see [Decoders](#decoders)) | `d Decoder[Int] := asInt` |
| `Name[T, ...]` | A generic type with its type arguments | `o Option[Int] := Some(1)` |
| `Option[T]` | A value that may be missing: `Some(value)` or `None`; predeclared | `o Option[Int] := head(xs)` |
| `Result[T, E]` | `Ok(value)` or `Err(error)`; predeclared | `r Result[Int, String] := Ok(1)` |
| `fn(T, ...) R` | Function | `f fn(Int) Int := fn(x) { x * 2 }` |

Annotations are optional on bindings and lambda parameters. A named function's
parameters need a type, and so does its result when it returns a value.
`fn add(a, b Int)` gives both parameters `Int`. A function with a result type
whose body is one expression returns it.

A function that can fail says so in its result type: `Result[T, E]` is a `T` or an `E`, and `Option[T]` is a `T` or `None`. There is no built-in error type: `E` is a `String` for a message, or a type of your own with a variant for each way the call can fail (`Int | Error` and `Error` are compile errors that say so).

```whisker
fn divide(a Int, b Int) Result[Int, String] {
  if b == 0 { Err("division by zero") } else {
    Ok(a / b)
  }
}

fn show(r Result[Int, String]) String {
  match r {
    Ok(v) => toString(v),
    Err(why) => "failed: " + why,
  }
}
```

A failure is handled where it is used: `match` takes it apart, `unwrapOr(r, 0)` takes the value or gives the fallback, and `?` passes it on to the caller. See the [spec](spec.md#result-types).

### Integers

```whisker
x := 9223372036854775807
print(x - 1)            // 9223372036854775806
print(x + 1)            // ends here: Integer overflow, status 3
```

An integer is 64 bits and does not wrap around: a result that does not fit in
an `Int` is a defect, like division by zero, and ends the program with status
3. A literal that does not fit an `Int` is a compile error. A literal is written
in decimal, `126`, or in hexadecimal after `0x`, `0x7e` (digits `a` to `f` in
either case); it prints in decimal either way, and `0755` is decimal, not
octal. There are no `int8`, `uint8`, `byte`, `float32` or the like: writing one
says to write `Int` (or `Float`).

### Unsigned integers

```whisker
h := 1000003u
print(h % 1024u)         // 579
print(0u - 1u)           // ends here: Integer overflow, status 3
```

A `UInt` is 64 bits and unsigned, 0 up to 18446744073709551615, written with the
suffix `u` (`0xffu` in hexadecimal). It is not an `Int` and is not a `Float`, and the three are never mixed:
`h % 1024` is a compile error, and `h % 1024u` is what to write. `-1u` is a
compile error too, since there is no negative `UInt`; use an `Int`. `+` `-` `*`
`/` `%` and the comparisons work on `UInt`; a result outside the range is a
defect, as an `Int` that overflows is, and division by zero is one as well.

### Runes

```whisker
c := 'a'
print(c, c < 'b', toString(c))        // a true a
print(runeToInt(c), intToRune(98))    // 97 Some(b)
print(toRunes("hé"), runesToString(['o', 'k']))   // [h, é] ok
```

A `Rune` is one Unicode code point, `0` to `0x10FFFF` and never a surrogate when
made here (a Go `rune` that is not a code point is carried as it is, and is
`U+FFFD` as text), written between single quotes: `'a'`, `'あ'`, `'\n'`, `'\t'`, `'\r'`, `'\\'`,
`'\''` and `'\u{3042}'`. It is not an `Int`: there is no arithmetic on it, and
`+` joins it to neither a `String` nor an `Int`. Two `Rune`s compare with `==`
`!=` `<` `<=` `>` `>=`, and a `match` takes a literal or a range
(`'a'..'z'`) that is a `Rune` too, not an `Int`. `toRunes(s)` gives the code points of a `String`,
`runesToString(cs)` joins them, `runeToInt(c)` is the code point as an `Int`, and
`intToRune(n)` is an `Option[Rune]`: `None` when `n` is not a code point.

### Conversions

The core has exactly seven conversions: `parseInt` and `parseFloat` read text
and give an `Option`, `toString` writes any value as text, `toFloat` widens an
`Int` or a `UInt`, `truncate` drops the fraction of a `Float`, and `toUInt` and
`toInt` move between `Int` and `UInt`, giving `None` when the number does not fit
(a negative `Int`; a `UInt` above 9223372036854775807). `int(v)`, `float(v)` and
`string(v)` are compile errors that name the one to write.

```whisker
print(toString(42) + "!")                // 42!
print(unwrapOr(parseInt("42"), 0) + 1)   // 43
print(toFloat(2))                        // 2
print(truncate(3.9))                     // 3
print(toUInt(5), toUInt(-5))             // Some(5) None
print(toInt(7u), toInt(18446744073709551615u))   // Some(7) None
print(unwrapOr(parseInt("cat"), 0))      // 0, text that is not a number is a None
```

## Operators

| Operator | Meaning |
|----------|---------|
| `+` `-` `*` `/` `%` | Arithmetic (`+` also joins strings) |
| `==` `!=` `<` `>` `<=` `>=` | Comparison |
| `&&` `\|\|` `!` | Logic |
| `\|>` | Pipe: `x \|> f(y)` is `f(x, y)` |
| `>>` `<<` | Compose functions: `f >> g` is `fn(x) { g(f(x)) }`, `f << g` is `fn(x) { f(g(x)) }` |
| `{ v \| f: x }` | Record update: a copy of the struct `v` with field `f` replaced: `{ u \| age: 21 }` |
| `..` | Inclusive range in patterns |
| `=>` | Match arm |
| `.` | Member access |
| `?` | Pass a failure on to the caller (postfix): `divide(a, b)?`; or turn it into the error the function gives: `parseInt(s) ? fn() { Bad(s) }` |

Precedence, loosest first: `||`, `&&`, `==` `!=`, `<` `>` `<=` `>=`,
`>>` `<<`, `|>`, `+` `-`, `*` `/` `%`, unary `!` `-`, then calls, indexes, members and `?`.

A record update in a `match` arm is written in parentheses, `=> ({ u | age: 2 })`,
since a `{` after `=>` opens a block.

## Comments

```whisker
// A line comment
/* A block comment,
   which may span lines */
```

## Syntax Examples

### Bindings

```whisker
x := 42
name String := "Hoge"
```

A binding cannot be rebound; `:=` in an inner scope makes a new one. `let` is
reserved, but it no longer binds anything.

### Functions and Lambdas

```whisker
fn greet(name String) String {
  "Hello, " + name + "!"
}
fn square(x Int) Int { x * x } // one expression

double := fn(x) { x * 2 }
add := fn(a Int, b Int) { a + b }
add5 := add(5) // partial application
print(add5(3), double(4)) // 8 8
```

### Conditionals

```whisker
n := 9
if n % 15 == 0 {
  print("FizzBuzz")
} else if n % 3 == 0 {
  print("Fizz")           // printed: 9 is a multiple of 3
} else {
  print(n)
}
```

`if` is also an expression: it is the value of the branch it takes, and a block is worth its last expression. Both branches are needed when a value is wanted; an `if` with no `else` has no value (its type is `Unit`).

```whisker
size := if n > 10 { "big" } else { "small" }

fn classify(n Int) String {
  if n % 15 == 0 { "FizzBuzz" }
  else if n % 3 == 0 { "Fizz" }
  else { toString(n) }
}
```

A function that declares a result type returns the last expression of its body. An early exit is written as `if c { a } else { rest }`, or with `match` or `?`.

```whisker
effect fn shout(name String) String {
  print("shouting at", name)
  upper(name) + "!"
}
```

### Iteration

Whisker has no loops. `each` calls a function on each element of a list, and `range` makes the list of integers from a start up to, but not including, an end:

```whisker
each(range(0, 5), fn(i) { print(i) })     // 0, 1, 2, 3, 4
each(range(1, 6), fn(i) { print(i) })     // 1 to 5
each(["a", "b"], fn(w) { print(w) })      // each element
ws := ["a", "b"]
each(range(0, len(ws)), fn(i) { print(i, ws[i]) })   // index and element
d := {"a": 1}
each(keys(d), fn(k) { print(k, d[k]) })   // key and value
```

Repeating while a condition holds is a function that calls itself:

```whisker
effect fn countdown(n Int) {
  if n > 0 {
    print(n)
    countdown(n - 1)
  }
}

countdown(3)   // 3, 2, 1
```

### Pattern Matching

```whisker
size := fn(n) {
  match n {
    0 => "zero",
    1..9 => "small",
    _ if n < 0 => "negative",
    _ => "large"
  }
}
print(size(5), size(-3), size(42))   // small negative large
```

Every `match` must cover what it is given, or it does not compile: a sum type
needs an arm for every variant, a `Bool` needs `true` and `false`, and anything
else (an `Int`, a `String`, a value of no known type) needs a `_` arm. A list
needs list patterns that take every length between them, such as `[]` and
`[_, .._]`. A guarded arm covers nothing for certain. `whisker lint` reports an arm written
after the arms that already cover everything (`unreachable-arm`).

A tuple is written `(1, "a")` and has the type `(Int, String)`; it is taken apart in a binding, `(q, r) := divmod(17, 5)`, which takes only names, `_` and tuples of them, or by a pattern in `match`: `(Ok(x), Err(e)) => ...`. A `match` of a tuple has to cover every combination of its elements, and the error names the one that is missing, such as `(Err(_), Err(_))`. `partition(results)` splits a list of `Result`s into `(values, errors)`.

A list is taken apart by its length and elements. `[]` is the empty list,
`[a, b]` a list of exactly two, and `[a, ..rest]` a list of at least one whose
other elements `rest` is bound to; `.._` ignores them. The rest goes last, and
elements are any pattern:

```whisker
fn sum(xs List[Int], acc Int) Int {
  match xs {
    [] => acc,
    [x, ..rest] => sum(rest, acc + x)
  }
}
print(sum([1, 2, 3], 0))   // 6
```

An arm's body is an expression, or a block worth its last expression. A `{`
after `=>` opens a block, unless it starts a dict literal (`{}` or
`{ "key": ... }`):

```whisker
v := match found {
  Some(x) => {
    y := x + 1
    y * 2
  },
  None => 0
}
```

A `match` that ends a function is in tail position: a call an arm ends in to
the function itself is a loop, however many turns it takes.

A condition is a `Bool`: there is no truthiness, so `if n { ... }` for an `Int`
is an error, and the same goes for a guard and the operands of `!`, `&&` and
`||`. Write the comparison (`n != 0`).

### Error Handling

A function that can fail returns a `Result[T, E]`: `Ok(v)` when it succeeds and `Err(e)` when it does not. `e` is a `String`, or a type of your own. A function with nothing to give returns an `Option[T]`: `Some(v)` or `None`.

```whisker
fn divide(a Int, b Int) Result[Int, String] {
  if b == 0 {
    Err("division by zero")
  } else {
    Ok(a / b)
  }
}
```

`?` stops at the first failure; a `match` of a tuple, `match (a, b) { ... }`, looks at a fixed number of results; `partition(results)` looks at a list of results and gives `(values, errors)`, so no error is lost.

A call of a function that may fail is a value, and nothing happens until it is handled. `match` takes it apart and has to cover both variants, and `unwrapOr(r, fallback)` takes the value out or gives the fallback:

```whisker
print(unwrapOr(divide(10, 0), 0)) // 0
print(match divide(10, 0) { Ok(n) => toString(n), Err(why) => "no: " + why })
// no: division by zero
```

`x?` passes the failure on: the enclosing function gives it back to its caller, and at the top of a program it ends the program with exit status 1:

```whisker
fn twice(a Int, b Int) Result[Int, String] {
  h := divide(a, b)?
  Ok(h * 2)
}

print(unwrapOr(twice(8, 2), -1)) // 8
print(twice(8, 0)?) // nothing handles it, so the program ends with
// main.wsk:3:1: error: division by zero
```

`x ? f` turns the failure into the error the function gives: `f` is a function literal, a function name or a constructor. For an `Option`, which holds no error, `f` takes no arguments. The forms, by what the enclosing function returns:

| The function returns | Form | A failure gives |
|----------------------|------|-----------------|
| `Result[T, E]` | `r?` | `Err(e)`, as it is |
| `Result[T, E]` | `r ? f` | `Err(f(e))` |
| `Result[T, E]` | `o ? f` for an `Option` | `Err(f())` |
| `Option[T]` | `o?` | `None` |

```whisker
type ParseError struct {
  Empty
  BadDigit(ch String)
}

fn parse(s String) Result[Int, ParseError] {
  n := parseInt(s) ? fn() { BadDigit(s) }
  if s == "" { Err(Empty) } else { Ok(n) }
}

kind := match parse("x") {
  Ok(n) => 0,
  Err(BadDigit(c)) => 1,
  Err(Empty) => 2
}
print(kind) // 1
```

An error of a type of your own is taken apart by kind with `match`, which checks that every kind is handled. Reading text as a number (`parseInt`, `parseFloat`) gives an `Option`, and a Go function that returns an `error` gives a `Result[T, error]`: its `Err` is the Go error, read as its text, and `e == pkg.errX` compares it with a sentinel error by identity, as `errors.Is` does.

A mistake in the program itself is not an error: a division by zero, an index out of range, a builtin used wrongly. It is a defect, which nothing takes; the program ends with exit status 3 (see the [spec](spec.md#defects)).

### Lists and the Pipe

```whisker
nums := [1, 2, 3, 4]
total := nums
  |> filter(fn(x) { x % 2 == 0 })
  |> map(fn(x) { x * x })
  |> fold(0, fn(acc, x) { acc + x })
print(total)   // 20
```

### Decoders

A `Decoder[T]` reads a `Dynamic`, such as what `json.unmarshal(text, _)` gives
back, as a `T`. `asInt`, `asFloat`, `asString` and `asBool` are decoders (written
without parentheses); `asList`, `asDict`, `field` and `optionalField` build
decoders for lists, dicts and fields; `decodeMap` to `decodeMap8` combine them,
and `decode` applies one:

```whisker
type User struct { name String, age Int, email Option[String] }

user := decodeMap3(fn(n, a, e) { User(n, a, e) }, field("name", asString), field("age", asInt), optionalField("email", asString))

print(decode(user, {"name": "Tama", "age": 3}))     // Ok(User{name: Tama, age: 3, email: None})
print(decode(user, {"name": "Tama", "age": "x"}))   // Err(at .age: expected Int, found String)
```

`decodeAndThen`, `decodeSucceed`, `decodeFail` and `decodeOneOf` are the other
combinators. See [Decoders](stdlib.md#decoders) for all of them.

### Composition and Record Update

```whisker
incThenDouble := inc >> double      // fn(x) { double(inc(x)) }
doubleThenInc := inc << double      // fn(x) { inc(double(x)) }

u2 := { u | age: 21 }               // a copy of u with age replaced; u is unchanged
u3 := { u | age: u.age + 1, name: "mike" }
```

### Types

```whisker
type Nickname = String            // alias: the same type as string
type UserId Int                   // new type: distinct from int
id := UserId(42)
print(id.value)                   // 42
ids := map([1, 2], UserId)        // the constructor is a function, as a struct's is

type Point struct {
  x Int
  y Int
}
p := Point(3, 4)
print(p.x)                        // 3

type Shape struct {               // a sum type: one of the variants
  Circle(radius Float)
  Rect(w Float, h Float)
  Dot
}

type Level struct {               // variants that stand for values
  Debug = 0
  Info                            // 1
  Warn = 10
}
print(levelCode(Warn))            // 10
print(levelFrom(1))               // Some(Info); None when no variant has the value
```

### Generics

```whisker
fn id[T](x T) T { x }                           // T is inferred at each call
fn maxOf[T ordered](a T, b T) T { if a > b { a } else { b } }
fn same[T comparable](a T, b T) Bool { a == b }

type Option[T] struct {                         // a generic sum type
  Some(value T)
  None
}
type Pair[A, B] struct { first A, second B }
type Pred[T] = fn(T) Bool                       // a generic alias

fn mapOption[A, B](o Option[A], f fn(A) B) Option[B] {
  match o {
    Some(x) => Some(f(x)),
    None => None,
  }
}

print(mapOption(Some(1), fn(x) { x + 1 }))     // Some(2)
```

Type arguments are always inferred (`f[Int](x)` is not syntax). A type parameter
has no operators unless it is `comparable` (`==`, `!=`) or `ordered` (also `<`,
`>`, `<=`, `>=`; `Int` and `Float`). See the [spec](spec.md#generics).

### Prelude

`Option[T]` and `Result[T, E]` are declared for every program, as if it began
with these two types. A program that declares a type of the same name (or a
variant of one of the names `Some` `None` `Ok` `Err`) uses its own: the built-in
ones are held under names a program cannot write, so the two never meet.

```whisker
type Option[T] struct { Some(value T), None }
type Result[T, E] struct { Ok(value T), Err(error E) }

print(head([4, 5]))                       // Some(4)
print(unwrapOr(find([1, 3], fn(x) { x % 2 == 0 }), 0))   // 0
```

`head(list)` and `find(list, fn)` give an `Option`, and `unwrapOr(opt, default)`
takes the value out of one. `Result` is an ordinary sum that `match` takes apart,
and `?` passes an `Err` on. See the [spec](spec.md#prelude).

### No methods or interfaces

There are no methods and no interfaces: everything is a function that takes the
value as its first argument. `x.field` reads a field, and a field that holds a
function is called with a dot. A method declaration or an `interface` is a
compile error that says what to write:

```text
methods are gone: write a function that takes the value as its first argument, e.g. fn area(s Shape) Float, and call it as area(s) or s |> area
interfaces are gone: use a sum type for a closed set of cases, or pass the function itself (a parameter of type fn(T) R)
```

```whisker
type User struct { name String, age Int }

fn show(u User) String { u.name + " (age " + toString(u.age) + ")" }

print(show(User("Hoge", 3)))
print(User("Hoge", 3) |> show)

// A sum type for a closed set of cases.
type Shape struct { Circle(r Float), Rect(w Float, h Float) }
fn area(s Shape) Float { match s { Circle(r) => 3.14 * r * r, Rect(w, h) => w * h } }

// The function itself, when the behaviour is the caller's to choose.
fn describe(label fn(User) String, u User) String { label(u) }
print(describe(show, User("Hoge", 3)))
```

### Imports

```text
import "money"                    // money.wsk beside this file: money.addTax(5)
import tax "billing/tax-rules"    // billing/tax-rules.wsk, called tax
```

An imported file only declares, and everything its top level declares can be
reached. See [Importing another file](spec.md#importing-another-file).

```whisker
import go "strings"               // a Go package
import go "net/http"              // reached as http
import go yml "gopkg.in/yaml.v3"  // renamed
```

An import with no `@version` reads the version that the `go.mod` above the file
requires or replaces its module with, and the latest release where there is none.
An `@version` is what is read, or the program is refused: a build holds one
version of a module, and something else may require another. See [Versions and side
effects](spec.md#importing-a-go-package).

The compiler reads the types of the Go packages a program imports, and checks a
call against them: how many arguments, of which types, and what comes back has the
type Go gives it. A Go `uint`, `uint64` or `uintptr` is a `UInt` (a parameter takes a `UInt` and nothing else:
`strconv.formatUint(5u, 10)`). Go's `rune` is a `Rune`, not an `Int`:
`unicode.isUpper('A')`, and `runeToInt(c)` for the number. A field of a Go struct is read with a dot,
`parsed.host`; `parsed["host"]` is a compile error, and `whisker fmt` rewrites
it. See [Go packages](spec.md#importing-a-go-package).

A pure `fn` may call a Go function of the program's own module that Whisker
reads completely (strings, structs, slices, maps from strings, a `strings.Builder` or `bytes.Buffer` of its own, its own numbers and structs handed to helpers that write through the pointer, errors made with `errors.New`, numbers parsed and written with `strconv`, text formatted with `fmt.Sprintf` and `fmt.Fprintf` into such a buffer in simple verbs, methods, and loops that search or fold, one inside another too, with `break`, `continue` and labels, are read, as is a package variable that nothing in the module writes, declared with a value written out of constants (`var units = map[string]int{"kb": 1000}`; an exported one only where it holds no slice, map, pointer, interface, func or channel and no type with a pointer method), and so are `for cond { ... }`, `for { ... }` and loops with any other condition or step (`for i := n; i > 0; i -= 2`), which `verify` asks to end and supports outside any other loop: a measure that falls at each iteration is looked for (`b - a` for `a < b`, in the condition or in an `if` of the body, an integer it carries, the length of a slice it carries), and where none is shown to, `unknown` names the loop, `the loop of lib.Spin at lib/lib.go:33 ends`; what such a loop leaves on an input the solver does not know is proved from an invariant the program declares of it, `invariant lib.countPos at "lib/lib.go:5"` and a condition of the variables in scope there by their Go names on the line below, which is proved to hold before the loop and to be kept by an iteration (see [the specification](spec.md#an-invariant-of-a-go-loop)); floating
point, a range over a map and most calls outside the module are not, among other things),
a Go function of any module that is not read but is shown to do nothing but give a
result ([only run](spec.md#go-that-is-only-run): its contracts are tried on up to
10,000 generated inputs and reported as `not proved`, as are those over [Go that is read and hard to prove](spec.md#contracts-over-go-that-is-only-run) that z3 does not prove),
and most functions of `strings`, `unicode` and `unicode/utf8`;
a sentinel error of the module, `var ErrX = errors.New("…")` or `var ErrX = path.ErrBadPattern` and the like, is the `String`
`pkg.errX`, its message. `whisker verify` expands such a call into what the Go function
does, with Go's wrapping arithmetic, and names the Go file and line of a
counterexample. It also runs each Go function read, compiled, on 100 inputs
against what the proof takes it to do (`differs from Go: …` and the seed when
they do not agree, and the proof is `unknown`), and reports a counterexample
through Go only once a run of the function breaks on it (`confirmed by a run:
…`). See [Go functions that are pure](spec.md#go-functions-that-are-pure).

In a file with `import go`, `whisker fmt` calls the Go toolchain to read those
types. It does not go out to the network: it fetches no module, looks up no
checksum and downloads no toolchain, so the types of a module that is not in the Go module cache are not
read, and `parsed["host"]` is then left as written instead of becoming
`parsed.host` (build the program once and the module is in the cache). The
toolchain's own messages are not shown. `whisker fmt -w` writes the result to a
temporary file and renames it over the original, and leaves a file alone when
the formatted text is the same.

### Models of Go interfaces

```whisker
model counter.Counter for Tally   // Counter is Get() int and Add(n int) error
  get = tallyGet                  // fn(Tally) (Tally, Int)
  add = tallyAdd                  // fn(Tally, Int) (Tally, Result[Unit, error])

(after, r) := counter.bump(Tally(1), 2)  // pure when verify reads the Go of bump
```

A Go function that takes the interface is given the model's state in its place
and answers `(state afterwards, result)`; `run` and `test` call it with a Go value
that implements the interface with the functions. A struct that keeps the
interface in a field does not keep the state: its methods, and the functions
given it, take the state right after the struct and answer the same pair,
`(st, s) := svc.newService(shelf)`, then `(after, r) := s.owner(st, "a")`. A method not listed ends the
program if Go calls it. `error` is the type of a Go error, writable in a program
with a model. `verify` and `check` read the Go function against the model, and
each result that rests on it says `rests on model: ...`; it counts as proved,
though no implementation is checked against the model. A Go function that takes a
modeled interface is not compared with compiled Go on drawn inputs, as other Go
functions that are read are. `guard` reports a model added, removed or changed,
reading a file and its test file as they were at each revision. `export lean`
skips what uses a model. See
[A model of a Go interface](spec.md#a-model-of-a-go-interface).

### Contracts

A named function may say what it needs (`requires`) and what it
promises (`ensures`) between its signature and its body. Inside an `ensures`,
`result` is the value returned. Every clause is checked each time the function
runs. A clause that does not hold is a *defect*, not an error: nothing
takes it, and the program stops with a report and exit status 3:

```whisker
fn abs(x Int) Int
  requires x > -9223372036854775807
  ensures result >= 0
{
  if x < 0 { -x } else { x }
}
```

```text
main.wsk:20:7: contract violated: clamp requires lo <= hi
  lo = 5
  hi = 2
```

The report names the `kind` (`requires` or `ensures`), the `function`, the
`clause`, the `values` of the names in it, and the `position` of whoever is
answerable: the call for a `requires`, the function for an `ensures`. A
condition that depends on input from outside is not a contract: check it and give an `Err`
where it comes in, and guard what is inside with the contract. A test
looks at a violation with `assertViolates(fn() { ... })`, which passes when the
call breaks a contract and returns the report.

A struct takes `requires` clauses too, over its fields, after its body. They
hold of every value of the type: each call of the constructor, the constructor
used as a function, and each record update checks them. A value that is read or
passed on is not checked again.

```whisker
type Range struct { lo Int, hi Int }
  requires lo <= hi

r := Range(1, 2)
print({ r | lo: 3 })     // contract violated: Range requires lo <= hi
```

A sum type, a new type and an alias take no clauses, and a type takes no
`ensures`. A clause may not make a value of its own type. `whisker verify`
proves that what pure functions make meets the clauses, and reports a line for
each such type (see the [specification](spec.md#types-with-clauses)); what
effect functions, tests and the top level make is checked when it runs, not
proved, and a generic function that makes one leaves the type unknown. A generic
type that no verified function uses is reported as skipped.
`whisker export lean` and `whisker prove` do not read a type's clauses yet, and
skip a function that takes or makes such a value.

A clause may name the requirement it stands for with a string and a colon
before it: `ensures "PASSWORD-2": result`. The ID is used wherever the clause
is named: `whisker export lean` names the clause's theorem after it
(`PASSWORD_2`, each character Lean does not take in a name written `_`, and
`req_` in front of one that starts with a digit or `_`) with the ID at the
start of the comment above it, so reordering clauses does not rename it, and declares it
`protected`, so an ID such as `Int` hides no name of Lean's; `whisker verify`
reports `breaks: PASSWORD-2 (ensures result)`; and `whisker guard` reads an ID that
changed on a clause that did not as information. An empty ID is a syntax
error, and two clauses in a file with the same ID, or with IDs that become the
same theorem name (`PASSWORD-2` and `PASSWORD_2`), are an error that names both
(see the [specification](spec.md#requirement-ids)). A clause with no ID is
named by its position, `f_ensures_1`.

`whisker test` tries the contract of each pure function in the file under test on
generated inputs, and `whisker verify` proves it with z3, and tries one it does
not prove the same way (`-no-try` leaves that out). The inputs are made to
satisfy the `requires` where it can be read: a bound on one parameter (`n >= 0`,
`len(xs) > 5`) narrows what is generated for it, an order between two
(`lo <= hi`) puts them in order, and with z3 on the `PATH` the inputs z3 finds
to satisfy it are run first (`PASS: contract of f (100 cases, 10 from z3)`).
One that still breaks it is dropped, and a contract whose `requires` drops 90%
or more of them is `SKIP`, naming the clause that dropped the most. `whisker export lean`
writes the pure functions as Lean definitions and each `ensures` as a theorem
with `sorry` for its proof, to be proved there (see the
[specification](spec.md#contracts)), and above each theorem a comment that
says it in English, read off the same clauses: `-- requirement ID: PASSWORD-2: For every s
such that allUsable(s), and len(s) is less than 12 or greater than 64:
password2(s) returns without stopping, and its result is true.` Each operator
and a `match` have one form, listed in the
[specification](spec.md#contracts-in-english); a call, a literal and anything
else is written as the program writes it. A pure Go function of your own module that
one of them calls is written as well, named as Go names it (`lib.Clamp`) and of
Go's own integer widths, so that it wraps around as Go's does. An `Int` is
Lean's `Int` and a `UInt` a `Nat`, each kept in its 64-bit range: a theorem
assumes each parameter is in it, and `/` and `%` truncate toward zero as Go's do
(`Int.tdiv`, `Int.tmod`). A `String`, Whisker's or Go's, is its bytes,
`Whisker.Bytes` (`List UInt8`), not Lean's `String`, which holds only valid
UTF-8: a theorem about every string covers those that are not valid UTF-8 too,
and assumes each string parameter is shorter than 2^63 bytes, as a Go string
is, and each list shorter than 2^63 elements, as a Go slice is (2^31 where a Go `len` in the module gives a 32-bit `int`).
A theorem that reaches Go code with a loop or a `make` assumes lengths below 2^47, which no process has 128 TiB to pass; a proof file
of such a theorem written by an older version is written again with `whisker prove -o`. A literal is the list of its UTF-8 bytes, and `len("é")` is `2`.
`len`, `map`, `parMap`, `filter` and `fold` of a list are `List.length`, `List.map`, `List.filter` and
`List.foldl` (`List.mapM`, `List.filterM` and `List.foldlM` where the function handed to them can stop),
a lambda a `fun` of the types the checker gave its parameters, `toBytes(s)` the bytes of `s` as `Int`s,
and `xs[i]` the element at `i`, with `.error .index` where `i` is out of range (`i` is an `Int`: the
checker refuses a `UInt` one); `toRunes`, `runesToString`, `runeToInt` and `intToRune` are the library's
`utf8.runes`, `utf8.encodeRunes`, `Int32.toInt` and `rt.IntToRune`. The builtins of strings (`upper`,
`split`, `slice` and the rest, see `export lean` under [Command Line](#command-line)), `parseInt`, `toUInt`,
`toInt`, `toString` of an `Int`, a `UInt`, a `Bool`, a `String` or a `Rune`, and `get`, `put` and `remove`
are written too. Any other builtin is not written yet, and a function that calls one is skipped, with the
builtin named. A struct
of the program is a Lean `structure`, a sum type an `inductive` (`inductive Verdict where | Allow | Ask | Deny`),
a new type a `structure` of one field, `value`, `Option[T]` Lean's `Option T` and `Result[T, E]` an `inductive`
of the file's with `Ok` and `Err`; each derives `DecidableEq` (one that holds a `Dict` does not), so `==` compares field by field, and a theorem
assumes each `Int` and `String` in their fields is in its range. A type that contains itself, or holds a
`Float` or a function, is not written yet. A `Rune` is Lean's `Int32`, any `int32`. A `Dict[V]` is `Whisker.Dict V` of Whisker's Lean
library, with `get`, `put`, `remove`, `d[k]` (`.error .index` where the key is not there) and literals
written; a comparison of dicts, `len` and `keys` of one, a `Dict` that goes to Go or comes from it, and an
expression whose type the checker does not know where Lean needs it (`d[k]` handed to a builtin) skip
the function, with the reason. A function
that can stop (a division by what may be `0`, an overflow, an index out of
range, an `Int` that does not fit the Go integer it is handed to, a Go `panic` or nil pointer, a call of
one that can, a call of a function with a `requires`) gives `Except Whisker.Defect T` (the defects and `Whisker.Bytes` are declared by Whisker's
Lean library, which the file imports: see below), with `.error .divByZero`,
`.error .overflow` and the like where it stops, and its theorem states that it
gives `.ok`: a proof of it shows that the function does not stop on any input
its `requires` allows. A call of a function with a `requires` checks it first and
gives `.error .contract` where it does not hold, so `fn f(n Int) Int { g(n) }`
is proved only when every input `f` takes is one `g` allows. A theorem that
rests on the `ensures` of a function called is written only where that
function's theorems are. A Go loop that `verify` reads is a definition of its own
(`lib.F.loop1`), recursive on its index and then carrying its termination proof, so
`prove` asks for none (a loop whose body always returns is not recursive and needs
none): a search gives what its body returns, a fold the
variables it assigns, and a loop inside a loop is a definition of its own too
(`lib.F.loop2`); a `continue` is the call for the next index, and a `break` the
loop's end (`none` of a search, the variables of a fold). A range over the runes of a string is a range over `utf8.runes`, and `WriteRune` appends `utf8.encode`. A loop with only a condition, or none, is a definition that takes what its body reads and the variables it carries, and calls itself with what an iteration leaves in them (`lib.Halve.loop1 n c`); it is written with no termination proof, which `prove` asks for (`### termination lib.Halve.loop1`), as Lean must be shown that it ends on every input. A loop with only a condition that holds a loop or is inside one, and a call in a loop of the function the loop is in, directly or through others, give definitions of `Whisker.Run`, which may not end (`none`) and need no termination proof (`partial_fixpoint`); what calls one is a `Run` too, and its theorem states `Run.Ends`, that it returns (see [the specification](spec.md#prove)). Go's `s[i]` of a string is its byte, a `UInt8`, and
`s[i:j]` its bytes, with `.error .index` out of range. A Go slice or array is a `List` (`xs.set i v` for
`xs[i] = v`, `xs ++ [a]` for `append`), and a `map[string]T` an `Option` of its entries sorted by key, so two
maps with the same entries are equal; writing to a nil map gives `.error .nil`. A Go function of several
results gives their product, and an `error` is `Whisker.GoError`, an `inductive` of `nil` and the module's
sentinel errors it can return (`password.ErrInvalidLength`), which `==` compares; a Whisker call of a value
and an error is the `Result` the bridge makes, `Ok` where the error is `nil` and `Err` of it otherwise, and of an
error alone `Ok ()` (`Ok` of the receiver for a method) where it is `nil`. A
method of a struct of the module takes its receiver first, named as Go names it (`password.Password.String`).
A function marked `effect` is reported on standard error as
`skipped: f (has side effects)`, along with
any pure function that cannot be written, in the order they appear in the file; none
of them changes the exit status.

### Go packages

`whisker export go order-rules.wsk -o internal/rules` writes the file as a Go
package in `internal/rules`, for the Go module that directory is in to import
(`example.com/shop/internal/rules`). It is `package orderrules`, the file's
name lower-cased with what is not a letter or a digit left out, unless
`-package rules` names it. The module requires `github.com/135yshr/whisker` at
the version of the `whisker` that wrote the package, whose runtime
(`runtime/rt`) it imports. The package is written from the file `verify` and
`prove` prove, so what was proved is what the service calls.

Every file `export lean` writes imports Whisker's Lean library (`import Whisker`), a Lean package of
Lean's core only, under `lean/` in Whisker's source and built into `whisker`. It declares the defects and
the bytes, and holds lemmas and the tactic `whisker` for the proofs: `whisker [clamp, lib.Clamp]` closes
the theorem about the `Int32` arithmetic of a clamp written in Go, and `whisker_norm` only rewrites (see
the [specification](spec.md#whiskers-lean-library)). Its module `Whisker.Std` holds the models of Go's
`strings`, `unicode` and `unicode/utf8`, which a file that calls one imports too. `prove` builds the library with your Lean, the first
time, in your cache folder (`whisker/lean`), one folder for each version of Whisker and each Lean, with no
network, and puts it on Lean's path. It supports Lean 4.37.1 up to, but not including, 4.38.0: with a
Lean outside that range, `prove` and `prove -check` exit 1 and name the range. `whisker lean path`
builds it the same way and prints its folder alone, so that `LEAN_PATH=$(whisker lean path) lean out.lean`
elaborates an exported file. A file in another
namespace, or one that declares a name of the library, declares the defects and the bytes itself, and
leaves out a function that calls a model.

Every pure top-level function is exported with its first letter upper-cased
(`checkPassword` is `CheckPassword`); an `effect fn` is not, and is reported as
`skipped: f (has side effects, ...)`. The file is type-checked with purity
checked strictly (contracts are verified by `whisker check`, not here), so a function that cannot be shown to
have no side effects (it calls a method of a Go value, or a value whose type is
not known) is an error until it is declared `effect fn`, and is then skipped. Nor is a generic function, reported as
`skipped: pick (is generic, ...)` without failing the command; it stays in the
package, so an exported function that calls it works. Top-level bindings run
once, in `func init`, in the order of the file, and one whose value has side
effects (it calls an `effect fn`, say) fails the command, naming the binding;
every other top-level statement (a `print`) and every test, property, fuzz
target or example is left out and reported as skipped. A function named as Go
predeclares (`make`, `panic`, `any`) or `fmt` is renamed inside the package and
exported as usual (`Make`); a type named `rt`, `fmt` or as Go predeclares is
renamed too (`type rt struct` is `rt_kw_rt`). A `-package` name the go command would not build
as `<name>.go` (`_x`, `rules_test`, `rules_windows`) is refused, and so is `init`, which Go
cannot import unless the import renames it. Values cross
as the bridge of `import go` converts them: `Int` is `int64`, `UInt` `uint64`,
`Float` `float64`, `String` `string`, `Bool` `bool`, `Rune` `rune`, `List[T]`
`[]T`, `Dict[V]` `map[string]V`. `Unit` is written as Go writes it: a function
that returns `Unit` returns nothing, a `Result[Unit, E]` is just `error`, and a
`Unit` inside a struct, a tuple or a list (or a parameter) is `struct{}`.
Generated in the package:

```go
type Order struct{ Total int64 }            // type Order struct { total Int }
type UserId int64                           // type UserId Int
type Shape interface{ isShape() }           // type Shape struct { Circle(radius Float), Dot }
type Circle struct{ Radius float64 }        // a variant: Shape's only values are its variants
type Tuple2[T0 any, T1 any] struct{ V0 T0; V1 T1 } // (A, B), up to Tuple8
type Option[T any] interface{ isOption(T) } // Some[T]{Value} or None[T]{}
```

A `Result[T, E]` returned by an exported function is `(T, error)`: an `Err(e)`
is an `*Error[E]` holding `e`. `var e *rules.Error[E]; errors.As(err, &e)`
reads it for any `E`, and `e.Value` is `e`. When `E` is a sum type (a Go
interface), `errors.As(err, &pe)` with `var pe PasswordError` also gives `e`
back; for a `String`, a record or a variant's struct, Go's `errors.As` takes
only the `*Error[E]` form. A defect (a broken contract, an overflow, a
division by zero) panics with a `*rt.Defect`, whose `Error()` is the report the
program would print; a broken `requires`, and a value Go handed in that is
none of a sum's variants, name the line of Go that made the call. A function
that takes or gives what Go cannot be handed (a function, a `Dynamic`, a value
held from Go) fails the command, which names the function and the type, and
nothing is written.

### Tests

A file named `foo_test.wsk` is run by `whisker test`, with `foo.wsk` read
alongside it. A test is a value: `test(name, body)` makes one and
`describe(name, tests)` groups a list of them, and every test bound at the top
level is run, in order. In a name written as a literal, `{x}` is the value of
`x`. `exampleXxx` functions compare what they print with the `// Output:`
comment at their end. The names that start with `test`, `prop`, `fuzz` or
`example` and a capital or a digit are kept for these in every file, and count as
having side effects, so a pure helper needs another name. Functions named `propXxx` are properties: `whisker test`
runs each on 100 generated inputs (`-prop-count <n>`; `-seed <n>` fixes the
inputs) and shrinks a failing input. Their parameters need type annotations:
`Int`, `UInt`, `Rune`, `Float`, `Bool`, `String`, `Unit`, `List`, `Dict[V]`,
`Option`, `Result`, a tuple, or a record or sum type the program declares made
of these. `whisker verify` proves a property for every input, where it can (see
the spec, "Proving properties"). A record is generated field by field and a sum a variant, then its
values, `None` and the variants that do not hold the type itself first; a
failing input is written as the program writes it, `o = Order(0, [])`. The same
types are generated to try the contract of a function in the file under test,
and a function whose parameters cannot be generated is reported as `SKIP:
contract of f - cannot generate a value of type ...`. A function named
`testXxx`, in a test file or in the file it tests, is a compile error under
`whisker test`.

```whisker
adds := test("1 と 2 を足すと 3", fn() {
  assertEq(add(1, 2), 3)
})

doubles := describe("double", map([(1, 2), (5, 10)], fn(c) {
  (n, want) := c
  test("{n} を 2 倍すると {want}", fn() {
    assertEq(double(n), want)
  })
}))

fn exampleHello() {
  print("Hello!")
  // Output:
  // Hello!
}
```

## Compile Errors

A program that does not parse or type check is reported with where, why and the line itself:

```
main.wsk:1:11: error: and is written &&
    1 | x := true and false
      |           ^
```

The first line of each error is `file:line:column: error: message`, and the lines below it that show the source are indented. Only the first 20 errors are written; the rest are counted.

After a mistake the parser cannot read past, it gives up that statement, so one mistake is one error; mistakes in other statements are still said. Where the mistake is a way of writing something in another language (`func`, `=>` outside a `match`, `and`, `->`, `x += 1`, a `type` with fields and no `struct`), or a name the program never defined (`length`, `toStr`, a misspelling), the message says what to write.

## Command Line

| Command | Meaning |
|---------|---------|
| `whisker run <file.wsk> [args...]` | Run a program |
| `whisker build <file.wsk> [-o name]` | Build a binary |
| `whisker transpile <file.wsk>` | Show the generated Go |
| `whisker test [flags] [files/patterns...]` | Run `_test.wsk` files; with none named, those of the current directory. `-seed <n>` and `-prop-count <n>` set the inputs of properties, `-fuzz` runs the fuzz tests (`-fuzztime <duration>`, default `10s`), `-mutate` runs mutation tests, `-cover` reports statement coverage and `-coverprofile=<file>` writes it to a file |
| `whisker fmt [-w] <files...>` | Format source |
| `whisker lint [files/patterns...]` | Static analysis |
| `whisker verify [-strict] [-steps n] [-timeout d] [-seed n] [-no-try] [files/patterns...]` | Prove the contracts of pure functions, and the `propXxx` properties (those of `foo_test.wsk` with `foo.wsk`), with z3. z3 gives up on a question after `-steps` steps of its own (default `50M` on integers and `Bool`s alone, and `25M` on the rest; `12M` for a contract over [newly read Go or a converting builtin](spec.md#how-much-z3-is-given)), so the answer does not depend on how busy the machine is; one stopped before that, after `-timeout` (default `30m`), leaves the function `undecided` (see [the specification](spec.md#how-much-z3-is-given)). A run of the program is ended by [steps](spec.md#how-much-a-run-is-given) too. A branch of an `if`, or an arm of a `match` with a guard, that no input meeting the `requires` reaches is named (`unreachable: a.wsk:3: else if x > 20 (no input reaches it)`); with `-strict` it makes the exit status 1. Arms without a guard, and the branches of a function written inside another, are not asked about; see [the specification](spec.md#branches-no-input-reaches). A file with `import go` also needs the Go toolchain: its Go packages are read, and the command fails when they cannot be. It fetches and compiles those packages as a build does. A call of a Go function of the module that is read completely is expanded into what it does, and the report lists the Go functions read (`reads Go: calc.Max (calc/calc.go:4)`). Each such Go function is run compiled on 100 inputs (`WHISKER_PROP_COUNT`), drawn from `-seed` or `WHISKER_PROP_SEED` (seed 1 when neither is given, so that each run tries the same), and compared with its model (a function that takes a [modeled interface](#models-of-go-interfaces) is not compared so); a counterexample through Go is reported only when a run in Go breaks on it |
| `whisker guard -since <rev> [-steps n] [-timeout d] [files/patterns...]` | Report declarations loosened since a git revision (a contract clause, of a function or of a type, a property or an assertion of one, an invariant of a Go loop, removed or changed, a `requires` added to a contract, something these use changed, or a model of a Go interface added, removed or changed), Go the proofs read that is no longer pure or depends on a new Go package, and a proof file removed (`foo.lean` beside `foo.wsk`) while its file still has a contract |
| `whisker check [-since <rev>] [-steps n] [-timeout d] [-no-try] [-no-lean] [-allow-empty] [files/patterns...]` | Run `verify -strict`, `guard` with `-since`, and `prove -check foo.lean foo.wsk` for each file with a proof file beside it: the CI gate. A contract over Go that is [only run](spec.md#go-that-is-only-run) passes when it was [tried on enough generated inputs](spec.md#contracts-over-go-that-is-only-run) and none breaks it: it is named as `not proved`, and the last line counts such contracts. With `-since`, each theorem that reads a definition changed since the revision is named (`foo.lean: clamp_ensures_1 reads Go lib.Clamp, which changed since HEAD~1`). A proof file with no Lean on the `PATH` fails, unless `-no-lean` skips the Lean proofs. `-no-try` is handed to `verify`. `-allow-empty` passes when there are no files. It says on its error stream which [Go modules it read](spec.md#go-modules-read), at which version and from where |
| `whisker suggest [-write file.wsk] [-code] [-seed n] [-prop-count n] <package> [function...]` | Write candidate contracts for the exported functions of a Go package and try each on generated inputs (10,000, or `-prop-count`): see [Candidate contracts for a Go library](guardrails.md#candidate-contracts-for-a-go-library). Nothing is proved, and z3 is not needed. As `check` does, it says on its error stream which [Go modules it read](spec.md#go-modules-read) |
| `whisker compare [-seed n] [-prop-count n] [-show n] [-timeout d] <package> <old> <new> [function...]` | Run the exported functions of two versions of a Go package's module on the same inputs (10,000 each, or `-prop-count`; no further function once `-timeout` has passed, 10 minutes where none is given) and show where the results differ: see [Before upgrading a dependency](guardrails.md#before-upgrading-a-dependency). No contract or z3 is needed, and it proves nothing. The exit status is 0 when no difference was found, 1 when some function differs, and 2 when nothing could be compared, or no difference was found and one version alone did not finish some call |
| `whisker export lean <file> [-o out.lean]` | Write pure functions and their contracts as Lean 4, and each property as a theorem that no input fails it (`export lean foo_test.wsk` reads `foo.wsk` with it; see the spec, "Proving properties"). The definitions of a file it imports are written too, and its theorems by the export of that file. An `if` with an `else` that gives a value (bound, in a `match` arm, an operand, an argument) is Lean's `if`; a branch, and an arm of a `match` that is a block, may bind names before its value, and one with another statement there skips its function, as a `?` does. A call of a function of `strings`, `unicode` or `unicode/utf8` that `verify` models, and each builtin of strings (`upper`, `split`, `join`, `replace`, `indexOf`, `slice`, `pad`, ...), is a call of a Lean model of what Go or the runtime runs, in Whisker's Lean library, which the file then imports (`import Whisker.Std`), with the lemmas it can be proved with (`strings.Join_Split` proves `join(split(s, sep), sep) == s`); a call of `regexp`, `encoding/json` or `time` skips its function |
| `whisker export go <file> -o <dir> [-package name]` | Write the file as a Go package in `<dir>` for a Go module to import: each pure function exported with its first letter upper-cased, an `effect fn` or a generic function reported as skipped (see [Go packages](#go-packages)) |
| `whisker prove <file> [-o out.lean] [-ai command] [-lean path] [-tries n] [-seed n] [-no-try]` | Export as Lean 4 and have an AI (by default `claude -p`) fill in each `sorry`, retrying with what Lean said; each theorem is reported on a line of its own (`proved: password1_ensures_1`, or `failed: password2_ensures_1 (after 5 tries)` with what Lean said of it last). A proof is taken only when Lean takes it, with no `sorry` and no axiom outside Lean's own; the proofs Lean takes are kept when others are not, and the tries after ask only for the others. When the tries run out, or a theorem is refused, with some theorems proved, the file (or `-o`) is written with those proofs, a `sorry` for each other and a first line that says it is incomplete, and the exit status is 1. Before the AI is asked, each definition is evaluated in Lean and run compiled in Go on 100 inputs (`WHISKER_PROP_COUNT`), drawn from `-seed` or `WHISKER_PROP_SEED`, or from seed 1 (two Dicts are compared by what each key holds, in the order of the keys); where the two differ, or Lean does not evaluate an input within 5 minutes, nothing is asked, the exit status is 1, and the smallest such input is reported (`differs from Go: lib.Clamp (lib/clamp.go:4) on x = 11: Go returns 110, Lean returns 11 (seed 5)`). Left out, each named with why, are: a Whisker function that takes or gives a value of a Go type, or the empty value of a Go function that gives only an `error`; a Go function that takes or gives an `error`, or a value that holds one, or that gives no result or several; and a definition of a type made of more than 1000 types. A property is a theorem too (see `export lean`), and is left to the AI and Lean. Then each function the theorem of an `ensures` is about is verified as `verify` does, and a theorem whose function has a counterexample a run confirms, breaking what the theorem states, is not asked for: it is reported `refused: SIGN_1 (counterexample)` with the counterexample in `verify`'s words, and the exit status is 1; a theorem the AI does not prove says what was found of its function (`tried: 100 generated inputs did not break it, seed 42`). With no z3 the contracts are tried on generated inputs alone, and a note says so; `-no-try` looks for no counterexample. When a Go file of the module changes while it compares or looks, `prove` stops and says so. The file written marks each proof (`-- whisker: proof <theorem> sha256:<statement hash>` … `-- whisker: end`); when the file of `-o` is there, the proofs in it that Lean still takes are kept, and the AI is asked only for the others. To compare, and to look for a counterexample, it builds and runs the program as `verify` does, with your permissions and not in a sandbox, so run it only on a file and in a checkout you trust |
| `whisker prove -check <proofs.lean> <file> [-lean path] [-seed n]` | Check the proofs of a file `prove` wrote, with no AI (Whisker's Lean library is built and put on Lean's path as for `prove`, and a Lean outside 4.37.1 up to 4.38.0 exits 1): the statements and definitions are written from the source, only the marked proofs, termination proofs and lemmas are taken from the file, the model is compared with Go first, and Lean must take every proof. Exits 1 when a theorem's statement changed since the file was written, when a marker is out of place, when a proof breaks the rules an AI's answer is held to, or when Lean refuses a proof (named with what Lean said). Like `prove`, it builds and runs the program to compare, with your permissions and not in a sandbox |
| `whisker lean path [-lean path]` | Build Whisker's Lean library with your Lean, when it is not built yet (as `prove` does), and print the folder Lean finds it in, on standard output and nothing else, for `LEAN_PATH=$(whisker lean path) lean out.lean`. Notes go to standard error. With no `lean` on the `PATH`, or a Lean outside 4.37.1 up to 4.38.0, it exits 1 and names the supported range |
| `whisker version` | Version |
| `whisker <file.wsk>` | Same as `whisker run` |
| `whisker help [command]` | Help for a command |

`--verbose` (`-v`), before the command or the file, turns on debug logging.
