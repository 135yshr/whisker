# Whisker Language Specification

This document defines the syntax and semantics of the Whisker programming
language.

Whisker is a small, gradually typed language that reads like Go: a handful of
reserved words, `fn` for every function, `type` for every type declaration,
and no semicolons. Source files use the `.wsk` extension and are encoded in
UTF-8. The `whisker` command transpiles a program to Go and builds it into a
native binary with the Go toolchain; `whisker run` builds and runs it in one
step.

A call that can fail gives a value that holds either its result or the failure,
and the program handles it where it is used with `?` or `match` (see [Error
Model](#error-model)). A failure that nothing handles ends the program with a
message such as `error: NotFound("/no/such/file")`.

## Notation

This specification uses Extended Backus-Naur Form (EBNF):

```ebnf
Production  = name "=" Expression "." .
Expression  = Term { "|" Term } .
Term        = Factor { Factor } .
Factor      = name | literal | "(" Expression ")" | "[" Expression "]" | "{" Expression "}" .
```

- `[ ... ]` denotes optional (0 or 1).
- `{ ... }` denotes repetition (0 or more).
- `" ... "` denotes terminal symbols.

## Source Code Representation

Source code is UTF-8 encoded text in `.wsk` files. Newlines terminate
statements; semicolons are not used. A line that begins with `|>` continues the
expression on the line above (see [Pipe Expression](#pipe-expression)). Line
breaks inside parentheses are skipped: in a tuple, in grouping, in the arguments
of a call and on the left of a binding (`(\n  a,\n  b\n) := p`). The
compiler reads one `.wsk` file at a time.

A line may end with a line feed or with a carriage return and a line feed, and
the two read the same: a string that runs over two lines holds a line feed
alone. A carriage return in a string is written `\r`.

## Lexical Elements

### Comments

```ebnf
LineComment  = "//" { any_char } newline .
BlockComment = "/*" { any_char } "*/" .
```

A line comment starts with `//` and runs to the end of the line. A block
comment starts with `/*`, ends with the first `*/`, and may span lines. Block
comments do not nest. Comments are treated as whitespace.

`#` is not a comment in Whisker.

### Reserved Words

Eleven words are reserved, and none of them can be used as a name. Seven are keywords:

```ebnf
keyword = "let" | "fn"    | "if"       | "else"   | "match"
        | "type" | "import" .
```

`for`, `break`, `continue` and `return` are reserved too, but only so that the compiler can refuse them: a loop is a compile error that names `map`, `filter`, `fold`, `each` and recursion instead, and `return` (removed; see [Returning a Value](#returning-a-value)) is one that says a function gives the value of its last expression and names `if`/`else`, `match` and `whisker fmt`.

`x := 1` binds `x`; `match := 1` is a syntax error. `let` is reserved but begins
nothing: it was once how a binding was written, and it is kept only so that
`let x = 1` can be refused with a pointer to `x := 1`. It cannot be a name
either, so `let := 1` and `fn let()` are errors too.

### Contextual Keywords

These words have a meaning in one position only, and are ordinary names
everywhere else:

| Word | Where it means something | Meaning |
|------|--------------------------|---------|
| `struct` | after `type Name` | a struct (or sum) type |
| `interface` | after `type Name` | retired: an error that says what to write instead |
| `effect` | before `fn` (and in a function type or lambda) | a function with side effects |
| `requires`, `ensures` | after a function's signature, before its body | a precondition, a postcondition |
| `requires` | after a struct's body | a clause every value of the type meets ([Clauses of a type](#clauses-of-a-type)) |
| `result` | inside an `ensures` clause | the value the function returns |
| `go` | directly after `import` | the path names a Go package |
| `model`, `for` (`for` is a [reserved word](#reserved-words)) | at the start of a line of the top level, `model pkg.Iface for State` | a [model of a Go interface](#a-model-of-a-go-interface) |
| `invariant`, `at` | at the start of a line of the top level, `invariant pkg.fn at "file:line"` | an [invariant of a Go loop](#an-invariant-of-a-go-loop) |
| `comparable`, `ordered` | after a type parameter's name, in `[T ...]` | a [constraint](#generics) on the type parameter |

`struct := 2`, `effect := 3`, `requires := 4`, `go := 5`, `invariant := 6` and `model := 7` are valid bindings.

### Predeclared Identifiers

These names are bound before the program starts. They are not reserved: a
program may bind any of them again, and the new binding hides the predeclared
one for the rest of its scope.

| Kind | Names |
|------|-------|
| Constants | `true` `false` |
| Functions | `print` `map` `filter` `fold` and the other [built-in functions](#built-in-functions) |
| Types | `Int` `UInt` `Rune` `Float` `Bool` `String` `Unit` `List` `Dict` `Dynamic` `Decoder` `Option` `Result` |
| Constructors | `Some` `None` `Ok` `Err` (the variants of `Option` and `Result`, see [Prelude](#prelude)) |

```whisker
print := 1      // valid: print is now an int in this scope
true := 0       // valid, though unwise
```

### Identifiers

```ebnf
identifier = letter { letter | digit } .
letter     = "a" ... "z" | "A" ... "Z" | "_" .
digit      = "0" ... "9" .
```

Identifiers name bindings, functions, types, fields. The names of functions,
bindings, parameters and fields are `camelCase`: one with an underscore or a
capital first letter is a compile error that says what to write (`user_name is
not a name Whisker accepts for a binding: ... so write userName`). By
convention, types and constructors use `PascalCase`. `_` alone is not a name: it
[discards a value](#expression-statement).

### Integer Literals

```ebnf
int_lit   = decimal | hex .
decimal   = digit { digit } .
hex       = "0" ( "x" | "X" ) hex_digit { hex_digit } .
hex_digit = digit | "a" ... "f" | "A" ... "F" .
```

An integer literal is a sequence of decimal digits, or `0x` and a sequence of
hexadecimal digits: `126`, `0x7e`. Its value is exact; the type is always `Int`
(see [Integers](#integers)). A literal larger than `9223372036854775807`
(`0x7fffffffffffffff`), the largest `Int`, is a compile error.

The `x` and the digits `a` to `f` may be written in either case: `0x7e`, `0X7E`
and `0x7E` are the same number, and `whisker fmt` keeps the spelling as written.
A number is printed in decimal however it was written: `print(0x7e)` prints `126`.
A hexadecimal literal ends where the word does, so `0x` with no digits, or with
a letter that is not one (`0xg`, `0x1z`), is a compile error that says so. There
is no `_` between digits, in either kind. A `0` that begins a decimal literal is
a digit like any other: `0755` is seven hundred and fifty-five, not an octal
number. There are no octal or binary literals.

### Unsigned Integer Literals

```ebnf
uint_lit = int_lit "u" .
```

An integer literal followed by `u` is a `UInt` (see [Integers](#integers)):
`0u`, `1024u`, `0xffu`, `18446744073709551615u`. A literal larger than
`18446744073709551615` (`0xffffffffffffffff`) is a compile error. There is no
negative one: `-1u` is a compile error, since an unsigned number has no
negative.

### Float Literals

```ebnf
float_lit = digit { digit } "." digit { digit } .
```

A float literal has a decimal point with digits on both sides, and is a 64-bit
IEEE 754 number.

### String Literals

```ebnf
string_lit = '"' { char | escape } '"' .
escape     = "\" ( '"' | "\" | "n" | "t" | "r" ) .
```

### Rune Literals

```ebnf
rune_lit    = "'" ( char | rune_escape ) "'" .
rune_escape = "\" ( "'" | "\" | "n" | "t" | "r" ) | "\u{" hex_digit { hex_digit } "}" .
```

A rune literal is one Unicode code point between single quotes, and its type is
`Rune` (see [Runes](#runes)): `'a'`, `'あ'`, `'\n'`, `'\u{3042}'`. A character
is written as itself; the escapes are `\n`, `\t`, `\r`, `\\`, `\'` and
`\u{...}` with the code point in hex, one to eight hex digits. A literal with no code point or with more than one,
a surrogate (`'\u{D800}'` to `'\u{DFFF}'`) or a value above `0x10FFFF` is a
compile error. `"` needs no escape in a rune literal, and `'` needs none in a
string.

### Operators and Delimiters

```text
Operators:
  +    -    *    /    %
  :=   =    ==   !=   <    >    <=   >=
  &&   ||   !
  |>   >>   <<   .    ..   =>   ?

Delimiters:
  (    )    {    }    [    ]    ,    :    |
```

`|` is written in two places: between a function's result type and the error
type it may fail with (see [Result Types](#result-types)), and after the value
of a [record update](#record-update), `{ u | age: 21 }`. In an expression a `|`
can only be the second.

`:=` binds a name (see [Binding](#binding)). `=` is written in a type
declaration (`type Pred = fn(Int) Bool`) and nowhere else; it is kept free for
a future assignment.

Operator precedence, from loosest to tightest:

| Precedence | Operators |
|------------|-----------|
| 1 | `\|\|` |
| 2 | `&&` |
| 3 | `==` `!=` |
| 4 | `<` `>` `<=` `>=` |
| 5 | `>>` `<<` |
| 6 | `\|>` |
| 7 | `+` `-` |
| 8 | `*` `/` `%` |
| 9 | unary `!` `-` |
| 10 | call `()`, index `[]`, member `.`, `?` (both forms, see [Try](#try)) |

All binary operators associate to the left. `>>` and `<<` are one level looser
than the pipe, so `f >> g |> h` is `f >> (g |> h)`.

## Types

Whisker is gradually typed. Every value carries its type at run time, so a
program whose bindings and lambda parameters carry no annotations still runs,
and a wrong operation is an error when it happens. An annotation states a type ahead of time: the checker
then refuses a program that contradicts it before it runs, and the compiler
generates native Go code for the annotated parts instead of code that handles
any value. Where an annotation is left out, the type is inferred when it can
be, and is otherwise unknown until the program runs.

Annotations are optional on bindings and lambda parameters, and required on
the parameters of a named function and on its result when it returns a value.

### Primitive Types

| Type | Description |
|------|-------------|
| `Int` | 64-bit signed integer |
| `UInt` | 64-bit unsigned integer, 0 up to 18446744073709551615 |
| `Rune` | a Unicode code point, 0 up to 0x10FFFF and never a surrogate when made here (a Go `rune` may be any `int32` and is carried as it is); not an integer (see [Runes](#runes)) |
| `Float` | IEEE 754 binary64; the only floating-point type |
| `Bool` | `true` or `false` |
| `String` | UTF-8 text |
| `Unit` | the type of what has no value |
| `Decoder[T]` | a value that reads a `Dynamic` as a `T` (see [Decoders](#decoders)) |
| `Dynamic` | the type of a value that is not known until the program runs, such as what Go hands back for an `any` (`json.unmarshal(text, _)`). It is checked gradually: a `Dynamic` goes where any type is wanted, and any value goes where a `Dynamic` is. It takes no type arguments. It is not reserved: a type the program declares as `Dynamic` wins |

There are no other numeric types. `int8`, `int16`, `int32`, `int64`, `uint`,
`uint8`, `uint16`, `uint32`, `uint64`, `byte`, `float32` and `float64`
are not names of anything: writing one is a compile error that says to write
`Int` or `Float`, or `UInt` for `uint`, `uint64` and `uintptr`. A code point is
a `Rune`, which is not a number, and `rune` is not a type either: the
built-in types are capitalised, and the error says to write `Rune`.

### Other Types

| Type | Description |
|------|-------------|
| `List[T]` | ordered collection: `[1, 2, 3]` |
| `Dict[V]` | string-keyed dictionary: `{"key": value}` |
| `fn(T1, T2) R` | a function type |
| `Unit` | the type of what has no value, with the one value `()` |

A list written out with one kind of element in it is a list of that kind, and
one written with several holds anything: `[1, 2, 3]` holds ints, `[1, "a"]`
holds whatever it holds. Nothing is refused for being mixed; what changes is
only how much is known about an element before the program runs.

The program declares further types with `type`: aliases, new types, structs,
and sum types (see [Type Declarations](#type-declarations)).

### Decoders

A `Decoder[T]` is a value that says how to read a value of no known type, a
`Dynamic`, as a `T`. It is the way to take apart what Go hands back for an
`any`, such as the result of `json.unmarshal(text, _)`, and to be told where it
does not fit. It takes exactly one type argument; bare, `Decoder` reads a
`Dynamic`. Like `Dynamic`, it is not reserved: a type the program declares as
`Decoder` wins. Decoders are values, built and combined with builtins and
applied with `decode`:

```text
decode(d, v) :: Decoder[T], Dynamic -> Result[T, String]
```

The builtins, and the semantics of each, are in
[the standard library](stdlib.md#decoders). The rules that make decoders part of
the language rather than a library are these:

- `asInt`, `asFloat`, `asString` and `asBool` are **constants**: values of type
  `Decoder[Int]` and so on, written as names and never called. Writing `asInt()`
  is a compile error.
- Every decoder builtin is **pure**. `decodeMap`, `decodeMap2` to `decodeMap8` and
  `decodeAndThen` call the function they are given, and take its effect, as `map`
  does: a pure function may not pass them a function that has effects.
- A decoder **fails with a String** that says where, written `at <place>: expected
  <type>, found <type>`. The place is `.name` for a field of a dict and `[i]` for
  an element of a list, counted from 0, joined from the value decoded inwards, or
  `the top` for the value itself. The first failure is the one reported: the
  leftmost for `decodeMap2` and up, and the first key in sorted order for
  `asDict`.
- Reading a number: a `Float` is an `Int` when it holds a whole number that an
  `Int` can, since JSON numbers arrive as floats. Anything else, including `NaN`,
  an infinity or a number too large, fails.
- A failure is a value (`Err`); handing a builtin the wrong kind of value, such as
  `decode(1, v)`, is a defect.
- Both execution backends, the compiled program and the playground's interpreter,
  run the same runtime functions and give the same results and messages.

### Type Expressions

```ebnf
TypeExpr      = identifier [ TypeArgs ] | TupleTypeExpr | FuncTypeExpr .
TypeArgs      = "[" TypeExpr { "," TypeExpr } [ "," ] "]" .
TupleTypeExpr = "(" TypeExpr "," TypeExpr { "," TypeExpr } [ "," ] ")" .
FuncTypeExpr  = [ "effect" ] "fn" "(" [ TypeExpr { "," TypeExpr } [ "," ] ] ")" [ ResultType ] .
ResultType    = TypeExpr .
```

A type name is an identifier: a predeclared type, or one the program declared
with `type`. A generic type is written with its type arguments in brackets:
`List[Int]`, `Dict[String]`, `Option[Int]`, and they nest, `List[Option[Int]]`.
`List` and `Dict` take one argument, the type of what they hold (a `Dict` is
keyed by strings). Written bare, `List` and `Dict` hold values of no known type;
a user-declared generic type written bare has arguments of no known type
either. See [Generics](#generics).

What goes into a list or a dict is held to the type of what it holds, where
that type and the type of the value are both known:

- `append(xs, v)` needs `v` to be of the element type of `xs`, and
  `put(d, k, v)` needs `v` to be of the value type of `d`. The type of `xs` or
  `d` may be declared or inferred: `append([1], "x")` is refused too.
- A dict often holds a mixture, so a dict literal has no value type of its
  own, and `d := {"a": 1, "b": "x"}` is accepted. Where a `Dict[V]` is declared
  for it (a parameter, a field, a binding with a type, the result of a
  function), each value written in it has to be a `V`.

```whisker
fn add(xs List[Int]) List[Int] {
  append(xs, "x")
}
// error: Argument 2: expected Int but got String

d Dict[Int] := {"a": 1, "b": "x"}
// error: Dict key "b": expected Int but got String
```

A value of no known type is accepted, and so is a dict with no declared value
type that is given where a `Dict[V]` is wanted.

A function type is written the way a function's head is: `fn`, the parameter
types in parentheses, and the result type. It can stand anywhere a type can, so
a higher-order function can say what it takes and what it gives:

```whisker
type Pred = fn(Int) Bool

fn twice(f fn(Int) Int, x Int) Int { f(f(x)) }
fn adder(n Int) fn(Int) Int { fn(x Int) { x + n } }

print(twice(adder(3), 1))       // 7
```

The result type may be left out (`fn(String)`), and is then unknown, as a
lambda's is. A function type is satisfied by any function of the same number of
parameters whose known types agree with it; a type left unknown on either side
agrees with anything, so `fn(x) { x + 1 }` is a fine `fn(Int) Int`. A value
whose type is known and is not a function cannot be called.

### Tuple Types

```ebnf
TupleLit      = "(" Expr "," Expr { "," Expr } [ "," ] ")" .
TupleTypeExpr = "(" TypeExpr "," TypeExpr { "," TypeExpr } [ "," ] ")" .
```

A tuple holds two or more values, each of its own type: `(1, "a")` is an `(Int, String)`. `()` is `Unit`, the tuple of nothing, and `(a)` is only `a` in parentheses, so there is no tuple of one. A tuple type is written wherever a type is: a parameter, a result, a type argument, a list element, a field. A tuple cannot change.

A tuple is read only by taking it apart, with a [binding](#binding) `(a, b) := pair` or with a pattern in `match`; there is no `.0`. Two tuples are equal with `==` when their elements are, and `print` writes one as a list writes its elements: `(1, a)`.

```whisker
fn divmod(a Int, b Int) (Int, Int) { (a / b, a % b) }
(q, r) := divmod(17, 5)
print(q)                        // 3
print(divmod(17, 5) == (3, 2))  // true
```

### Result Types

A function that can fail says so in its result type, with `Result[T, E]`: a `T` when it succeeds, an `E` when it does not. A function that may have nothing to give says `Option[T]`: a `T`, or `None`. Both are ordinary sum types (see [Prelude](#prelude)), so `Ok(v)`, `Err(e)`, `Some(v)` and `None` are plain constructors that `match` takes apart, and nothing is lifted into one for you.

```whisker
fn divide(a Int, b Int) Result[Int, String] {
  if b == 0 { Err("division by zero") } else { Ok(a / b) }
}

print(divide(10, 2)) // Ok(5)
print(divide(10, 0)) // Err(division by zero)
```

**There is no built-in error type.** (The one exception is `error`, the type of a Go error, which a program with a [model of a Go interface](#a-model-of-a-go-interface) may write.) `Error` is not a type, and neither is `T | Error`: writing either is a compile error that says what to write instead, one of

- a type of your own with a variant for each way the call can fail, `Result[T, ParseError]`;
- `String` for a message, `Result[T, String]`;
- `Option[T]` when no reason is needed.

A function that gives no value on success is `Result[Unit, E]`. `|` is no longer part of a type: it belongs to the record update only.

**The error type is the program's choice.** A type of its own is an ordinary `type`, so it can say as much as the program needs, and a `match` over it has to cover every variant:

```whisker
type ParseError struct {
  Empty
  BadDigit(c String)
}

fn parse(s String) Result[Int, ParseError] {
  if s == "" { Err(Empty) } else {
    if s == "x" { Err(BadDigit("x")) } else { Ok(len(s)) }
  }
}

fn describe(r Result[Int, ParseError]) String {
  match r {
    Ok(n) => "ok " + toString(n),
    Err(Empty) => "empty",
    Err(BadDigit(c)) => "bad digit " + c
  }
}
```

**What reads text and the outside world.** `parseInt` and `parseFloat` give an `Option`: text either spells a number or it does not, and there is no more to say about it. A call into a Go package whose last result is an `error` gives a `Result[T, error]`: its `Err` holds the Go error, which reads as its text, `err.Error()`, wherever a `String` goes (see [Errors held from Go](#errors-held-from-go)); a function that returns only an `error` gives a `Result[Unit, error]`, and a method that returns only an `error` gives `Ok(receiver)` when it does not fail. Whisker has no `file`, `http` or `json` modules: files, HTTP and JSON are Go's, reached with `import go "os"`, `"net/http"` and `"encoding/json"` (see [Files, HTTP and JSON](stdlib.md#files-http-and-json)). A `String` goes where Go wants a `[]byte`, as its bytes, and a `[]byte` that Go hands back is the `String` it spells.

**The `?` forms.** `?` takes the value out of a success and ends the function on a failure (see [Try](#try)). What it may be applied to depends on what the enclosing function returns:

| The function returns | Form | A failure gives |
|----------------------|------|-----------------|
| `Result[T, E]` | `r?` for a `Result[U, E]` | `Err(e)`, the error as it is |
| `Result[T, E]` | `r ? f` for a `Result[U, F]` | `Err(f(e))` |
| `Result[T, E]` | `o ? f` for an `Option[U]` | `Err(f())`, where `f` takes no arguments |
| `Option[T]` | `o?` for an `Option[U]` | `None` |

Any other combination is a compile error that says what to write, for example `an Option has no error to pass on: write o ? f to give one`, or `? passes the Err of r on, but function f returns an Option, which has no error to hold it`.

```whisker
fn read(s String) Result[Int, ParseError] {
  n := parseInt(s) ? fn() { BadDigit(s) } // an Option, given a reason
  Ok(n)
}

fn wrapped(n Int) Result[Int, ParseError] {
  h := half(n) ? BadDigit // a Result[Int, String], its error made into a ParseError
  Ok(h)
}
```

A function type may say that a function can fail like any other: `fn(String) Result[Int, String]` is a function that answers a `Result`. `map(xs, parse)` with a function that answers a `Result` is a list of them, one for each element, and each is handled where it is used.

## Integers

### Two integer types

An integer is an `Int`, a 64-bit signed number from `-9223372036854775808` to
`9223372036854775807`, or a `UInt`, a 64-bit unsigned number from `0` to
`18446744073709551615`. There are no sized integer types (`Int8`, `Int32`, ...),
and no byte type. A code point is a [`Rune`](#runes), which is not an integer.

```whisker
n := 42          // int
c Count := n     // an alias of int is int
```

An integer literal larger than `9223372036854775807` is a compile error:

```whisker
x := 9223372036854775808   // error: 9223372036854775808 overflows int
```

(The smallest `Int` is written `-9223372036854775807 - 1`.) `Int` and `Float`
do not mix: `1 + 2.5` is refused with `Cannot add Int and Float`, and
`1 < 2.5` with `Cannot compare Int and Float`. Write `toFloat(1) + 2.5`. When the
types are known only at run time, the same operation is an error then (`Cannot
add Int and Float`).

### Unsigned integers

A `UInt` is written with the suffix `u`, and is a number of its own kind, not an
`Int` that happens to be positive. It is never mixed with an `Int` or a `Float`:
`h % 1024` with a `UInt` `h` is refused (`Cannot modulo UInt and Int`), and `h % 1024u`
is what to write. `+`, `-`, `*`, `/`, `%` and the comparisons work on two `UInt`s.
There is no unary minus: `-x` of a `UInt` and `-1u` are compile errors, since an
unsigned number has no negative. A subtraction that goes below `0u` is a
defect; a number that can be negative is an `Int`.

```whisker
fn bucket(h UInt, n UInt) UInt { h % n }

print(bucket(1000003u, 1024u))    // 579
print(18446744073709551615u / 2u) // 9223372036854775807
```

`UInt` is where a Go `uint`, `uint64` or `uintptr` goes (see
[Importing a Go package](#importing-a-go-package)), so a hash from `hash/fnv` is a
number to calculate with rather than a value that cannot be used. A property test or a
fuzz test may take a `UInt` argument, and the mutation tester changes a `UInt`
literal as it does an `Int` one (`0u` to `1u`, any other to `0u`).

### Overflow is a defect

Arithmetic does not wrap around. An operation on `Int`s whose result does not
fit in an `Int` is a defect (see [Defects](#defects)), like division by zero:
nothing takes it, and it ends the program with exit status 3. The
operations are `+`, `-`, `*`, unary `-` of the smallest `Int`, and `/` and `%`
of the smallest `Int` by `-1`. A `UInt` is the same: `0u - 1u` and the largest
`UInt` plus `1u` are defects, and so is a division by `0u`. Typed and untyped code, compiled and
interpreted, all say the same:

```whisker
max := 9223372036854775807
print(max + 1)      // ends here: error: Integer overflow, status 3
```

### Conversions

The core has exactly seven conversions, and no others:

| Function | Type |
|---|---|
| `parseInt(s)` | `String -> Option[Int]` |
| `parseFloat(s)` | `String -> Option[Float]` |
| `toString(v)` | any value to a `String`, as it prints |
| `toFloat(n)` | `Int -> Float`, or `UInt -> Float` |
| `truncate(x)` | `Float -> Int`, toward zero |
| `toUInt(n)` | `Int -> Option[UInt]`, `None` if `n` is negative |
| `toInt(u)` | `UInt -> Option[Int]`, `None` if `u` is more than the largest `Int` |

`int(v)`, `float(v)`, `string(v)` and `int(true)` are compile errors that name
the function to write instead. A finer conversion (a width) goes
through a Go package in effect code. A `Rune` crosses to an `Int` and back with
`runeToInt` and `intToRune` (see [Runes](#runes)).

A string is read as a number, ignoring space around it. Text that is not one,
or one outside the range of the type, is a `None`, to handle with `?`,
`unwrapOr` or `match`. `toFloat` and `truncate` cannot fail; `toUInt` and `toInt` give
`None` for a number the other type cannot hold. (`toFloat` of a `UInt` above 2^53 is
rounded to the nearest `Float`.) The names are function
values too, and `map(xs, toString)` takes the same inputs as `toString(x)`.

```whisker
print(toString(42) + "!")                  // 42!
print(unwrapOr(parseInt("42"), 0) + 1)     // 43
print(unwrapOr(parseFloat(" 3.5 "), 0.0))  // 3.5
print(unwrapOr(parseInt("9223372036854775808"), 0)) // 0
```

`truncate` drops the fraction, toward zero. A float that is NaN, infinite or
outside the range of `Int` is not converted: that is a defect.

```whisker
print(truncate(3.9))    // 3
print(truncate(-3.9))   // -3
```

`toUInt` and `toInt` do not guess either:

```whisker
print(toUInt(5), toUInt(-5))                       // Some(5) None
print(toInt(7u), toInt(18446744073709551615u))     // Some(7) None
```

### Division by zero

A division by zero, of an `Int`, a `UInt` or a `Float`, is a defect (see
[Defects](#defects)), and so is a remainder. It is not an error: nothing takes
it, and it ends the program with exit status 3. A `Float` divided by `0.0` or
`-0.0` stops there too, where IEEE 754 would give an infinity or a NaN.
Check the divisor where it comes in:

```whisker
z := 0
print(1 / z)              // ends here: error: Division by zero, status 3
```

## Runes

A `Rune` is one Unicode code point, as a literal or `intToRune` makes it: a
number from `0` to `0x10FFFF` that is not a surrogate (`0xD800` to `0xDFFF`).
It is a type of its own, not an `Int` that happens to be small, and it never
mixes with one. A literal is written between single quotes (see
[Rune Literals](#rune-literals)).

A `Rune` that comes from Go is carried as it is, and Go's `rune` is any `int32`:
it may be negative, a surrogate or above `0x10FFFF`. Such a `Rune` is not
refused: `runeToInt(c)` gives its value, and as text (`print`, interpolation,
`runesToString`) it is `U+FFFD`, as in Go. So a `Rune` is a code point when it
was made here, and may be any `int32` when Go made it; nothing here depends on
it being a code point.

```whisker
fn isLower(c Rune) Bool { c >= 'a' && c <= 'z' }

fn kind(c Rune) String {
  match c {
    'a' => "the first"
    'b'..'z' => "lower"
    _ => "other"
  }
}

print('a', ['a', 'b'], toString('c'))   // a [a, b] c
print(isLower('q'), kind('m'))          // true lower
```

`==` and `!=` work on two `Rune`s, and so do `<` `<=` `>` `>=`, which order them
by value. A `Rune` is also a pattern: a literal, or a range
`'a'..'z'` that includes both ends. A pattern is of the type of what is matched:
`match c { 97 => ... }` on a `Rune`, or `match n { 'a' => ... }` on an `Int`, or
a range with a `Rune` at one end and an `Int` at the other, is a compile error
that says what to write (`'a'`, or `match runeToInt(c)`). It prints as the character, alone or in a
list, and `toString('a')` is `"a"`. A `Rune` is not a `Dict` key, as an `Int`
is not.

There is no arithmetic on a `Rune`, and `+` does not join one to a `String` or
add it to an `Int`: each is a compile error that says what to write instead.
A `Rune` is not text, and it is not a number, so it crosses on purpose:

| Function | Type |
|---|---|
| `toRunes(s)` | `String -> List[Rune]`, the code points of `s` in order |
| `runeToInt(c)` | `Rune -> Int`, the code point |
| `intToRune(n)` | `Int -> Option[Rune]`, `None` when `n` is not a code point: negative, a surrogate, or above `0x10FFFF` |
| `runesToString(cs)` | `List[Rune] -> String`, the runes as UTF-8 |

`toRunes` reads `s` as Go's `[]rune(s)` does: a byte that is not valid UTF-8
is `U+FFFD`, and takes one byte of `s`. So `runesToString(toRunes(s))` is `s`
for a `s` that is valid UTF-8, and is not for one that is not.

```whisker
print(len(toRunes("héllo")), len(toBytes("héllo")))   // 5 6
print(runeToInt('a'), intToRune(97), intToRune(55296)) // 97 Some(a) None
print(runesToString([ 'w', 'h', 'y' ]))               // why
next := match intToRune(runeToInt('a') + 1) {
  Some(c) => c
  None => 'a'
}
print(next)                                           // b
```

A property test or a fuzz test may take a `Rune`. The generated values are
code points, never a surrogate (that is the generator's choice, not a limit of
the type), with `0`, `'a'`, `0x7F`, `0x80`, `0xD7FF`,
`0xE000`, `0xFFFF`, `0x10000` and `0x10FFFF` first, and a failing one is shrunk
toward `'a'`. A property test's failure report shows a `Rune` as it prints,
and one that cannot be seen (a space, `0`, a control character) as its literal,
`c = '\u{0}'`, in a list too (`cs = [a, '\u{0}']`). A fuzz test's report gives
a `Rune` as the code point the test was given, `c=U+0000`: the fuzzer makes an
`int32` that is no code point into one first, so that may differ from what it
made. A
`Rune` from Go that is no code point has no literal: in a property test's
failure report and in a structured error, in a list too, it is the number
`runeToInt` gives, such as `-1`.
`whisker fmt` writes a rune as itself when it is printable, and otherwise as
`\n`, `\t`, `\r`, `\\`, `\'` or `\u{...}`.

## Expressions

### Literals and Names

```ebnf
ListLit  = "[" [ Expr { "," Expr } [ "," ] ] "]" .
DictLit  = "{" [ DictEntry { "," DictEntry } [ "," ] ] "}" .
DictEntry = string_lit ":" Expr .
UpdateExpr = "{" Expr "|" FieldInit { "," FieldInit } [ "," ] "}" .
FieldInit = identifier ":" Expr .
```

`{` in an expression starts a dict, or a [record update](#record-update). It is
a dict when the next token is `}` or a string followed by `:`; otherwise an
expression is read, and a `|` after it makes the braces an update.

`true` and `false` are the predeclared constants. A name evaluates to
the value it is bound to. A dict's keys are string literals, and a literal
writes each of its keys once: `{"a": 1, "a": 2}` is a compile error
(`key "a" is written twice`). Keys are compared once their escapes are read, so
a tab typed as it is and `\t` spell the same key.

`()` is the unit value: what a call with nothing to say answers with (`print`, `each`, a function with no result type, a block that ends in a binding, an `if` without an `else`). It is the only value of the type `Unit`. There is no `nil`: writing it is a compile error that points at `None` (an `Option`, for a missing value) and `()`.

`print(())` prints `()`, and an error prints its message, such as
`error: division by zero`. A struct prints as `Point{x: 1, y: 2}`, a new type
as `UserId{value: 42}`, and a variant of a sum type the way it is written,
`Circle(1.5)`.

### Unary and Binary Expressions

```ebnf
UnaryExpr  = ( "!" | "-" ) Expr .
BinaryExpr = Expr binary_op Expr .
binary_op  = "+" | "-" | "*" | "/" | "%" | "==" | "!=" | "<" | ">" | "<=" | ">="
           | "&&" | "||" .
```

- `-` negates an `Int` or a `Float`, and not a `UInt`. `!` negates a `Bool`; any other operand is an error
  (there is no [truthiness](#truthiness)).
- Arithmetic (`+`, `-`, `*`, `/`, `%`) needs operands of the same type (see
  [Integers](#integers)). `+` also joins strings.
- Ordering (`<`, `>`, `<=`, `>=`) works on numbers of the same type.
- Equality (`==`, `!=`) needs operands of the same type: `1 == "one"` is an
  error. There is one exception: any two values of [new types](#type-declarations) may be compared:
  two of the same type compare their underlying values, and two of different
  types are never equal. Two different struct types are not excepted.
- `&&` and `||` take `Bool` operands and give a `Bool`, and evaluate the right
  side only when the left does not decide the answer. An operand that is not a
  `Bool` is an error, or, where its type is known only at run time, a defect
  (see [Truthiness](#truthiness)).

```whisker
m := {"a": "A"}
print(get(m, "missing"))                       // None

type Temperature Int
type Humidity Int
print(Temperature(72) == Temperature(72))      // true
print(Temperature(72) == Humidity(72))         // false
```

### Call Expression

```ebnf
CallExpr = Expr "(" [ Expr { "," Expr } ] ")" .
```

A call applies a function, a lambda, a built-in, or a type's
constructor, to its arguments.

**Arity.** Calling a function with fewer arguments than it takes is a partial
application: `add(5)` is a function waiting for the rest. Calling it with more
is an error. A built-in called with the wrong number of arguments is refused
before the program runs, with the position of the call:

```whisker
fn add(a Int, b Int) Int { a + b }
add5 := add(5)
print(add5(3))                  // 8

print(lower())                  // error: lower requires 1 argument(s), got 0
print("a-b" |> replace)          // error: replace requires 3 argument(s), got 1
```

A pipe's left side is one of the arguments counted.

**Functions are values.** A function named rather than called is the function
itself, and can be bound, piped into, or passed along like any other value. A
built-in named rather than called is the built-in itself; the number of
arguments it takes travels with it, so one called through a binding with the
wrong number answers with an error:

```whisker
fn double(n Int) Int { n * 2 }
twice := double
print(twice(21))                // 42
print(map([1, 2, 3], double))   // [2, 4, 6]

f := upper
print(f("hi"))                  // HI
g := lower
print(g())                    // a defect: lower takes 1 argument, got 0
```

**What a built-in passes to a function.** A built-in that calls the function it
is given (`map`, `parMap`, `filter`, `find`, `flatMap`, `each`, `fold`,
`decodeMap` to `decodeMap8`, `decodeAndThen`) holds that function to what a
call written out is held to: `map(xs, f)` is refused when `f(x)` would be, for
an element `x` of `xs`. `fold` passes the start value and an element, then what
the function answered and the next element. A value whose type is not known
(`Dynamic`, or the elements of an empty list) is accepted, and so is any value
for a lambda parameter written without a type. This applies where the built-in
is called by its name, not through a binding that holds it.

```whisker
fn size(s String) Int { len(s) }

print(map(["ab"], size))        // [2]
print(map([1], size))           // error: Argument 1 of size, which map calls: expected String but got Int
```

**Names.** Which declaration a name reaches is settled where it is written. A
binding takes the name over for as long as it is in scope, whatever it holds,
and this covers a built-in and a type's constructor as well as a function:

```whisker
upper := fn(s) { "shadowed:" + s }
print(upper("hi"))              // shadowed:hi
```

A parameter is a binding too. `whisker lint` warns where a
binding hides a built-in.

**Recursion.** A compiled program recurses as deep as its stack holds, 500 MiB,
which is millions of calls of a small function and fewer of a large one. A call
that goes deeper is a [defect](#defects): the program stops with `error:
recursion too deep: the calls have filled the stack` at the line of the call,
and exit status 3. Where a recursion goes round through several calls, the line
is that of the first of those in the source, on every system. A function it calls
on the way is not named, unless that one is itself a recursion some 100,000
calls deep. So is comparing or writing out values nested that deep. This
is so on amd64 and arm64; on other processors Go itself ends the program, as it
does for a recursion inside a Go function a program calls, and in the trials
`verify` makes of a contract. A recursion through `parMap` or `par2` to `par8`
is stopped the same way: parallel calls one inside another share the program's
goroutines, and one that finds fewer than two free runs on its caller's stack.
A recursion that branches into parallel calls can fill a stack on each core
before it stops, so on a machine of many cores it may run out of memory first.
The playground, which runs
programs without a Go toolchain, bounds the number of calls, 10,000, and a call
nested deeper is a defect too. The playground counts the expressions being
evaluated, one inside another, in the same budget as the calls (a call is worth
32 and an expression one level deeper is worth 1), so a recursion under hundreds
of levels of expression meets the limit sooner. The
parser refuses expressions and blocks nested more than 1000 levels deep, with
`error: expression nested too deeply (more than 1000 levels)`, in a compiled
program and in the playground alike. A chain of operators, pipes, calls,
members or subscripts counts a level for each link (`a + b + c` is a sum of a
sum), so a chain of 1000 terms is the longest. A *self tail call* takes no
depth at all: when a top-level function's body ends in a call to that same
function with every argument, the function starts over with the new arguments instead
of nesting a call, and runs in constant space however deep it goes:

```whisker
fn count(n Int, acc Int) Int {
  if n == 0 { acc } else {
    count(n - 1, acc + 1) // a tail call
  }
}
print(count(10000000, 0)) // 10000000
```

The arguments are worked out before the next turn begins. Only a call of the
function to itself counts: a call inside a lambda or a nested function, one
written as a pipe, are ordinary calls, and so is
any call in a function with a contract.

### Lambda Expression

```ebnf
LambdaExpr = "fn" "(" [ ParamList ] ")" Block .
```

A lambda is `fn` without a name, and declares no result type: its result type
is inferred. A body that is one expression yields that expression. A longer
body yields, when it ends with an expression statement, that expression's
value (when that is an `if` with an `else`, the value of the branch taken); a
body that does not end in one yields `()`.

```whisker
double := fn(x) { x * 2 }
add := fn(a Int, b Int) { a + b }
twice := fn(x) {
  y := x * 2
  y                  // the result
}
```

A lambda may read the bindings in scope where it is written.

### Index and Member Expressions

```ebnf
IndexExpr  = Expr "[" Expr "]" .
MemberExpr = Expr "." identifier .
```

An index reaches a list element by zero-based position, or the value stored
under a key of a dict. A position outside the list is an error; a key that is
not in the dict is a defect too; `get(dict, key)` asks for an `Option` instead: `Some(value)`, or `None`.

A list's position is an `Int`, and so are the bounds of `slice`: a `UInt`, a
`Rune` or a new type is a compile error, as the program would stop on it.
`toInt(u)` gives a `UInt` as an `Option[Int]`. An index whose type is not known
when the program is checked, such as a `Dynamic` one, is checked when it runs.

What the type shows is certain to stop the program is a compile error, on its
line: an index of anything but a list or a dict, a dict key that is not a
`String`, a field or method of a value that has none (`xs.length()` on a list:
write `len(xs)`), and an argument a built-in function does not take (`len(3)`,
`map(xs, 3)`). It is refused where it is written, in code that never runs and
for a callback over a list that may be empty too. In a program with `import go`, a member of a number, a `String`,
a `Bool`, a list, a dict, a function or a `Unit` is left to the run, since a
value read out of Go keeps the Go methods of its type whatever type it is then
given.
The check takes a declared type at its word, as it does for an operator or an
argument of a function the program declares: a function that says it returns an
`Int` is refused where an `Int` is, even if a `Dynamic` could bring a `String`
through it when it runs.

A member reaches a field of a struct, the value inside a new type (`.value`),
or a member of an imported Go package or of a value held from Go. A member read
rather than called is a value of its own: a field is what it holds, and a Go
method is that method bound to what it was reached through, a function like any
other:

```whisker
import go "strings"

r := strings.newReplacer("a", "b")
swap := r.replace
print(swap("aaa"))              // bbb
```

When the value a member is reached through is an error, the member is that
error too, and so is a call of it: an error passes along a chain untouched
until something handles it.

#### Chains

A call, an index and a member are postfix forms, and each can follow any
operand: a name, a literal, a parenthesized expression, or another postfix
form. They chain in any order and read left to right:

```whisker
type Point struct { x Int, y Int }
fn show(p Point) String { toString(p.x) + "," + toString(p.y) }
fn adder(n Int) fn(Int) Int { fn(x Int) { x + n } }
points := [Point(1, 2)]
handlers := [fn(x) { x * 2 }]

print(adder(1)(2))              // 3: a call of what a call returned
print(handlers[0](3))           // 6: a call through an index
print(points[0] |> show)        // 1,2: a function of an indexed element
print(points[0].x)              // 1: a field of an indexed element
print(fn(x) { x * 2 }(5))       // 10: a lambda called where it is written
print((5 |> Point(6)).x)        // 5: a member of a parenthesized expression
```

A postfix form binds tighter than any operator: `a - b.c` subtracts `b.c`, and
`-f(1)` negates the call. A postfix form continues the expression only on the
line it is written on: a line that opens with `(` or `[` starts an expression
of its own.

### Pipe Expression

```ebnf
PipeExpr = Expr "|>" Expr .
```

Passes the left value as the first argument of the right side:

```whisker
x |> f(y)       // f(x, y)
x |> f          // f(x)
```

A line that begins with `|>` continues the expression on the line directly
above it:

```whisker
[1, 2, 3, 4]
  |> filter(fn(x) { x % 2 == 0 })
  |> map(fn(x) { x * x })
  |> print
```

The continuation reaches exactly one token past the newline, so a blank line or
a comment between two stages ends the statement. A `|>` that opens a statement
is an error.

### Composition Expression

```ebnf
ComposeExpr = Expr ( ">>" | "<<" ) Expr .
```

`f >> g` is the function `fn(x) { g(f(x)) }`: f runs first, then g on what f
gave. `f << g` is `fn(x) { f(g(x)) }`, the same two the other way round. Both
operands are evaluated once, where the composition is written, and give a
function of one argument. They associate to the left, and bind one level looser
than `|>`, so a pipe in either operand needs no parentheses and a composition
that is piped into does: `5 |> (double >> inc)`.

```whisker
fn inc(x Int) Int { x + 1 }
fn double(x Int) Int { x * 2 }
fn show(x Int) String { toString(x) }

incThenDouble := inc >> double
print(incThenDouble(3))                     // 8
print((inc << double)(3))                   // 7
print(map([1, 2, 3], inc >> double >> show)) // [4, 6, 8]
```

The checker holds a composition to these rules:

- each operand is a function of one argument, or a value whose type is not
  known (which is checked when it runs: a value that is not a function is a
  defect);
- when both types are known, what the first gives must be what the second takes
  (`cannot compose with >>: show gives String, but inc takes Int`), and the
  composition has the type `fn(A) C`;
- the composition has effects if either operand does (see
  [Pure Functions and Effects](#pure-functions-and-effects)). Building it in a
  pure function is fine, since nothing runs; calling it there is refused as a
  call of any function with effects is;
- the function that runs first may not be one that may fail: `parse >> inc` with
  `parse` returning a `Result[Int, String]` is an error, because `inc` would be
  handed a `Result`. Handle the failure in a function of your own (`fn(s String) Int {
  unwrapOr(parse(s), 0) }`). The one that runs second may fail, and
  then so may the composition, and a call of it gives a result to be handled.

### Record Update

```ebnf
UpdateExpr = "{" Expr "|" FieldInit { "," FieldInit } [ "," ] "}" .
FieldInit  = identifier ":" Expr .
```

`{ u | age: 21 }` is a copy of the struct `u` with the named fields replaced.
`u` itself is unchanged. The fields not named keep their values, and the
replacements are evaluated in the order written, before the copy is made.

```whisker
type User struct { name String, age Int }

u  := User("tama", 20)
u2 := { u | age: 21 }
u3 := { u | age: u.age + 1, name: "mike" }
print(u.age, u2.age, u3.age)   // 20 21 21
```

The value is a struct. Naming a field the struct does not have
(`User has no field nick`), naming a field twice (`field age is updated twice`)
and giving a value of the wrong type (`Field age of User expects int but got
string`) are errors, and so is an update with no field. The update has the type
of the value updated. A sum type's value cannot be updated: which variant it is
is only known once it is taken apart, so it is refused with a message that says
to use `match` and build the variant wanted. Where the type of the value is not
known, the fields are checked when the update runs: a field the value does not
have is a defect.

An update in a `match` arm is written in parentheses, `=> ({ u | age: 2 })`,
because a `{` after `=>` opens a block (see [Match Expression](#match-expression)).

### Try

```ebnf
TryExpr = PostfixExpr "?"
        | PostfixExpr "?" ( identifier { "." identifier } | FuncLit ) .
```

`x?` is the value `x` holds when `x` succeeds: the `v` of `Ok(v)` or of `Some(v)`. When it fails, the enclosing function stops there and gives back the failure, so a function that calls one that can fail and wants to fail with it writes `?`. The rest of the block is what runs on success: `h := half(n)?` followed by more statements is a `match` on `half(n)` whose `Ok(h)` arm is the rest.

`x ? f` is the infix form. `f` makes the error the function gives back from what `x` failed with: for a `Result`, `f(e)` of the `e` it holds; for an `Option`, which holds none, `f()` with no arguments. `f` is a function literal, the name of a function (a dotted one such as `errors.wrap` too), or a constructor; a variant with no fields stands for itself, so `o ? Gone` is `o ? fn() { Gone }`.

Which form is meant is read from what follows the `?` on the same line: a name or an `fn` makes it infix, and anything else, a line end, an operator, a `)` or a `,`, leaves it postfix. Both are postfix operators, like a call, an index and a member, so they bind tighter than any binary operator and chain from the left: `a ? f ? g` is `(a ? f) ? g`, `parseInt(s) ? fn() { Bad(s) }` is one expression, and `half(n) ? Bad + 1` adds to the result of `half(n) ? Bad`. The operand `f` is only a name or a function literal; to apply a function and pass its result, put it in a literal: `r ? fn(e) { wrap(e, 1) }`.

```whisker
fn halve(a Int, b Int) Result[Int, String] {
  divide(a, b)? / 2 // divide fails: halve fails with the same Err
}
```

Where the enclosing function cannot give a failure back, `?` is a compile error that says why: a function that declares no result type, or one whose declared type is not a `Result` or an `Option`. A function that returns an `Option` may apply `?` to an `Option` and not to a `Result`, and a function that returns a `Result` may apply it to either, as the table under [Result Types](#result-types) says. With `r?` the error type of `r` has to be assignable to the error type of the function; when it is not, write `r ? f`. Inside a lambda it returns from the lambda, and a lambda declares no type, so the form is read when it runs. At the top level of a program, and in a `test` or `example` function, a failure that `?` meets ends the program with exit status 1 (the test fails), for a `None` as for an `Err`, and the failure is reported as one nothing handled.

`?` may stand in a branch of an `if` or an arm of a `match` that something follows, as a value or as a statement:

```whisker
fn plusOne(n Int) Result[Int, String] {
  k := if n > 0 { half(n)? } else { 0 }
  Ok(k + 1)
}
```

When `half(n)` fails, `plusOne` gives that `Err`; the branch that is not taken never runs `half`, which writing `half(n)?` on a line of its own first would not give. Every branch gives the value of its last expression, and an `if` with no `else` gives nothing, so the branches have to agree in their types as they do without a `?`; the failure the `?` passes on is not one of them. A nested `if` or `match` works the same, from the inside out.

`?` may not stand where its operand may not run: on the right of `&&` or `||`, or in the guard of a `match` arm, nor in a `requires` or `ensures` clause, which states what is true and does not leave the function. The compiler refuses it; handle the result in a binding first.

### Match Expression

```ebnf
MatchExpr = "match" Expr "{" { MatchArm } "}" .
MatchArm  = Pattern [ "if" Expr ] "=>" ( Expr | Block ) [ "," ] .
Pattern   = CtorPattern | TuplePattern | ListPattern | LitPattern | RangePattern | "_" .
CtorPattern  = Constructor "(" [ SubPattern { "," SubPattern } ] ")" .
SubPattern   = identifier | Pattern .   (* a lower-case identifier binds the field *)
TuplePattern = "(" SubPattern "," SubPattern { "," SubPattern } [ "," ] ")" .
ListPattern  = "[" [ SubPattern { "," SubPattern } [ "," ] ] [ ".." ( identifier | "_" ) ] "]" .
RangePattern = PrimaryExpr ".." PrimaryExpr .
LitPattern   = PrimaryExpr .
```

`match` works out its subject and tests it against each pattern in order. Its
value is the body of the first arm whose pattern matches and whose guard, if it
has one, holds. Every `match` must cover what it is given (see
[Exhaustiveness](#exhaustiveness)), so some arm is always taken: there is no
value for "no arm matched".

An arm's body is an expression, or a block. A block runs its statements in a
scope of its own, and is worth its last expression, as the branch of an `if`
that is a value is:

```whisker
match found {
  Some(x) => {
    y := x + 1
    y * 2
  },
  None => 0
}
```

A `{` after `=>` opens a block, unless what follows it is a dict literal: `{}`,
or a string and a colon, `{ "a": 1 }`. Those two shapes are dicts, so a dict in
an arm stays possible; a [record update](#record-update) in an arm is written in
parentheses, `=> ({ u | age: 2 })`; a dict whose first key is not a string literal is written
in a block (`{ d := { k: 1 }; d }`) or bound first. A block arm is worth its
last expression.

When a `match` is the last expression of a function body (or of a branch of an
`if` that is), each arm is in tail position: a call an arm ends in to the
function itself is a tail call, run as a loop, so a function can count through
any number of turns with a `match`:

```whisker
fn count(n Int, acc Int) Int {
  match n {
    0 => acc,
    _ => count(n - 1, acc + 1)
  }
}
```

A literal pattern is a *primary* expression: a literal, a name, a `-` followed
by a number, a parenthesized expression, or one of these followed by a member,
call or index. It is not an arbitrary binary expression: write `(k * 2) => ...`,
not `k * 2 => ...`. A name in a literal pattern is compared with the subject,
not bound to it. A range pattern `lo..hi` is inclusive, and its bounds are
worked out when the `match` runs, so they may be negative or names; a bound or
subject that is not a number never matches. A `UInt` subject matches `UInt`
bounds only, compared exactly; an `Int` bound never matches it. `_` matches anything.

```whisker
size := fn(n) {
  match n {
    0 => "zero",
    1..10 => "low",
    _ => "other"
  }
}
print(size(0), size(5), size(11))   // zero low other
```

#### Constructor Patterns

A capitalized name followed by parentheses is a constructor pattern. It
matches a value built by that constructor — a variant of a [sum
type](#sum-types), a struct, or a new type — and matches each field, in
declaration order, against the pattern in its position. Inside the parentheses
a lower-case name *binds* the field: taking the value apart is what the
parentheses are for. `_` ignores a field, a literal compares it (`true` and
`false` are literals here, as everywhere), and constructor patterns nest.

A tuple is covered once every combination of its elements is, and the error names the missing one: leave the `(Err(_), Err(_))` arm out of the `match` above and it does not compile (`match does not cover (Err(_), Err(_)); add an arm for it or a _ arm`). An arm of a tuple pattern that earlier arms already cover is `unreachable-arm` too.

```whisker
type Option struct {
  Some(value)
  None
}

describe := fn(found) {
  match found {
    Some(0) => "zero",
    Some(Some(x)) => "nested " + toString(x),
    Some(x) => "got " + toString(x),
    None => "nothing"
  }
}
print(describe(Some(Some(2))))   // nested 2
print(describe(None))            // nothing
```

A literal of another kind than the value it is compared with does not match: `Some(0)` against `Some(Some(2))` falls through to the next arm, and is not an error.

#### List Patterns

A pattern in brackets takes a list apart by its length and its elements:

| Pattern | Matches |
|---------|---------|
| `[]` | the empty list |
| `[p1, p2]` | a list of exactly two elements, each matching its pattern |
| `[p1, ..rest]` | a list of at least one element; `rest` is bound to the list of the others |
| `[a, b, ..rest]` | a list of at least two, and so on for any number of fixed elements |
| `[p1, .._]` | the same, when the rest is not wanted |

An element pattern is any pattern: a literal, `_`, a name (which binds the element, as
in a constructor pattern), a constructor, a range, or another list pattern. The rest
goes last, and there is at most one; `[..rest, x]` and `[a, ..b, ..c]` are compile
errors (`error: the rest of a list pattern must come last: nothing can follow ..`
and `error: a list pattern can have only one rest`). On a `List[T]` the elements
are bound as `T` and the rest as `List[T]`; on a value of no known type the elements
are of no known type and the length is tested when the program runs. A list pattern
on a value known not to be a list is an error. The rest shares the list it was
taken from, so taking it costs the same however long the list is, and a self tail
call in the arm of such a `match` is still a loop:

```whisker
fn total(xs List[Int], acc Int) Int {
  match xs {
    [] => acc,
    [x, ..rest] => total(rest, acc + x)
  }
}
```


A name bound by a pattern is visible in that arm's guard and body only, and may
be bound once per pattern. The case of the name is what separates `Some(x)`,
which takes a value apart, from `limit(x)`, which calls a function and compares
the subject with its result. A constructor written alone, as `None` is above,
is a literal pattern.

#### Guards

`if` after a pattern adds a guard: a `Bool` condition tested once the pattern
has matched, with its bindings in scope. When the guard does not hold, matching
continues with the next arm.

```whisker
type Option struct {
  Some(value)
  None
}

reading := fn(r) {
  match r {
    Some(t) if t > 30 => "hot",
    Some(t) => "fine",
    None => "no reading"
  }
}
print(reading(Some(35)))   // hot
```

#### Tuple Patterns

A pattern in parentheses with a comma takes a tuple apart, element by element, and each element is any pattern: a name, `_`, a literal, a constructor, a list pattern or another tuple pattern. It is how two results are looked at together:

```whisker
fn both(a Result[Int, String], b Result[Int, String]) String {
  match (a, b) {
    (Ok(x), Ok(y)) => "sum " + toString(x + y),
    (Err(e), Ok(_)) => e,
    (Ok(_), Err(e)) => e,
    (Err(e), Err(f)) => e + " and " + f
  }
}
```

A tuple pattern on a value known not to be a tuple, or a tuple of another size, is a compile error. A self tail call in the arm of a tuple pattern is still a loop.

#### Exhaustiveness

Every `match` must cover every value its subject can have. One that leaves a
value out is a compile error that names it:

| Subject | Covered by |
|---------|------------|
| a sum type | an arm for every variant (and every value of each field) |
| `Bool` | `true` and `false` together |
| a list | list patterns that between them take every length (`[]` with `[_, .._]`, or `[]`, `[x]` and `[x, y, .._]`), or a `_` arm |
| a tuple | arms that between them cover every combination of its elements; each element is covered as it would be alone |
| anything else: an `Int`, `Float`, `String`, dict, struct or new type, or a value whose type is not known | a `_` arm |

```whisker
type Option struct {
  Some(value)
  None
}

a := fn(found) { match found { Some(x) => x } }
// error: match does not cover None; add an arm for it or a _ arm
b := fn(found) { match found { Some(x) if x > 0 => x, None => 0 } }
// error: match does not cover Some(_); add an arm for it or a _ arm
c := fn(n Int) { match n { 0 => "zero", 1 => "one" } }
// error: match does not cover every int; add a _ arm
d := fn(flag Bool) { match flag { true => 1 } }
// error: match does not cover false; add an arm for it or a _ arm
e := fn(xs List[Int]) { match xs { [] => 0, [x] => x } }
// error: match does not cover [_, _, .._]; add an arm for it or a _ arm
```

An arm with a guard covers nothing for certain, since its guard may fail, and a
literal or a range covers only the values it names; `true` and `false` together
cover a `Bool`. An arm of `_` covers everything. A struct or a new type taken
apart is covered once its fields are (`Box(_)`). A list is covered once every
length is; the error names a shape that is missing, such as `[_]`, or
`[_, _, .._]` for every list of two or more. `whisker lint` reports a list arm
that an earlier one already covers as `unreachable-arm`.

An arm written after the arms that already cover everything is never reached;
`whisker lint` reports it as `unreachable-arm`. An arm that has to answer "no
value" for the values it does not want says so with `None`, and the arms that do have one give `Some(value)`.

## Statements

### Binding

```ebnf
BindStmt = identifier [ TypeExpr ] ":=" Expr newline .
```

A tuple is taken apart where it is bound:

```ebnf
DestructStmt   = "(" BindingPattern "," BindingPattern { "," BindingPattern } ")" ":=" Expr newline .
BindingPattern = identifier | "_" | "(" BindingPattern "," BindingPattern { "," BindingPattern } ")" .
```

```whisker
(oks, errs) := partition(results)
(name, (x, _)) := ("a", (1, 2))
```

A binding has to match every value, so it takes only names, `_` and tuples of them; a literal, a constructor or a list there is a compile error (`the left of := must be a name, _ or a tuple of them`); to take any other shape apart, use `match`. A typed binding with a tuple type, `x (Int, Int) := v`, reads its parentheses as the type, and `x (Int) := v` means `x Int := v`. Each name is bound as a plain one is, and cannot be bound twice in one scope.

`x := 1` binds `x` to a value, and `x Int := 1` binds it with a type, in the
order a parameter `x Int` has. A bound name cannot be rebound: there is no
assignment, and `=` after a name that is already bound is a compile error that
says to write `:=`.

```whisker
count := 0
size Int := 255
f fn(Int) Int := fn(x) { x * 2 }

fn shadow() Int {
  count := 5 // a new binding; the outer count is still 0
  count
}

total := 0
each([1, 2, 3], fn(i) {
  total = total + i // error: total is already bound; use total := ...
})
```

A binding in an inner scope is a new one, and hides a name from outside it
until the scope ends. Binding the same name twice in one scope is an error
(`x already declared in this scope`). `whisker lint` reports a `:=` that hides a
name bound by an outer block of the same function (`shadows-outer`); a name from
the top level is not reported. It also reports a binding that takes the name of a
builtin, or of a struct or new type the program declares (`shadows-builtin`): calls
to that name then reach the binding.

`let x = 1`, `let x Int = 1`, and a bare `x = 1` for a name that is not bound
anywhere are not bindings: each is a compile error that says to write `:=`.
`whisker fmt` rewrites them.

A binding at the top level of the program belongs to the whole program, so a
function can read it even when the function is written above it. Its value
exists only once its line has run, though, and a function called before then
fails:

```whisker
fn greet() String { label }
label := "tama"
print(greet()) // tama

fn early() String { later }
print(early()) // error: later is used before it is bound
later := "too late"
```

That is a defect (see [Defects](#defects)), not an error: nothing takes it,
and it ends the program with exit status 3. A name bound nowhere at all is
refused before the program runs.

### Function Declaration

```ebnf
FuncStmt  = [ "effect" ] "fn" identifier [ TypeParams ] "(" [ ParamList ] ")" [ ResultType ]
            { Contract } Block .
Contract  = ( "requires" | "ensures" ) Expr .
ParamList = Param { "," Param } .
Param     = identifier [ TypeExpr ] .
Block     = "{" { Stmt } "}" .
```

Every parameter of a named function needs a type, and a function that returns
a value needs a result type. No two parameters of a function, or of a lambda,
have the same name. A function that can fail returns a
`Result[T, E]` or an `Option[T]` (see [Result Types](#result-types)). Grouped parameters share the type that follows
them: in `fn add(a, b Int)`, both are `Int`. A function without a result type
returns `()`: its result type is `Unit`.

A block has a value: its last expression. A function that declares a result
type returns the last expression of its body, however many statements come
before it. What counts is one expression, not one line, so a pipe that spans
lines qualifies. The last statement may be an `if` with an `else`, or a
`match`, whose branches give the value; an early exit is written as
`if c { a } else { rest }`. A body that ends in anything else (a
binding, a function) has no value to return, and is refused with `does not
return on all paths`. A function without a result type returns nothing,
whatever its body ends with, and one declared `Unit` has no value to give
either.

```whisker
effect fn shout(name String) String {
  print("shouting at", name)
  upper(name) + "!"      // the value of the body
}
```

```whisker
fn greet(name String) String {
  "Hello, " + name + "!"
}

fn square(x Int) Int { x * x }

fn total(xs List) Int {
  xs
    |> filter(fn(x) { x > 0 })
    |> fold(0, fn(a, x) { a + x })
}
```

#### Nested Functions

A function may be declared inside another. It is visible only within the block
it is written in (an `if` body has its own scope), it may read the
enclosing scope, and it hides a top-level function of the same name. A nested
function may call itself, and a sibling written after it; calling one before
its declaration has run is an error.

```whisker
fn outer(x Int) Int {
  fn inner(y Int) Int { x + y }
  inner(10)
}
print(outer(5)) // 15
```

#### Pure Functions and Effects

A function is pure by default: it computes its result from its arguments and
does nothing else. A pure function (or lambda) may call only other
pure functions and builtins that have no side effects. A function that has
side effects says so with `effect`:

```whisker
fn add(a Int, b Int) Int { a + b }              // pure

effect fn show(label String, n Int) {           // has side effects
  print(label, n)
}
```

What counts as an effect:

- the builtins `print`, `exit`, `each`, `seed`, and the assertions `assert`,
  `assertEq`, `assertNot` and `assertViolates`; every other builtin is pure,
  since a failure is a value;
- every member of a Go package imported with `import go`, except a function of
  your own module that Whisker reads completely, and the functions of `strings`,
  `unicode` and `unicode/utf8` that `verify` models (see
  [Go functions that are pure](#go-functions-that-are-pure));
- a call of a function or lambda whose type says it has effects.

Where effects are allowed:

- an `effect fn` may call anything;
- the top level of a program is an effect context, like Go's `main`;
- a function with a name the test runner calls (it starts with `test`, `prop`,
  `fuzz` or `example`, followed by a capital or a digit) is an effect context
  without being marked, and so is the body of a test, which the runner calls.
  These names are kept for that in every file, a test file or not, so such a
  function counts as having side effects wherever it is declared: a pure
  function cannot call it, and a helper needs another name;
- a contract clause (`requires`, `ensures`) is always pure: it may call any
  function that has no effects, and nothing that has them.

Calling a function with effects from a pure body is a compile error:

```text
error: function noisy is pure, so it cannot call print, which has side effects; declare it as effect fn to let it have side effects
```

A lambda is not marked: its effect is inferred from its body. A lambda that
prints has effects, and the error shows up where it flows into something pure.
`effect fn(x Int) { ... }` marks one explicitly.

The marker is part of a function's type: `fn(Int) Int` is a pure function type
and `effect fn(Int) Int` one with effects. A pure function fits an `effect fn`
type, because nothing is lost by calling it where effects are allowed; a
function with effects does not fit a pure type. That holds inside a type too:
a `List[effect fn() Int]` does not fit `List[fn() Int]`, nor a function that
returns a function with effects `fn() fn() Int`. For a parameter of a function
type it is the other way round: a function that takes a pure function
`fn(fn() Int) Int` does not fit `fn(effect fn() Int) Int`, since it would be
given a function with effects. A list written out, and an `if`
or a `match` that picks one of several values, has effects wherever any of its
elements or branches has them; a function in it may be given one with effects
only where all of them take one.

```whisker
effect fn run(f effect fn(Int) Int, x Int) { print(f(x)) }
fn inc(x Int) Int { x + 1 }
run(inc, 1)                    // a pure function where an effect one is wanted: fine

fn twice(f fn(Int) Int, x Int) Int { f(f(x)) }
// twice(fn(x int) { print(x) }, 1)
//   error: expected fn(int) int but got effect fn(int) (the function has side effects, ...)
```

Naming a function with effects is not calling it, so a pure function may take
one as a value and hand it on; it may not call it.

`map`, `filter`, `fold` and `flatMap` take the effect of the function they are
given. With a pure function the call is pure. With a function that has side
effects the call has side effects itself, so it is allowed in an effect context
and an error in a pure body (`function f is pure, so it cannot call map with a
function that has side effects`). `each` is for effects and takes either.

```whisker
names := ["tama", "mike"]
print(map(names, upper))                        // pure callback, pure call
each(names, fn(n) { print(n) })                 // effect callback
print(map(names, fn(n) { print(n)
  n }))                                          // allowed at the top level
```

What a builtin passes to the function it is given (an element of a list, the
accumulator of `fold`, what a decoder read) has to fit that function's parameter
as an argument of a call written out does. So in a pure function, an `effect fn`
and at the top level alike:

```whisker
effect fn loud(n Int) Int { print(n)
  n }

fn take(g fn(Int) Int) Int { g(7) }

// map([loud], take)
//   error: Argument 1 of take, which map calls: expected fn(Int) Int but got effect fn(Int) Int (...)
```

A callback whose parameter is an `effect fn` type takes it. A lambda whose
parameter has no type takes the element's, so calling it is an effect of the
lambda. What `append`, `put`, `unwrapOr` and `fold` give back has the effects of
everything that goes into it.

`parMap`, `par2`, `par3`, `par4`, `par5`, `par6`, `par7` and `par8` are the
exception: they run the functions they are given on several goroutines, where
effects would happen in no fixed order, so they take only functions shown to be
pure (`parMap` its last argument, the others every argument). A function with
effects is an error wherever the call is, the top level included (`parMap takes
only a pure function, and show has side effects; use map for a function that has
side effects`; for `par2` to `par8` the message names the builtin and says to
call the functions one after another instead), and so is a function whose type
is not known, even without `-strict`. What they take is checked as `-strict`
checks it, with or without the flag: a function that calls a value whose type is
not known, or a method of a Go value, has side effects, and so does whatever
calls it or holds it. That reaches through a binding, an `if` or a `match` that
picks one of two functions, a function applied in part, and a named function
declared pure, and through what a function returns and the elements of a list.
A function type written without `effect` that is given such a function, or a
value of unknown type that could be one (a parameter, a binding, a field, the
element type of a `List`, a function's result), has side effects too, so what is
read back from it is refused (`par2 takes only a pure function, and g has side
effects`). Since this is checked where they are called, they can only be called:
bound to a name or handed to a function, they are an error (`par2 can only be
called, not used as a value`).

Not every value has a type that says what is in it: a dict written out, a list
of things of different types and a builtin named as a value (`p := print`) do
not. The effects are kept all the same. What is taken out of a value that a
function with effects went into (by an index, a pattern, `get`, a generic
function and so on) may have effects, so a pure function or a contract clause
may not call it:

```whisker
fn greet() {
  d := {"say": print}
  d["say"]("hi")
  // error: function greet is pure, so it cannot call d["say"], which may have side
  //        effects: its type is not known, and a function with side effects goes into it
}
```

Which of them it is is not followed: a pure function may not call a pure
function either when it takes it out of a dict that also holds one with
effects, and such a value does not fit where a pure function type is wanted, at
the top level too. A dict of pure functions is used as before.

A value the program itself gives no type (a parameter, field or result written
`Dynamic`, or a lambda's parameter that nothing gives a type) is not checked,
whether it is called or passed where a function is wanted: nothing can be said
about it, and refusing it would make every program that mixes typed and untyped
code unwritable. Neither is a call of a method of a Go value. They are where a
pure function can reach an effect.

`whisker verify -strict` closes those places, on the principle that what cannot
be shown to hold is refused. There, calling a value whose type is not known, or
a method of a Go value (other than one that is
[pure](#go-functions-that-are-pure)),
counts as an effect: a pure function or a contract
clause that does it is an error, and a lambda that does it is a lambda with
effects. A value of no known type, or a builtin that has effects, may not be
passed (by a builtin to the function it calls as well), bound, returned or stored (as a field, or an element of a `List` or
`Dict` written out) where a pure function type is wanted, or a type that holds one (a `List`,
an `Option`, a tuple, a struct with a function field). So is a value whose
type is only partly unknown (a `List[Dynamic]`, a tuple with a `Dynamic` member)
where the type wanted holds a pure function at that place. Give the value a
type, for instance by reading it with `decode`, or, where a function type is
wanted, declare it `effect fn`.

A failure is a value, not an effect: a pure function may be
declared to fail (`fn parse(s String) Result[Int, String]`). A defect (division by
zero, overflow, a broken contract) is not an effect either.

The rule is about the declaration a name reaches, not the name: a pure body may
bind a name of its own that happens to be the name of a function with effects.

`pure fn` no longer exists. Writing it is a syntax error that says to remove
`pure`, and to mark side effects with `effect` instead.

#### Contracts

Between the signature and the body, any number of contract clauses may be
written: `requires <expr>` is a precondition, `ensures <expr>` a postcondition,
and inside an `ensures` clause `result` is the returned value. The clauses keep
the order they were written in, may share the signature's line or sit on lines
of their own, and are allowed on named functions, not on a lambda.
`whisker fmt` writes each clause on its own line, indented two spaces, with the
opening brace on a line of its own.

```whisker
fn abs(x Int) Int
  requires x > -9223372036854775807
  ensures result >= 0
{
  if x < 0 { -x } else { x }
}
```

Every clause is checked each time the function runs, under `whisker run`,
`whisker build` and `whisker test` alike: the `requires` clauses on the way in,
in order, and the `ensures` clauses on the value about to be returned,
whichever path of the body it comes from.

A clause that does not hold is a *defect*, not an error. A contract is the
program's own promise about itself: a `requires` that does not hold means a
function was called wrongly, an `ensures` that does not hold means it answered
wrongly, and a correct program never meets either. So nothing in the language
handles one. There is no form that turns it into a value. The program stops, writes a report
to standard error and ends with exit status 3. (1 stays the status of an error
nothing handled. 2 is never used: the Go runtime ends a program with 2 for a
panic of its own, which a report could not be told from.) There is no
transition period; a program that used to catch a violation now ends at it, and
the report says where.

A contract violation is not an `Err`, so no `match` or `unwrapOr` sees it either: a function that has a contract and also returns a `Result` still ends the program when the contract is broken.

The report has five fields:

| Field | Type | Meaning | Example |
|-------|------|---------|---------|
| `kind` | string | `"requires"` or `"ensures"` | `requires` |
| `function` | string | the function whose contract it is | `clamp` |
| `clause` | string | the clause that did not hold, written back in one fixed spelling | `lo <= hi` |
| `values` | dict | each name the clause mentions that has a value to show, and that value: the parameters, and for an `ensures` also `result` | `lo = 5`, `hi = 2` |
| `position` | string | who is answerable, as `file:line:column` | `main.wsk:20:7` |

The `values` are the names the clause mentions, not every argument the function
was called with: the parameters it names, `result` for an `ensures` when it
names that. A `requires` that mentions only `lo` and
`hi` reports those two and not `x`. A global the clause reads is not listed,
since the function has no value of its own to show for it, and neither is a name
that is no parameter. An `ensures` that names `result` and a global reports only
`result`:

```whisker
limit := 10
fn below(x Int, y Int) Int
  ensures result < limit
{
  x
}
print(assertViolates(fn() { below(50, 7) }).values)   // {result: 50}
```

The position says whose mistake it is. A `requires` is the caller's to keep, so
its position is the call that broke it, where the called function's name is
written. An `ensures` is the function's own promise, so its position is the
function, where its `fn` begins. A `requires` is reported at the call for a call of
a named function written with any number of arguments, none included, and for a
call written as a pipe, `x |> f(y)` or `x |> f`, where the call is the name after
the pipe. The calls that are not of that kind have no call to point at, and
report the statement they were made from: a call through a function value (a
function held in a variable, or passed to `map`), and a partially
applied function, which is completed by a call through a function value.
`whisker run`, `whisker build` and the playground report the same position for
each.

```text
main.wsk:20:7: contract violated: clamp requires lo <= hi
  lo = 5
  hi = 2
```

A value is shown on one line. A string is quoted wherever it is, inside a list,
a dict or a struct as well, and a newline, an escape or any other character that
cannot be seen is written out (`\n`, `\x1b`), so nothing a value holds can break
the report into lines of its own:

```text
main.wsk:8:7: contract violated: firstNote requires len(tags) == 0
  tags = ["line one\nline two", "plain"]
```

A value longer than 80 characters is cut there, a string that was cut is closed
with its quote, and `…` ends it. Only as much of a long value is written out as
the line needs. The `values` field holds the whole value, as it is.

A clause that is itself an error (a function it called failed and the clause
used `?`) is an ordinary error, passed on as it is.

##### Clauses of a type

A struct may say what holds of every value of it, with any number of `requires`
clauses after its body, on lines of their own or on the line of the closing
brace. A clause names the fields, and may carry a
[requirement ID](#requirement-ids).

```whisker
fn ordered(lo Int, hi Int) Bool { lo <= hi }

type Range struct { lo Int, hi Int }
  requires ordered(lo, hi)
  requires "RANGE-2": hi < 1000
```

Everything that makes a value of the type checks the clauses, in the order
written:

- a call of the constructor, `Range(1, 2)`, also written in a pipe;
- the constructor used as a function value, `map(xs, Point)`, also when it is
  applied to some of its arguments first;
- a [record update](#record-update), `{ r | lo: 3 }`: all the fields it names are
  replaced, and then the new value is checked once;
- a Go program that hands a value to a [package](#a-go-package) written from the
  file.

A value that is read, matched or passed on is not checked again.

A clause of a type is a promise about every value of it, so
[`whisker guard`](#verify) reports one that was removed or changed.

A clause that does not hold is the same defect as a function's `requires` that
does not hold. In its report the `kind` is `requires`, the `function` is the
name of the type, and the `values` are the fields the clause names. The
`position` is the name of the constructor where a call of it is written, the
`{` of an update, and, for a call through a function value, the statement it is
made from.

A clause is a `Bool` with no effects, under the rules of a function's
`requires`: it may not use `?` or `result`. It may not make a value of its own
type, itself or through the functions it calls, also those a top-level binding
holds, since checking that value would run the clause again. A function that
comes in a field of the value is not looked into: a clause that calls one which
makes a value of the type runs without end. A type with clauses is declared at
the top level.

Only a struct takes clauses, not a sum type, a new type or an alias, and it
takes no `ensures`. Since `requires` is also an ordinary name, a line after a
struct that begins with it is read as a clause unless it is a binding or an
assignment (`requires := 4`). In a file that declares a function or a binding
called `requires`, a line that begins with `requires` followed by `(`, `[`, `.`
or `|>`, or that holds nothing else, uses that name instead. Each file is read
by itself for this, so a binding in `foo.wsk` does not count in `foo_test.wsk`.

Generated inputs of `whisker test` are values that meet the clauses. A property
or a contract for which nearly no value does is reported as `SKIP`.
`whisker verify` proves that what pure functions make meets the clauses (see
[Types with clauses](#types-with-clauses)). `whisker export lean` and `whisker
prove` do not read a type's clauses yet: they skip a function that takes or
makes a value of such a type. They also write no theorem of a function whose
call can run a clause that makes one, its own or that of a function it calls;
where the body makes none, the definition is still written, but not that of a function that
calls one whose `requires` makes such a value.

##### Requirement IDs

A clause may name the requirement it stands for: a string literal and a colon
before its expression, `requires "PASSWORD-1": allUsable(s)` or
`ensures "PASSWORD-2": result`. A string followed by a colon is not an
expression, so `ensures "abc" == s` is still a clause with no ID that compares
a string. The ID is a name, not part of what the clause asks or promises: it
changes nothing a run checks or a proof proves. It is used where the clause is
named.

```whisker
fn clamp(x Int, lo Int, hi Int) Int
  requires "CLAMP-1": lo <= hi
  ensures "CLAMP-2": result >= lo && result <= hi
{
  if x < lo { lo } else if x > hi { hi } else { x }
}
```

- An ID that is an empty string (`ensures "": result`) is a syntax error.
- An ID may not start with `whisker:`, in any case and with any spaces before
  it: that is how the markers of a [proof file](#prove) start, and `check`
  refuses it.
- An ID names one clause in a file: two clauses with the same ID, in one
  function or in two, are an error that names both. So are two IDs that become
  the same theorem name (below), such as `PASSWORD-2` and `PASSWORD_2`: the
  file is refused, never a theorem silently renamed.
- `whisker export lean` names the theorem of an `ensures` clause with an ID
  after the ID, and starts the comment above it, which says the theorem in
  English (see [Contracts in English](#contracts-in-english)), with
  `requirement ID:` and the ID, so that no ID makes the comment a marker of a
  [proof file](#prove) (`-- whisker: end`): each character other than an ASCII
  letter, a digit or `_` becomes `_`, and a name that would start with a digit
  or `_` starts with `req_`: Lean takes no name that starts with a digit, nor
  `_` alone, and keeps the names that start with `_` for its own. A name Lean
  reserves is written in `«»`, as a definition's is. The theorem is
  `protected`, so an ID that is a name of Lean's (`Int`, `Bool`) hides nothing
  the statements after it use: it is reached by its full name, `Whisker.Int`.

  ```text
  -- requirement ID: CLAMP-2: For every x, lo and hi such that lo is at most hi: clamp(x, lo, hi) returns without stopping, and its result is at least lo and at most hi.
  protected theorem CLAMP_2 (x : Int) (lo : Int) (hi : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) (lo_range : -2 ^ 63 ≤ lo ∧ lo < 2 ^ 63) (hi_range : -2 ^ 63 ≤ hi ∧ hi < 2 ^ 63) (h1 : lo <= hi) : clamp x lo hi >= lo && clamp x lo hi <= hi := by sorry
  ```

  `ensures "1-2": ...` is the theorem `req_1_2`, and `ensures "-": ...` or
  `ensures "要": ...`, which have no character a name takes, `req__`, so the
  two in one file are refused as any two IDs that become one name are. Moving
  or reordering clauses that have IDs does not rename their theorems. A clause
  with no ID is named by its function and its position among the `ensures`,
  `clamp_ensures_1`,
  with `_` added when that name is taken, by an ID's theorem too. When an ID's
  name is the name of a definition in the file, the contract is left out and
  named with the reason, as one that cannot be translated is. A `requires`
  clause is a hypothesis, which keeps its name (`h1`, `h2`, ...); its ID is
  held to the rules above all the same.
- `whisker verify` names the ID of a clause it disproves before the clause:
  `breaks: CLAMP-2 (ensures result >= lo && result <= hi)`, and so the ID of
  a callee's `requires` that a call does not satisfy:
  `breaks: CLAMP-1 (the call clamp(x, 5, 2) satisfies requires lo <= hi of clamp)`.
  When two clauses of one function read alike in the report (two `match`
  expressions are both written `…`), no ID is named, since which of them
  broke is not known.
- `whisker guard -since` reads an ID that changed on a clause whose
  expression did not as information, not as a loosening:
  `main.wsk: clamp: requires lo <= hi: requirement ID changed from "CLAMP-1" to
  "CLAMP-4"`, and `requirement ID "CLAMP-1" added` or
  `requirement ID "CLAMP-1" removed, the clause kept`. Of a function or a type
  it reads as renamed, these follow the `renamed to` line, under the new name. A
  clause removed or changed is reported as before, with its ID:
  `requires removed or changed: "CLAMP-1": lo <= hi`.
- `whisker fmt` keeps the ID, written `"ID": ` before the expression.

##### Contracts in English

`whisker export lean` writes each theorem in plain English in a comment above
it, so that someone who does not read Lean can check that the theorem says
what the requirement says. The sentence is read off the same clauses as the
statement, so the two cannot drift apart:

```whisker
fn password2(s String) Bool
  requires allUsable(s)
  requires len(s) < 12 || len(s) > 64
  ensures "PASSWORD-2": result
{
  len(s) < 12 || len(s) > 64
}
```

```text
-- requirement ID: PASSWORD-2: For every s such that allUsable(s), and len(s) is less than 12 or greater than 64: password2(s) returns without stopping, and its result is true.
protected theorem PASSWORD_2 (s : Whisker.Bytes) (s_lt : s.length < 2 ^ 63) (h1 : allUsable s) (h2 : ...) : ... := by sorry
```

The sentence starts with `requirement ID:`, the clause's [requirement
ID](#requirement-ids) and a colon when it has one. Then `For every` and the parameters (`s`; `a and b`;
`a, b and c`), `such that` and the `requires` clauses joined by `, and`, and a
colon; a function with no parameters starts with `When` and its `requires`
instead, and one with neither starts with the call. Then the call,
`password2(s)`, `returns without stopping, and` and the `ensures` clause, and
a full stop. A function that cannot stop is said to return without stopping
too, since its definition gives no defect. The ranges a theorem assumes of
each `Int`, `UInt` and `String` are not said: they are what every value of the
type is.

Each operator and a `match` has one form:

| Clause | English |
| --- | --- |
| `result` | its result |
| `a == b` | a is equal to b |
| `a != b` | a is not equal to b |
| `a < b` | a is less than b |
| `a <= b` | a is at most b |
| `a > b` | a is greater than b |
| `a >= b` | a is at least b |
| `a && b` | a and b |
| `a \|\| b` | a or b |
| `!a` | not a |
| `x`, where a `Bool` is wanted | x is true |
| `!x`, where a `Bool` is wanted | x is false |
| `a + b` | a plus b |
| `a - b` | a minus b |
| `a * b` | a times b |
| `a / b` | a divided by b |
| `a % b` | the remainder of a divided by b |
| `-a` | minus a |
| `match s { P => a, ... }` | when s is P, a; ... |
| an arm `P if g => a` | when s is P and g, a |
| an arm `_ if g => a` | when g, a |
| an arm `_ => a` | otherwise, a |

`x` there is a name, `result`, a field (`p.ok`) or an element (`xs[0]`): a
call is said as it is written, `allUsable(s)`, and `!allUsable(s)` is
`not allUsable(s)`. A `Bool` is wanted in a whole clause, an operand of `&&`,
`||` and `!`, a guard, and an arm of a match that stands where one is. `/` and
`%` are Whisker's, which truncate toward zero. Of two operands in a row of one
run of `&&` or of `||` that say something of the same value, the second
leaves the value out: `len(s) < 12 || len(s) > 64` is
`len(s) is less than 12 or greater than 64`, and `n >= 0 && n <= 9`
`n is at least 0 and at most 9`. Everything else is written as the program
writes it, never guessed at: a call, a field, an index, a literal (`0x7e`, as
written), a list, a tuple, a lambda and a pattern, and inside any of these the
returned value is `result`: `len(filter(xs, fn(x Int) { x > 0 })) is at most 2`.

English has no precedence, so parentheses stand where the clause groups what
the words would not: around a `&&` in a `||` and a `||` in a `&&`, a
comparison, `&&`, `||` or `!` that is an operand of a comparison
(`its result is equal to (n is greater than 0)`), an operand of arithmetic
that is arithmetic or a `-`, unless it is the left operand of an operator
that binds as tightly (`a plus b minus 1`, `a minus (b minus 1)`, and always
for `%`), an operand of `!` that is an operator or a match, and a `match`
that is not the whole of an `ensures` clause.

The comment is a plain `--` line comment. Lean does not read it, and nor do
`whisker prove`'s reading of the file and its rules for an answer: the
statement under it is what is checked and proved.

##### Contracts or errors

A contract states what is true of a correct program. What depends on the world
outside it is not that, so it is not a contract: a number a user typed, the
contents of a file, the answer of a server. Any of those can be wrong even when
the program is correct, so each one has to be a value the program can handle. Check it
where it comes in, giving an `Err` when it is wrong, and let the contract guard
what lies behind that check:

```whisker
// The contract: a caller that gets this wrong has a bug.
fn clamp(x Int, lo Int, hi Int) Int
  requires lo <= hi
{
  if x < lo { lo } else if x > hi { hi } else { x }
}

// The door: the range comes from outside, so it is checked as an error.
fn clampInput(x Int, lo Int, hi Int) Result[Int, String] {
  if lo > hi { Err("lo is above hi") } else {
    Ok(clamp(x, lo, hi))
  }
}

print(clampInput(15, 0, 10)) // Ok(10)
print(unwrapOr(clampInput(1, 5, 2), -1)) // -1
```

The rule of thumb is to ask where the value came from. A value the program
computed itself, from values it has already checked, is the program's to get
right: write a contract. A value that came in from a user, a file or the
network is not the program's to get right: give an `Err`. A program is
usually both, with the entrance doing the checking and the functions behind it
keeping their promises:

```whisker
// Inside: the program's own promises. A caller that breaks one has a bug.
fn percent(part Int, whole Int) Int
  requires whole > 0
  requires part >= 0
  ensures result >= 0
{
  part * 100 / whole
}

// The entrance: both numbers arrive as text from outside, so every way they
// can be wrong is an error the caller can handle.
fn percentOfText(part String, whole String) Result[Int, String] {
  p := parseInt(part) ? fn() { "part is not a number" }
  w := parseInt(whole) ? fn() { "whole is not a number" }
  if w <= 0 { Err("whole must be above zero") } else {
    if p < 0 { Err("part must not be negative") } else {
      Ok(percent(p, w))
    }
  }
}

print(percentOfText("3", "4")) // Ok(75)
print(unwrapOr(percentOfText("three", "4"), -1)) // -1
print(percentOfText("3", "0")) // Err(whole must be above zero)
print(percent(3, 0)) // a bug in the caller: ends the program
```

The last line is not an error to handle. It calls `percent` the way its
`requires` says no caller will, so it ends the program with status 3:

```text
main.wsk:23:7: contract violated: percent requires whole > 0
  whole = 0
```

##### Looking at a violation

A test of a contract has to see the violation happen, and this is the one place
a defect is looked at. `assertViolates(fn)` calls `fn()` and passes when the
call breaks a contract, answering with the report as a value whose five fields
can be read. It fails when `fn` runs to the end, and when it fails with an
ordinary error, since an error is not what was asked for.

```whisker
rejectsInvertedRange := test("clamp rejects an inverted range", fn() {
  v := assertViolates(fn() { clamp(1, 5, 2) })
  assertEq(v.kind, "requires")
  assertEq(v.clause, "lo <= hi")
})
```

An `assertViolates` that fails is an ordinary assertion failure, like a failed
`assert` or `assertEq`: it fails the test it is in, and nothing handles it.
Its message says the error it met once: `error: assertViolates expected the
function to break a contract, but it failed with an error: no luck`.

`assertViolates` is a built-in like `assert` and works wherever a program is
written, not only in a test file, but a program that wants to carry on after a
broken contract has no other way to say so: a test is where it belongs.

Under `whisker test`, a test that ends at a broken contract fails, and is
reported with the report of the violation, and the tests after it run. The run
ends with status 1 as it does for any failed test; 3 is the status of a program
that stopped at a defect. `-fuzz` fails a case that breaks a contract with the
same report and the input that did it, and `-mutate` kills a mutant that makes
a test fail in this way.

A clause must be a `Bool` and is a pure place: it may call any function that
has no side effects, and nothing that has them (an `effect fn` may carry a
contract, but its clauses are always pure), and sees the parameters and the top-level bindings but not the
locals of the body. `result` exists only in `ensures`, in a function that
returns a value, and a parameter called `result` clashes with it. A clause with
no expression, a contract on a lambda, and `result` outside an `ensures` are
syntax errors.

Three tools use contracts:

- `whisker test` tries the contract of each pure function in the file under test
  (`foo.wsk` for `foo_test.wsk`) that has an `ensures`, on inputs of the types of
  its parameters: `Int`, `UInt`, `Rune`, `Float`, `Bool`, `String`, `Unit`,
  `List`, `Dict`, `Option`, `Result`, tuples, and the records, sum types and new
  types the program declares, made of these (see [Property
  tests](#property-tests) for how each is generated). It runs the function on
  100 inputs (`-prop-count`, `-seed`), made to satisfy its `requires` where the
  clauses can be read:

  - A clause, or a part of one joined by `&&`, that bounds one parameter by a
    constant (`n >= 0`, `x < 100`, `0.5 < x`, `c >= 'a'`, `n == 7`,
    `m > 0 - 9223372036854775807`) narrows the inputs of an `Int`, `UInt`,
    `Float` or `Rune` parameter to the range it allows, and one that bounds
    the length of a list parameter (`len(xs) > 5`) the lengths of its lists,
    up to 1000: a list asked to be longer is generated as any other, and the
    `requires` refuses those too short. The constant is a literal, a negated
    one, or a sum or difference of them. The edge values tried first are the
    type's own that fall in the range, and its ends: for `n >= 0`, 0, 1, the
    largest `Int` and the one below it. A
    clause that orders two parameters of the same type (`lo <= hi`, `a < b`)
    generates both, then puts them in order.
  - When `z3` is on the `PATH` and `whisker verify` translates the `requires`
    (see [Verify](#verify)), z3 is asked, as the test is built, for up to 10
    different inputs that satisfy it, some pinned to the edges (0 and the
    limits of an integer, 0.0, the empty list and the empty string), and they
    are run before the generated ones, on top of the attempts those are given,
    so that ones the function refuses leave the generated inputs all of
    theirs. A function with a parameter that is a function gets none. A
    function the `requires` calls is
    read as it is, opened up to four times inside itself when it calls
    itself, so `requires isSorted(xs)` is satisfied by sorted lists of a few
    elements. The report says how many came from z3:
    `PASS: contract of abs (100 cases, 10 from z3)`. Without z3, or with a
    `requires` it does not translate, the inputs are generated alone.

  Any other clause is left as it is: an input that breaks the function's own
  `requires` is thrown away and not counted (an input it refuses is no
  counter-example), and shrinking does not move onto one. It reports
  `PASS: contract of abs (100 cases)` or `FAIL: contract of abs` with the
  smallest input found, written as the program writes the value
  (`o = Order(0, [])`), and the seed. When 90% or more of the inputs fail a
  `requires`, the function is reported as `SKIP`, naming the clause that
  refused the most of them:
  `SKIP: contract of f - too few valid inputs: only 3 of 1000 generated satisfied requires, so the contract was not tried; most were refused by requires x % 1000 == 7`.
  A function with a parameter of a type no input can be generated for is
  reported as `SKIP` too, with the type:
  `SKIP: contract of run - cannot generate a value of type Box, which holds
  fn(Int) Int`.
- `whisker verify` proves a contract for every input, and tries the contract of
  a function it does not prove as `whisker test` does; see [Verify](#verify).
- `whisker export lean <file>` writes each pure function as a Lean 4 definition
  and each `ensures` as a theorem, with its `requires` as hypotheses and `sorry`
  for its proof, to be proved in Lean. A theorem is named after the clause's
  requirement ID when it has one, and by its position (`abs_ensures_1`) when it
  has none; see [Requirement IDs](#requirement-ids). A comment above each
  theorem says it in English; see [Contracts in English](#contracts-in-english).
  A property is written as a theorem that no input fails it; see [Proving
  properties](#proving-properties).
  A function it cannot translate is left
  out and named on standard error as `skipped: name (reason)`; the reason names
  a type in lower case, such as `fn(int) int` and `List[int]`.

  A function that can stop is written as a function into `Except Whisker.Defect
  T`, so that a theorem proved about it also says it does not stop. The places
  it can stop are the ones [Verify](#verify) asks about: a division or remainder
  by a value that may be `0`, a `Float` included (a literal other than `0` asks
  nothing), an operation of integers whose result can leave
  the 64-bit range (below), an index of a list that may be out of its range
  (below), an `Int` handed to a Go integer it may not fit, and in Go a division
  by zero, a negative shift count, a nil pointer, a `panic`, an index of a
  string, a slice or an array out of range, a `make` of a length out of range,
  a write to a nil map, and a Go pointer that is handed to Whisker nil. A call
  of a function that can
  stop can stop too. So can a call of a function that has a `requires`: the call
  checks the clauses on its arguments and gives `.error .contract` where one
  does not hold, as the program stops there. The arguments are worked out
  first, then the clauses in the order written, then the function called. The
  clauses are written once, as a definition named after the function
  (`half.requires`, a `Bool`, or an `Except` where a clause can stop;
  `half.requires_` where a type is named `half`), and the check is around what
  follows the call (`if !(half.requires n) then .error .contract else do`), so
  that the proof that a recursive function ends has that it passed. The
  function called is written as before: it does not check its own `requires`,
  which are the hypotheses of its theorems. A function handed over as a value,
  as in `map(xs, half)`, checks them on each value it is given, and so does a
  call in a contract clause. A function that calls one whose `requires` cannot
  be written is skipped. `Whisker.Defect` is an `inductive` with one
  constructor for each kind of defect: `divByZero`, `overflow`, `index`, `nil`,
  `shift` and `panic`, and `contract` for a `requires` a call breaks. It is declared by Whisker's Lean library, which the file imports
  (see [Whisker's Lean library](#whiskers-lean-library)); a file that cannot
  import the library declares it at the top of the file, after the namespace
  (`Defect_` where a Go package the program calls is named `Defect`). Each place gives `.error`
  with its kind (`if y == 0 then .error .divByZero`), and the body is a `do`
  block in which what a call that can stop gives is bound with `←`, in the order
  the program meets it, and a value is returned with `pure` (`Pure.pure` where a
  parameter, a binding or a function is called `pure`). The right side of `&&`
  and `||` and the arms of a `match` stop only where they run, each in a `do` of
  its own, and so does a call in an arm's pattern or range bound, which runs
  only once the arms before it have failed; a guard that can stop is not written
  yet, and its function is skipped. A function with none of these places, that
  calls none that has one, is written as before, returning its value.

  An `if` with an `else` that gives a value, bound to a name, as the body of a
  `match` arm, an operand, an argument or in a clause, `else if` included, is
  Lean's `if c then a else b` (`let y : Int := if x > 0 then x else 0`). Where
  something in a branch can stop, each branch is a term of an `Except`, so it
  stops only where that branch is taken, and what the `if` gives is bound with
  `←`. A branch may bind names before its value (`x := ...`, `(a, b) := ...`
  and `_ := ...`), which are written as `let`s in that branch; a branch with
  any other statement before its value skips its function, with a reason that
  says so. An arm of a `match` that is a block is written the same way. A
  function that uses `?` is not written yet, and is skipped with that reason. A
  guard that is an `if` that can stop is not written, as no guard
  that can stop is. A reason names an expression as the program writes it, on
  one line: `the expression fn(y Int) { y + x } is not supported`.

  Where two operands of one expression can stop, the definition stops on the
  one the compiled program stops on. In a Whisker function that is the first as
  written, since each operation of the Go it compiles to is a call, and Go runs
  calls from left to right: in `1 / n + f(n)` the division is first. A value
  handed to a Go function is converted once every argument is worked out, so in
  `lib.two(n + 1000, stop(n))` a stop in `stop` comes before the `.error
  .overflow` of the conversion. In a Go function it is the order of gc: it
  walks an expression from left to right, depth first, and evaluates each call,
  `len`, `make`, `append`, slice expression, map written out, `&&` and `||`
  where it meets it, with what it needs, and what is left of the expression (a
  division, a shift, an index, a dereference) afterwards, from left to right.
  So in `1/n + B(n)` `B` runs first, and a panic in it is the defect, though it
  is written last. The values of a `return` or of an assignment are one such
  expression, as are the arguments of a call and the elements of a literal; a
  loop's first index is worked out before its bound. `verify` follows the same
  order (see [Verify](#verify)) for Go functions.

  An `Int` is Lean's `Int`, the integers, not `Int64`, which wraps around where
  the program stops: each `+`, `-` and `*` of `Int`s whose result can leave the
  64-bit range gives `.error .overflow` there (`if a + b < -2 ^ 63 || a + b >=
  2 ^ 63 then .error .overflow`), and so do `-a` of the smallest `Int` (`if a
  == -2 ^ 63`) and `a / b` and `a % b` of the smallest by `-1` (`if a == -2 ^
  63 && b == -1`), for `%` too, as the program stops there, though Go's `%`
  gives `0`. `/` and `%` of `Int`s are `Int.tdiv` and `Int.tmod`, which
  truncate toward zero as Go does (`-7 / 2` is `-3`, and `-7 % 2` is `-1`),
  where Lean's own `/` and `%` are Euclidean, whose remainder is never negative
  (`-7 / 2` is `-4`, and `-7 / -2` is `4`). A division by a literal other than
  `0` and `-1` asks nothing, and neither does a negative literal such as `-5`,
  which is a constant; a division by the literal `-1` asks only `if a == -2 ^
  63`. A `UInt` is a `Nat` kept below 2^64 the same way: a `+`
  or `*` whose result is `2 ^ 64` or more, and an `a - b` with `b > a`, give
  `.error .overflow`. Arithmetic on literals alone is given its type, `(1 :
  Int) - 2`, as Lean would read it as `Nat`'s. A clause's arithmetic is checked
  as the body's is.

  The theorem of a function that can stop states, under the `requires`, that it
  gives `.ok` and that the clause holds of what it gives, with `result` naming
  it: `match half x y with | .ok result => (result <= x) | .error _ => False`.
  So a proof shows that the function does not stop on any input the `requires`
  allows, and with no `requires` on `y`, `x / y` has no proof, since `y = 0`
  gives `.error`. The `ensures` of a function called is not checked at the call,
  as its own theorem states that it holds: so a theorem of a function that
  reaches one with an `ensures`, through any number of calls, is written only
  when every theorem of that `ensures` is, and is else left out as `skipped:
  name's contract (it rests on the ensures of f, of which no theorem is
  written)`. It shows what it says only once those are proved too. Each `Int` parameter is an `Int` with the hypothesis that it
  is in the 64-bit range, `(x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63)`, and each
  `UInt` a `Nat` below 2^64, `(n_lt : n < 2 ^ 64)`, and each `String` shorter
  than 2^63 bytes, `(s_lt : s.length < 2 ^ 63)`, and each `List` shorter than
  2^63 elements, `(xs_lt : xs.length < 2 ^ 63)`, as a Go slice is (2^31 for
  both where a Go `len` in the module gives a 32-bit `int`, as on
  `GOARCH=386`), wherever it sits in the parameter: in a tuple part by part
  (`p.1`, `p.2`), in a list for each element, beside the list's own length
  (`(xs_range : xs.length < 2 ^ 63 ∧ ∀ e ∈ xs, ...)`), in a struct or a new type field by field (`u.age`,
  `c.value`), in an `Option` for what it holds (`∀ e ∈ o, ...`), and in any
  other sum type by a `match` on its variants, in which a variant that holds
  none is `True` (`match s with | Shape.Circle e1 => -2 ^ 63 ≤ e1 ∧ e1 < 2 ^
  63 | Shape.Dot => True`); the hypothesis of a parameter that holds an `Int` is named
  `_range`, and one of only `UInt`s, `String`s and `List`s `_lt`. A length of
  2^63 - 1 is allowed, so these do not show that `len(xs) + 1` cannot
  overflow. A theorem that reaches Go code with a loop or a `make`, through
  its function, its `requires` or the clause it states, assumes instead that
  each `String`, and each list, slice and map, is shorter than 2^47, `(s_lt :
  s.length < 2 ^ 47)`, but for a slice of elements that take no memory: no
  process has the 128 TiB such a length is, and twice it still fits in an
  `int`, so an index stepped by two and a `make([]byte, 0, 2*len(s)+2)` are as
  Go runs them (2^31 stays where an `int` is 32 bits). A proof file written for
  such a theorem by a version of `whisker` that assumed 2^63 has no proof of
  the statement as it is now: `prove -check` says that the statement changed,
  and `whisker prove -o` writes the proof again. A parameter that holds
  more than 1000 of them, as a type that holds another twice, which holds
  another twice, and so on, can, leaves the function's contract out, with a
  reason that names the parameter's type. Lean's `omega` reasons
  about `Int` and `Nat` directly, so it proves such bounds. A clause that can
  stop is worked out in `Except` too: a `requires` is the hypothesis that it
  gives `.ok true`, and an `ensures` the conclusion, `((if y == 0 then .error
  .divByZero else if x == -2 ^ 63 && y == -1 then .error .overflow else pure
  (Int.tdiv x y > 0)) : Except Whisker.Defect Bool) = .ok true`.

  A `String` is its bytes, `Whisker.Bytes`, `abbrev Bytes := List UInt8` of
  Whisker's Lean library, which a file that cannot import the library declares
  after the namespace when it uses a string (`Bytes_` where a Go package the
  program calls is named `Bytes`), and not Lean's
  `String`, which holds only valid UTF-8: a Whisker string, and a Go one, holds
  any bytes, and a theorem about every `Whisker.Bytes` holds of those that are
  not valid UTF-8 too, such as `[0xff]`. A byte is a `UInt8`, whose type holds
  its range, and as `Bytes` is an `abbrev`, Lean's lemmas about `List` apply to
  it. A parameter, a result, a local, an element of a list or a tuple, a field
  of a Go struct and what a Go pointer points at are all `Whisker.Bytes`. A
  literal is the list of its UTF-8 bytes, `"é"` is `([195, 169] :
  Whisker.Bytes)` and `""` is `([] : Whisker.Bytes)`, in a `match` pattern too.
  `len(s)` is the number of bytes, `(s.length : Int)`, so `len("é")` is `2` as
  in the program, and Go's `len(s)` is `Int64.ofNat s.length`, of the width of
  Go's `int` (`Int32.ofNat s.length` where it is 32 bits). A list can be any
  length, while a string's length is a Go `int`, below 2^63: a theorem assumes
  each `String` parameter is, or shorter (above), and each string field of a Go struct
  parameter, nested structs and pointers too, and each string in a slice, an
  array or a map of one, so Go's `len` does not wrap, and
  `len(s) <= 9223372036854775807` has a proof. That is the only bound: `len(s) + 1`
  still gives `.error .overflow` of a string of 2^63 - 1 bytes, which the
  program could not hold in memory. `==` and `!=` are the lists' equality and
  `+` their `++`, and Go's `<`, `<=`, `>` and `>=` the lists' order, which
  compares the bytes in turn as Go does: a prefix comes first, and a byte above
  `0x7f` after every ASCII one.

  The list builtins are written as their counterparts of Lean's core.
  `len(xs)` of a list is its length, `(xs.length : Int)`, as of a string; a
  theorem does not bound the length of a list, so `len(xs) + 1` gives `.error
  .overflow` of a list of 2^63 - 1 elements. `toBytes(s)` is the bytes of `s`,
  each an `Int` from 0 to 255 as the program has it, `List.map (fun (b :
  UInt8) => (b.toNat : Int)) s`. `map(xs, f)` and `parMap(xs, f)` are
  `List.map f xs`, given the type of the list (`(List.map (fun (x : Int) => 0)
  xs : List Int)`), `filter(xs, p)` is `List.filter p xs`, and `fold(xs, init,
  f)` is `List.foldl f init xs`, which folds from the left, `f` taking what was
  folded so far and then the element, as the program does. A lambda handed to
  them is a Lean `fun` whose parameters have the types the checker gave them
  (`fun (b : Int) => b < 33 || b > 126`), and its body is written as a
  function's is; a pure function of the program is handed by its name. Where
  the function can stop, they are `List.mapM`, `List.filterM` and
  `List.foldlM`, the lambda a `do` of its own, and each goes through the list
  in order and gives the first `.error`, as the program stops at the first
  element it stops on (`parMap` too, which stops at the lowest index that
  fails). `xs[i]` of a list is the element at `i`, and an index that is
  negative or past the end stops the program: `if i < 0 then .error .index`,
  then `match xs[i.toNat]? with | some v => pure v | none => .error .index`
  (only the `match` for a literal such as `xs[0]`). An index not known to be
  an `Int` skips the function (the checker refuses a `UInt` one). In a contract
  a lambda is written on the theorem's line, and one whose body has statements is not
  written yet. Where an `ensures` clause binds the function's name or a
  parameter's, as a lambda's parameter or in a pattern, `result` is named
  before the clause, so that what it stands for is not taken for the name
  bound there: `ensures map([0], fn(x) { result }) == [0]` of `f(x Int)` is
  `let result := f x; (List.map (fun (x : Int) => result) ...`, and of a
  function that can stop, the name of the `.ok` arm gives way to a name
  `result` that a clause binds, such as a lambda's parameter (`.ok result_`).

  The builtins of strings are the models of the functions the runtime calls,
  which Whisker's Lean library holds (below): `upper(s)` is
  `strings.ToUpper s`, `lower(s)` `strings.ToLower s`, `trim(s)`
  `strings.TrimSpace s`, `contains(s, sub)` `strings.Contains s sub`,
  `split(s, sep)` `strings.Split s sep`, `join(xs, sep)` `strings.Join xs sep`
  and `replace(s, old, new)` `strings.ReplaceAll s old new`, after `if old = []
  then .error .panic`, as the runtime stops on an empty string to search for.
  `indexOf`, `slice` and `pad` count runes, as the runtime does, and are the
  models of its own functions: `indexOf(s, sub)` is `rt.IndexOf s sub`, the
  number of runes before the first match, or `-1`; `slice(s, i, j)` is `rt.Slice
  s i j`, the runes from `i` up to `j`, a negative index counted back from the
  end and both clamped to the string, written back as UTF-8, so a byte that is
  not valid UTF-8 comes back as U+FFFD; and `pad(s, n)` is `rt.Pad s n`, `s`
  with spaces after it up to `n` runes, or before it for a negative `n`, after
  `if n < -2 ^ 20 || n > 2 ^ 20 then .error .panic`. So `join(split(s, sep),
  sep) == s` holds of every string and separator, and has a proof by the lemma
  the file writes beside the models, `strings.Join_Split` (`simp [roundTrip,
  strings.Join_Split]` of `fn roundTrip(s String, sep String) String ensures
  result == s { join(split(s, sep), sep) }`).

  A `Rune` is Lean's `Int32`, any `int32`, not its `Char`, which is a code
  point: a theorem is of every `int32`, as a `Rune` from Go may be negative, a
  surrogate or above `0x10FFFF`, so a contract that holds only of code points
  needs a `requires` that says so, and a property that takes a `Rune`, which a
  test tries on code points, states a theorem of every `int32`. A rune literal
  is its code point (`(97 : Int32)`), `==`, `<` and the like and a `match` on
  literals and ranges are the `Int32`s', `toRunes(s)` is `utf8.runes s`, the
  runes of `s` as Go reads them, `runesToString(cs)` `utf8.encodeRunes cs`, a
  rune that is no code point the three bytes of U+FFFD, `runeToInt(c)`
  `Int32.toInt c` and `intToRune(n)` `rt.IntToRune n`, an `Option`. The library
  proves of them that a string has no more runes than bytes
  (`utf8.length_runes`) and that a rune takes 1 to 4 bytes
  (`utf8.length_encode`, `utf8.decode_width`). Any other builtin (`flatMap`,
  `keys`, `toString`, ...) is not written yet, called or handed to `map`: the
  function is skipped, with the builtin named (`skipped: flat (it calls the
  builtin flatMap, which is not written yet)`).

  A `Dict[V]` is `Whisker.Dict V` of Whisker's Lean library (below), in a
  parameter, a result, a binding and a field of a struct or a variant: an
  association list of the key's bytes and the value, read only through `get`,
  so that of two entries under a key the first is the one under it.
  `get(d, k)` is `Whisker.Dict.get d k`, an `Option`; `put(d, k, v)`
  `Whisker.Dict.put d k v`; `remove(d, k)` `Whisker.Dict.remove d k`; `d[k]` is
  `match Whisker.Dict.get d k with | some v => pure v | none => .error .index`,
  as the program stops on a key that is not there; `{}` is
  `Whisker.Dict.empty`, and a literal is that with a `put` for each entry. A
  Dict has no `==` in Lean, as comparing one stops the program: a type that
  holds one derives only `Repr`, and a function, a clause or a property that
  compares a Dict, or a value that holds one (`==`, `!=`, `assertEq`), is
  skipped. `len` and `keys` of a Dict are not written, a Dict is not handed to
  Go as a map nor does a Go map come back as one, and a Dict whose values have
  no known type (a bare `Dict`), or are of a type that is not written, skips
  its function. A theorem bounds what a Dict parameter holds under its keys
  (`∀ e ∈ d, ...`); it assumes nothing of the number of its keys. The checker
  does not know the type of `d[k]`, so it cannot hold one to the type of a
  Dict it is put in, where Lean's types would convert a `UInt` to an `Int`
  without a word: so in a function that uses a Dict, a value is written only
  where it is seen to be of the type wanted of it, and
  the function is skipped, with the expression named, where it is not
  (an operator on `d[k]` whose other side is of another type, `d[k]` handed to
  a builtin or to Go, `Some(d[k])`, a literal or a `put` of two types of value).
  A function is also skipped whose `match` has a literal or range pattern of the
  other kind of integer (`1` for a `UInt`, `1u` for an `Int`): in a run it
  matches nothing, where Lean would read the number in the type of what is
  matched.

  The structs, sum types and new types of the program are Lean types, declared
  ahead of the definitions, each after the types it holds, when a definition or
  a theorem written uses it. A struct is a `structure` of its fields
  (`structure Point where`, `x : Int`, `y : Int`), a new type a `structure` of
  one field, `value`, and a sum type an `inductive` with a constructor for each
  variant, which takes the variant's fields (`| Write (area : Area)`); a sum of
  names alone is an `inductive` of constructors with none (`inductive Verdict
  where | Allow | Ask | Deny`). Each derives `Repr` and `DecidableEq` (one that
  holds a `Dict`, `Repr` only), so `==`
  and `!=` compare two values field by field, as the program does.
  `Option[T]` is Lean's `Option T`, `Some(x)` is `Option.some x` and `None` is
  `Option.none`, and `Result[T, E]` is `Result T E`, an `inductive` the file
  declares with `Ok` and `Err`, not Lean's `Except`, which says where a function
  stops (`Result_` where the program declares a type called `Result`, as
  `Bytes_` and `Defect_` are where it declares `Bytes` or `Defect`). A generic
  type of the program is a type with parameters too (`structure Pair (α : Type)
  (β : Type)`, `Pair Int Bool`), named α, β, ... in order rather than as the
  program names them, so a parameter called `Nat` or `Whisker` does not hide
  the `Nat` a `UInt` is or the `Whisker.Bytes` a `String` is (a letter the
  program declares a type as, or a field of the type has as its name, is passed
  over). A constructor call is the constructor applied
  to the fields (`Action.Write Area.Source`, `Point.mk 3 7`, `Age.mk 3`), with
  its type given when the type is generic (`(Option.some 1 : Option Int)`), as
  Lean would read the numeral as a `Nat`. A binding takes the type written on
  it (`o Option[Int] := None` is `let o : Option Int := Option.none`); one with
  no type written whose value says no type arguments, `b := None`, leaves its
  function out with a reason that names the binding, as Lean cannot work them
  out either, while `b.item == None` is written as it is. `p.x` is the
  projection, and a field
  that every variant of a sum has is a `match` that takes it out of each;
  `{ p | x: 1 }` is `{ p with x := 1 }`; and a constructor pattern, or a
  variant with no fields, is the Lean pattern (`| Action.Write area =>`,
  `| Option.some (Option.some 0) =>`), inside a tuple or a list pattern too. A
  type that contains itself, directly or through other types (a tree), is not
  written yet, nor is one that holds a `Float` (whose `==` Lean cannot decide)
  or a function at any depth, or a `Dict` of values of no known type, nor one with the name of a type
  of Lean's that the file uses (`Nat`, `Option`) or a field Lean gives a
  structure itself (`mk`, `rec`): a function that uses one is skipped, with the
  type and the field named (`skipped: total (parameter m: the type Money is not
  written: its field amount holds a Float, whose == Lean cannot decide)`).

  A pure Go function of your own module that such a function calls (see [Go
  functions that are pure](#go-functions-that-are-pure)) is written too, with
  those it calls, named as Go names it (`lib.Clamp`) and of Go's own types: an
  `int32` (and a `rune`) is Lean's `Int32`, which wraps around as Go's does, a `uint64` a
  `UInt64`, a `bool` a `Bool`, a `string` its bytes, `Whisker.Bytes` (above), a
  struct of the module a `structure` written ahead of the definitions, and a
  pointer an `Option`, with nil as `none`. A Whisker value handed to it is
  converted as the bridge converts it (`Int32.ofInt x`, `UInt8.ofNat x.toNat`),
  and what comes back is widened (`r.toInt`, or `Int.ofNat r.toNat` of an
  unsigned one). `if`, `return`, a `switch`, local variables, calls and
  recursion are written; an `if` that does not return is written with what
  follows it in each branch. A shift by the width or more gives what Go gives,
  not Lean's count taken modulo the width. Where Go panics (a division by zero,
  a negative shift count, a `panic`, a nil pointer read with `*p` or `p.f`), the
  function gives `.error` with the kind, as above, and a pointer Go hands to
  Whisker gives `.error .nil` where it is nil. A nil pointer or a negative count
  that a condition on the same variable already rules out is not a place: after
  `if c == nil { return d }`, on the right of `c != nil &&`, after `if n < 0 {
  return 0 }` or under `if n >= 0`, reading `c.Val` or shifting by `n` cannot
  stop, until the variable is assigned again, so a function with no other place
  returns its value. A division by a value that may be `0` is written even under
  a condition that rules it out. A Whisker `Int` handed to a narrower Go integer
  gives `.error .overflow` where it does not fit, as the program stops there
  (`if x < -2 ^ 31 || x >= 2 ^ 31` for an `int32`, `if x < 0 || x >= 2 ^ 8` for
  a `uint8`, `if x < 0` for a `uint64`), and a literal that fits is handed over
  as it is; a `uint64` that comes back as an `Int` gives `.error .overflow`
  above the largest `Int`. Go's `s[i]` of a string is its byte at `i`, a
  `UInt8` (`s[i.toInt.toNat]!`), and `s[i:j]`, `s[i:]` and `s[:j]` are its
  bytes from `i` up to `j` (`(s.take j.toInt.toNat).drop i.toInt.toNat`); an
  index out of range, a bound that is negative or past the end, and `i > j`
  give `.error .index`, as Go panics there (`if i.toInt < 0 || i.toInt >=
  s.length then .error .index`).

  A slice and an array are `List`s of their elements, with the limits `verify`
  reads them with: no element of a slice or a map from outside is written, and
  one the function makes may be written to while it shares nothing, as a slice
  from outside may be appended to, so each is a value
  and a nil slice the empty list. `len(xs)` is `Int64.ofNat xs.length`,
  `xs[i]` is `xs[i.toInt.toNat]!` and `xs[i:j]`, `xs[i:]` and `xs[:j]` are as
  of a string, with `.error .index` where an index is out of range, a bound
  negative or past the length (a slice from Whisker has no room past its
  elements), or `i > j`. A slice the function makes is written out
  (`([a, b] : List Int64)`), `make([]T, n)` (`List.replicate n.toInt.toNat 0`,
  with `.error .index` where `n` is negative or longer than Go makes on the
  target: its bytes are at most `maxAlloc` of Go's runtime, 2^48 on a 64-bit
  target and 2^40 on iOS, and are taken to be at most 2^31 - 1 on a 32-bit one
  and WebAssembly, so `n <= 281474976710656` for a `[]bool` on `amd64` say;
  `make([]T, n, c)` is the same, with `.error .index` also where `n` is more
  than `c` or `c` is too long. Running out of memory below that is outside the
  model, as it is for a Whisker program. So is a string or a list built longer
  than Go can allocate (2^48 bytes on a 64-bit target), whether Go ends or
  panics, as `strings.Join` of many references to one long string does, but for
  the lengths a program asks for by number (`make`, `Grow`, `Repeat`), which are
  checked. A slice of elements that take no memory
  (`struct{ A [0]int64 }`) could be as long as an `int` goes, so a `make` of one
  stops past 2^32, sooner than Go, and a function that appends to one is not
  written. `verify` asks more of a `make`, at
  most 2^32 elements and what every target of the architecture allocates) or
  `nil` (`[]`); a buffer is the
  `Whisker.Bytes` written to it (`WriteRune(r)` appends `utf8.encode r`); `[]rune(s)` is
  `utf8.runes s`, with `.error .index` where a slice of it is bounded past its
  length (Go, whose capacity of it the language does not say, may not stop there; the
  comparison with Go that `prove` makes leaves such an input out, and counts it, where the
  slice is what `[]rune(s)` made and nothing else), and
  `string(rs)` of a `[]rune` is `utf8.encodeRunes rs`; a range over the runes of a
  string, `for i, r := range s`, is a range over `[]rune(s)` that, where it names
  `i`, carries the byte offset, adding `(utf8.decode (s.drop i.toInt.toNat)).2`,
  the bytes of the rune there; `xs[i] = v` binds `xs` to `xs.set
  i.toInt.toNat v`, after `.error .index` where `i` is out of range, and `xs
  = append(xs, a, b)` to `xs ++ [a, b]`. Where the model
  stops at a slice of a slice, or at a `make` of a length, and Go may not, no theorem is
  written of a function whose `requires` reach it, directly or through a function they
  call: a hypothesis there would leave out inputs the program accepts. An array is a
  `List` of its length:
  an index is checked against the length of its type and a constant one not at
  all, `len` is that length, and assigning one copies it, as a Lean value is.
  An array that `len` reads, or that a range that reads no element ranges over,
  is not evaluated where it holds no call: `len(xs[k])` and `for i := range
  xs[k]` of a `[][3]int` do not check `k`. Where it holds one, gc evaluates all
  of it: `len(xs[f(k)])` checks the index.
  A range over a slice or an array reads each element at its own index, which
  is in range, without a check. A map from strings, `map[string]T`, is
  `Option (List (Whisker.Bytes × T))`: nil is `none`, and a map its entries
  sorted by the bytes of their keys, with no key twice, so two maps with the
  same entries are the same value, which can be compared and printed, whatever
  the order they were put in. A map written out with constant keys is the
  sorted list (`some [(k1, v1), (k2, v2)]`), and one with other keys puts its
  entries in turn, a key twice holding its last value; `make` is `some []`.
  `m[k]` is `(List.lookup k (m.getD [])).getD z`, `z` the zero value of the
  map's values, `v, ok := m[k]` gives that and `(List.lookup k (m.getD
  [])).isSome`, `len(m)` is the length of the list and `m == nil` is
  `m.isNone`. `m[k] = v` gives `some` of the entries with keys before `k`,
  `(k, v)`, and those after it, after `.error .nil` where `m` is nil, as Go
  panics there (not where the map was made, written to, or seen not nil by a
  condition), and `delete(m, k)` takes the entry of `k` out, a nil map staying
  `none`. A write, `xs[i] = v` or `m[k] = v`, and each entry of a map written
  out stop where Go stops, in the order gc evaluates them: the function calls
  of the left side first, with its `len`, `make`, `append`, slice expressions,
  `&&` and `||`, in the order written, then, of a slice or an array, what gc
  computes of the index, then the value, then what is left of the left side,
  and only then the check of the index or of nil. An index that only reads (a
  variable, an element of a slice, an array or a string, a field, a
  dereference) is left for after the value; anything else (`+`, a conversion,
  `-x`, a division, a read of a map) is computed before it. A map key is all
  left for after the value but its calls. So `m[key()] = value()` stops in
  `key`, `ys[zs[i]+0] = 10 / n` at the index of `zs`, and `ys[zs[i]] = 10 / n`
  and `m[xs[i]] = 10 / n` at the division. A theorem assumes of a Go struct parameter that each slice and each
  map in it is shorter than 2^63, or 2^47, as a string is (above), each array of its length, and
  the entries of each map sorted by key (`e.Pairwise (fun a b => a.1 < b.1)`).
  A Whisker `List[Int]` is handed to a `[]int64` (or a 64-bit `[]int`) as
  `xs.map Int64.ofInt`, a list of the same Lean type as it is, and an array
  comes back as a list; a Go result that is a slice, a slice field Whisker
  reads (a nil slice crosses as `()`, which a `List` does not tell from an
  empty one), a list handed to an array parameter (the bridge refuses one of
  another length), a `Dict` handed to a map and a map that comes back as a `Dict` are not written. A form
  `verify` does not read (writing to a slice or a map that could be shared, a
  range over a map, `append` to another slice) leaves the Go function not read,
  with the reason `verify` gives, and a function that calls it is skipped.

  A loop that `verify` reads (see [Go functions that are
  pure](#go-functions-that-are-pure)), `for i := a; i < b; i++`, `for i :=
  range n` or `for i, x := range xs`, is a definition of its own, named after
  the function and numbered (`lib.Printable.loop1`), recursive on a counter
  `k` that runs from `a` up to the bound `hi`, both worked out once before the
  loop: an `Int` where the index is signed and a `Nat` where it is not, so
  that `k + 1` does not wrap, with the index of its Go width at the head of
  the body (`let i : Int64 := Int64.ofInt k`). The definition takes the
  variables of the function its body reads, then `hi` and `k`. A search, whose
  body assigns nothing declared outside it, gives `some` of what the first
  iteration that returns returns, or `none`, and the function goes on after
  the loop (`match lib.Printable.loop1 s (Int64.ofNat s.length).toInt 0 with |
  some r => r | none => ...`); a fold, whose body assigns variables declared
  outside it, takes them after `k` and gives them back as the loop leaves
  them, and the function binds them again (`let (a, b) := lib.Sum.loop1
  n.toNat 0 a b`). A loop whose body can stop is written into `Except` as a
  function is. A loop whose body always returns does not call itself and needs
  no termination proof; any other carries its own, as `hi - k` decreases at
  each call: `termination_by (hi - k).toNat` (`hi - k` of a
  `Nat`) and `decreasing_by all_goals omega` under its body, which Lean takes
  before any proof, and `prove` asks for none. A loop inside a loop is a
  definition of its own too, numbered after the one it is in and written
  before it (`lib.F.loop2` inside `lib.F.loop1`), that takes, besides the
  variables of the function, the outer loop's index as its Go variable and
  the variables of the outer body it reads; a search inside a search gives
  `some` of what it returns to the search around it, which gives it too. A
  `continue` is the call for the next index, with the variables as they are
  there, and a `break` the loop's end: a fold gives the variables as they
  are, and a search `none`. A
  fold whose body also returns, a search inside a fold among them, gives
  `Sum.inl` of what the body returns and `Sum.inr` of what it carries where it
  ends, which the function matches on. `verify` does not read one, and `export
  lean` writes it all the same; it keeps its termination proof. A loop `verify` does
  not read at all (a range over a map) leaves the Go function not read,
  with the reason `verify` gives, and a function that calls it is skipped.

  A package variable that is [read as what is written for
  it](#package-variables-that-are-read) is a definition of its own, before the
  functions that use it (`def lib.units : ...`); one that is a number or a
  `Bool` is written where it is used.

  A loop with only a condition, `for cond { ... }`, or of any other form that
  does not count up to a bound (`for i := n; i > 0; i -= 2`), is a definition of its
  own too, named and numbered as the others are, that takes the variables of
  the function its body reads, then those it carries, and calls itself with
  what an iteration leaves in them; it has no counter:

  ```lean
  def lib.Halve.loop1 (n : Int64) (c : Int64) : Int64 × Int64 :=
    if n > 0 then
      let n : Int64 := n / 2
      let c : Int64 := c + 1
      lib.Halve.loop1 n c
    else
      (n, c)
  ```

  It gives what it carries where its body does not return, `some` of what
  the body returns or `none` where it carries nothing, and where it does
  both, `Sum.inl` of what the body returns and `Sum.inr` of what it carries
  where it ends, which the function matches on (`match __v1 with | Sum.inl r
  => pure r | Sum.inr i => ...`). A loop without a condition, `for { ...
  }`, is one whose condition is `true`; where it does not `break`, it ends
  only where it returns, and gives what the function returns. Nothing bounds how many times such a loop runs, so it is
  written with no termination proof under it, as a recursive function is:
  the measure `verify` finds holds on the inputs a program gives, and with
  its invariant, but a Lean definition ends on every input, and `export lean`
  does not run Lean to see that a clause it would write is taken. `prove`
  asks for the proof (`### termination lib.Halve.loop1`), which the tactic
  `whisker` closes where the measure is plain arithmetic of the variables:

  ```lean
  termination_by n.toInt.toNat
  decreasing_by all_goals whisker [Int64.toInt_div]
  ```

  Some such definitions could be given no proof at all, though the Go ends.
  What Lean leaves to be shown at the loop's call of itself has the conditions
  of the `if`s ahead of the call and the values of a plain `let` of one name,
  but not what a name bound by `←` or a `let` of several names holds, nor what
  a check of the file (`if ... then .error .index`) has seen. A loop whose end
  rests on one of these is written as a `Run` (below) instead, whose theorem
  follows the code step by step. It is told by either of two signs, of a
  variable the loop's condition reads or one such a variable is computed from:

  - it takes its next value from a call that can stop, or with others from
    several values at once (`r, size := utf8.DecodeRuneInString(s)`, `a, b =
    b, a%b`), and no `if` in the loop orders it (`<`, `<=`, `>`, `>=`) or
    compares it with `0`, which the goal would keep;
  - the condition is `i < n` or `i > n` with `n` no constant, an iteration may
    step `i` by other than one step of 1 (`i++` twice, `i += w`), and no `if`
    in the loop orders `i`: past the last `int` `i` wraps around, which only
    the checks of the index would rule out.

  Both are signs, not a proof: a loop with neither may still be one whose
  termination cannot be shown, and one with a sign may be one that could have
  been.

  Three forms of Go give definitions that may not end, of the type
  `Whisker.Run T`, `ExceptT Whisker.Defect Option T`, from the module
  `Whisker.Run` of the library: `none` is a run that does not end, `some
  (.error d)` one that stops with a defect and `some (.ok v)` one that returns
  `v`. They are a loop with only a condition that one of the two signs above is
  of, a loop with only a condition, or none, that holds a loop or is
  inside one, to any depth, and a call, in a loop, of the function the loop is
  in, directly or through others, whose loop and function definitions are then
  in one `mutual` ... `end`. What calls such a definition, from Go or from
  Whisker, is a `Run` too, and so is every loop with only a condition of a
  function that is. Nothing else is written so, and what `export lean` wrote
  before as a plain definition or an `Except` it writes as before.

  ```lean
  def lib.Drain.loop1 (n : Int64) : Whisker.Run Int64 := do
    if n > 0 then
      let m : Int64 := n
      let m ← lib.Drain.loop2 m
      let n : Int64 := n + (m - 1)
      lib.Drain.loop1 n
    else
      pure n
  partial_fixpoint
  ```

  A definition of a `Run` that calls itself, on its own or through others,
  ends in `partial_fixpoint`: Lean takes it with no proof that it ends, `prove`
  asks for none, and a termination section for a definition of a `Run` is
  turned away. A counted loop in one that does not call back keeps its
  termination proof. An `Except` is lifted into a `Run` (`Run.lift`), and a
  check is `Run.check cond .index >>= ...`. The theorem of a contract on a
  `Run` states that the run returns, and what the `ensures` holds of:
  `Run.Ends (drain n) (fun result => result == 0)`, which is `∃ v, (drain
  n).run = some (.ok v) ∧ ...`. So a function that does not end on an input its
  `requires` clauses allow has no true theorem, and one whose `requires`
  exclude such inputs can have. A clause, or a `requires` checked at a call,
  that calls a `Run` or can stop in one is said the same way (`Run.Ends (...)
  (· = true)`). A file that declares a name `Run` itself cannot import the
  module, and a function that needs it is skipped with that reason, as is one
  that binds the name.

  A variable or a parameter named as a model that its definition calls
  (`utf8`, `strings`, `unicode`, `rt`), which Lean would read in the model's
  place, leaves the function out (`it binds the name strings, which would hide
  Whisker's strings in Lean: rename it`).

  A Go function of several results gives their product (`Int64 × Int64`), and
  a `return` the tuple of its values (`(q, r)`): named results start at their
  zero values and a bare `return` gives what they hold, a `return` of a call
  of as many results gives them, and `q, _ := lib.DivMod(a, b)` takes the
  product apart (`let (q, _) : Int64 × Int64 := ...`). An `error`, which
  `verify` reads as `nil` or a sentinel error of the module (see [Sentinel
  errors and what else is read](#sentinel-errors-and-what-else-is-read)), is
  `Whisker.GoError`, an `inductive` written after the namespace, of `nil` and
  of each sentinel error the Go functions written can return or the program
  names, under its name in Go, with its message beside it (`|
  password.ErrInvalidLength -- errors.New("password length is out of
  range")`); `err == ErrX` and `err != ErrX` compare the constructors, as
  `errors.Is` does of errors none of which wraps another (`GoError_` where the
  program declares a type called `GoError`). A `==` or `!=` of two values that may each hold a Go error,
  as two `Result`s of Go calls, is skipped: the program compares the errors'
  messages there, and the constructors tell apart two of one message. Against
  a value written `Ok(...)` it is written. A method of a struct of the
  module, of a value receiver or a pointer receiver, is a definition that
  takes the receiver as its first parameter, named as Go names it
  (`password.Password.String`), a pointer receiver an `Option` as a pointer
  is; Go's `p.String()` and Whisker's `p.string()` call it, handing a pointer
  receiver the value's address, `some p`, as Go does. A method with a name
  Lean gives a structure itself (`mk`, `rec`) is not written yet.

  A Whisker call of such a function is what the bridge makes of it: several
  results a tuple, each part read as one result is (`match lib.Swap a b with
  | (x, y) => (x.toInt, y.toInt)`), and a value and an error the `Result` of
  the file, `Ok` of the value where the error is `nil` and `Err` of the error
  where it is not, the value read only where the error is `nil`, so that a
  nil pointer stops the program only there (`(match password.NewPassword s
  with | (v, Whisker.GoError.nil) => Result.Ok v | (_, e) => Result.Err e :
  Result password.Password Whisker.GoError)`). An `error` alone is the
  `Result[Unit, error]` the bridge makes of it, `Ok ()` where it is `nil`
  (`(match lib.Check b with | Whisker.GoError.nil => Result.Ok () | e =>
  Result.Err e : Result Unit Whisker.GoError)`), and for a method `Ok` of
  the value it was called on. A `match` on it reads the
  error held in `Err(e)` as that `GoError`, and `e == password.errInvalidLength`
  compares it with the sentinel. A call of several values and an error, which
  `verify` does not read either, and a Go error the program reads as its
  message (`"failed: " + e`, a binding, an argument) are not written yet: the
  function is skipped with the reason. An error that `verify` does not read
  (a wrapped error, a value of an error type of the module) leaves the Go
  function not pure, and the program does not check, with the reason `verify`
  gives.

  A call of a function of `strings`, `unicode` or `unicode/utf8` that `verify`
  models (see [`strings`, `unicode` and
  `unicode/utf8`](#strings-unicode-and-unicodeutf8)), from Go or from Whisker,
  is a call of its Lean model, named as Go names it (`strings.Index s sub`,
  `unicode.IsUpper r`, `utf8.RuneLen r`), which Whisker's Lean library holds,
  with their lemmas, in the module `Whisker.Std`: a file that calls one says
  `import Whisker.Std` and defines no model itself, and one that cannot import
  the library, since it declares a name the library declares, leaves the
  function out. (`prove` still reads a file an older `whisker` exported, with
  its models between the lines `-- The models of Go's strings, ...` and `--
  End of the models.`, and asks no proof of what is between them.) Each model is written over the bytes of the string, as Go
  runs it: a string is read a rune at a time as Go's `range` reads it, a byte
  that starts no valid UTF-8 sequence U+FFFD of one byte, and a rune written
  back that is no code point the three bytes of U+FFFD, so each gives what Go
  gives on a string that is not valid UTF-8 too. An index is a byte offset, an
  `Int64`, a rune an `Int32` and a byte a `UInt8`, and several results are a
  product (`strings.Cut` gives `Whisker.Bytes × Whisker.Bytes × Bool`). The
  classifications and case mappings of `unicode`, and its tables
  (`unicode.Han`), are the runs of code points of the toolchain's tables, as
  `verify`'s are. A function handed to one is handed to its model as Go hands
  it: one of `unicode` by its model (`strings.TrimFunc s unicode.IsSpace`),
  one of the module by its definition (`strings.IndexFunc s lib.isVowel`),
  and a table by its runs (`unicode.Is unicode.Han r`, `unicode.In r
  [unicode.Latin, unicode.Greek]`). `strings.Repeat` gives `.error .panic`
  where Go panics, on a negative count or a result longer than Go can allocate,
  which takes no memory to ask for: 2^48 bytes on a 64-bit target, and on iOS
  and WebAssembly the limit of a `make` of bytes there, written
  `strings.RepeatWithin 1099511627776`; the bound of 2^32 that `verify` puts on
  what it makes is not stated. On WebAssembly Go allocates up to 2^32 bytes, so
  there a contract whose requires reach a `strings.Repeat` is not written. As
  `verify` does, a call
  is refused where the target's `int` is not 64 bits (`skipped: strings.Index
  (strings.Index is modeled for an int of 64 bits, and this target's int is of
  32)`) and where a function of the module handed to it can panic (`skipped:
  strings.IndexFunc (the function lib.odd given to strings.IndexFunc may panic,
  which is not supported)`), and the function that makes the call is skipped
  (`skipped: lib.Odd (it calls strings.IndexFunc, which cannot be
  exported)`). A call of a function of `regexp`, `encoding/json` or `time`
  skips its function the same way, as their models are left to issues of their
  own (`skipped: regexp.MatchString (regexp.MatchString is not written in Lean
  yet: its model is left to an issue of its own)`). Each model is compared
  with Go on strings that are not valid UTF-8, empty strings and separators,
  and matches that overlap, and the builtins of strings with the runtime.

  The functions of `strconv` that `verify` reads (see [Sentinel errors and
  what else is read](#sentinel-errors-and-what-else-is-read)) are models in
  `Whisker.Std` too (`strconv.Atoi`, `strconv.ParseInt`, `strconv.Itoa`),
  each exact for every string, the text of its error included: `verify` knows
  `strconv.Quote` of printable ASCII alone, and the model quotes every string.
  A function that can give a `*NumError` is handed the two constructors it
  answers with, `Whisker.GoError.nil` and `Whisker.GoError.parseError`, the
  latter of whether the parse was out of range and of the message. The
  program's `e == strconv.errRange` (and `errSyntax`) is true of such an error,
  as `errorIs` follows its wrapping, and Go's own `err == strconv.ErrRange`,
  in the Go written, is not. `errors.New` called in a function, and
  `fmt.Errorf`, are `Whisker.GoError.made` of the message, which is no
  sentinel error. `fmt.Sprintf` in Go is its parts put together. A
  `fmt.Sprintf` or `fmt.Errorf` with an `error` operand is not written: the
  function is skipped. The builtins `parseInt`, `toString` (of an `Int`, a
  `UInt`, a `Bool`, a `String` or a `Rune`), `toUInt` and `toInt` are written
  as the runtime runs them (`rt.ParseInt`, `strconv.itoa`). The library proves
  that a printed `Int` is read back (`rt.ParseInt_itoa`, `strconv.Atoi_Itoa`)
  and what a successful parse says of the text (`strconv.Atoi_ok`). Each model
  is compared with Go, or the runtime, by a test. A field of a named string
  type of Go (`type Tag string`) is read as its string. `strings.fields`
  called from Whisker stays skipped, as its `[]string` may be `nil`.

  A recursive Go function needs
  its termination shown in Lean, as a Whisker one does; `prove` names it as
  the file does, `### termination lib.Depth`. One that calls itself in a loop
  is a `Run` (above), and needs none.
- `whisker prove <file>` exports the file as `export lean` does and has an AI
  fill in each `sorry`, and `whisker prove -check` checks the proofs it wrote
  again with no AI, as `whisker check` does for the proof file `foo.lean`
  beside `foo.wsk`; see [Prove](#prove).
- `whisker export go <file> -o <dir>` writes the file as a Go package that a Go
  service imports, so the functions `verify` and `prove` proved are the ones it
  calls, with their contracts checked on every call; see [A Go
  package](#a-go-package).

#### Prove

`whisker prove <file> [-o out.lean] [-ai command] [-lean path] [-tries n] [-seed n] [-no-try]`
writes the file as `export lean` does, asks an AI for the proofs, and checks
each answer with Lean, which must be installed (`-lean`, by default `lean` on
the `PATH`). When Lean takes a proof of every theorem, the file is written with
the proofs in place, to standard output or to `-o`, and the exit status is 0.
When Lean turns an answer away, what it said, with the file's line numbers,
goes back to the AI, which answers again, up to `-tries` times (5 by default).
When the tries run out, the exit status is 1. For a file with a loop, the AI is
also told how to prove one (see [Proving loops](proving-loops.md)).

Each theorem is reported on a line of its own on standard error, as `verify`
reports each function: `proved:` when Lean took its proof, with `(kept from
proofs.lean)` when the proof is one of the file of `-o` (see [The proof
file](#the-proof-file)), `refused:` when a counterexample shows it false (see
[A theorem the program breaks](#a-theorem-the-program-breaks)), and `failed:`
with the tries when it did not, followed by what Lean said of its proof in the
last try and what was found of its function. A theorem whose proof Lean takes
is `failed:` too while a theorem it rests on, that of an `ensures` of a
function it calls (another one of its own, where the function calls itself), is not proved: `failed: top_ensures_1 (it rests on
post_ensures_1, which is not proved)`. So is one whose proof uses another
theorem of the file that is not proved. Its proof is kept. Where the function
called is in the file a test file tests, whose contracts are proved with that
file, a note says so, with `-check` too: `note: top_ensures_1 rests on the
ensures of post, which this does not prove: whisker prove foo.wsk does`. What was wrong with the last
try outside the proofs of theorems, an answer turned away before Lean saw it, or
a problem in the lemmas, a definition or a termination proof, follows under `in
the last try:`.

```text
proved: password1_ensures_1
failed: password2_ensures_1 (after 5 tries)
  Proof.lean:31:2: error: unsolved goals
error: Lean did not take a proof of password2_ensures_1 after 5 tries; Proofs.lean is written with the proofs Lean took and a sorry for each other
  whisker prove -o Proofs.lean asks the AI for those alone
```

A proof Lean takes is kept when another is not. When Lean refuses an answer,
the proofs it took in that answer, those of theorems no problem is put on, are
kept, and the tries after it ask the AI only for the others. They are kept only
when Lean found no problem outside the proofs of theorems, which could be in
what a proof rests on. A section of a later answer for a proof kept is not
used, as with a proof kept from the file of `-o`. When the tries run out, or
a theorem is refused (see [A theorem the program breaks](#a-theorem-the-program-breaks)),
with some theorems proved, the file is written
all the same, to standard output or to `-o`, with the proofs Lean took, a
`sorry` for each other theorem, and a first line that says it is incomplete:

```lean
-- Incomplete: Lean did not take a proof of password2_ensures_1, left as sorry; whisker prove -o with this file asks the AI for those alone.
```

`whisker prove -check` refuses such a file, as a theorem has no proof in it,
and `whisker prove -o` with it asks the AI only for the theorems left. When Lean
took no proof, nothing is written.

The theorem of a function that can stop states that it gives `.ok` (see
[Contracts](#contracts)), so a proof Lean takes also shows that the function
does not stop on any input its `requires` allows, at a `requires` of a
function it calls neither: `x / y` of `Int`s with
`requires y > 0` is proved, and with no `requires` on `y` no proof is taken,
nor with `requires y != 0`, since the smallest `Int` divided by `-1`
overflows. As an `Int` is Lean's `Int` with its range as a hypothesis, `omega`
proves what is linear in it: `fn countdown(n Int) Int requires n >= 0 ensures
result == 0`, which calls itself on `n - 1`, is proved with `omega` showing
that `n - 1` does not overflow, that the call keeps the `requires`, and that
the recursion ends.

A proof is about the model, so before the AI is asked, the model is held to
the program: each definition the file writes is evaluated in Lean and run
compiled in Go on the same inputs, and the two must agree. A Whisker
function's inputs are drawn as a `propXxx` function's are, and a Go function's
as `verify` draws them (see [Verify](#verify)): 100 for each definition
(`WHISKER_PROP_COUNT` changes the number), the edges of each type first, then
drawn from a seed, `-seed n` (or `WHISKER_PROP_SEED`; it is 1 when neither is
given, so every run compares the same inputs). A `Rune`, and a Go `rune` or
`[]rune`, is drawn from every `int32`, the ends of the surrogates, of each
length of UTF-8 and of `int32` often among them. Where Go returns, Lean must give the same value, `.ok` of it
for a definition that gives an Except. Where Go stops on a defect, Lean must
give `.error` of the same kind: `.divByZero`, `.overflow`, `.shift` for a
negative shift count, `.nil`, `.index` for an index or a slice out of range,
`.panic`, or `.contract` for a `requires` that does not hold where a function is
called. An input the function's `requires` refuses, one on which it stops on an
`ensures`, or in the clauses of one, or while it works out its own `requires`,
one that runs Go out
of its 64 MB of stack, and one Go does not end on within a million
[steps](#how-much-a-run-is-given) are left
out, and counted. When the two agree on every input compared, a line on
standard error says how many were, and the AI is asked:

```text
compared with Go: half on 53 of 100 inputs (47 refused by its requires), lib.Clamp on 100 inputs (seed 1)
```

When they differ, the AI is not asked, nothing is written, the exit status is
1, and the smallest input they differ on is reported, made smaller as a
`propXxx` function's counterexample is, with the function, its file and line,
and the seed:

```text
error: The Lean model does not do what the program does, so no proof is asked for:
  differs from Go: lib.Clamp (lib/clamp.go:4) on x = 11: Go returns 110, Lean returns 11 (seed 5)
```

Lean is given 10 minutes to take the definitions, as long as it has to check
the file, and then 5 minutes for each input, each its own, however many there
are: far more than an input takes that Go is done with in its steps. A Lean that does not take the definitions in time is stopped, and the
definitions it was to evaluate are named. An input it does not evaluate in
its time is reported in the same way (`not evaluated by Lean: countdown
(countdown.wsk:1) on n = 7 did not end within 5m0s, so it is not compared with
Go (seed 5)`), and the exit status is 1. So is the first it does not
evaluate in time while a difference is made smaller, on a line of its own
under the difference (`... did not end within 5m0s while the difference was
made smaller, so it is not compared with Go`): shrinking goes on from an
input tried before it that still differs, and ends there when none does. So it is, with
nothing asked, for a definition none of whose inputs is compared, and when Lean cannot evaluate the
file. The inputs of a Whisker function are `Int`, `UInt`, `Bool`, `Float` and
`String` values, lists and tuples, the structs, new types and sum types of the
program, `Option` and `Result`, however they hold one another; those of a Go
function are integers, `bool`, `string`, structs, pointers, slices, arrays and
maps. A Go function of several results is compared part by part, and an
`error` it gives by which sentinel error it is, told by the value and not by
its message, so two of one message differ (`nil` only with `nil`). What is left
out, and the rest compared, is exactly:

- a Whisker function that takes or gives a value of a Go type (a struct of the
  module, or an `error` held from Go) or the empty value in the `Result` of a
  Go function that gives only an `error`, or a value that holds one;
- a Go function that gives no result;
- a definition with a parameter or a result of a type made of more than 1000
  types (one that holds another twice, which holds another twice, and so on).

A line under the count names each one left out, and why:

```text
not compared with Go: firstOf (main.wsk:3), as its parameter p is of the type lib.Point, which the comparison does not draw yet
```

A recursive definition is evaluated with its termination
left unproved (`decreasing_by all_goals sorry`) in a file only the comparison
reads: the AI is still asked for the proofs of the file `export lean` writes.
A definition of a `Run` is evaluated as it is; an input on which it does not
end is reported as one Lean did not evaluate in time.
A `Dict` is drawn, handed to both and compared like any other value, by what
each key holds, in the order of the keys: the order of the entries of the Lean
`Whisker.Dict` is not a difference, and an entry an earlier one with its key
hides is not one either, as nothing reads it.

`export lean` needs no Lean and compares nothing.

To compare, `prove` builds the program and runs it, as `verify` does (see
[Verify](#verify)): the Whisker functions are built from the file's
declarations, with none of its top level's effects, and called on the inputs,
and the Go functions the file writes are built and run as `verify` runs them.
A file with `import go` has its modules fetched and its packages compiled, as a
build does. Each run is in an empty temporary directory, with nothing of the
environment but `PATH`, `TMPDIR`, `SYSTEMROOT` when it is set, and a `HOME` of
its own. That is not a sandbox: the runs can read and write any file the user
can, and the runtime of Whisker the compiler chose (the Whisker source tree at
or above the working directory or its own executable, or, with none, the
release it requires) has its initialization code run. So run `prove`, as
`verify` and `check`, only on a file and in a checkout you trust.

##### A theorem the program breaks

A theorem the program breaks cannot be proved, so before the AI is asked (for
the theorem of an `ensures`; a property's is not searched), the
function each theorem is about is verified as `whisker verify` verifies it
(see [Verify](#verify)): z3 looks for a counterexample, which is run to
confirm it, an input z3 finds and cannot confirm is run, and the contract of a
function z3 does not prove is tried on generated inputs, from the seed of the
comparison. A theorem is refused when a run broke on its function's
counterexample, and what the run broke is what the theorem states: its own
`ensures` clause, or, for a function that can stop, a defect in its body or
in a function the body calls, or a `requires` that a call breaks, since each of
its theorems states that it gives `.ok`. A clause that can stop itself, as one that divides by a parameter can,
is stated to give `.ok true`, so a defect in that clause refutes its theorem
too. A defect in another clause refutes neither. When the function could
have stopped in more than one of these places, the body and a clause or two
clauses, the counterexample is run again to find where: the body with no
`ensures` checked (a defect there is the body's), then, when the body returns,
each clause that can stop on its own. So it is for a counterexample the trial
found, whose input is written as Whisker expressions to run it again. Where
that cannot be found, as for an input with a value that no expression writes,
a defect refutes none of them, and the AI is asked. A run that stops while it
works out the `requires` of the function itself, on a division or on a
`requires` that a call there breaks, refutes nothing either, since the theorem
says nothing of that input: where a clause could stop, the clauses are run
alone on the input to find out. Every run is of the
program `export lean` read, not of the file as it is when the run is made, so
a file saved again while `prove` runs does not change what a counterexample is
of. The Go files cannot be kept that way: when a file a build reads, of the
module or of a module its `go.mod` replaces with a directory, is edited, added
or removed while `prove` compares the model or looks for a counterexample,
`prove` says so and stops with status 1, and says nothing of what that step
found (`error: the Go of the module changed while prove ran (lib/lib.go), ...
run prove again`). The AI is not asked for a theorem
refused, its `sorry` stays in the file written, to standard output or to
`-o`, with the proofs Lean took of the others (when it took none, nothing is
written), and it is reported with the counterexample in the words `verify`
uses; the exit status is 1:

```text
refused: SIGN_1 (counterexample)
  counterexample: sign (n = 5)
  breaks: SIGN-1 (ensures result > 0)
  confirmed by a run: sign.wsk:1:1: contract violated: sign ensures result > 0
proved: same_ensures_1
error: A counterexample shows SIGN_1 false, so no proof was asked for; the file is written with the proofs Lean took and a sorry for each other
```

A theorem refused is reported when a later step fails too: when the AI command
is not found or cannot be run, Lean cannot be run, or the file cannot be
written, the `refused:` lines come before the error.

A counterexample that breaks only what the theorem does not state, another
`ensures` clause of the function (a defect in it as well), or the `ensures`
of a function it calls, which the model does not check, refuses nothing. The AI is asked for that
theorem, as it is for one whose function z3 proves or leaves `unknown`, or
that no run broke. A theorem the AI does not prove is reported with what was
found of its function, so that a hard theorem can be told from a doubtful one:
`proved by z3, as verify proves it`, what the trial came to (`tried: 100
generated inputs did not break it, seed 42`), or the counterexample that
refused nothing.

```text
failed: same_ensures_1 (after 5 tries)
  Proof.lean:31:2: error: unsolved goals
  tried: 100 generated inputs did not break it, seed 42
```

With no z3 on the `PATH`, the trial alone is run, and a note on standard error
says that z3 was not used. `-no-try` looks for no counterexample, as `verify
-no-try` runs nothing to try a function: every theorem is asked for, as
before. `prove -check`, which asks no AI, looks for none, and takes no
`-no-try`.

The AI is a command (`-ai`, by default `claude -p`): the prompt goes to its
standard input, and its standard output is the answer. The command line is
split at spaces. It runs in a temporary folder of its own, not in the current
one, but with the user's own permissions: what else it can do is up to the
command and its settings. The proofs may use only Lean's core and Whisker's
Lean library (below), not Mathlib. Under elan, the toolchain is the one the
current folder selects. The file of
`-o` is replaced through a temporary file and a rename, so a write that fails
leaves what was there before; it keeps its permissions, and a symbolic link is
followed to the file it points to. A new file is made with the permissions the
umask leaves of `0644`.

### Whisker's Lean library

Every file `export lean` writes imports Whisker's Lean library (`import
Whisker`), a Lean package under `lean/` in Whisker's source that uses Lean's
core only. It declares what each file used to declare for itself, the defects
(`Whisker.Defect`) and a string's bytes (`Whisker.Bytes`), and holds lemmas and
a tactic for proofs about the files:

- `whisker` closes a goal about the definitions of a file: the range checks of
  `Int` and `UInt`, Go's fixed-width integers (`Int8` to `Int64` and `UInt8` to
  `UInt64`, which wrap around), `if`, `match`, `filter(...) == []` and the
  `Except` a definition gives. `whisker [defs, lemmas]` unfolds the definitions
  given and rewrites with the lemmas given, turns Go's integers into the `Int`
  or `Nat` they stand for, and decides what is left with `omega` and `grind`.
  `whisker_norm [defs, lemmas]` does the rewriting only. The theorem about the
  `Int32` arithmetic of a clamp written in Go is `whisker [clamp, lib.Clamp]`.
  A recursive definition, a Go loop among them, still needs an induction of
  the proof's own.
- `Whisker.Run`, in the module `Whisker.Run`, which a file with a definition of
  one imports, is a run that may not end (above). `Whisker.Run.Ends x P` says
  that `x` returns a value of which `P` holds, and `Run.Ends.pure`, `.bind`,
  `.mono`, `.check`, `.ite` and `.lift` are its rules. A proof about a
  `partial_fixpoint` definition unfolds a step of it (`rw [f.eq_def]`) and
  goes by induction on a measure of its own that says the run ends.
- For loops over a string: Go's `int` index arithmetic (`i64_add`, `slice_ok`),
  how runes are decoded from either end (in `Whisker.Std`), and
  `Run.Ends.loop`. [Proving loops](proving-loops.md) says how they are used.
- `Whisker.check_eq_false_iff` and `Whisker.nat_check_eq_false_iff` read a
  range check of the file that is false as the bounds it states;
  `Whisker.int8_toInt_ofInt` to `Whisker.int64_toInt_ofInt`,
  `Whisker.int64_toInt_ofNat` and `Whisker.uint64_toNat_ofNat` say that a
  value in the range of a Go integer, handed to it, is itself;
  `Whisker.filter_eq_nil_iff_forall`, `Whisker.filter_beq_nil_iff_forall`,
  `Whisker.filter_map_eq_nil_iff_forall` and
  `Whisker.filter_beq_nil_eq_false_iff_exists` read `filter(...) == []` as
  what it says of each element; `Whisker.exists_mem_map_iff`,
  `Whisker.getElem!_eq_getElem` and `Whisker.getElem!_toNat_mem` are about the
  elements of a list.
- `Whisker.Dict α` is a `Dict` of the program (above), with `Whisker.Dict.get`,
  `put`, `remove` and `empty`. Of every value of the type, with no invariant:
  `get_put_self` and `get_remove_self` say what `get` answers under the key
  put or removed, `get_put_of_ne` and `get_remove_of_ne` that under another it
  answers as before (`get_put` and `get_remove` say both), `get_empty` that
  `{}` has nothing, and `mem_of_get`, `mem_put` and `mem_of_mem_remove` are
  about `v ∈ d`, a value under some key of `d`. `whisker` rewrites with the
  laws of `get`.

The library's module `Whisker.Std` holds the models of the functions of Go's
`strings`, `unicode` and `unicode/utf8` and of the string builtins (above),
with their lemmas, `Whisker.strings.Join_Split` among them; a file imports it,
beside `Whisker`, when it calls one.

A proof uses them as it uses Lean's own: the prompt names them, and a proof
needs no `open`, `set_option` or attribute to use them, so it is held to the
same rules as any. Every lemma of the library is proved, and rests on Lean's
own axioms alone (`propext`, `Classical.choice` and `Quot.sound`); a proof
that reaches `Lean.ofReduceBool`, or another axiom, through anything is
refused as before.

A file is written without the import, declaring the defects and the bytes
itself, when it is not in the namespace `Whisker` (a Tabby program's is
`Tabby`) or declares a name the library declares (a type of the program called
`Defect` or `Bytes`, a Go package named after a lemma, or, with the theorems,
a theorem a [requirement ID](#requirement-ids) names after a lemma, such as
`ensures "check_eq_false_iff": ...`). A theorem named by a requirement ID is
never renamed, so the file declares its own defects and bytes rather than
leave the contract out; an ID whose name the library does not declare keeps
the import. A file without the import has no models either: a function that calls
one is left out, with the reason.

The library's sources are built into `whisker`, so a `whisker` installed by
Homebrew or `go install` has the library of its own version. `prove` writes
them to a folder of the user's cache (`whisker/lean` in the folder Go's
`os.UserCacheDir` gives, such as `~/.cache` on Linux and `~/Library/Caches` on
macOS), one for each version of Whisker, each Lean and each content of the
sources, and builds them there with the user's Lean the first time, with no
network, saying so on standard error (`note: whisker's Lean library was built
for this Lean in ...`). A folder already built is not built again. Lean runs
with the library's folder on its `LEAN_PATH`, for the comparison with Go and
for the proofs. A library that does not build is not kept, and `prove` stops
with Lean's error: no proof is checked against a library that was not built.

The library supports Lean 4.37.1 up to, but not including, 4.38.0, and is
tested with each Lean of that range. With a Lean outside it, `prove` and
`prove -check` stop with exit code 1 before anything is asked or checked, and
say which Lean they need:

```text
error: whisker's Lean library needs Lean 4.37.1 up to, but not including, 4.38.0, and this is Lean 4.36.0: install a Lean of that range, or give its path with -lean
```

To check a file `export lean` wrote with Lean by hand, put the library on
Lean's path: `lake build` in `lean/` of Whisker's source builds it in
`lean/.lake/build/lib/lean`, or use the folder `prove` names when it builds it.

The AI is not trusted; Lean decides. The AI supplies only the text of proofs, in
sections: `### proof <theorem>` for the tactics of a theorem, `### termination
<definition>` for a `termination_by` or `decreasing_by` clause under a
recursive definition, and `### lemmas` for theorems of its own, put ahead of
the theorems to prove. The definition of a Go loop over an index carries its
own termination proof, so the AI is not asked for one, and a section that
gives one is turned away; that of a loop with only a condition, or none,
carries none, and the AI is asked for one as for a recursive function. A
definition of a `Run` needs none, and a section that gives one is turned away.
`partial_fixpoint` and `mutual` are written by `whisker` alone: an answer that
uses either is turned away. The definitions and the statements are written by
`whisker`, not by the AI. Before Lean sees an answer, one is turned away that
uses `sorry`, `admit`, `stop`, `axiom` or `native_decide`, that declares anything other
than a theorem among the lemmas, or that could change what a statement means
or what Lean checks: a notation, macro or syntax, an instance, an `open`, a
`set_option`, an attribute other than `@[simp]`, a `#` command, or a
definition, which `where` and `let rec` declare too. So is one that would have
Lean run code or read a file while it checks the proof: the option `native` of a
tactic, a `(config := ...)` that is not options set to values, `include_str`,
`by_elab`, `run_tac`, `bv_decide`, `IO.` or a name of Lean's own namespace
`Lean`. `whisker` reads the text as Lean's tokenizer does, and turns away what it
does not know. Then Lean parses the whole file and runs nothing in it, and only a
file it could parse whole is checked: after an error, Lean would go on at the next
place where a command may start, even inside a word or a comment, and run what it
reads there. The file it parsed is also compared, command by command, with the file
`whisker` writes with no proof in it: a definition, a statement or any other command that is
not the same, or is left out or added, stops the check (`this is not what whisker wrote here`),
and so does anything among the lemmas but a theorem. What may differ is the proofs: a
`termination_by` or `decreasing_by` under a definition that has none, and what stands in place of
a theorem's `sorry`. A proof Lean cannot parse is reported, and the others are checked with a
`sorry` in its place. A comment or a string must end in the section it starts in, since
one left open would hide the statement after it; a string is written `"..."`
only, with no `s!"..."` or `r"..."`; and a number, a character or a string has a
space between it and a word. A `/--` comment, a `@[simp]` and a word such as
`protected` stand ahead of a theorem of the lemmas. A name in `«»` made of letters, digits and `_`
only, such as `«axiom»` for a function called `axiom`, is a name and may be used,
as is one of those and `#` with a number, `«switch#1»`, which `export lean` names a
second `switch` of Go by; a `«»` with anything else in it is turned away. A
variable called `stop`, `mstop` or `impossible`, which written bare in a proof
are tactics that leave a `sorry`, is written `«stop»` in a proof, the same name
to Lean as the `stop` of the statement.
The same rules hold for the proof files `prove -check` and
`check` read. Lean itself is given its own variables, `PATH`, `HOME` and the
like of your environment, and not the rest. Lean is also given each statement a second time, ahead of the lemmas and of every proof
of a theorem, and says whether the theorem of that name still states it. The answer is taken only when Lean gets to the end of the file, ends with status 0 and reports no error
and no `sorry`, and `#print axioms` shows
that every theorem and definition rests on Lean's own axioms (`propext`,
`Classical.choice`, `Quot.sound`) alone.

##### The proof file

The file `prove` writes is one Lean file, which Lean checks as it is. Each
part the AI wrote is between two marker comments: a proof in its theorem's
tactics, lined up with them, a termination proof under its definition's body,
and the lemmas ahead of the theorems:

```lean
def countdown (n : Int) : Except Whisker.Defect Int := do
  ...
-- whisker: termination countdown
termination_by n.toNat
decreasing_by omega
-- whisker: end

-- whisker: lemmas
theorem countdown_ok (k : Nat) : ... := by
  ...
-- whisker: end

theorem half_ensures_1 (x : Int) (y : Int) ... := by
  -- whisker: proof half_ensures_1 sha256:657a0648f639feae
  have h0 : y ≠ 0 := by omega
  ...
  -- whisker: end
```

The marker of a proof records what it proves: `sha256:` and the first 16 hex
digits of the SHA-256 of the theorem's statement as `export lean` writes it,
from the word `theorem` up to the ` := ` of its proof (without `protected`).
A theorem's header may run over several lines, with comments in it, and a
`:=` of its own (a default value, a `let` in the statement): `prove` reads all
of it, and the statement is those lines as they are written.
A proof whose marker records no hash is tried against the statement there is.
The hash says only whether a statement changed; it is never what makes a proof
taken, which Lean alone decides. No proof may hold a line that starts with
`-- whisker:`.

`whisker prove -check <proofs.lean> <file> [-lean path] [-seed n]` checks the
proofs of such a file again, with no AI, as a CI step or a hook does: the file
is exported again, and only what is between the markers is taken from the
proof file. The statements and the definitions always come from the source,
so a statement or a definition edited in the proof file, or anything written
outside the markers, is not what Lean checks. Then:

- A theorem whose statement changed since the file was written (a clause or a
  type changed) has no proof: `error: proofs.lean has no proof of the current
  statement of half_ensures_1: the statement changed since the file was
  written`, and the exit status is 1. So it is for a theorem with no proof in
  the file. A proof of a theorem, or a termination proof of a definition, that
  the source no longer has is reported in a note, and not checked.
- A marker out of place, an end with nothing to end, a part that starts inside
  another or has no end, a part marked twice, or a marker `whisker` does not
  write, is an error that names its line, and the exit status is 1: where a
  proof starts is never guessed. A file with no marker is refused the same way.
- The parts taken are held to the rules an AI's answer is held to (no
  `sorry`, `axiom`, `native_decide`, `set_option`, ...); one that breaks them
  is reported as `prove` reports it, and the exit status is 1.
- The model is compared with Go as `prove` compares it, before Lean runs on
  the proofs, and Lean must be installed, as for `prove`.
- Lean checks the file as `prove` does. A definition that changed is checked
  with the proofs as they are: a proof Lean refuses is named, with what Lean
  said, on the lines of the file as `prove -o` would write it now
  (`the proof of half_ensures_1: ...: error: unsolved goals`), and the exit
  status is 1. When Lean takes every proof, `proved by proofs.lean:` and the
  theorems go to standard error, and the exit status is 0; when the file is not
  as `prove -o` would write it now, a note says so.

`whisker prove -o proofs.lean`, when the file is there, keeps its proofs: a
proof whose statement did not change is checked by Lean in the file as the
source exports it now, with a `sorry` for each theorem left, and kept when
Lean takes it. A proof that uses a theorem left with a `sorry` rests on that
`sorry` too, and is kept all the same: it has none of its own. When a theorem
is refused (see [Prove](#prove)), such a proof is not kept, as the `sorry` may
be that of the theorem refused, which no proof may rest on. The AI is then
asked only for the others, those whose statement changed, those with no proof,
and those Lean refuses since a definition they read changed, and the proofs
kept stay as they were: a section of the AI's answer for one of them is not
used. A proof kept that Lean refuses with the answer's proofs in place, as a
lemma of the answer's changed what it reads, is asked for from the next try
on. When Lean takes every proof kept, the AI is not asked at all, and the AI
command need not be there. The lemmas and the termination proofs
are checked and kept the same way, also when no proof of a theorem is kept, so
that a recursive definition that did not change keeps its termination proof
when every statement changed. A problem Lean finds outside the proofs of
theorems, in the lemmas, a definition or a termination proof, cannot be put on
one theorem: then nothing is kept, the place is named, and every theorem is
asked for.
A file of `-o` with no marker has nothing to keep; one whose markers are out of
place is not replaced, and the exit status is 1.

Kept in the repository, the proof file of `foo.wsk` is `foo.lean`, beside it,
written with `whisker prove foo.wsk -o foo.lean`. `whisker check` then runs
`prove -check foo.lean foo.wsk` on each run, so a proof is checked again
whenever the source or the Go it reads changes, and a theorem the file states
with no proof in `foo.lean`, as of an `ensures` added, fails it; `guard`
reports the proof file removed while `foo.wsk` still has a contract (see
`whisker check` and `whisker guard` under [Verify](#verify)).

#### Verify

`whisker verify`, and the other commands that ask z3, take z3 4.13.3 or a later
4.13 only: on another release a proof can end `unknown`, run out of memory or rest on
a model that differs from Go. With another z3 on the `PATH`, `verify` and
`check` stop with exit status 1 and say which to install, and `test`, `guard`
and `prove` say that it was not used and go on as they do without z3.

`whisker verify [files...]` hands each pure function that has a contract to the
[z3](https://github.com/Z3Prover/z3) solver, which must be on the `PATH`, and
asks whether some input satisfies every `requires` and still breaks an
`ensures`. Integers are 64-bit vectors that wrap around on overflow, where the
program stops with a defect, so overflow is a question of its own. A `UInt` is
an unsigned 64-bit vector, compared, divided and taken the remainder of as one
(`bvult`, `bvudiv`, `bvurem`). A `Float` is an IEEE 754 binary64, the solver's
`(_ FloatingPoint 11 53)` rounded to nearest even as Go does, with NaN and the
infinities: `+`, `-`, `*`, `/` and `-x` are `fp.add`, `fp.sub`, `fp.mul`,
`fp.div` and `fp.neg`; `<`, `<=`, `>` and `>=` are the IEEE comparisons; `==`
is IEEE equality (`fp.eq`), so NaN is not equal to itself and `0.0 == -0.0`, and
`!=` is its negation. A float never overflows into a defect (it becomes an
infinity), so its overflow is not a question. A counterexample writes a float
the way Go does (`NaN`, `+Inf`, `-0.0`, `1.5`). A list of `Float`, `toFloat`
and `truncate` are not translated. A division, of integers or of floats, adds
the question whether its divisor can be zero, `breaks: the divisor in total /
heads is not zero`; `-0.0` is a zero, and a `Float` literal other than zero
asks nothing. What is asked after a division, an `ensures` or a call or
division met later on the path, assumes that divisor was not zero, since a run
that divided by zero stopped there.

`xs[i]` on a list is the element at index `i`, read by a recursive function over
the list datatype, as `len` is. It adds the question whether `i` can be out of
range, `breaks: xs[0] is in range`: below 0, which is a defect at run time as it
is past the end, or not below `len(xs)`. It is asked wherever the index is
reached, in a branch only under its condition, and in a clause as a division is;
what is met after it on the path assumes the index was in range. A callee that
indexes out of range is, like one that divides by zero, a divisor-like fact for
confirming a counterexample, and an index of the function's own is confirmed. An
index that is a `UInt` where the checker did not see it, as of a lambda's
parameter, is not supported: the program stops on every one.

Each `+`, `-` and `*` on `Int` or `UInt`, each `-x` of an `Int`, and each `/` or
`%` of `Int` adds the question whether it can overflow, where the program would
stop with a defect: a result that does not fit, `-x` of the smallest `Int`, the
smallest `Int` divided by `-1`, and for a `UInt` a `-` whose right side is the
larger. It is asked wherever the operation is reached, in a branch only under
its condition, and it is reported as `breaks: x + 1 does not overflow` with the
input that overflows. A negative literal such as `-5` is a constant and asks
nothing, and neither does arithmetic in a contract that is called. Once an
operation has been met on a path, everything after it, the `ensures` clauses
included, assumes that it did not overflow, since a run that overflowed stopped
there. So a contract is never broken only by a value that wrapped, and a
function that is `proved` cannot stop on an overflow. A function that can
overflow needs a `requires` that keeps its operands away from the limits, as the
`abs` below has one. A call of another pure function is not expanded: its
`requires` is proved at the call and its `ensures` is assumed of the value it
returns, so each function is proved once, against its own contract. A callee is
taken as a function of its arguments: two calls with equal arguments are the
same value, so a caller that calls `inWindow(d, today)` in its body and in its
`ensures` knows they agree, even when `inWindow` promises only part of what it
returns. What is known of a result that is not covered by the callee's
`ensures`, or of a call with other arguments, is still nothing. A function
whose proof relies on the contract of a callee that is not itself proved is
reported as `unknown`. A callee with no contract at all, no `requires`
and no `ensures`, that is not an `effect fn` and does not call itself, directly
or through others, is expanded into what it does instead, when its body is
translated on its own: there is no contract to stand for it, so
`requires allUsable(s)` is about what `allUsable` computes. Past 200 bodies
expanded so in one function, a call is left as it is and promises nothing,
so that callees that each call the next twice do not grow into a tree of
every path. A callee with no
`ensures` that is not expanded promises nothing to rely on:
when it is `skipped`, what it does is outside what `verify` reads, so its
caller is `skipped` too, as it would be with that code in its own body. A
callee that is not proved for any other reason still makes the caller
`unknown`.

A counterexample that rests on the contract of a callee may not be a real one,
since the solver was given what the callee promises and not what it does. So the
solver is asked again. The second question is the same one with two changes:
every parameter is fixed to the value the solver found, and every call of
another function is replaced by that function's body, through its own callees.
A callee's `requires` and `ensures`, and the divisors and the overflows in its
body, are taken to hold, since a run that broke one would have stopped there and never reached the
clause. When the second question is satisfiable, the counterexample is reported
as one, as for a function that calls nothing. When it is not, or the solver does
not decide it, the answer stays `unknown`: the solver's input depended on
what a callee promises and not on what it does. A callee that calls itself is
opened inside itself as many times as the input is long (the most elements any
parameter holds, and one more, up to 64), and a path that would go deeper is cut as one no
run reaches, so the answer stays `unknown` there. It also stays `unknown` when a
callee cannot be expanded: its body is outside what is translated, or expanding
it comes back to a function being expanded. A function that calls itself, or a function of
its group (below), is one of the callees here: the solver was given what the
call promises and not what it returns, so the call is opened as any other is, up
to 64 deep. A counterexample is reported only when that confirms it; one that
does not is `unknown`, and is run as any input of an `unknown` is. A
clause of the function's own contract, the `requires` of a callee, or a
divisor or an overflow of the function's own is confirmed. So a division by zero
or an overflow that a callee's contract lets through is reported as that
divisor or overflow, not as an `ensures` the run never reaches.

A top-level binding of a constant value can be named in a contract and in a
body: `limit := 2` is read as a definition with no parameters, and a binding
built from others (`cap := limit * 2 + 1`) as the value they give. A constant is
a literal, or `+ - * / %`, comparison and boolean operators over other such
bindings, with no call; a string literal, `+` of two strings and `==`, `!=` on
them are constants too (`active := "active"`). It is worked out as a run does, so one whose own
arithmetic would overflow or divide by zero, which would end the program before
it started, is not read, and neither is any other top-level binding; a function
that names one is skipped as before. A parameter or a local of the same name
hides the constant. `whisker guard` compares clauses as text, so it does not
notice a constant used in a clause being given another value.

An integer literal is an `Int` and one with `u` is a `UInt`, as in a run,
whatever stands beside it. Where the checker does not know a type, as of
`unwrapOr(o, 1)` with `o Option[UInt]` or of a value of a dict literal, a literal
of the other kind can stand where a run stops on it (`unwrapOr(o, 1) + 1u`), so a
function that has one is skipped, with the literal named. So is one where such a
value is returned as, or passed for, another type than it is, or where the arms
of a `match` give an `Int` on one path and a `UInt` on another. A literal or range
pattern of the other kind matches nothing, and is read so. A literal that
`assertEq` compares takes the kind of the other side, as the two print alike.

A tuple is its elements, one solver symbol each, so tuple values, tuple
bindings (`(a, b) := p`) and tuple patterns are translated, and a
counterexample shows a tuple parameter whole, as `p = (0, true)`. A `List` of
integers, bools, strings or lists of them is a list datatype, built from an empty list
and a constructor that puts an element in front: a list pattern tests which
built it and names what it takes off, a list literal is built from them, and
two lists compare with `==` and `!=`. A counterexample shows a list as
`xs = [3, 0]`. A `match` that takes a list or a tuple apart covers every value,
as the checker made sure, and needs no `_` arm. A function may call itself on
a part that a pattern took off one of its parameters, passed in that
parameter's place: the rest a list pattern took at least one element off it
(`[x, ..rest] => larger(x, max0(rest))`), an element it took, or a field a
constructor pattern named (`Node(l, v, r) => ... f(l) ... f(r)`), and a part of
such a part, however deep. The call is replaced by the function's own contract,
as a call of another function is, which is a proof by induction on the size of
the parameter: a value is finite, so a part of it is smaller. A function may
call itself on several parts, and the other arguments may be anything. That is
the same parameter at every such call, the one the first took apart. A function
that calls itself on the rest of one list and, at another call, on the rest of
another is proved only on another measure: `merge(r, ys)`
and `merge(xs, s)` shorten one list and keep the other, and `swap(r, xs)` and
`swap(ys, s)`, which take turns for ever, are skipped. A value that is not such a part is not one, however small it is: the
parameter itself, a value built again (`f(Node(l, v, r))`), a field of another
parameter or of a computed value, a field read as `p.x`, what `unwrapOr` gives,
or an `if` or a `match` that chooses among parts.

A function may also call itself on a smaller integer. A `requires` clause (or a
conjunct of one, joined by `&&`) of the form `n >= c`, `n > c`, `c <= n` or
`c < n` with a literal `c` is the lower bound of the `Int` parameter `n`; an
unsigned parameter is bounded by 0 with no clause. The first self-call whose
argument for such a parameter is not the parameter itself chooses it as the
measure of the whole function. At each self-call there is one more obligation,
`the call f(n - 1) decreases n and stays >= 0`: on the path to the call the
argument `a'` satisfies `bound <= a' < n`, as signed (or unsigned) bit vectors,
which z3 proves rather than the source being read. That `n - bound` is a
natural number that falls at every call is what makes it an induction, and the
bound on the vector is what rules out a subtraction that wraps. The call is then
replaced by the function's own contract, as for a list, where the measure
falls: a call where it does not is the failed obligation, and the contract is
not assumed of it, so it cannot make the path to that call impossible. What the function
requires is proved at the call as for any call. So `if n == 0 { true } else {
f(n - 1) }` under `requires n >= 0` is proved. A call that does not decrease
the measure, or can go below its bound, fails the obligation and the function is
`unknown`, never proved, unless another measure is found (below). That alone is no
counterexample, since the function may end by a measure that is not tried. The
input it fails on is run, and one on which the function never ends is
reported. A call in a contract is not accepted.

**Another measure.** Where the measure read off the
source is not shown to fall at every call, another is looked for. It is made of
components, each a parameter and a direction: an integer that falls, or one that
rises, or a list or a string whose length falls. One may do for every call
(`b` for `gcd(b, a % b)`, `i` that rises for `upto(i + 1, n)`), or several are
taken in turn, as the letters of two words are compared: at each call one of
them falls (or rises) and those before it are kept, as in `ack(m - 1, 1)` and
`ack(m, n - 1)`, on `m`, then `n`. The obligation at each call then says so,
`the call ack(m, n - 1) decreases m, or keeps it and decreases n`, and the rest
of the proof is as above. No bound is needed: an `Int` or a `UInt` is one of
finitely many, so it neither falls nor rises for ever, and a length is not below
0. So a function whose integer has no lower bound in its `requires` is proved
too, as is one that calls itself on a part of one parameter at one call and of
another at the next.

Which measure is taken is a guess, and nothing rests on it: the function is
proved only when z3 has shown that the measure falls at every call, and the
contract is taken of a call only where it does. Where none is found, what the
first one gave stands: the function is `unknown`, or, where none could be read off the
source, `skipped`. So it is for a function that ends by a measure that is
not one of these (the size of `n` in `f(-n)`, the sum of two parameters).
How deep the stack lets the calls go is outside the model: a proof says what the
function returns, and a run on a large enough argument may still stop because
the calls [filled the stack](#call-expression), where the call is not a
tail call.

Functions that call each other (a strongly connected component of the call
graph) are proved together, by induction on one measure the whole group shares:
the parameter at a single position, an integer with a lower bound in each
member's `requires`, or a list, a struct or a sum type. A call of any member,
from the body of a member, is replaced by the callee's contract, as a call of
itself is, and the argument at that position has to fall (an integer decreases
and stays at or above the caller's bound; anything else is a part a pattern took
off the caller's parameter there, which may be of another type, as the `Stmt` in
an `Expr` is). Every call round the group has to, so a group that passes the
same tree on is not proved. The first position that works for every member is
the measure. Where it is an integer that is not shown to fall at every call,
another measure is looked for, of the same positions in every
member. So
`isEven` and `isOdd`, each calling the other on `n - 1` under `requires n >= 0`,
are proved, with or without `ensures`. The group is proved only when every
obligation of every member is: if any member fails or is undecided, none is
reported `proved`; the members that held up are `unknown`, resting on the one
that did not. The same holds for what a member rests on outside the group, a
function it calls or the clauses of a [type](#types-with-clauses) it makes or
reads: where that is not proved, no member is. Where a member is skipped because
it calls a function that is skipped and promises nothing, the others are skipped
too if that member has no `ensures`, and `unknown` if it has one. A
counterexample in a member rests on the contracts of the others,
so the calls are opened to confirm it, as for a callee, and it is `unknown` where
that does not. A group
that has no such measure (a
call that is not on a falling argument, or one in a contract) is `unknown`,
each member resting on the other's contract. Any other recursion is out of
scope. A product such as
`n * fact(n - 1)` is a multiplication like any other: it must be proved not to
overflow, which a contract that bounds neither `n` nor the result cannot do.

A struct and a sum type are algebraic datatypes of the solver: a struct has one
constructor, a sum type one per variant, and every field is a selector. The
built-in `Option[T]` (`Some`, `None`) and `Result[T, E]` (`Ok`, `Err`) are sum
types like any other, so a parameter, a result, a binding or a field may be one,
as long as every field is of a type that is translated and is not a tuple, a
dict or a `Float`. A field access
`p.x` is the selector, a record update `{ p | x: 1 }` is the constructor applied
to the new value and to the selectors of the fields it keeps, a constructor call
is the constructor, and a constructor pattern in a `match` (`Circle(r)`,
`Some(x)`, `None`) tests which variant built the value and names its fields with
the selectors. A `match` over a sum type covers every value, as the checker made
sure, and needs no `_` arm. Two values of one type compare with `==` and `!=` as
the program does, field by field. `unwrapOr(x, fallback)` of an `Option` or a
`Result` is the value it holds, or the fallback; the fallback is evaluated
either way, as an argument is. A counterexample shows a struct as
`p = Point{x: 3, y: -4}` and a variant as it is written, `o = Some(7)`,
`r = Err(true)`, `o = None`, and a tree as `t = Node(Leaf, 0, Leaf)`.

A type may contain itself, directly or through other types (a tree, an
expression, `Expr` and `Stmt`), also in an `Option`, a `Result` or a `List`
field: it is a recursive datatype of the solver's. A type no value of which is
finite, every variant of it holding the type again (`type Bad struct { More(b
Bad) }`), is out of scope, as is one that holds itself with other type arguments
each time round (`Nest[T]` holding `Nest[List[T]]`). A field of a type that is
not translated is out of scope too, and the reason names the type and the field.
Nothing is assumed of the numbers or strings inside a tree, and a list inside
one has a length `len` is assumed to give between 0 and 2^62, as any list does.
A function that calls itself in a clause without a contract of its own
(`contains(result, x)`) promises nothing of what it returns.

<a id="translated-builtins"></a>Besides `len`, only `append`, `map`, `filter` and `fold`
over a list (and `parMap`, which answers what `map` answers and is read as
`map`, without reasoning about the goroutines), `toBytes`, `toRunes` and `runesToString`, `runeToInt` and
`intToRune`, the builtins of strings (`upper`, `lower`, `trim`, `replace`,
`pad`, `contains`, `indexOf`, `split`, `join`, `slice`), and `get`, `put` and
`remove` of a dict are translated (below), as are the builtins that convert a
value: `toString` of an `Int`, a `Bool` or a `String`, `parseInt`, `toUInt`,
`toInt` and `reverse` of a list. Each is translated as the runtime runs it
(`parseInt` leaves out the spaces around the text, then reads it in base 10 and
64 bits, and is `None` past what an `Int` holds) and compared with the
runtime's function by a test. No other builtin is translated. A function that
uses one of these and that the solver does not decide is reported as
`skipped`, as it was when the builtin was not translated.

A `String` is the solver's `String` sort, set to its 8-bit alphabet, so a string
parameter, result, local, literal, `==`, `!=`, `+` (concatenation), `len` and a
`match` on string literals are translated, and a counterexample shows a string
quoted, as `status = "ab"`. A program's strings are bytes, and so are the
solver's: each character it has is one byte, 0 to 255. Equality, concatenation
and length mean what they mean in the program, and a proof is about every
string, valid UTF-8 or not. A string literal is its UTF-8 bytes, so `len("é")`
is 2. `len(s)` is the number of bytes, and, as the length of a list is, it is
taken to be at most 2^62. `toBytes(s)` is the list of the bytes of `s`, as long
as `s`, each element 0 to 255: `filter(toBytes(s), fn(b) { b < 0 || b > 255 })
== []` is proved. The solver is told what each of the first four bytes is, so a
string of up to four bytes has its bytes known; for a longer one, a
counterexample that rests on its bytes is not reported unless the bytes the
solver gave are the string's, and is `unknown` when they are not. `toBytes` in a function given to `map`, `filter` or `fold` is told to the solver where the function is translated, not for each element, so a counterexample of a function that has one is `unknown`. A counterexample that holds a string that is not valid UTF-8
shows it with escapes, as `s = "\xff"`, and the run in Go that confirms it is
given those bytes. The checker allows no ordering (`<`) on strings, so none is
translated.

A `Rune` is a signed 32-bit vector, an `int32`, and nothing assumes it is a code
point, as a `Rune` from Go need not be. So a `Rune` parameter, result, local,
literal, `==`, `!=`, `<`, `<=`, `>`, `>=` and a `match` on rune literals and
ranges are translated, and a contract that holds only for code points is not
proved: `runeToInt(c) < 55296 || runeToInt(c) > 57343` has the counterexample
`c = -1` unless a `requires` says what `c` is. `runeToInt(c)` is the `int32` as
an `Int`; `intToRune(n)` is `Some` of the `Rune` for a code point and `None` for
any other `n`. A counterexample shows a `Rune` as it is written, `c = 'b'`, and
one that is not a code point as a number, `c = -1`; the run in Go that confirms
it is given that `Rune`, not the `Int` of the same number. A `Rune` is read as a
parameter, a result, a local and an element of a tuple, an `Option`, a `Result`,
a `Dict`, a list or a struct. `toRunes(s)` decodes the bytes of `s` as Go's
`[]rune(s)` does, valid UTF-8 or not: a byte that does not start a valid
sequence is `U+FFFD` and takes one byte; and `runesToString(cs)` encodes as Go's
`string(rs)` does, a `Rune` that is not a code point as `U+FFFD`. A string
literal is decoded when the script is written. Another string is decoded by a
function of the solver's over its bytes, which it knows for the first four
bytes, as for `toBytes` (above): a theorem about the runes of every string, or
of one a `requires` fixes to at most four bytes, is proved, and one that needs
a longer string to be worked out is `unknown`. The solver is told that a string
has no more runes than bytes. The solver's decoding and encoding are checked
against Go's on edge cases and on random bytes, invalid UTF-8 among them.
Known limits: the bytes of a string decoded in a function given to `map`,
`filter` or `fold` are not tied to its characters, so a claim about its runes
there is `unknown` rather than a counterexample. The comparison with Go works
the model out on each input on its own, every byte of each string known. In
Lean, a `Rune` is an `Int32` too (see [Contracts](#contracts)).

The builtins of strings are translated as the runtime runs them, on the models
of the functions of Go's `strings` it calls (see
[`strings`, `unicode` and `unicode/utf8`](#strings-unicode-and-unicodeutf8)):
`upper(s)` is `strings.ToUpper(s)`, `lower(s)` `strings.ToLower(s)`, `trim(s)`
`strings.TrimSpace(s)`, `contains(s, sub)` `strings.Contains(s, sub)`,
`split(s, sep)` `strings.Split(s, sep)`, `join(xs, sep)` `strings.Join(xs,
sep)`, and `replace(s, old, new)` `strings.ReplaceAll(s, old, new)`. What the
runtime counts in characters, it counts in the runes `toRunes` gives: `indexOf`
is the number of runes before the first match, or `-1`; `slice(s, i, j)` takes
the runes from `i` to `j`, a negative index counted from the end and each
clamped to the string, as runes put back together (a byte that is not valid
UTF-8 comes back as `U+FFFD`); `pad(s, n)` adds spaces after `s` (before it
when `n` is negative) up to `n` runes. What stops the program is an obligation:
`replace` with an empty string to search for, and `pad` to more than 2^20 runes
either way. So `contains(s, sub) == strings.contains(s, sub)` and
`join(split(s, sep), sep) == s` are proved for every string. Each builtin is
compared with the runtime on strings with invalid UTF-8, empty strings and
separators, and matches that overlap. Of the builtins that take or give a string,
`parseFloat` is not translated, nor is `toString` of anything but an `Int`, a
`Bool` or a `String`.

A `Dict[V]` is an array of the solver's from `String` to the `Option` of `V`:
`None` under a key that is not in the dict, `Some(v)` under one that is. A dict
parameter, result, local and a dict literal (an array with a store for each
entry), `get(d, k)` (a select, which is the `Option` itself), `d[k]`,
`put(d, k, v)` (a store of `Some(v)`) and `remove(d, k)` (a store of `None`) are
translated; `d[k]` is the value inside the `Some`, and that the key is in the
dict is an obligation of its own (`index`), as an index of a list in range is. A
field of a struct or of a variant of a sum type may be a dict, so that a store of
several tables is one value, built, taken apart by `match`, read and changed by a
record update `{ s | events: put(s.events, id, e) }`. A counterexample shows a
dict as `d = {"a": 1}`, with the keys in order, and one in a record as
`s = Store{events: {"a": 1}}`. A dict has finitely many keys, and a model the
solver gives with a value under every other key is asked again with each dict,
in a record too, cut down to the keys the function reads, so that what is shown
is a dict a program can be given; when there is none the answer is `unknown`.

The size of an array is not something the solver can count, so `len(d)` and
`keys(d)` are not translated. Neither is `==` or `!=` on a dict, or on a value
that holds one at any depth (a record, a variant, an `Option`, a tuple): a
program cannot compare two dicts (it is a defect at run time), so there is no
equality to prove things about. In a property, `assertEq` of two dicts compares
what they print and is translated; of values that hold a dict it is not. A
pattern that is a variant with no fields (`Nothing`, `None`) asks only which
variant the value is and is translated. A dict is not translated as the value of
another dict, inside the element of a list, or in a type that contains itself. A
dict's values are any type that can be a parameter other than a tuple, a `Float`
or a type that holds a dict. A value of another type than the dict holds, which
the checker lets through where it does not know the type of the value (as of
`d[k]`), is not translated. An empty dict literal is
translated where its type is known (as a result, an argument, or the first
argument of `put`, which takes it from the value put) and refused elsewhere,
since the checker does not know what it holds.

A `String` is the solver's `String` sort, set to its 8-bit alphabet, so a string
parameter, result, local, literal, `==`, `!=`, `+` (concatenation), `len` and a
`match` on string literals are translated, and a counterexample shows a string
quoted, as `status = "ab"`. A program's strings are bytes, and so are the
solver's: each character it has is one byte, 0 to 255. Equality, concatenation
and length mean what they mean in the program, and a proof is about every
string, valid UTF-8 or not. A string literal is its UTF-8 bytes, so `len("é")`
is 2. `len(s)` is the number of bytes, and, as the length of a list is, it is
taken to be at most 2^62. `toBytes(s)` is the list of the bytes of `s`, as long
as `s`, each element 0 to 255: `filter(toBytes(s), fn(b) { b < 0 || b > 255 })
== []` is proved. The solver is told what each of the first four bytes is, so a
string of up to four bytes has its bytes known; for a longer one, a
counterexample that rests on its bytes is not reported unless the bytes the
solver gave are the string's, and is `unknown` when they are not. `toBytes` in a function given to `map`, `filter` or `fold` is told to the solver where the function is translated, not for each element, so a counterexample of a function that has one is `unknown`. A counterexample that holds a string that is not valid UTF-8
shows it with escapes, as `s = "\xff"`, and the run in Go that confirms it is
given those bytes. The checker allows no ordering (`<`) on strings, so none is
translated.

A list may hold tuples (`List[(Int, Int)]`): the tuple is a datatype of its
own inside the list, one field per element, and a list pattern takes it apart
(`[(d, a), ..rest] => a + total(rest)`). `len`, list literals, recursion on the
rest and counterexamples work as for any list, and a counterexample shows
`xs = [(1, 2), (0, 0)]`.

A pipe is another spelling of a call and is translated as one: `x |> f` is
`f(x)` and `a |> f(b, c)` is `f(a, b, c)`, the value on the left taking the first
place, so a callee's contract, `len` and a call of the function itself on the
rest of a list are read the same way, and a chain (`x |> inc |> inc`) is two
calls. A pipe into `map`, `parMap`, `filter` or `fold` is translated as the call; a pipe
into another builtin is refused as a call of one is.

A function used as a value is translated where it is applied. A lambda that is
bound to a local (`g := fn(y) { y + 1 }; g(x)`) or written at the call
(`fn(y) { y + 1 }(x)`, `x |> g`) is inlined: its parameters are bound to the
arguments and its body is translated there, in the scope it was written in, so
what it reads of the locals and parameters around it is the value they had when
it was written. A division or an overflow in its body is a question at the
place it is applied, under the path condition there, as the same code written
at that place would be. A top-level pure function used as a value (`h := g;
h(x)`) is applied by its contract as a call of it is, and its `requires` is
proved where it is applied. A parameter of the function being verified that has
a function type (`fn(Int) Int`) is an uninterpreted function: it is pure, since
a function with effects does not fit a pure function type, so it gives the same
result for the same arguments, and nothing else is known of it; the proof holds
for every such function. Its arguments and its result must be integers, bools or
lists, not tuples, and a counterexample does not show it: it is one for some
function. A function value is refused when it is returned, stored in a list or a
tuple, or passed to a named function, and so is a
lambda with side effects or a parameter of an `effect fn` type.

An `if` with an `else` is translated where a value is wanted as well as at the
end of a body: as an operand (`count(rest) + (if d > 0 { 1 } else { 0 })`), in
a binding, as an argument, and in a `match` arm, which may also be a block with
bindings of its own that ends in the value. Each branch is reached only where
its side of the condition holds, so a division in a branch is a question only
there. An `if` without an `else` has no value, and the checker refuses it.

`map(xs, f)`, `filter(xs, p)` and `fold(xs, init, f)` of a list are translated as
recursive functions over the list datatype, as `len` is, with the function
inlined: `f` is a lambda, a top-level pure function or a parameter of a function
type, applied as above (a function of a parameter is an uninterpreted function,
so the proof holds for every one). The length of what they return is stated as a
fact the solver could not find by itself: `len(map(xs, f)) == len(xs)` and
`len(filter(xs, p)) <= len(xs)`; the definitions let it compute them for a list
written out (`map([a, b], f)`). What `f` can do wrong (an overflow, a division by
zero, a `requires` of a named function) is a question for every element: for
`map` and `filter` that it holds at every position of the list, and for `fold`
with the accumulator the fold has reached there, not any number, so a sum of
bounded elements over a short list is proved not to overflow, and a sum of
arbitrary ones is disproved. What `f` learns on the way (a divisor that is not
zero) is not carried to the code after the call. A `map`, `filter` or `fold` in
the function given to another sees the element, and the accumulator, of the ones
around it. What is left open once, as whether a slice of Go is nil where the
model does not know, would be the same for every element, so a function that
asks it is refused. A filter of the bytes or runes of a string by a function
that depends on what is around it is told no more than any other filter. The
solver has no induction, so
a fact that rests on one is shown by [an induction `verify`
makes](#induction-over-a-list), or is `unknown` for a list the solver does
not know; a function that cannot fail needs none. A function given to them that
returns a tuple, a fold that starts from a tuple, a list of tuples, and a
function value that is none of the three above are refused, and the reason names
the builtin as the program writes it. `contains`, `any` and `all` over a list do
not exist as builtins (`contains` is a test on a string), and the other builtins
over lists (`flatMap`, `partition`, `slice`, `sort`, ...) are still
refused.

`append(xs, v)` is `xs` with `v` added at its end, defined over the list
datatype. It is one longer than `xs`, its element at `len(xs)` is `v` and those
before are those of `xs`, and a `map`, `filter` or `fold` of it is that of `xs`
and then of `v`: `filter(append(xs, v), p)` is `filter(xs, p)`, with `v` added
where `p(v)`. These are true of every list and are said to the solver, so a
function that builds a list by calling itself can promise its length
(`len(result) == n`) or what its elements satisfy
(`len(filter(result, fn(x) { x <= 0 })) == 0`): the contract of the call gives
it of the list so far, and `append` carries it to the longer one. For that, the
functions of the builtins in the two contracts must be written alike, up to the
names of what they bind. A list of Floats or dicts is refused, as everywhere.
The length of a list built with `append` in a `fold` can be proved by [an
induction over the list](#induction-over-a-list), where the fold starts from a
list whose type is known and whose contract says what is needed of it
(`fn nothing() List[Int] ensures len(result) == 0 { [] }`). Of a bare `[]` the
type is not known there, and the function is `skipped`.

##### Induction over a list

What a `fold`, a `map` or a `filter` gives of a list of any length takes an
induction, which the solver does not make. `verify` makes it, with nothing to
write in the program, and asks the solver its cases:

```whisker
fn best(xs List[Int]) Int
  ensures result >= 0
{
  fold(xs, 0, fn(acc, x) { if x > acc { x } else { acc } })
}

fn positives(xs List[Int]) List[Int]
  ensures len(filter(result, fn(x) { x <= 0 })) == 0
{
  filter(xs, fn(x) { x > 0 })
}
```

```
proved: best
proved: positives
```

- **Of a `fold`**, that something holds of what it starts from, and that the
  function given to it keeps it: here `0 >= 0`, and that `acc >= 0` gives
  `(if x > acc { x } else { acc }) >= 0` for any `x`. It then holds of the
  accumulator at every element, and of what the fold gives.
- **Of a `map` or a `filter`**, that what is asked holds of the empty list, and,
  where it holds of a list, of that list with one more element at its head.

What is tried is what the function's contract, the calls and the assertions in it
ask, with the fold in it read as the accumulator and the length of the list as
how many elements were folded; and, of an `Int` or a `UInt`, that the accumulator
is no less than what the fold starts from, and no more than one above it for each
element. What the function needs of its input (`requires`) may be used, and so
may what a function given to the builtin promises. So a count proves
`result == len(xs)`, and that its `+ 1` does not overflow.

What takes more than that is still `unknown`. A stronger `ensures` can help, since
each clause is used to show the others: a clause that holds and that the function
given to the fold does not keep by itself (`result != 5` of a fold that counts up
to 3 and stays there) is shown beside one that says why (`result <= 3`). These
are not shown:

- a fact that ties a `fold` to a `filter`, a `map` or another `fold` of the same
  list, or that rests on what `requires` says of its elements;
- a `fold` in the function given to another builtin;
- most equalities between a sum of lengths and a length.

An induction that fails is no counterexample: the question is then asked of the
solver as any other is.

##### The length of a list

`len(xs)` of a list is supported, as a recursive function over the list datatype
that gives a signed 64-bit `Int`, in `requires` and `ensures` clauses, in a
body and in the contract of a function that is called. Every length is assumed
to lie between 0 and 2^62, since a list of more elements than that does not fit
in memory, so a length the solver could pick above it is not one a program can
have. That bound is what lets a count over a list be proved not to wrap:
with `ensures result >= 0` and `ensures result <= len(xs)` on a recursive count,
the induction hypothesis bounds the count of the rest by its length, and one
more still fits. Without the second clause the same count is `unknown`, for the
count of the rest might be the largest `Int`, and the `+ 1` could overflow. No
other assumption about overflow is made. A function of the program named `len` is that function, not the
builtin.

When a run reports on more than one file, the files a program imports among
them and a file and its test file counted as one, the lines of each file follow a line that names it, `in money.wsk:`, since
two files can declare the same names. A file with nothing to report has no such
line.

| Report | Meaning | Exit status |
|--------|---------|-------------|
| `proved: f` | no input breaks the contract | 0 |
| `counterexample: f (x = -9223372036854775808)` | this input does ([made small](#how-a-counterexample-reads)); the line `at: f.wsk:3` under it names where `f` is declared, and the clause it breaks follows, after its [requirement ID](#requirement-ids) when it has one, and, when the solver did not find it, the run that did | 1 |
| `unknown: f (reason)` | z3 did not decide it in [the steps it is given](#how-much-z3-is-given) (`-steps`, default 50M for each question), or its input relied on what a callee promises and running it did not break the contract, or a Go function it reads differs from its model, or a run in Go does not break on its counterexample | 1 |
| `undecided: f (reason)` | z3 was stopped, by `-timeout` or by the system, before it had [made its steps](#how-much-z3-is-given), so nothing is known of `f`: run it again | 1 |
| `skipped: f (reason)` | outside what is translated: recursion other than on a part a pattern took off a parameter or on what no measure is found for, a list that holds a float, a dict of floats, the length or the keys of a dict, comparing dicts or values that hold one, a dict inside the element of a list, inside the value of another dict or in a type that contains itself, a value of another type than the dict it is put in holds, a type with no finite value, or a struct or sum type with a field of one of those, a tuple or a float | 0, or 1 with `-strict` for a function with a contract |

A function whose `requires` no input meets is `unknown`, not `proved`: no input
breaks its contract, but nothing was shown of anything. So is one with a
parameter whose type has [clauses](#types-with-clauses) that no value meets. The
report names the clauses, after their requirement IDs when they have them:

```text
unknown: f (no input meets requires x > 10 and CLAMP-2 (requires x < 5), so there is nothing to prove of it)
```

It names the clauses that conflict. Where one of them can stop the program, as a
division or an addition that can overflow can, it names them all. A `match` is
not written out, so its line is given. Telling the
clauses apart is given the `-steps` of one question, split evenly over them; those
not told apart in their share are named too.

Nothing is tried on generated inputs, since there is none. A call of such a
function that a run could make breaks its `requires`, so it is a counterexample.
A function that calls it where no run gets to is `unknown`, as for any callee
that is not proved. Where z3 cannot tell whether an input exists, the function
stays `proved`.

##### How a counterexample reads

Under the input, `at:` (left out of the other examples here) names the file and the line of the function (of the
type, for one of a type's clauses), and `breaks:` says what the input breaks:

```text
counterexample: total (price = 1000000000, qty = 10000000000)
  at: shop.wsk:1
  breaks: price * qty does not overflow
```

The integers of an input that z3 finds are made small before it is reported.
First all of them are brought within one magnitude, taken from every integer up
to a million and the powers of ten above that: the least that will do. Then for
each parameter in turn, the first parameter first, the least magnitude it can have within
that is looked for, and of two numbers of a magnitude the positive one is taken
where both break the contract. Above a million, the least is kept only where z3
decides every question on the way to it in few steps, as for a sum or a
comparison, and the power of ten otherwise, as near where a multiplication
overflows. What is not an integer (a
`Bool`, a string, a `Float`, a `Rune`, a dict) keeps the value z3 found, and so
do the length of a list and the variant of a value. Only the first eight
integers of an input are made small.

Each question is given a part of the [steps](#how-much-z3-is-given) a proof is,
so an input can stay larger than the least where z3 does not decide one, as
near where a multiplication overflows, and the verdict is never changed by it.
Where z3 is stopped while it is asked, by `-timeout` or by the system, the
input is as first found, and `not made small:` says so under it. These are not
made small either:

- an input of a function that calls itself, alone or with others, or whose proof
  rests on lemmas, or that uses `map`, `filter` or `fold`, where one question
  about a smaller input can take long;
- one that a Go function reads the bytes of with `s[i]`, and one where the
  smaller input does not pass the check the first one passed;
- one found by trying generated inputs, which shrinks its own.

##### How much z3 is given

The same code gets the same answer on any machine, busy or idle, with the same
release of z3. So what decides when z3 gives up on a question is not time but
steps, which z3 counts itself (its `rlimit`). A question on integers and `Bool`s
alone is given 50 million, and one with strings, lists, records, floats or Go
loops, whose steps take longer, 25 million. A contract that translates the Go
[that is tried where not decided and skipped where not tried](#contracts-over-go-that-is-only-run)
(a `strings.Builder`, a write through a pointer and the others named there with
them), another name of an error of the standard library, or one of the
[builtins that convert a value](#translated-builtins)
(`toString`, `parseInt`, `toUInt`, `toInt`, `reverse`), in itself or in the Go it
calls, is given 12 million instead, for either kind of question: not being
proved fails nothing of it, so z3 is not left long on it. Whether what
`strings.Repeat` makes of a parameter is short enough is given 1 million where
nothing in the contract or the Go before the call says anything of that string
(and there is no loop or function value, which may): where the call is reached
with a count over 0, a long enough one is too long, so bound its length with a
`requires`. `-steps` gives every question as
many as it says instead, this one's too (raise it where such a contract is not
decided), in `verify`, `check` and `guard`: `-steps 200M` is 200
million, and the most is `4294M`.
Two questions beside the proof have the usual steps, such a contract's too:
whether any input meets the `requires` of a contract that was proved is given
the 50 or 25 million, and each search for a branch no input reaches a part of
them.
A question z3 gives up on is given up on at the same step each time. How long
that takes depends on the machine and the question: seconds as a rule, and a
minute or more for a few that z3 does not decide. Two things z3 is used for prove nothing, and are given less: `prove` looks
for a counterexample in 10 million for each question, and the inputs a contract
is tried on are looked for in 10 million at most for each function. Where z3 is asked a question in two ways at once, which way it
answers first changes nothing either. One about the length of a string is also
asked with the lengths as integers, which is given half the steps.

Nor do the steps count the memory z3 takes, which a few of them can make
gigabytes: a text the model builds by adding to itself is one way. Each z3 is
given 2,048 MB (its `memory_max_size`), several times what the proofs of the
tests take. A question it needs more for is not decided, as one it runs out of
steps on is not, and is never proved; the others are asked as ever:

```text
unknown: f (z3 needed more memory than it is given (exit status 101), so it was not decided)
```

`-steps` does not give more.

Several z3 are asked at once for one question, and as many at once as that would
take more memory than a small machine has. So no more run at once than leave a
quarter of the memory to everything else at 2,048 MB each (one at least), by the
memory of the machine or, on Linux, of the control group `verify` is in, where
that is less. One over that waits, and its `-timeout` is counted from when it
starts, so this changes how long `verify` takes and not what it answers. The
bound is that of one `whisker`: others, and other programs, take memory too. A
z3 the system ends by a signal all the same, or that fails for memory while
another runs beside it, is run once more with no other beside it, and only what
that run says counts. A machine that cannot give one z3 its 2,048 MB can still
end it, or make it say `out of memory`, and may then not decide a question
another decides; it never proves or refutes one for that.

A model is compared with Go on one process per processor.

z3 does not count every step it makes, so there is a limit on time too, for one
that would not end: `-timeout`, by default `30m` for each question. A z3 that
runs into it has shown nothing of the function, nor has one the system ended,
when it was short of memory say. That is not a proof that failed, nor one that
held, and is reported as neither:

```text
undecided: f (z3 was still running after 30m0s, so nothing was decided: run it again, on a machine less busy or with a longer -timeout)
```

The exit status is 1, and nothing is tried on generated inputs. A function that
relies on it is `unknown` (`it relies on the contract of f, which is undecided`).
In `guard` a change z3 was stopped at is reported as one it did not prove, with a
note that says so. A counterexample found beside a question z3 was stopped at is
still reported. To give a proof more, use `-steps`: a longer `-timeout`
alone does not.

##### How much a run is given

Beside z3, `verify`, `check` and `prove` run the program, compiled: to confirm a
counterexample, to try a contract on generated inputs, and to compare a model
with Go. What ends such a run is not time either, but steps, which the program
counts as it runs: a call of a function is one, and so is each turn of a loop,
in Whisker and in the Go code of your module, and each number `range` lists.
Reading or copying a long value counts by its length, as a turn that adds to a
string or a list takes longer the longer it is: one step for every 256 bytes of a
`String`, 32 elements of a `List` or 8 entries of a `Dict` that a builtin, an
operator or a Go function is given or answers. `sort` counts more, for each time
it goes over the list.

| The run | Its steps |
| --- | --- |
| confirming a counterexample, or running an input z3 found | 50 million |
| trying the contract of a function | 20 million for all its inputs, 1 million for each, and 5 million to make one, with the clauses of its type |
| comparing a function with its model, on each input | 1 million, and as many to make the input, with the clauses of its type |

An input a trial does not end on in its steps shows nothing, and is counted
(`tried: 97 generated inputs did not break it, seed 1; 3 more did not end within the steps a run has`).
A counterexample whose run does not end in them is not confirmed, so the function
is `unknown`. `parMap` and `parN` do their work in order in such a run, so that it
makes the same steps each time.

What the standard library and the modules your module requires do inside is not
counted. A run
that spends its time in one is stopped after 5 minutes, and that, like a run the
system ended or gave no more memory, leaves the function `undecided`:

```text
undecided: f (the run was still running after 5m0s, so nothing was decided: run it again, on a machine less busy)
```

The inputs are the same each time too: they are drawn from seed 1, unless `-seed`
or `WHISKER_PROP_SEED` gives another. Another seed tries other inputs, so it can
find what seed 1 does not. (`whisker test` draws a new seed each time.) What still
differs from run to run is what the program itself makes differ: Go code that
reads the clock, or the order of a map, or starts goroutines.

##### Branches no input reaches

`verify` names each branch of a function it verifies, or of a property, that no
input meeting the `requires` reaches, such as a rule written after a wider one:

```whisker
fn deadBranch(x Int) Int
  ensures result >= 0
{ if x > 10 { 1 } else if x > 20 { 2 } else { 3 } }
```

```text
proved: deadBranch
unreachable: a.wsk:3: else if x > 20 (no input reaches it)
```

The branches are the two sides of an `if` (`else after if c` names an `else`)
and an arm of a `match` with a guard (`match guard g`). The line is information:
it changes neither what the function is reported as nor the exit status, since a
branch kept as a defence is no mistake. Under `-strict`, so in `whisker check`,
it makes the exit status 1. Where z3 is [stopped](#how-much-z3-is-given) at the
question, that is an error, and the exit status is 1 with or without `-strict`,
since which branches are reached is not known then.

For each branch z3 is asked once whether it is taken, in a fifth of the
[steps](#how-much-z3-is-given) a proof is given, and a branch it does not decide
is not named. A branch
inside one already named is not named again, and none is where no input meets the `requires`, which is reported as above. Where the function is not
`proved`, what the functions it calls promise is not taken into account. Not
asked about: the arms of a `match` without a guard (`whisker lint` reports the
ones their patterns leave unreachable), the branches of a function written
inside another or given to `map`, `filter` or `fold`, those of the functions
called, Go functions included, those of the clauses of a type, and those of a
function that is skipped or whose model of a Go function differs from Go.

Without the `requires` clause, the `abs` above is disproved:

```text
counterexample: abs (x = -9223372036854775808)
  breaks: -x does not overflow
```

since `-x` of the smallest `Int` is not an `Int`: the program stops with a
defect. The `ensures` clause is not what breaks, for it assumes that `-x` did
not overflow.

A call of a Go function of your module that is read completely (see [Go
functions that are pure](#go-functions-that-are-pure)) is expanded into what the
Go function does, everything it calls included, with Go's meaning: arithmetic
wraps at the width of its type, and a conversion keeps the low bits or extends
the sign. Nothing is assumed of it, so there is no contract of its own to rely
on. Each division or remainder by a value that may be zero, each shift by a
count that may be negative, each `panic` that may be reached, and each Whisker
number handed to a narrower Go parameter is a question of its own, asked where
it is met and assumed answered after, as an overflow is. Such a question names
the Go file and line, from the module's root; a broken `ensures` names the Go
`return` the input went through; and every report lists the Go functions the
proof read, after its line, whatever became of it. So is an index or a slice of
a string out of range. What Go reads of a string with `s[i]` is a byte the
solver is told of only for the first four indexes of each string, and only
through its characters, which not every version of z3 sees past; so a question
that reads bytes is put twice at once, whole and without what ties the bytes
to the characters, and is proved when either cannot be broken. A model of
either is read back as the strings its bytes say, and put again with every
byte stated: it is a counterexample only if the question is still broken
there, so the input shown is one whose bytes are the string's. Each of the two is
given the `-steps`, and so is the input put again:

```text
proved: biggest
  reads Go: calc.Max (calc/calc.go:4)
counterexample: ratio (a = 0, b = 0)
  breaks: the divisor at calc/calc.go:26 is not zero (in calc.Ratio)
  reads Go: calc.Ratio (calc/calc.go:25)
counterexample: next (n = 127)
  breaks: ensures result > n
  in Go: calc.Inc returned at calc/calc.go:21
  reads Go: calc.Inc (calc/calc.go:20)
```

What is proved is proved of the model of the Go, so the model is held to Go.
Each Go function a proof reads, and each it calls, is run compiled and in its
model on 100 inputs (`WHISKER_PROP_COUNT` changes the number), the edges of its
types first (0, -1, 1, the smallest and the largest; for a string the empty
one, single bytes and runs of lengths about the usual bounds), then drawn from
a seed, as
a `propXxx` function's are, within the range of each Go type. The two must return
the same results, and where Go panics, the model must break the question of the
same kind: a division by zero, a negative shift count, an index or a slice
out of range, or a `panic`. Go evaluates the function calls of an
expression (and `len`, `make`, `append`, a slice expression, `[]rune(s)`, and
`&&` and `||`) before its other operands, in the order they are written, and
the model does the same: in `1/n + b(n)` a panic in `b` is the first, and it
is the one named.

A write to an element follows gc too. In `ys[i] = v` of a slice or an array
the calls of both sides, and `len`s with them, come first, then what gc
computes of `i`, then `v`, then what is left of `i`, and last the check that
`i` is in range. Left of `i` are its variables, constants, indexes, fields and
dereferences; a sum, a negation, a conversion, a division, a shift or a read of
a map in it is computed first, with what it reads. So `ys[zs[j]] = 10/d` stops
at the division, and `ys[zs[j]+0] = 10/d` at the index of `zs`. In `m[k] = v`
of a map `v` comes before all of `k` but its calls, so `m[zs[j]+0] = 10/d`
stops at the division.

Of an array, `len(a)` and a `range` with no second variable evaluate nothing
where `a` holds no call that is not a constant (a conversion is not a call), so
`len(g[j])` of a `[2][3]int` does not stop on `j`. Where it holds one, all of
`a` is evaluated, and `len(g[f()])` stops where `f()` is out of range. A second
variable that is `_` is one too: `for i, _ := range g[j]` stops on `j`.

A program that runs them is built for the file, in the build directory its Go
packages are read in, so it reaches what the module keeps unexported, and
under an import path that lets it import a package behind an `internal`
directory. One that does not end on an input in its [steps](#how-much-a-run-is-given)
is not compared, and leaves the proof `unknown`. When they
differ, the proof is `unknown`, and the smallest input they differ on, the Go
function with its file and line, and the seed are shown; `-seed n` (or
`WHISKER_PROP_SEED`) draws other inputs than seed 1 does. z3 works out the model on
each input in 30 million [steps](#how-much-z3-is-given), or in what a proof is
given when that is more; one it does not work out in them leaves the proof `unknown`, and never proves it:

```text
unknown: biggest (its proof rests on the model of calc.Max, which differs from Go)
  reads Go: calc.Max (calc/calc.go:4)
  differs from Go: calc.Max (calc/calc.go:4) on a = 11, b = 0: Go returns 110, the model returns 11 (seed 5)
```

A counterexample through Go is reported only when Go breaks on it too: the
function is built as `whisker run` builds it and run on the input, in a
directory of its own. The program it is built in keeps only what the file
declares: its imports, functions and types, and the top-level bindings whose
value is plain: literals, names, operators, indexing, a record update, and
lists, tuples and dicts of those. The rest of the top level, where a program
has its effects, is left out, so verifying never runs them. A binding whose
value is of any other kind, a pipe, a member, a lambda, an `if` or a `match`
among them, is left out too, though it calls nothing. The line after the
counterexample says what the run said:

```text
counterexample: next (n = 127)
  breaks: ensures result > n
  in Go: calc.Inc returned at calc/calc.go:21
  confirmed by a run: main.wsk:3:1: contract violated: next ensures result > n
  reads Go: calc.Inc (calc/calc.go:20)
```

When the run returns, or cannot be built (an input the solver gives that is not
written as a literal, a struct or a dict for example, or a function that uses a
top-level binding that is left out), the function is `unknown`, and the reason
says so:
`unknown: next (the solver found n = 127, which breaks ensures result > n, but a
run of next(127) in Go returns, so it is not reported as a counterexample)`. A
run that stops before the function is called, on a top-level binding that is
kept, is `unknown` the same way.

A function that is not proved, `skipped` or `unknown`, and that has an
`ensures`, is then run on inputs, in a program built as the one above, with
none of the top level's effects. When the solver found an input it could not
confirm, because it rested on what a callee promises, the function is run on
that input first, and a run that breaks is a counterexample `confirmed by a
run`, as above, unless what it breaks is the `ensures` of a callee, which is
left to that callee.

A run often breaks a wrong contract at once, where z3 makes all its steps and
finds nothing. So z3 is given a fifth of its [steps](#how-much-z3-is-given)
first, or a third where it is given lemmas of strings or lists. Where the bytes
of a string or JSON are read and no regular expression is matched, it is also
asked then whether [a few inputs](#strings-unicode-and-unicodeutf8), short strings
that the program names among them, break the contract. A function that a question
ran out of them on is tried on inputs, and only when none breaks it does z3 start
again, with all of its steps, as it does when it was interrupted. `-no-try` gives
it all of them at once, and proves the same functions.

The contract of a function that is tried is put to the test as `whisker test`
does it (see [Contracts](#contracts)): on 100 generated inputs, edges first
(`WHISKER_PROP_COUNT` sets how many), drawn from the seed `-seed` gives (or
`WHISKER_PROP_SEED`, or 1), narrowed by the bounds and orders its
`requires` states, after the inputs z3 finds to satisfy the `requires`, and an
input the function's own `requires` still
refuses dropped and not counted (the same `requires` broken by a call the
function makes on itself, on other values, is a counterexample). A run takes what a function it calls
promises on trust, as the proof does: an input on which a callee breaks its
`ensures` is that callee's to answer for, and is dropped too. An input that
breaks the contract, or makes the function break the `requires` of a function
it calls or stop on a defect (a division by zero, an overflow, a Go value that
is nil), is shrunk, and the function is a counterexample, with the exit status
1, `-strict` or not:

```text
counterexample: f (n = -1)
  breaks: ensures result >= 0
  found by a run on generated inputs, seed 42
```

What is not the function's own contract is named by the run's message
(`breaks: error: Division by zero`). A function no input broke keeps its
status, since a run is not a proof, and the line under it says what was tried:
`tried: 100 generated inputs did not break it, seed 42`, or, when z3 found
some of them, `tried: 100 inputs did not break it, 10 of them from z3, seed
42`. One that was not
tried says why, on a line `not tried: ...`: its parameters are of a type no
input is generated for (one generated for a property, see [Property
tests](#property-tests)), it takes none, 90% or more of the inputs were
dropped (the line names the `requires` clause that dropped the most), or the
program could not be built or run (a function that uses a
top-level binding that is left out, for one). Each function is tried in a run
of its own, in the [steps a run is given](#how-much-a-run-is-given), so one that
returns on no input in them, or that ends the
program (a recursion that overflows the stack), is `not tried` and leaves the
others to their runs. A function that calls itself at two places, as one that
counts Fibonacci numbers does, makes all the steps of an input on a large one,
which is then not tried: a `requires` that bounds the input keeps to the ones it
ends on. `-no-try` leaves the runs out: nothing is built, and the
status is the proof's alone. An input on which a deeper call breaks the contract
first is then `unknown`, where a run would have found it.

Verify reads what a Go function does, not what its package does when a program
starts, so neither program is built when a package that it links, of the module
or of a module the module requires, has initialization code that is not shown
to do nothing but set variables of the packages of the modules, its own or an
exported one of another (the judgement the trials of
a contract over [Go that is only run](#go-that-is-only-run) are made under).
Initialization code is a `func init`, or
a package-level variable whose value is anything but literals, constants,
operators, conversions to a basic type, a few calls of the standard library
known to touch nothing but the value they make, and composite or function
literals made of those (any other call, above all). Those calls are
`errors.New`, `regexp.MustCompile` and `regexp.MustCompilePOSIX` of such a
value, and `fmt.Errorf` of such a format and literal arguments only, since it
calls a method of any other argument that has one: so
`var ErrEmpty = errors.New("empty")` is run. The name before the dot must be
the file's import of that package of the standard library. A call of a name the
package declares itself, a function named `int` say, is a call, not a
conversion. The proof, or the counterexample, is then `unknown`, and the
reason names the package, the
file and the line:
`example.com/app/calc (calc/setup.go:5) has initialization code, which verify
does not run`. Only the standard library, and the runtime of Whisker that the
compiler chose, its own source tree or the release it requires, are left to Go;
a runtime the module's go.mod replaces is looked in like any other module.
A package whose initialization code that judgement accepts is run, in the
comparison of `verify` and of `prove` as in a trial and a counterexample's run.
Accepted code is not thereby confined to its own package: it may set an
exported variable of another package of a module. Nor is it shown to end: a run
whose initialization does not end is stopped at the 5 minute limit. What a proof
takes a package variable to hold does not rest on this judgement: a variable
that its own module writes, in an `init` too, is not read. A write from another
module is not looked for (see "A Go package variable written from where Whisker
does not look" in the [threat model](threat-model.md)).
Both
programs run in an empty temporary directory, with nothing of the environment
but `PATH`, `TMPDIR`, `SYSTEMROOT` when it is set, and a `HOME` of their own.

That is all that keeps them in: they are not sandboxed, and can read and write
any file the user can. The runtime the compiler chose is the Whisker source
tree it finds at or above the working directory or its own executable, or,
with none, the release it requires, and that runtime's initialization code
runs. So run `verify`, and `check`, only in a checkout you trust: a source
tree of Whisker at or above the working directory is linked as the runtime.

A Go function that may have a side effect cannot be called from a pure `fn` at
all, so the file does not check, and `verify` fails on it with the Go file, the
line and the construct, `-strict` or not. A theorem whose Go arithmetic multiplies and
divides 64-bit numbers together can be beyond what z3 decides in its steps; it is
then `unknown`, which fails as any `unknown` does, but over the Go
[said below](#contracts-over-go-that-is-only-run) that is hard to prove.

A file with no function to verify says so and
exits 0. Without `-strict` the functions to verify are the pure ones that have a
contract or make a value of a type with clauses, and the
[properties](#proving-properties); with it, every pure function is one. With no files, `verify` reads `./...`: the `.wsk` files of the current directory and of every subdirectory. `verify .` reads only the current directory. Without `z3` on the `PATH` the
command says how to install it and exits 1.

`-strict` verifies every pure function, not only those with a contract. A function with no contract is proved for the divisions and the arithmetic it makes and for the `requires` of the functions it calls, so a division by a value that may be zero, or an addition that may overflow, is a counterexample. Nothing is shown about its result, since it has no `ensures`. A skipped function with a contract is a failure, unless it is one that calls Go that is [only run](#go-that-is-only-run) and a trial did not break it: its line is printed as before, the exit status is 1, and the command adds a note on stderr that it refused the skipped functions. A skipped function with no contract is only reported. A [branch no input reaches](#branches-no-input-reaches) makes the exit status 1 too. Without `-strict` a skip changes nothing unless a run breaks the function's contract, so a file that cannot be translated still exits 0 when none does, and a function with no contract is not verified at all. A function declared inside another is not translated, so its contract is a skip too: `skipped: outer.inner (it is declared inside another function: declare it at the top level to have its contract proved)`. The contract of an `effect fn` is checked when it runs and never proved, so it is named, with `-strict` or without, and changes no exit status: `not proved: show (an effect fn: its contract is checked only when it runs)`. Use it where a silent skip would let unchecked code through, such as a CI gate. It also checks purity strictly, as described under [Pure Functions and Effects](#pure-functions-and-effects): a pure function that calls a value of no known type is an error, and the file is not verified.

##### Contracts over Go that is only run

A function that calls Go that is not read but is
[only run](#go-that-is-only-run), itself or through a function it calls, is never
proved, since nothing but a run tells what that Go does. Neither is one that takes
a struct of a Go package and calls Go, since that may be a nil pointer from Go (one
that only reads the fields of such a struct is `skipped`, and `check` fails on it).
Its contract is tried as one that is not proved is, with these differences:

- it is given 10,000 inputs, or as many as `WHISKER_PROP_COUNT` sets when that is
  more. A trial ends sooner when it has made the [steps a run
  has](#how-much-a-run-is-given), so what it says it tried may be less. The trial
  counts when at least 100 of them met its `requires` and ended, and more ended
  than did not, however many were dropped, and says so when they were fewer;
- part of the inputs are made of the strings, characters and numbers written in
  the Go it reaches and in the Whisker functions and clauses it reads, and of
  characters that code reading text often treats apart, since those are what its
  branches turn on. Two parameters of one type are often given values that are the
  same, or the same in part;
- a parameter that is a struct of a Go package is given one, when each of its
  fields is exported and is a number, a `Bool`, a string, or a slice or a struct of
  these. A nil pointer is not tried;
- once they are run, up to 100 of the inputs are run again. A function that gives
  another result then, breaks its contract or does not end, keeps something
  between calls, and counts as not tried;
- a function with no parameters has a single input, and one with a `requires` alone is
  tried for whether it stops on a defect.

When no input breaks it, it is reported as not proved, with why, and with what was
tried:

```text
not proved: total (it calls loop.sum, Go that is not read: loop/loop.go:8: a range over anything but an integer or a slice is not read: ...)
  tried: 10000 generated inputs did not break it, seed 1
```

That is not a failure, with `-strict` or without: `whisker check` passes, and its
last line counts such contracts (`All checks passed, but 1 contract is not proved:
it was only tried on generated inputs (named above)`). A contract an input breaks
is a counterexample and fails, as any is, and so does one that could not be tried,
that was tried on too few inputs, most of whose inputs did not end in the [steps a
run has](#how-much-a-run-is-given) (a `requires` that bounds them helps), or that `-no-try` left untried: it stays
`skipped`. The inputs are the same each time.

Some Go is read, and a proof of what it does is often not found. A contract over it is
proved where z3 shows it, and where z3 does not, or `verify` does not support the
form, it is tried in the same way, with 10,000 inputs, and passes as `not proved` too, with the
reason z3 or `verify` gives. A contract whose Go is compared with its model
and differs does not pass so. That Go is a function that has, or calls one that has:

- a loop that neither counts up to a bound (`for i := a; i < b; i++`, a range)
  nor has only a condition, or one with only a condition inside another loop;
- a label, a `break` that leaves a `switch`, a `fallthrough`, or a range whose
  body assigns its variables;
- a call in a loop of a function that has a loop or calls itself, or a loop in
  a function that calls itself;
- a [package variable](#package-variables-that-are-read) read as what is written for it,
  or an error of the standard library named;
- a `strings.Builder` or a `bytes.Buffer`, `make` with a capacity, a call of
  `errors`, `fmt` or `strconv` that is read, a write through a pointer, the
  address of a variable returned, a range over a string that names the byte
  offset, a method of a type that is no struct, a local pointer, a local
  variable that holds a function, or a struct of more than 4096 fields in all.

```text
not proved: total (the solver did not decide it in 25000000 steps)
  tried: 10000 inputs did not break it, 10 of them from z3, seed 1
  reads Go: lib.Down (lib/lib.go:5)
```

A contract over the Go of the last of these forms, or over another name of an
error of the standard library, that is not decided and not tried (`-no-try`,
fewer inputs than the 100 it passes on, a model that could not be compared with
Go, a solver that crashed or was stopped) is `skipped`, with the reason, and so
is a function that relies on it: none of them fails. A counterexample, and a
model that differs from Go, still do.

Over any other Go that is read, a contract that is not proved is `unknown` or `skipped`,
and fails. A change to Go of these forms after which a contract is no longer
proved leaves `check` passing, so read its last line.

##### Types with clauses

`verify` proves the [clauses of a type](#clauses-of-a-type) where a pure
function makes a value, and assumes them where a value is read.

```whisker
type Event struct { owner String }

fn known(events Dict[Event], users Dict[Bool], id String) Bool {
  match get(events, id) {
    Some(event) => match get(users, event.owner) {
      Some(_) => true,
      None => false
    },
    None => true
  }
}

fn ownersKnown(events Dict[Event], users Dict[Bool]) Bool {
  filter(keys(events), fn(id) { !known(events, users, id) }) == []
}

type Store struct { events Dict[Event], users Dict[Bool] }
  requires ownersKnown(events, users)

fn addUser(s Store, id String) Store {
  { s | users: put(s.users, id, true) }
}

fn addEvent(s Store, id String, owner String) Store {
  match get(s.users, owner) {
    Some(_) => ({ s | events: put(s.events, id, Event(owner)) }),
    None => s
  }
}

fn removeEvent(s Store, id String) Store {
  { s | events: remove(s.events, id) }
}

fn ownsNothing(events Dict[Event], user String) Bool {
  filter(keys(events), fn(id) {
    match get(events, id) {
      Some(event) => event.owner == user,
      None => false
    }
  }) == []
}

fn removeUserIfUnused(s Store, id String) Store {
  if ownsNothing(s.events, id) {
    { s | users: remove(s.users, id) }
  } else {
    s
  }
}

fn removeUser(s Store, id String) Store {
  { s | users: remove(s.users, id) }
}
```

`verify` prints, and exits with status 1 (the input it shows depends on the
version of z3):

```text
proved: addUser
proved: addEvent
proved: removeEvent
proved: removeUserIfUnused
counterexample: removeUser (s = Store{events: {"!3!": Event{owner: "!3!"}, "!5!": Event{owner: "!8!"}, "!8!": Event{owner: "!1!"}}, users: {"!1!": false, "!3!": false, "!5!": false, "!8!": true}}, id = "!3!")
  breaks: the update { s | users: remove(s.users, id) } satisfies requires ownersKnown(events, users) of Store
unknown: type Store (removeUser, which makes one, has a counterexample)
```

- **Making a value** is something to prove, one question for each clause in
  the order written, at a call of the constructor, a call through a binding of
  it, a pipe and a record update. It is named `the call Range(a, b) satisfies
  requires lo <= hi of Range` or `the update { r | lo: 3 } satisfies requires
  lo <= hi of Range`, after the clause's requirement ID when it has one. So
  `verify` also verifies each pure function that makes such a value, with or
  without a contract. A function that names a top-level binding holding the
  constructor, or a function that makes a value, is one of them: such a
  binding is not translated, so the function is `skipped` and its type is not
  proved. The function that gave the binding what it holds is read for this,
  and so is what it names. Where the program hands Go a function, a function
  that names what Go hands back that may be one is one of them too, for every
  type. A name such as `testRange` marks a test in a
  [test file](#tests) only.
- **Reading a value** gives its clauses: a parameter, a field, an element, a
  dict value, a binding of a pattern, the result of a call. They are assumed
  only on the path where the value is there, and after the point where it is
  made, so a value read back from where the same function put it does not
  prove its own clauses.
- **The clauses themselves** must not stop for any values of the fields, each
  one assuming those before it, as for a function's `requires`. A function
  that makes or reads a value of a type rests on this, as on a callee: it is
  `unknown` when the clauses are not proved safe, and `skipped` when they
  cannot be translated.
- **A counterexample** is reported only when the values in it can be made. An
  input of the solver's that holds a value that breaks its clauses, in a part
  the function does not read, is not shown: the answer is then another input,
  `proved` or `unknown`. An input that a run is to confirm is a counterexample
  only when a run can make its arguments.
- `filter(keys(d), p) == []` says that `p` holds of no key of the dict `d`,
  also with the sides swapped, and `!=` says that it holds of one. This is the
  only use of `keys` that is translated. `p` is a function that asks about one
  key: one that uses `map`, `filter` or `fold` itself is not translated.

After the functions, a line for each type with clauses:

| Line | Meaning | Exit status |
|------|---------|-------------|
| `proved: type T`, then `made in f, g` | the clauses do not stop, and each pure function that makes a `T` is proved | 0 |
| `proved: type T`, then `no pure function of its file makes one` | only that the clauses do not stop | 0 |
| `counterexample: type T` | a clause stops the program for some values | 1 |
| `unknown: type T` | a pure function that makes one is not proved, or the clauses are not, or no value meets them | 1 |
| `unknown: type T (f, which makes one, is skipped)` | the same, where the function is `skipped` | 0, or 1 with `-strict` |
| `skipped: type T` | the clauses cannot be translated | 0, or 1 with `-strict` |

A type whose clauses no value meets, say `a > 0` and `a < 0`, is `unknown`
(`no value meets requires a > 0 and requires a < 0, so there is nothing to
prove of it`). A function that takes a `List` of them may still be `proved`,
of the empty list.

A line `checked when it runs, not proved:` under a type names the other places
that make one: `effect fn`s, the tests of a test file and the top level.
Nothing is proved of them, and they do not change the exit status. A generic
function is pure and is not translated, so one that makes a `T` leaves the type
`unknown`, as any skipped function does; so do the clauses of a generic type
that makes a `T` and that nothing verified uses. A generic type is verified at
the types the functions use it at. One that nothing verified uses has no type to
be verified at: its line is `skipped`, whatever makes it.

The lines of a type are printed with the file that declares it, and speak of the
functions of that file. When a function of its test file (see below) makes one
and is not proved, a further `unknown: type T` line says so.

What is not translated here: a generic type's constructor used as a value, a
constructor applied to some of its arguments, a field of an element of a dict
written `d[k].lo` (call a function with `d[k]` instead), and a clause that uses
`map`, `filter` or `fold` inside a function given to the `filter` of
`keys(d)`.

##### Proving properties

`whisker test` tries a property (see [Property tests](#property-tests)) on
generated inputs; `whisker verify` asks z3 to prove it for every input. A
property says what a contract cannot: a law that relates a function to itself
or to another.

```whisker
fn propClampIsIdempotent(x Int, lo Int, hi Int) {
  if lo <= hi {
    assertEq(clamp(clamp(x, lo, hi), lo, hi), clamp(x, lo, hi))
  }
}
```

Every `assert`, `assertNot` and `assertEq` the body reaches is a question:
whether some value of the parameters gets there and breaks it. A precondition is
written as an `if` around the assertions. What stops a run is a question too, as
in a function: a division, an index, an overflow, the `requires` of what is
called. What follows an assertion on its path assumes it held. A function the
property calls is taken as it is for a function: by its contract when it has
one. A property is reported by name as `proved`, `counterexample`, `unknown` or
`skipped`, as a function is:

```
proved: property propClampIsIdempotent
counterexample: property propNeverSeven (x = 7)
  breaks: assert(x != 7, "seven")
  confirmed by a run: seven
```

- A counterexample is reported only when a run of the property on that input
  fails, as `whisker test` runs it, `-no-try` or not; otherwise the property is
  `unknown`. An `unknown` property is then run on generated inputs, as the
  contract of an unproved function is (see [Verify](#verify)),
  unless `-no-try` is given: one that fails is a counterexample, `found by a run
  on generated inputs`. Its `seed(...)` inputs are not part of that run, and a
  `skipped` property is not run.
- `assertEq` compares what its two values print. So it is proved when the two
  are the same value: `assertEq(x, x)` holds for a `Float` that is NaN, though
  `x == x` does not, and `-0.0` is not `0.0`. The two must be of one type.
  Functions, values from Go, a `UInt` beside a negative number, an `Int` beside
  a `UInt` literal and the literal `-0.0` are not read.
- A property with no assertion, or none that any input reaches as far as z3 can
  show, is `unknown`: nothing was shown of anything. Where z3 cannot tell whether
  one is reached, the property stays `proved`: no input fails it all the same.
- A property is `skipped`, with the reason, when it does what is not read: an
  assertion anywhere but as a statement (in a function literal, say),
  `assertViolates`, `print`, a call of an `effect fn` or of another function the
  test runner runs, or a construct or parameter type that a function is
  skipped for (a list of Floats, a `Dynamic`). `seed(...)` adds nothing to a
  proof and is left out.
- Constant `Float` arithmetic, such as `-1.0 * 0.0`, is not read: the property
  is `skipped`.
- What a property asserts of a `fold`, a `map` or a `filter` is shown by [the
  same induction](#induction-over-a-list) as an `ensures` is, with the same
  limits. One that would need another induction, over a recursive type say, is
  not proved.
- A proved property is still run by `whisker test`.

`whisker export lean` writes a property as a theorem too, for what z3 does not
prove, and `prove` and `prove -check` treat it as they treat the theorem of an
`ensures`. `check` still asks z3 too, and fails on a property z3 does not prove,
whatever Lean took; `prove -check` alone gates one that only Lean proves.

```lean
-- propNext: for every x, no assertion fails and nothing stops the run.
theorem propNext_holds (x : Int) (x_range : -2 ^ 63 ≤ x ∧ x < 2 ^ 63) : ((if x < 10 then (...) else (pure ())) : Except Whisker.Defect Unit) = .ok () := by sorry
```

- The statement is the run: each parameter is universally quantified over the
  values the program can give it, and the body is a term of `Except
  Whisker.Defect Unit` in which an assertion that does not hold gives `.error
  .panic`, on the path the run takes to it, and a division, an overflow or an
  index give their defect as in a function. The theorem says the term is `.ok
  ()`, so it can be proved only when no input fails the property. A property is
  not written as a definition.
- `assertEq` is written as `==`, which asks for one value on both sides. A run
  compares what the two print, so it also passes on two values that print alike
  (`["a, b"]` and `["a", "b"]`): the theorem of such a property cannot be proved.
- A function with a contract that the property calls itself has its `requires`
  and `ensures` written out around the call, and each is checked as a run
  checks it.
- A property is left out, as `skipped: propName (reason)`, when the model would
  not do what the run does: it uses or reaches a `Float`; it
  reaches a function with a contract through another function, or hands one over
  as a value (a definition in Lean does not check the `ensures` of what it
  calls); it binds a name that such a contract calls a function by; `assertEq`
  compares values that are not of one type; a `match` stands
  as a statement; its program imports Go; or it does what no function is written
  for (`print`, another builtin not written yet, `assertViolates`).
- `export lean foo.wsk` writes the properties `foo.wsk` holds. `export lean
  foo_test.wsk`, when the test file holds a property or names what `foo.wsk`
  declares, and `foo.wsk` is beside it, reads the two as one, as `verify` does, and writes the properties of both and
  the contracts of the test file's own functions: the contracts of `foo.wsk` are
  the theorems of `foo.wsk`'s export. The proof file of `foo_test.wsk` is
  `foo_test.lean`. Two files that import Go are not joined.
- `prove` does not look for a counterexample to a property, nor to anything of a
  test file it reads with the file it tests: those theorems are left to the AI
  and Lean.

The properties of `foo_test.wsk` are read together with `foo.wsk`, as `whisker
test` reads them, when the test file is among the files: with no files, a
directory or `./...` it is. A test file named on the command line is read with
`foo.wsk`, whose own contracts are then taken as proved only when they are.
`whisker verify foo.wsk` reads that file alone, as `whisker test foo.wsk` does.
Under `-strict`, so in `whisker check`, a property that is not proved fails,
`unknown` and `skipped` too.

#### Guard

`whisker guard -since <rev> [files]` compares the declarations of each file with the ones it had at a git revision, and reports each one that was loosened: a `requires` or `ensures` clause removed or changed, a `requires` added to a function that had a contract (`main.wsk: clamp: requires added: x > 5`), [what a promise rests on](#what-a-promise-rests-on) changed, a pure `fn` made `effect fn`, a function with a contract removed, a [property](#property-tests) removed, its parameters or an assertion of it changed (with the conditions and bindings that lead to the assertion; its message is not compared), an `import go` added, a [model of a Go interface](#a-model-of-a-go-interface) added, removed or changed (another state type or method line, or a changed function, top-level binding or type that its state or its functions use, directly or through others, in a body, a contract or a type, whatever the new one asks: `main.wsk: model counter.Counter: tallyAdd changed, which proofs rest on`; a file and its test file (`foo_test.wsk` beside `foo.wsk`) are read together, each as it was at the revision, whichever of the two is compared, and either one that does not parse makes `guard` fail), or an [invariant of a Go loop](#an-invariant-of-a-go-loop) removed or changed (`main.wsk: invariant lib.sum at "lib/lib.go:5" changed: s >= 0 && i <= len(xs), now s >= 0`; one that moved with its loop to another line is one removed). A [requirement ID](#requirement-ids) changed, added or taken off a clause that is otherwise the same is printed as information. A changed contract, a `requires` added included, that z3 proves no looser (the new `requires` is implied by the old, and the old `requires` with the new `ensures` implies the old `ensures`, over the same parameters and result) is printed as `contract tightened` information and does not make it exit 1; when that cannot be proved or the clauses are not translated, or z3 is missing, the change is reported as before. In a file with `import go`, the old contract is checked with the Go of the revision and the new one with the Go as it is, which `guard` then reads, fetching and compiling the packages as `check` does without running them; where either cannot be read, and where a clause names a Go package or a value the contract is about is of a Go type or is read differently on the two sides (a Go alias made `int` of `uint`), the change is reported as before. A function with a contract that is gone is reported as `removed, it had a contract`, unless exactly one new function in the file has the same parameters (names and types), result and `effect` marker and a contract with the same clauses or proved no looser: that is printed as `renamed to` information, and as a loosening when its contract is looser. The [clauses of a type](#clauses-of-a-type) are compared too, by the same words: `main.wsk: Range: requires removed or changed: lo <= hi`. No solver is asked about them, so every rewritten clause is reported, one that names a renamed field too, and a clause added is reported only where a function with a contract, or a property, takes a value of the type. A clause is also gone when the type became a sum type, a new type or an alias. A type with a clause that is gone is reported as `removed, it had a contract`, unless exactly one new struct has the same type parameters and fields (names and types, in order), which is read as a rename in the same way. Where the Go of the file's module changed since the revision (a `.go` file, `go.mod` or `go.sum` under the directory of its `go.mod`), `guard` also reads the revision's tree with the same reader, and reports each Go function or method that the file's proofs read as pure then and that is no longer pure now, with why, and each that depends now on a Go package it did not then, through what it or a function it calls uses (a constant of another package is read as its value, and is not counted), which is reviewed as an `import go` added: `main.wsk: Go calc.Double, which the proofs read, was pure at HEAD~1 and is not now: …` and `… depends on the Go package "strings" now, and did not at HEAD~1 (as a Go import added)`. A Go change that keeps the function pure is left to `verify`, which proves the theorems again against the Go as it is, unless a contract uses the function (see [What a promise rests on](#what-a-promise-rests-on)). Where the Go cannot be read at the revision or now (a `go.mod` removed since, say), that is no comparison, and `guard` fails. A file that still has a contract, whose [proof file](#the-proof-file) (`foo.lean` beside `foo.wsk`) was there at the revision and is gone now, is reported as a loosening, since `check` no longer checks its Lean proofs: `foo.wsk: proof file foo.lean removed, and the file still has contracts: check no longer checks their Lean proofs`. It exits 1 when it reports anything else. `whisker check [-since <rev>] [-steps n] [-timeout d] [-no-try] [-no-lean] [-allow-empty] [files]` runs `verify -strict` (with `-no-try` when it is given), when `-since` is given `guard` on the same files, and `prove -check foo.lean foo.wsk` for each file `foo.wsk` that has a proof file `foo.lean` beside it, and exits 1 if one of them refuses. When all pass, the last line is `All checks passed`; when `verify` named contracts that are checked only when they run, it says so and how many: `All checks passed, but 1 contract is not proved: it is checked only when it runs (named above)`. The proof file is found by its place, with no flag, so it cannot be left out by forgetting one; a file with no proof file has no Lean step. That step needs Lean as `prove` does: with a proof file and no `lean` on the `PATH`, `check` fails and says Lean is needed, unless `-no-lean` is given, which skips the Lean proofs and says so on stdout (`skipped: the Lean proofs of foo.wsk in foo.lean (-no-lean)`). With `-since`, before Lean runs, each theorem of the file that reads a definition whose Lean is not what the export wrote at the revision, directly or through the definitions it reads, is named on stdout: `foo.lean: clamp_ensures_1 reads Go lib.Clamp, which changed since HEAD~1`, or `reads next` for a Whisker function. The Lean of a Go function includes that of its loops, which the export writes as definitions of their own (`lib.Printable.loop1` for `lib.Printable`): a change to a loop alone names the function. That is for a person to know, and not a failure: Lean checks the proofs against the definitions as they are, and refuses one that no longer holds. A directory, or a pattern such as `./...`, also names the `.wsk` files it had at the revision: what one that is gone declared is reported as removed, or as `moved to` another file that is verified too (see [What is guarded](#importing-another-file)). With no file arguments, `check` verifies `./...` as `verify` does, and `guard` compares the `.wsk` files changed since the revision, and those that import Go of a module whose Go changed (`main.wsk: compared because the Go of its module changed since HEAD~1 (calc/calc.go)`), and those whose proof file changed, so a commit that changes only the Go a theorem reads is guarded and proved again, by z3 and by Lean. With no files at all it exits 1 and says `No .wsk files found` once; `-allow-empty` makes that a pass, with a note on stdout, unless `-since` is given and a file that is gone had a contract. It is the one command to put in CI or an agent hook. The [guardrails guide](guardrails.md) describes what a person reviews with them and what they do not catch yet.

##### What a promise rests on

A clause that reads the same can promise less: `ensures small(result)` does once
`small` answers `true` more often. So `guard` also compares what each promise
that is kept uses, and reports every change to it, since it cannot tell a weaker
one from another. A promise here is the contract of a function (an `effect fn`
too), the clauses of a type, an invariant of a Go loop, or a property.

| What changed | Reported as |
|---|---|
| a function, a top-level binding or a type that a clause uses, directly or through others | `main.wsk: small changed, which is used by the contract of clamp` |
| a name of the language that a clause uses (a builtin, `true`), when the program declares it now | `main.wsk: len changed, which is used by the contract of f` |
| a name a clause uses that was a parameter or a field and is not now, or the other way round | `main.wsk: f: limit is no longer a parameter, which its contract is about` |
| a pure Go function of the module that a clause calls, or one it calls or a constant or a package variable it reads; a Go constant or sentinel error that a clause names; a Go function of any module that is [only run](#go-that-is-only-run) and that a clause calls, or a function, a package variable, a constant or a type of a module that it reaches | `main.wsk: Go calc.Small changed since HEAD, which is used by the contract of clamp` |
| the order or the type of the parameters, the type parameters, or the type of the result, of a function with a contract | `main.wsk: f: parameters reordered: x, y, now y, x, which its contract is about` |
| the type of a parameter, of the result, or of a field a clause names, or a type inside one: a variant or a field removed (`==` no longer compares it), a field of another type | `main.wsk: Kind changed, which is used by the contract of width` |
| a `requires` added to the type of a parameter, or to a type inside it | `main.wsk: Range: requires added: lo <= hi, which may leave fewer inputs to the contract of width` |

A function declared inside another can use the names around it, so what each name
its contract uses is, where the function is declared, is compared: a change to it
is reported, and so is the function moved to where the name is another.

A comment, the layout, a requirement ID, a parameter that no clause names, and a
field or a variant added to a type are not reported (a field added can make a
clause with `!=` promise less, and a variant added one that has a `_` arm for it). A type that has another name and says the same is
the same type, when only one new type does. Nor is the body of a function itself
when its own contract calls it. A property is about the code it tests, whose
body is free to change, so of what a property uses only the functions, bindings
and types its test file declares are compared, and a `requires` added to a type
of its parameters; for a property declared in the file it tests, only the latter.

### Returning a Value

A function has no return statement. It gives the value of the last expression of its body, and a lambda block, an `if` branch and a block `match` arm are each worth their last expression the same way. A function with a result type (other than `Unit`) returns that expression; a function with no result type, or `Unit`, returns nothing.

An early exit is written by giving each path its value: `if c { a } else { rest }`, or a `match`, or `?` (see [Try](#try)); `f()?` passes on a failure of `f` and gives its value otherwise.

`return` was the return statement and has been removed. The word stays reserved: writing it is a compile error from the parser that says what to write instead (`return was removed: a function gives the value of the last expression of its body; ...`). `whisker fmt` still reads old sources and rewrites the returns that can go without copying code: a `return` that ends a body, one in each branch of a final `if`/`else` or `match`, an early exit at any depth (it becomes an `else`), an else-if chain, and a bare `return` in a function that gives nothing. In a lambda it rewrites only a final `return`, or branches whose values are all literals of one kind, because a lambda declares no type and its branches must agree. A `return` whose removal would need the rest of a block copied into more than one branch, such as `if a { if b { return 1 } } return 2`, is left as written, and the compiler refuses it; rewrite those by hand.

A function whose result is a `Result[T, E]` or an `Option[T]` ends in `Ok(v)` or `Err(e)` (or `Some(v)` or `None`).

### If Expression

```ebnf
IfExpr = "if" Expr Block [ "else" ( IfExpr | Block ) ] .
```

`if` is an expression. Where a value is wanted (a binding, an argument, an
operand, a lambda body, a `match` arm, a returned value) it is the value of the
branch taken, and a branch is a block worth its last expression. Both branches
are then needed.

The condition is written without parentheses and must be a `Bool`: `if 5 { … }`
is refused with `Condition must be Bool, got Int`. A condition whose type is
known only at run time is checked then, and is a defect if it is not a `Bool`
(see [Truthiness](#truthiness)).

```whisker
size := if n > 10 { "big" } else { "small" }

fn classify(n Int) String {
  if n % 15 == 0 { "FizzBuzz" }
  else if n % 3 == 0 { "Fizz" }
  else if n % 5 == 0 { "Buzz" }
  else { toString(n) }
}
```

The type of the expression is the type the two branches share; branches of
different types are refused with `Branches of the if have inconsistent types`.
A branch that gives a `Result` and one that gives a plain value are two types,
so the branches disagree: write `Ok(v)` in the second.

An `if` with no `else` has no value. Its type is `Unit`, so its branch must give
nothing too: `x := if c { 1 }` is refused with `if without else has no value;
add an else branch`. An `if` that starts a statement is run for what it does,
and needs no `else`.

```whisker
n := 9
if n % 15 == 0 {
  print("FizzBuzz")
} else if n % 3 == 0 {
  print("Fizz")
} else {
  print(n)
}
// Fizz
```

Give each branch its value as its last expression. A `?` is allowed there (see [Try](#try)): it passes its failure on
as the value of the whole `if`, and the rest of that branch runs only when there
is none. An `if` at the end of a function body is the value of the function when each branch ends in an expression.

A self call that is the last expression of a function body, or of a branch of
an `if` that ends the body, is a tail call and runs in constant stack.

### Import Statement

```ebnf
ImportStmt = "import" [ "go" ] [ identifier ] string_lit newline .
```

`import "money"` brings in another file of the program, `money.wsk`, and
`import go "github.com/x/y"` a Go package. A name before the path renames what is
imported: `import m "money"`, `import go yml "gopkg.in/yaml.v3"`. Whisker has no
packages of its own, so an `import` without `go` that finds no file is an error;
for a few names of Go's packages, such as `import "file"`, it says what to write
instead (`import go "os"`), and the
[standard library reference](stdlib.md#imports-whisker-refuses) lists them.

#### Importing another file

A program can be written in several files. `money.wsk`:

```whisker
type Price struct { amount Int }

rate := 10

fn addTax(n Int) Int
  requires n >= 0
  ensures result >= n
{
  n + n * rate / 100
}
```

and `order.wsk` beside it, which `whisker run order.wsk` runs:

```text
import "money"

fn total(price Int, count Int) Int
  requires price >= 0
  requires count >= 0
{
  money.addTax(price * count)
}

print(total(500, 3))         // 1650
print(money.Price(3))        // Price{amount: 3}
```

**Names.** What the imported file declares at its top level, a function, a
binding, a type or a constructor, is written after the name of the import and a
dot, with its own capitals: `money.addTax`, `money.rate`, `money.Price` as a type
and as a constructor, `money.Paid(on)` in a pattern. Every declaration of the top
level can be reached. Two files can declare the same name, and a name a file gives
that of a builtin takes the builtin's place in that file alone. What the
imported file imports is not passed on: a program that wants it imports it too.

**The path** is that of the file from the one that imports it, without its
extension: `import "billing/tax"` is `billing/tax.wsk`, and `import "../money"` the
file above. The parts are written with `/` on every system, and the capitals are
those of the file, on macOS and Windows too. The import is called by the last part
of the path; where that is no name a program can write (`"order-rules"`), a name
before the path gives it one: `import rules "order-rules"`.

**The top level** of an imported file only declares. A statement there, such as
a `print`, and a binding whose value has a side effect are errors, found as they
are in a pure function: to import a file only declares. What is bound at the top level of a file is bound
before the files that import it run.

**What is read** is decided by the imports alone, and never by the other files
named on a command line. A file that two files import is read once, and its types
are one type. These are errors:

- files that import each other in a circle; the error names the files in it
- a file imported twice from one file, or two imports of one name
- an import with the name of something the file declares
- a test file (`money_test.wsk`), which is run with the file it tests, and an
  import of `money.wsk` from it, which uses the names of `money.wsk` as they are
- a file under another `go.mod` than the file that imports it

`run`, `build`, `transpile`, `test`, `fmt` and `lint` take a file that imports
others, and so do `verify`, `check`, `guard`, `prove` and `export`; `fmt` and
`lint` read the files they are given, and not those imported. The playground has
one file, and takes none that imports another.

**What is proved.** `verify` and `check` verify, with each file they are given,
every file it imports, directly or through others, and fail when one of those
does: `whisker check order.wsk` proves the contracts of `money.wsk` too. Each file
is reported once. A proof in `order.wsk` that rests on the contract of
`money.addTax` stands only if that contract is proved, as in one file. What is
said of a file is the same whichever files are named with it, and in whatever
order, since what a file is proved with is what it imports and nothing else.
The clauses of a generic type are proved at the types it is used at, so a file
that declares one with `requires` clauses holds a function that makes a value of
it: with none, the type is skipped with its file, which `check` refuses, whoever
imports it.

**In Lean.** `export lean order.wsk` writes the definitions of the imported
functions that `order.wsk` reaches too, `money.addTax` as `money'addTax` (a program cannot
write a `'`, so no other name is that one), and the theorems of `order.wsk`
alone: those of `money.wsk` are in its own export, and its proofs in
`money.lean`. `prove` compares the definitions of all of them with what runs, and
names the contracts a theorem rests on that another file proves: `note:
total_ensures_1 rests on the ensures of money.addTax, which this does not prove:
whisker prove money.wsk does`. `check order.wsk` checks `money.lean` as well as
`order.lean`.

**In Go.** `export go order.wsk` writes one package. It exports the functions of
`order.wsk`, and holds those of the files imported unexported. A type of an
imported file that an exported function takes or gives has the path of the file
before its own: `Price` of `import "money"` is `MoneyPrice`, and of `import
"billing/money"` it is `BillingMoneyPrice`, whatever name it is imported by. Of
two files that would give the same name, as `subMoney` and `sub/money`, one has
a number after it: `SubMoney2Price`.

**What is guarded.** `guard` compares, with each file it is given, those it
imports or imported. What a contract uses of another file is followed there:
`order.wsk: money.rate changed, which is used by the contract of total`. A
function, a type or a property that is gone from one file and is new in exactly
one other of the files compared has moved, with whatever it uses that moved with
it: `order.wsk: total: moved to billing.wsk` is information, and a contract that
changed on the way is reported as it is in one file. The file it moved to has to
be imported or named, so that it is verified too; otherwise the contract is
reported as removed. So it is when it moved under another `go.mod`, whose Go is
another, and a property that moved out of a test file, where `test` no longer
runs it. A function whose file had a [proof file](#the-proof-file) takes it along:
one that moved to a file with none is reported. An import that is gone, or that is
outside the repository, makes `guard` fail, since it cannot be compared.

#### Importing a Go package

With `go`, the string is a Go import path, and any Go package can be named.
Nothing has to be written for it first: the call is made through a bridge,
which reads what Whisker has a shape for and holds what it has not.

```whisker
import go "strings"
import go u "net/url"

print(strings.toUpper("whisker"))       // WHISKER

parsed := u.parse("https://example.com/a/b")?
print(parsed.host)                       // example.com
```

**Names.** The package is called by the last element of its path — `url` for
`"net/url"` — except that a major-version element belongs to the module, so
`"github.com/x/y/v2"` is `y`. When that leaves a name a program cannot write,
such as one that is a reserved word or holds a `-`, a name before the path
gives it one. Go names are spelled the way Whisker writes names:
`strings.toUpper` is `strings.ToUpper`, and `sts.newFromConfig` is
`sts.NewFromConfig`. An initialism is lowercase with the rest of its word:
`time.rfc3339` is `time.RFC3339`, `json.htmlEscape` is `json.HTMLEscape`,
`url.parseRequestURI` is `url.ParseRequestURI`. The compiler reads the exported
names of the package when it builds and matches what is written against them
without regard to case; an exact spelling is preferred, so a package with both
`Foo` and `FOO` gives `Foo` for `foo`. A name that matches several names
differing only in case is a compile error listing them, and one that matches
none is a compile error naming the package. Go's own capitalised spelling is a
compile error that names the lowercase one. A Go method `String()` is written
`.string()`. The playground reads only the packages built into it (see below).

**Types.** The compiler reads the types of the Go packages a program imports,
and a call of a Go function or method is checked against them: the number of
arguments, the type of each, and where `_` may stand. What the call answers has
the type Go gives it, so `strings.toUpper(5)` is a compile error (`Argument 1:
expected String but got Int`) and `strings.repeat("a")` is one too
(`strings.repeat expects 2 arguments but got 1`), rather than a defect when the
program runs. A Go type maps to a Whisker type like this:

| Go | Whisker |
|----|---------|
| `int`, `int8` … `int64`, `uint8`, `uint16`, `uint32` | `Int` |
| `rune` (and an untyped rune constant) | `Rune` |
| `uint`, `uint64`, `uintptr` | `UInt` |
| `float32`, `float64` | `Float` |
| `string`, `[]byte` | `String` |
| `bool` | `Bool` |
| `[]T`, `[N]T` (but not a byte slice) | `List[T]` |
| `map[string]T` | `Dict[T]` |
| `any`, `interface{}` | `Dynamic` |
| a trailing `error` | `Result[…, error]`, the Go error read as its message (see [Errors held from Go](#errors-held-from-go)) |
| a sentinel error of your module (`var ErrX = errors.New("…")`, or another name of one of the standard library) | `error`, the sentinel, read as its message |
| several results | a tuple |
| a struct, a pointer to one, an interface with methods | the Go type, written `pkg.Type` |

A Go `rune` is a `Rune`, not an `Int`. A typed `int32` is still an `Int`, because
Go itself does not tell the two apart at run time: what makes a Go value a
`Rune` is the type Go declares for it, which the compiler reads.

A value of a Go type that is held whole, a struct read as a record or a
handle such as a `regexp.Regexp`, has no `==` or `!=`, and neither has a list
or a tuple that holds one: comparing them is a compile error, `Cannot compare
lib.S and lib.S: a Go struct or handle, or a value that holds one, cannot be
compared with == or !=`, since the program would stop there. Compare its fields,
or what its methods give. A Go type read as a number or text (`time.Duration`)
is compared as that.

A pointer and a value of a type are the same type. A named type whose underlying
type is one of the first rows is read as that: `time.Duration` is an `Int`,
`url.Values` a `Dict[List[String]]`, and `time.Time` a `String`. What the table does
not cover — a generic function or type, a channel, a function value, a map keyed
by anything but text — is a `Dynamic`, and is called as it always was, checked when
the program runs.

- Several results from a Go function are a tuple, `(a, b)`, not a list. A tuple
  goes where Go wants a slice, an array or an `any`, its elements converted to
  the element type.
- A Go array is a `List`. Only a byte slice is a `String`.
- Go's `rune` is a `Rune`, so an `Int` does not go where Go wants a rune, and a
  rune from Go is not an `Int`. Write `unicode.isUpper('A')`, or make the `Rune`
  from a number with `intToRune(n)` and match the `Option`. To calculate with a
  rune from Go, take its code point with `runeToInt(c)`. `utf8.decodeRuneInString`
  answers a `(Rune, Int)`, and a `[]rune` is a `List[Rune]`. A Go rune that is not
  a code point (negative, a surrogate, or past `0x10FFFF`) is carried as it is:
  `runeToInt(c)` gives it, and as text it is `U+FFFD`. This holds for a result
  of a function, a method (also through a method value), a field, a pipe into a
  Go function, a `[]rune`, a `map[string]rune` and a named type over `rune`.
  No Whisker function can be handed to Go at all (`cannot read a Func as a
  func(int32) int32`), so there is no callback that takes a `rune`.
  Known limit: a Go rune is made a `Rune` where the checker knows its type. Where
  the type is not known, as the parameter of a lambda with no annotation
  (`fn(rd) { rd.readRune() }`), it arrives as an `Int`; give the parameter a type
  (`fn(rd strings.Reader) { ... }`) and it is a `Rune`. The playground, which has
  no Go signatures, reads a rune by a table of the standard library and may
  answer a `Rune` where the compiled program answers an `Int` in that case, and
  does not check a variadic parameter for a rune.
- A parameter of Go's `uint`, `uint64` or `uintptr` takes a `UInt` and nothing
  else: an `Int` there is a compile error, so `strconv.formatUint(5, 10)` is
  written `strconv.formatUint(5u, 10)`. A parameter of `uint8` … `uint32` takes an
  `Int`. A `Float` parameter takes an `Int` or a `Float`, and not a `UInt`: write
  `toFloat(x)`.
- A `Dict` goes where Go wants a struct, as it did, and `()` goes where Go has a
  nil (a pointer, an interface, a slice, a map). A value of a Go struct does not
  go where a `Dict` is wanted: that is a compile error.
- A type of an imported package is written `pkg.Type`, anywhere a type may be
  written: `fn hostOf(x u.URL) String { x.host }`, with `u` the name the package
  goes by. `url.URL` stands for `*url.URL` as well.
- A named type that is read as a number or text keeps its Go type through
  arithmetic, as it does in Go, so its methods are still there: `time.second * 90`
  is a `time.Duration`, and `(time.second * 90).string()` is `1m30s`. Whisker has
  no untyped constants, so a plain number takes the place of Go's: `90 * time.second`
  and `time.second + n` are a `time.Duration` too, and so is `-time.second`. Two
  different named types do not meet, as in Go: `time.second + time.january` is a
  compile error (`Cannot add time.Duration and time.Month`). A comparison is a
  `Bool`, as it was. A Go number is still a number where one is wanted, so
  `n Int := time.second / time.millisecond` is `1000`, and it prints as the number
  (`print(time.second * 90)` shows `90000000000`). The same holds for a type read
  as a `UInt`, a `Float` or a `String`; a result that does not fit the type (an
  `os.FileMode` past 32 bits) is a defect, as an overflow is for an `Int`.
- A Go type is converted to by writing it as a call, `time.Duration(5)`, as in Go,
  and the result has the type's methods: `time.Duration(90000000000).string()` is
  `1m30s`, `time.Month(3).string()` is `March`. The type is written as Go spells
  it, with its capital (a capital is a
  type everywhere in Whisker); the lowercase spelling every function has is a
  compile error that says to write `time.Duration(5)`. Only a type that is read as
  a number, text, a `List` or a `Dict` can be converted to, and the argument has to
  be what it is read as: `time.Duration(1.5)` and `time.Duration("x")` are compile
  errors, a `UInt`-based type takes a `UInt`, and another Go type with the same
  representation goes (`time.Month(time.second)`). A struct has nothing it is read
  as, so `url.URL(x)` is a compile error (`url.URL is a Go type, not a value, so
  it cannot be used as one`). A type narrower than an `Int` is held to its range:
  `os.FileMode(-1)` is a defect, not a wrapped number. The playground converts to
  the types of the packages it has (`time.Duration`, `time.Month`, and so on).
- A member of a Go value is typed too. A field has the type Go gives it; a method
  is checked like a function, and a method that has no result of its own answers
  its receiver. A member that is read rather than called is a function of the
  method's signature (`f := p.hostname` is an `fn() String`).
- A call that can fail answers a `Result`, and a method is no different:
  `p.unmarshalBinary(text)` as a statement of its own is a compile error (`this
  Result[url.URL, error] is never used`), as it is for any other value dropped.
  Take it apart with `?` or `match`, or discard it on purpose with `_ := …`.

If the types of a package cannot be read (no Go toolchain, a package that will not
load), its calls are left to be answered when the program runs, and the error comes
from `go build`.

**Results.** What comes back is read if Whisker has a shape for it and held if
not. A record is a value of its Go type, which the program reads with a dot,
under the names a Whisker program writes — `p.host`, and Go's own spelling
`resp.StatusCode` for `resp.statusCode`. It is not indexed: `p["host"]` is a
compile error that says to write `p.host`, since the type is known and two ways
of reading a field would be one too many. (A `Dynamic` — what
`json.unmarshal(text, _)` gives back — is a `Dict`, and is read by key as ever.)
A method the name spells exactly is the method even when a field has the same
name in lower case. A `time.Time` becomes its text; a trailing `error` becomes the
`Err` of a `Result[T, error]` that holds the Go error, read as its text. A client, a connection, a handle — anything with methods and
nothing to read — is held whole, and the next call is made on it:

```whisker
import go "regexp"

re := regexp.mustCompile("[0-9]+")
print(re.findString("abc 123 def"))     // 123
```

A value held whole is shown as its type and what tells it from another of that
type, so that `toString(a) == toString(b)` is not true of any two. The text is
made each time it is asked for, of what the value is then:

- A struct whose `String` method is [shown to have no side
  effects](#go-that-is-only-run) is shown as what that says,
  `<decimal.Decimal 1.5>`, be it a method of the type or of a pointer to it, where
  the pointer is held. Here the method may also read a package variable of
  numbers or texts, a map apart, that a function of its package changes: a pure
  function cannot change one, but once an effect of the program has, the text may
  differ. A value with a map, a lock, an atomic or a channel is not shown so. The
  type has to be one that the Go the program names gives, in its result or in
  what the methods and fields of that give.
- Any other value is shown with a digest of what it holds, `<lib.Loud #` and 16
  digits: of its fields, those not exported too, and what they lead to. None of its
  methods is run, and what the fields hold is not shown, since it may be a
  password. Two that hold the same are shown alike, on every run and system.
- A value that another part of the program may be changing is shown as its type
  alone, `<*http.Client>`, so two of them read the same though they differ: one
  with a map, a lock, an atomic or a channel anywhere in it. So is a function.

The digest leaves out what a function or an address is, what a pointer of package
`unsafe` leads to (a text in a `slog.Value` is known by its length and first byte),
and what lies past the first megabyte. It hides a secret only as well as the secret
is hard to guess: whoever has the text of a value that holds a short password can
try passwords until one gives the same digest. What is after the type is for telling
values apart, not for a program to read: a new version of the library may change
it. Call a method where its text is wanted.

What is read also remembers what it was read out of, so it can still be called
on and handed to the next call as itself:

```whisker
import go u "net/url"
import go "time"

p := u.parse("https://example.com/a/b?x=1")?
print(p.host)                            // example.com
print(p.hostname())                      // example.com

d := time.parseDuration("90m")?
print(d)                                 // 5400000000000
print(d.minutes())                       // 90
```

A method is found by the spelling Go gives it, or by one differing only in its
capitals when that names exactly one method. A method that wants a pointer can
be called on a record held by value: it is called on a copy. A dict the program
wrote itself remembers nothing, and is built into the Go record a call asks for.

What was read is a reading, taken when it was taken. A Whisker value cannot be
changed once made, and the Go value behind it can be, by a call or a method;
after such a call the two say different things. A method with nothing of its
own to return gives back a fresh reading of what it was called on, so the
change has somewhere to show; the checker knows it, and types the call as the
receiver's type:

```whisker
import go u "net/url"

q := u.parseQuery("x=1&y=2")?
print(q.set("z", "9"))                   // {x: [1], y: [2], z: [9]}
print(q)                                 // {x: [1], y: [2]}
```

A method with nothing to say is not the same as one whose answer is nothing: a
search that found nothing answers `()`, and a method that failed answers with
an error.

Go has a nil and Whisker does not. What Go gives back as nothing (a function
with no result, a nil pointer, interface, slice or map) arrives as the unit
value `()`, but a nil slice of bytes (a `[]byte`, or a type declared as one),
which is a `String` and arrives as `""`. A `[]byte` that arrived so and is
given back to Go is an empty one, not nil. A `List`, a `Dict` or a Go value may
be compared with `()` for that (`xs == ()`), the one comparison between
different types that is allowed; a value of any other type is never `()`, so
asking is a compile error, and a `Dynamic` is asked `== ()` or settled first.
JSON is read the same way: a `null` is `()`, and `()` is written as `null`.

A Go `uint`, `uint64` or `uintptr` is a `UInt`, whatever its value, so a hash from
`hash/fnv` or `strconv.parseUint` is a number like any other
(`18446744073709551615u`) and is calculated with (`h.sum64() % 1024u`). A smaller
Go integer is read as an `Int`, and an `Int` given to a Go parameter of a narrower
unsigned type (`uint8` … `uint32`) is checked against its range: one that does not
fit is a defect, not a wrapped number. A Go constant past the largest `Int`, such as
`math.MaxUint64`, is a `UInt` when it fits 64 unsigned bits (`math.maxUint64 % 1024u`), and refused (`does not fit in an Int`) when it fits neither.

Some things are held where they would otherwise be read wrongly: a
record with no field to read and methods to call; a record met again while it is being read, and anything more than 64
levels down. A pointer to a plain number or text
(`*int`, `*string`, a named kind such as `*time.Duration`) is a value of its own,
not the number or text it points at: it is typed `*Int`, `*UInt`, `*Float`,
`*String` or `*Bool`, is held as the pointer, and shows as its Go type and a digest
of what it points at now, `<*int #4ef287e9ee41185a>`. A nil one is
`()`, so `p == ()` asks. `p.deref()` reads what it points at now, every time, as
the type it points at (`Int`, `UInt`, `Float`, `String` or `Bool`); on a nil `p`
it is a defect. `p + 1` and an `Int` binding given `p`
are compile errors that point at `.deref()`. Two pointers are compared only with
`()`: `p == q` is a compile error that names `.deref()`, because the address of a
pointer is not a value. A Go parameter of type `*T` takes a
pointer, `()` or a value of `T`; the Go type pointed at has to match, so a `*Int`
from `flag.int` is not a `*int64`. A pointer type cannot be written (`fn f(p *Int)`
is a parse error); a `Dynamic` parameter takes a pointer, and a Go parameter of
type `any` receives the pointer itself (`fmt.sprintf("%v", p)` prints an address).
`json.marshal` writes what the pointer points at only because Go's `encoding/json`
does so for a pointer. `flag.int` is used by
keeping what it gave, calling `flag.parse()`, then `n.deref()`.

A program written before the dot was the one way to read a field can be moved by
`whisker fmt`, which writes `v["field"]` as `v.field` wherever the
checker knows `v` is a Go struct. The index is matched against the field by the
name the program reads it under, and the dot is spelled the Whisker way
(`rawQuery`). A chain is rewritten whole:
`r["url"]["host"]` becomes `r.url.host`. A `Dict`, a `url.Values` and a `Dynamic` are
indexed by key and are left as they are, as is every index that is not a string
literal. `fmt` needs the Go packages' types to tell which is which, so a program
with no `import go` is never touched, and when the packages cannot be read (no
Go toolchain, a package that will not load) nothing is rewritten. It reads them with
the Go toolchain but never goes out to the network: the Go commands it runs have
`GOPROXY=off` and `GOTOOLCHAIN=local`, and `-mod=mod` added to `GOFLAGS`, so a module
that is not in the Go module cache is a package that cannot be read (a build puts it
there), and the toolchain's own messages are not shown. Other type errors in the
program do not stop it. Formatting the result again changes nothing. `fmt -w` writes
through a temporary file and a rename, so a failed write leaves the original, keeps its
permissions, follows a symbolic link to the file it points to, and does not write a
file whose formatted text is the same.

**Arguments.** A function taking an empty interface — `fmt.sprintf`,
`json.marshal` — gets the plain Go value behind the Whisker one: what was read
out of Go arrives as the Go value it was, and what the program wrote itself
arrives as a plain one, a list or a tuple as a slice and a dict as a map. A
tuple can also be passed where Go wants a slice or an array, its elements
converted to the element type. A list of ints read from a Go `[]byte`, arrives
as a `[]byte`; any other list of ints arrives as a slice of `int64`. A function that takes a context is
given one that lasts thirty seconds from the call.

```whisker
import go "fmt"
import go j "encoding/json"

print(fmt.sprintf("%s has %d", "whisker", 4))     // whisker has 4
print(toString(j.marshal({"name": "whisker"})))     // {"name":"whisker"}
```

**Versions and side effects.** A path that names a version with `@` reads that
one: `import go "github.com/aws/aws-sdk-go-v2/aws/arn@v1.32.0"`. With no `@`, a
`.wsk` file under a `go.mod` (the first found going up from its directory) that
requires the module of the package, directly or as `// indirect`, or replaces
it, reads what that `go.mod` gives: the version it requires, or the module or
directory it replaces it with, whether or not the program imports a package of
the `go.mod`'s own module. All of its requirements, replaces and excludes are
then taken, and its `go.sum`, so that Go settles on the versions it does for
the module; an `@` version of another import can still move them, as `go get`
does. A build holds one version of a module, so when something else it reads
requires another version than an `@` names, the program is refused, naming what
requires it. A requirement of the `go.mod` that cannot be read (a private
module with no access to it, a `replace` to a directory that is not there)
stops the build, even where nothing of the program imports that module, since
leaving it out could change the versions of the others: the error names it.
With no `go.mod`, or with one that says nothing of the module, the version is
the toolchain's choice, the latest release. A `go.mod` that would have to be
read for this and cannot be is an error, which naming a version with `@`
avoids. The whisker source tree's own `go.mod` is not used. What was read is
[said](#go-modules-read).

A package imported and never called is still imported, for what its `init`
does, as Go's `import _` is: `import go "image/png"` registers the format.

**A copy of a library.** With no `go.mod` above a `.wsk` file, an import with no
`@` is read from the published module. When the directory of the file, or one
above it, holds a Go package of the imported one's name (there, or where the
import path puts it below), the published code is likely not what was meant: a
copy of a library with no `go.mod`, say. The import is refused, by `run` and
`build` as by `check`, with the two ways to say which is meant: `go mod init
<path>` there, which reads the files, or a version named with `@`.
Not every copy is caught: one in a directory below the `.wsk` file's, unless
the import path puts it there, or one with a `go.mod` above the file that is
another module's, is passed by, and the published module is read. What was read
is [said](#go-modules-read).

**Your own module.** A `.wsk` file that sits inside a Go module may import that
module's own packages, by their full import path. Given `example.com/app` with a
package `password` and a `main.wsk` beside its `go.mod`, `main.wsk` writes
`import go "example.com/app/password"` and calls `password.double(21)`. The
module is the first `go.mod` found going up from the directory of the `.wsk`
file, so a file in a subdirectory finds the module above it. Its path is read
from the `module` directive, written on one line or as a block (`module (` and
the path on a line of its own before `)`), as Go reads it. It is added to the
build only when the program imports its path or a path below it; for a program
that does not, only its requirements count (see Versions and side effects
above). An imported path
under the module that belongs to another module its `go.mod` requires or
replaces, such as a nested module with `require example.com/app/sub v0.0.0`
and `replace example.com/app/sub => ./sub`, is reached through that module, as
the module's own Go code reaches it. Every other imported path under the module
must be a package of it: a directory of the module that holds Go files, and not
inside a subdirectory with a `go.mod` of its own (another module, which has to
be required and replaced to be imported). The same holds for the packages of
the module that those packages import, their tests included, directly or
through a module the `go.mod` replaces with a local directory. A path that is
not is an error before anything is fetched, saying the package is not in the
module, which package imports it, and where the module is. A package of the
module reached only through a published module, one fetched into the module
cache, is left to the Go toolchain, as `go mod tidy` in the module itself
leaves it. The module's
`internal` packages may be imported too
(`import go "example.com/app/internal/calc"`), as a Go file in the `.wsk`
file's directory may import them: the program is built as a package below that
directory's import path. (When that path cannot be an import path, or lies
inside another module the `go.mod` requires or replaces, as `lib/tool` does
when it has `require example.com/app/lib v1.0.0`, the program is built as a
package at the module's root instead, and may import only the `internal`
packages a Go file there may.) An import that Go would refuse to build, such
as an `internal` package outside the directory's tree, is an error for
`whisker check` as well as for the build. The `replace`
directives of that `go.mod` are used, a relative directory in one taken from the
module's own directory, and so is its `go.sum`; a module that an import names a
version of with `@` is not replaced. The `go.mod` is read by the Go toolchain
only when the program imports that module, or imports with no `@` a path
outside the standard library. Whisker reads the module and
never writes to it: no `go.mod`, `go.sum` or other file appears in it, because
the program is built in a temporary directory. A `go.work` file is not read, and
neither is a `vendor/` directory; point at the modules this one needs with
`replace` in its `go.mod`. When a build that used the module (the program
imports it) fails and a `go.work` exists in the module's directory or above it,
the error says so. The whisker
source tree itself is not treated as a user's module.

`whisker check` and `whisker verify` read the Go packages of a program that has
`import go`, in the same way a build does, so a member a package lacks
(`strings.nosuch("a")`) and an argument of the wrong type are errors for them
too. When the packages cannot be read (no network for a module to fetch, a
package that cannot be found, `go mod tidy` failing, an imported package that
does not compile, even one whose members the program does not use) they do not
go on without them: the command fails and prints why. They fetch modules as a build does (through the module proxy, over the
network) and compile the imported packages. They also build and run the
functions they do not prove, with none of the top level's effects, to try
their contracts (see [Verify](#verify)), and a Go function those call runs as
it does in a build. Running them on a `.wsk` file you do not trust is running
its functions. `-no-try` leaves those runs out, but not the runs that go with
Go: a Go function a proof reads is run to compare it with its model, and a
counterexample through Go is run to confirm it (see [Verify](#verify)), with
or without it. A program with no `import go`, and no function to try, builds
and runs nothing; a proof that rests on Go's Unicode tables still asks the Go
toolchain which version of Unicode it has (`go env GOROOT`), which runs none of
the program's code.

##### Go modules read

A command that reports on a program's Go
(`check`, `verify`, `test`, `guard`, `prove` and `export lean`) says, on its
error stream, each module other than the standard library's that the imports
were read from: the version and what chose it, or the directory, for the
program's own module and for one a `replace` points at a directory. A module
that is only depended on is said too where the version read is not the one the
`go.mod` requires.

```text
Go module example.com/app: this program's own module, read from /home/me/app
Go module github.com/x/y v0.3.1: chosen by Go, as no @version is given
```

Each is said once, and again only if a later file of the same run reads it
otherwise. `guard` also says what it read of the revision it compares with
(`at HEAD: Go module ...`). `run` and `build` say nothing.

A revision that had no `go.mod` above the file is read with none, so a version
that a `go.mod` written since changes is reported. The exception is a copy of a
library: where the program imports a package of the module the `go.mod` names
now, the revision is read with that module line and the replaces by a directory,
and nothing it requires.

##### One version of each package

A file that another imports, and one that a test file tests, is verified on its
own, with the Go that its own imports and `go.mod` give. The program that
imports it has the Go of all its files in one build, which may settle on a
later version of a module: an `@` in one file, or a dependency of another's
import. What is proved must be what is built, so `verify` and `check` compare,
for every package outside the standard library that the file is built from, the
module, version and `replace` it is read from with those of the whole program,
and fail when one differs, naming both, with a line `not proved for main.wsk:
lib.wsk (other Go)` in the report. A file of which nothing is proved, tried or
named is not compared. `export lean` and `prove` refuse such a program too.
Require that version in `go.mod`, or name it with the same `@version` in each
file.

##### Errors held from Go

A Go function whose last result is an `error` gives a `Result[T, error]`. Its
`Err` holds the Go error itself, of the type written `error`, which is read as
its message, `err.Error()`: it goes wherever a `String` goes, so `"failed: " +
e`, `print(e)` and a function that takes a `String` all take it as its text.
What `+` makes of it is a `String`, text with no Go error behind it.
A sentinel error of your module, `pkg.errX` (see [Sentinel errors and what
else is read](#sentinel-errors-and-what-else-is-read)), is such an error too.
It is what a Go call and a sentinel give, and only a program with a [model of a
Go interface](#a-model-of-a-go-interface) may write the type.

Being the Go error, it goes where a Go function wants an `error` as itself:
`errors.is(e, pkg.errX)` and `sink.has(pkg.errX)` hand Go the error, not its
text. A `String` has no Go error behind it, so passing one there is a compile
error (`Go wants an error, and a String is not one`), as is binding the error
to a `String` and passing that. Where Go takes any value (`any`, `...any`) the
error is its text, as the program reads it: `json.marshal([e])` gives
`["bad"]`, and `fmt.errorf("wrap: %w", e)` has no error to wrap and gives
`wrap: %!w(string=bad)`; write `%s`, or `%v`, for the message.

`e == pkg.errX` and `e != pkg.errX`, where one side is a sentinel error, compare
the two Go errors with `errors.Is`, not their messages: two sentinels with the
same message are two errors, and an error that wraps `ErrX` is `pkg.errX`,
whichever side the sentinel is written on. The other side must be a Go error:
one held from Go, or a value of a Go type that is an error (a named string
type with an `Error` method, say, read as the field of a struct). The wrapping
followed is the standard library's: an error of a type of the standard
library's, such as what `fmt.Errorf` with `%w` or `errors.Join` makes, is
followed through its `Is` and `Unwrap` as `errors.Is` follows it, but an `Is` or
`Unwrap` method of a type of the program's own module, or of a module it
depends on, is not called, since a pure `fn` may compare and such a method may
do anything. An error of such a type is a sentinel only when it is the
sentinel itself (`==` in Go). A `String`,
which has no Go error, is a compile error that says
so: `Cannot compare String and error: password.errX is a sentinel error,
compared by identity with errors.Is, and s is a String`. To compare messages,
bind the sentinel to a `String` first, `m String := pkg.errX`, and compare `m`:
a binding written `String` holds the message as text, with no Go error behind
it, so `m` is no sentinel even where it reaches code whose types are not known,
and the same is so where the value bound is of a type not known
(`m String := id(pkg.errX)`).
Every other `==` of an error, with another error or a `String`, compares
messages, as `==` of two `String`s does.

```whisker
import go "example.com/app/password"

fn rejected(s String) Bool {
  match password.newPassword(s) {
    Ok(p) => false
    Err(e) => e == password.errInvalidCharacter
  }
}
```

##### Go functions that are pure

A pure `fn` may call a Go function, or a method of a Go value, or pipe into one
with `|>`, in two cases: Whisker **reads** all of it, and then a proof says what it
does; or it does not, but it is shown to do nothing but give a result, and then it
is [only run](#go-that-is-only-run).

A function of a package of your own module is read when Whisker can read all of
it. Whisker reads
the Go source with `go/parser` and `go/types`, so names, integer widths and
constants are the ones Go settled. It also reads every function of your module
that the function calls, in the same package or another one of the module, and
the function is read only if all of them are.
The standard library and other modules are never read. A function of the standard
library that a program calls itself has side effects to the checker, whatever it
does, so `strconv.itoa`
cannot be called from a pure `fn`. `strings`, `unicode` and `unicode/utf8` are
the exception: verify has a model of each of their functions (see below), so
`strings.toUpper` may be called from a pure `fn`, in a program with no module
of its own as well.

What is read:

- functions that are top-level and not generic, and methods of a struct type of
  your module, with a value receiver or a pointer receiver, with one result or
  several, named results and a bare `return` included. A method read
  completely is pure as a function is, so a pure `fn` may call it on a value
  of its type, as `p.string()`. A method with a value receiver of a type of
  your module whose underlying type is a string, an integer, a `bool` or an
  array is read too where Go calls it, as a function whose first parameter is
  the receiver;
- the types `int`, `int8` to `int64`, `uint8` to `uint32` (a Whisker `Int`),
  `uint` and `uint64` (a `UInt`), `bool`, `string`, and named types made from
  these; a struct of your module whose fields are of types that are read, and
  a pointer to one, to an integer, to a `bool` or to a `string`, which may be
  nil; a slice of any of these, except a slice of
  errors, of bytes (a `[]byte` is a `String` at the boundary), and of strings
  (not read yet), or of structs that hold any of these; and `error` as the last
  result of a function. A slice is not read in a type with methods, its own or
  those of a field it embeds, nor as one: the program keeps the Go value of
  such a type and hands that back to Go, which may have changed its elements
  since Whisker read them.
  A `rune` (an `int32`, which a Whisker `Rune` is) and a rune literal are read,
  and so are `[]rune(s)`, the runes of a string decoded as `toRunes` does, and
  `string(rs)` of a `[]rune`, encoded as `runesToString` does. A `[]rune` the
  function makes with `[]rune(s)` is its own, and may be written to;
- `if` and `else` (with an init statement), `return`, a `switch` on a value
  or with no tag (a `default`, several values in a `case`, `break` and
  `fallthrough` are fine), local variables with `:=`, `var` and `=`, `x += 1` and
  the other operators that assign, `x++` and `x--`, and blocks;
- a loop: `for i := a; i < b; i++ { ... }`, `for i := range n` over an
  integer `n`, or `for i, x := range xs` over a slice (either name may be `_`
  or left out; `xs` is evaluated once), or `for _, r := range s` over a
  string, which is a range over `[]rune(s)`, whose bound does not read `i` and whose
  body assigns neither `i` nor `x`. `for i, r := range s` or `for i := range s`
  over a string is read too, `i` the byte offset at which `r` starts, a byte
  that encodes no rune taking one: such a loop carries the offset, so `verify`
  does not prove of one that also returns or panics, whose contracts are tried
  on generated inputs, and `prove` does not write it. A body that assigns nothing declared
  outside it (its own locals are fine) may `return`: the loop is a search, the
  first `i` at which the body returns, or none. A body that assigns variables
  declared outside it (`total += x`, under an `if` or not) makes the loop a
  fold: each iteration starts from what the one before left in them. Either
  is read for a bound of any size: it is not unrolled. A loop may hold loops
  of these forms, as deep as you like, whose bounds may read the index of the
  loop around them (`for j := i; j < n; j++`): a variable declared outside
  both that the inner loop assigns is carried by both, and one declared in
  the outer body by the inner loop alone. A body may `break` and `continue`,
  in a branch or not: a `continue` ends the iteration, and the next
  starts from what the variables it carries hold there; a `break` ends the
  loop, a fold with the variables as they are there and a search having found
  nothing. A `break` in a `switch` leaves the `switch`, and with the label of a
  loop around it (`break search`) that loop, as Go's does; a `break` or a `continue`
  with the label of a loop around the innermost one is read as a `bool` that
  the inner loop sets before its `break`, looked at after it. So such a loop
  is a fold, and one that also returns is what `verify` says it does not
  support yet;
- any other loop: `for cond { ... }`, `for { ... }`, and `for init; cond;
  post { ... }` with any of the three left out, whatever the condition and the
  post statement are, one whose body assigns its index or changes its bound
  (`i++` in the body, `for i := 0; i < len(xs); i++` that appends to `xs`)
  included. It is read as one with only a condition:
  its body runs while `cond` holds (a loop with none is `for true { ...
  }`, which only a `return`, a panic or a `break` ends), each iteration from what the one before left in the variables
  declared outside it that it assigns, the index among them, with the post
  statement at its end and before each `continue`. That it ends is not known,
  so `verify` asks it ([below](#go-functions-that-are-pure)). A range is
  read as it was: `i` and `x` of `for i, x := range xs` are the iteration's
  own, and assigning them changes no other;
- `const` and `iota`, in a package or in a function;
- integer and `bool` values, `+ - * / % & | ^ &^ << >>`, the unary `- ^ !`,
  comparisons, `&&` and `||` (which stop as Go's do), and conversions between
  integer types;
- strings: a constant, `len(s)` (the number of bytes), `s[i]` (the byte at
  `i`), `s[i:j]`, `s[i:]` and `s[:j]`, `+`, and `==`, `!=`, `<`, `<=`, `>`,
  `>=`; calls of the functions of `strings`, `unicode` and `unicode/utf8`
  that verify models, and matching with a `regexp` pattern that is a constant
  (below);
- structs: `T{}` and `T{f: v}`, and a field read `p.f`;
- pointers: `&T{...}`, `new(T)`, `new(v)` (a new variable that holds `v`), the zero value and `nil`, `p == nil` and
  `p != nil`, and what a pointer points at, `*p` and `p.f`, which Go panics on
  when `p` is nil, so that it is not is asked (the obligation `nil`). A method
  of a pointer receiver is called on a value as Go calls it, on its address,
  when what it gives holds no pointer (one could be that address, which sees
  what the variable is given later), and one of a value receiver on what a
  pointer points at. Nothing writes
  through a pointer and nothing takes the address of a variable, but as the
  next item says, so a pointer
  shares nothing: it is nil or the value it points at. A result that crosses
  to Whisker holds at most one pointer to a struct: two may be one
  (`p := &S{}; return T{A: p, B: p}`), and the bridge reads a pointer it meets
  a second time as a handle, whose fields Whisker cannot read;
- writing through a pointer, where nothing else reaches what it points at
  until the call is over. A function (or a method with a pointer receiver)
  writes through a parameter of type `*T`, `T` a struct, an integer, a `bool`
  or a `string`, where it assigns `*p` or `p.f`, hands `p` to a parameter that
  is written through, or calls on `p` a method that writes; a parameter
  `*strings.Builder` or `*bytes.Buffer` counts as written whatever is done with
  it. Such a parameter is read as taking what it points at and giving it back,
  and the function may have no result of its own. Inside it the pointer is
  only read and written as `*p` and `p.f`, has methods called on it, and is
  handed to functions of your module: it is not copied, stored, returned,
  compared (with `nil` either) or captured. It is given `&x` of a local
  variable, a pointer of the caller's own (`p := &T{...}`, `new(T)`, or `&v` of
  a variable of the same block that is not used after), such a parameter handed
  on, or, for a method, a local variable it is called on; a buffer also as the
  pointer the function made. So it is never `nil`. Two arguments of a call are
  not the same variable, and no other argument or receiver that could hold a
  pointer names one of them. The call is a statement, the value of an
  assignment or of a `var` declaration (in the init of an `if` or a `switch`
  too), or what a `return` gives: not part of a condition, an operand or an
  argument, where the order of what is read around it would matter. There it
  may be the only operand of a conversion or of parentheses
  (`x := Tag(cut(&s, "-"))`), and what it gives is then assigned to a variable
  or returned, not written through a pointer. A pointer
  of the function's own may be written (`*p = v`, `p.f = v`) and returned, as
  may `&v` of a local variable. A function that writes through a parameter is
  read only where Go calls it: a Whisker value is not written, so a `.wsk` file
  cannot call it from a pure `fn`. `verify` proves of what calls it, but not of
  a recursion that writes through a pointer, which no `fn` can be a lemma of:
  a contract that reaches one is tried on generated inputs;
- a local pointer to a string, an integer, a `bool` or a struct that is only
  ever `nil` or `&x` of a local variable `x` (a parameter too) and is only
  compared with `nil` and read, as `*p` and `p.f`: `*p` is what `x` holds when
  it is read, and reading it while `p` is `nil` panics, as in Go. Such a
  pointer is not written through, copied, handed on, returned, captured,
  compared with a pointer or has a method called on it, and neither it nor what
  it points at is declared in a loop;
- a local variable of a function type that is only ever set to a function
  named there, one of the module or one of the standard library that is read
  (`f := strings.ToLower`, then `if up { f = strings.ToUpper }`), and only
  called: the call is the whole value of an assignment, of a `var` declaration
  or of a `return`, or the element of `xs = append(xs, f(a))`, and is read as
  a call of whichever function the variable holds then. Such a function gives
  one result, is not a method, generic or variadic, takes no context, writes
  through no pointer and calls no interface; a variable that is declared with
  no function, set to `nil` or a closure, compared, copied, stored, handed on
  or returned, or is a parameter or a result, is not read;
- maps from strings, `map[string]T`, of what a slice may hold but a slice,
  a slice of bytes or an error, and maps too: a map written out
  (`map[string]T{k: v}`, where no constant key follows one that is not a
  constant: Go puts the entries whose keys and values are constants in
  first, so `map[string]int{a: 1, "z": 3}` holds 1 under `"z"` when `a` is
  `"z"`), `make(map[string]T)` (a size, if given, is a
  constant), the zero value and `nil`, `m[k]` (the zero value where `m` does
  not hold `k`), `v, ok := m[k]`, `len(m)`, `m == nil` and `m != nil`. A map
  the function makes itself, written out, with `make` or as `nil`, may be
  written to, `m[k] = v` (`m[k] += v`, `m[k]++`), which Go panics on when `m`
  is nil, so that it is not is asked (the obligation `nil`), and deleted from,
  `delete(m, k)`, as long as it is shared with nothing: it may otherwise only
  be indexed, given to `len`, compared with `nil`, given to a call whose
  result holds no slice or map, assigned a map written out, `make` or `nil`,
  and returned. A map from outside is only read. A map is the keys it holds,
  each with its value, or nil; a map crosses to Whisker as a `Dict` of its
  values, the same type or an integer that an `Int` holds, and that it is not
  nil is asked (the bridge reads nil as `()`); a map held in what crosses, and
  a `Dict` handed to Go, are not read;
- slices: `len(xs)`, `xs[i]` (the element at `i`), `xs[i:j]`, `xs[i:]` and
  `xs[:j]`, a slice written out,
  `[]T{a, b}`, `make([]T, n)` (`n` zero values), `make([]T, n, c)` (the same,
  and `0 <= n <= c` is asked, as Go panics otherwise; `c` is held to the limit
  `n` is), and the zero value, `var xs
  []T`, or `nil`, which are empty. A slice made with a capacity counts as one
  that is written to, whether or not anything writes it: it has room past its
  elements, which `xs[:j]` and `cap` could see. A slice the function makes itself, from a
  slice written out, with `make` or as `nil`, may be
  written to, `xs[i] = v` (`xs[i] += v` and `xs[i]++` at an index that is a
  variable or a constant), and appended to, `xs = append(xs, a, b)`, as long as
  it shares its elements with nothing: it may otherwise only be indexed, given
  to `len`, given to a call whose result holds no slice, ranged over by a loop
  that does not write it, given to `json.Marshal`, cut from its start, `xs =
  xs[i:]`, assigned a slice written out, `make`, `nil` or its
  own `append`, and returned. A slice is not compared with `nil` (`[]T{}` and
  `nil` are both the empty slice here, but only `nil` is `== nil` in Go). A
  slice from outside, a parameter, may be appended to in the same way, `p =
  append(p, a)`, and none of its elements written. `append` may write past the
  end of the slice it is given, where another slice of the same array sees it,
  so a call from Go of a function that appends to its parameter is read only
  when it is given a slice made there (`F([]int{a})`, `F(nil)`) or a variable
  that is itself appended to or written to, once in a call; `F(xs[:1])` is not
  read. A list from Whisker shares nothing;
- arrays of at most 64 elements, and of at most 4096 in all counting those of
  the arrays they hold (an empty array counts as one), of what a slice may hold but a slice of bytes
  (`[][]byte` is read, `[2][]byte` is not): `len(a)`, `a[i]`,
  an array written out, `[3]T{a, b}` (the elements left out are zero values),
  `[...]T{a, b}`, the zero value, `for i, x := range a`, and `a[i] = v`. An
  array is a value, as in Go: `b := a` copies it, so writing to `b` leaves `a`
  as it was, and a parameter may be written to. An array crosses to Whisker as
  a list of its length; a list handed to an array parameter has to be of that
  length, which is an obligation, as the bridge refuses any other, and a
  struct or a list that holds an array is not handed to Go;
- a `context.Context` that is the first parameter, only where it is handed on as
  it is, as the first argument of a call that is read (`load(ctx, id)`), as are
  `context.Background()` and `context.TODO()`; what a context says (`ctx.Err()`,
  `ctx.Value(k)`) and a context made from another are not read. Nothing is asked
  of it, and Whisker does not pass it, as in any call;
- buffers: a local `strings.Builder` or `bytes.Buffer` (`var w
  strings.Builder`), or a pointer the function makes once (`&strings.Builder{}`,
  `new(bytes.Buffer)`, `&bytes.Buffer{}`, `bytes.NewBuffer(nil)`,
  `bytes.NewBufferString(s)`, and `bytes.NewBuffer` of a
  `make([]byte, 0, n)` written there or held in a variable used nowhere else).
  A buffer is the bytes written to it: `WriteString`, `WriteByte`, `WriteRune`
  (an invalid rune writes U+FFFD), `Write` of a `[]byte` the function reads,
  `Reset`, `Len`, `String`, `Grow(n)` (which changes nothing; `n < 0` panics
  and a count past what `make` may make is not proved past. In the Lean model,
  a buffer that is as it was made, with nothing between its declaration and
  `Grow` that names it, stops where `n` is past what `make([]byte, n)` takes,
  and any other where `2*len + 3*n` is, since Go then makes under that many
  bytes, where it makes any: `len` is what the buffer holds, and the room it
  already has is not read, so the model may stop where Go does not. `verify`
  asks the same of a buffer that may hold something on a 32-bit target and on
  WebAssembly. On another target it asks only that `n` is at most `2^32`: Go can
  then panic only where the buffer holds about 2^47 bytes (2^39 on iOS), which is
  outside the model as running out of memory is. Where an `int` is 32 bits,
  both take a page of 8192 bytes, less one, off the limit of a `Grow`, since Go
  rounds its size up to one) and `a.WriteTo(b)`
  of one `bytes.Buffer` into another, which leaves `a` empty, and
  [`fmt.Fprintf`](#formats) into it. A write gives the
  length written and a `nil` error. The variable may only be the receiver of one
  of these, the buffer `WriteTo` writes to, or what is handed to a
  `*strings.Builder` or `*bytes.Buffer` parameter of a function of your module
  (above): it is not copied, passed to another call, returned, captured, held in a struct or a slice, assigned again, and
  its address is kept nowhere;
- for an `error`, `nil`, a sentinel error (below) and a new error made in the
  function ([errors made and text](#errors-made-and-text));
- `panic` with a constant of a basic type, or of an alias of one (an untyped
  constant, a string, an integer or a bool; a named type is not read, since
  printing a panic would run its `Error` or `String` method);
- calls of functions and methods of your module. Your module is the module the
  `.wsk` file sits in: a package under a `go.mod` of its own, reached with
  `replace`, is another module and is not read.

What is not read, and the reason the error gives: a `range` over anything but an integer, a slice, an array or a string, a range over a
string that names its index (`for i, r := range s`: the index is the offset of
the rune in bytes, which is not read), a conversion
to or from a string but for `[]rune(s)` and `string(rs)`, writing to
an element of a slice that comes from outside, or to a slice that could share its elements (`ys := xs`
of a slice written to, `S{X: xs}`, passing it to a call that could hand it
back, ranging over it in a loop that writes it), `append` in any other form
than `xs = append(xs, a, ...)` (`ys = append(xs, a)`, `append(xs, ys...)`), an
assignment of several values that writes an element (`xs[i], xs[j] = xs[j],
xs[i]`), a slice that sets its capacity (`xs[i:j:k]`), `cap`, any other use
of a buffer (`Bytes`, `Truncate`, `Cap`, `AvailableBuffer`, the `Read` methods,
`fmt.Fprint` into it), a string made of a `[]byte` (`string(b)`), an element of a
slice written with its index, `xs == nil`, a range that assigns variables
declared outside it (`for _, x = range xs`), slicing an array (`a[i:j]`,
which shares it), comparing arrays, an element of an array written with its
index, a conversion of a slice to an array (`[2]int(xs)`: Go panics on a
shorter slice and keeps the first elements of a longer one), an array that
holds itself (`type A [1][]A`), a map whose keys are not strings or are of a
type with methods (`encoding/json` writes a key with its `MarshalText`), a map
of slices or of errors, a map of a type with methods or in a struct that has
them, a range over a map (Go visits its keys in an order of its own), writing
to a map from outside or one that could be shared (`k := m`, `S{M: m}`, a map
read from another), `clear`, `make` of a map with a size that is not a
constant, a pointer to anything but a struct, an
integer, a `bool` or a `string`, `nil` as anything but an `error`, a slice, a
pointer or a map, the address of a variable (`&x`, which would share it) but
where it is written through as above, a conversion
of a pointer, an assignment to a field or through a pointer but as above, comparing
structs or arrays, with `==` or in a `switch` on one, and comparing two
pointers but with `nil` (Go compares a pointer by its address), a
method of anything but a struct with a pointer receiver or of a slice or a map
type, a method as a value, a method of an embedded
field, an `error` as a parameter or anywhere but the last result, a comparison
of two errors neither of which is `nil` or a sentinel, a wrapped error, an error
type of your own, floating point, goroutines, channels, `select`,
`defer` and `recover`, closures and function values but the local variables
above, a type `switch`,
`goto`, a label on anything but a loop or a `switch`, more than 200 clauses
fallen through to in one function, calls through an interface, generics,
package variables other than [those that are
read](#package-variables-that-are-read) and a `Regexp` compiled from a
constant pattern (a function of a package with a
dot import, `import . "path"`, is not read, since it would make a package
variable look like a local), cgo (no function of a package with a file that
has `import "C"` is read, nor of a package that imports one: what `C` declares
is known only to cgo, which even a constant such as `unsafe.Sizeof` of a
struct with a `C` field depends on), and a call of anything outside the
module, the standard library included, but for the methods of a buffer
(above), the functions of `strings`,
`unicode` and `unicode/utf8`, matching with `regexp`, `Marshal`,
`MarshalIndent`, `Unmarshal` and `Valid` of `encoding/json`, and the calendar
of `time`, below.

###### `strings`, `unicode` and `unicode/utf8`

These three packages are not read from their source, which works by tables and
loops over bytes: verify has a model of each function, made to do what Go's
does, byte for byte, on every string, valid UTF-8 or not, and the call is
expanded as the model. The functions modeled are:

- `unicode`: `IsControl`, `IsDigit`, `IsGraphic`, `IsLetter`, `IsLower`,
  `IsMark`, `IsNumber`, `IsPrint`, `IsPunct`, `IsSpace`, `IsSymbol`, `IsTitle`,
  `IsUpper`, `ToLower`, `ToTitle`, `ToUpper`, `To`, `SimpleFold`, and `Is`,
  `In` and `IsOneOf` with the package's own tables (`unicode.Han`,
  `unicode.Latin`, ...);
- `unicode/utf8`: `DecodeRuneInString`, `DecodeLastRuneInString`, `RuneLen`,
  `RuneCountInString`, `ValidString`, `ValidRune`, `FullRuneInString` and
  `RuneStart`; the forms over a `[]byte` (`DecodeRune`, `Valid`, ...),
  `EncodeRune` and `AppendRune` are read but not translated, so a proof that
  reaches one is `skipped`;
- `strings`: `Contains`, `ContainsAny`, `ContainsRune`, `HasPrefix`,
  `HasSuffix`, `Index`, `IndexByte`, `IndexRune`, `IndexAny`, `LastIndex`,
  `LastIndexByte`, `LastIndexAny`, `Count`, `Compare`, `EqualFold`, `Cut`,
  `CutPrefix`, `CutSuffix`, `TrimPrefix`, `TrimSuffix`, `Trim`, `TrimLeft`,
  `TrimRight`, `TrimSpace`, `Split`, `SplitN`, `SplitAfter`, `SplitAfterN`,
  `Fields`, `Join`, `Repeat`, `Replace`, `ReplaceAll`, `ToUpper`, `ToLower`,
  `ToTitle`, `ToValidUTF8`, `Clone`, and `ContainsFunc`, `IndexFunc`,
  `LastIndexFunc`, `TrimFunc`, `TrimLeftFunc`, `TrimRightFunc`, `FieldsFunc`
  and `Map` when the function they are given is one of the `unicode` functions
  above, or a function of your module named by its name (not a function
  literal or a method) that takes one rune, calls nothing, has no loop and
  cannot panic.

A negative count given to `strings.Repeat`, or one that makes the result longer
than Go allows, is a panic, an obligation like an index out of range. A result
longer than 2^32 bytes, which Go may make or panic on, is asked not to be made,
as of a `make`, so an input that asks for one is `unknown`. Anything
else of these packages is refused with its reason: `strings.NewReplacer`
(a `Replacer` is not modeled), `strings.NewReader`, a use of a
`strings.Builder` other than those of a [buffer](#go-functions-that-are-pure),
`strings.Lines` and the other functions that give an iterator,
`strings.Title`, a `unicode.SpecialCase` (`unicode.TurkishCase.ToUpper`) and
`strings.ToUpperSpecial` and its kind. As a proof cannot read them, the checker
refuses a pure `fn` that calls them. A Go function that uses them is not read, and
may be [only run](#go-that-is-only-run).

The tables of `unicode` are generated from Go's (`go generate ./pkg/verify`),
and verify records the version of Unicode they are of. A proof that rests on
them, through a `unicode` function or one of `strings` that classifies or maps
runes (`TrimSpace`, `ToLower`, `EqualFold`, `Fields`, ...), or through one of
Whisker's builtins that does (`upper`, `lower`, `trim`), holds of a Go whose
`unicode.Version` is that one. The version is read from the Go toolchain that
builds the program, the one its module's `go` line selects, so such a proof
needs Go installed, as a run does, even in a program that imports no Go: when
that toolchain's version is another, or it cannot be read, the proof is
`unknown`, and says both versions:

```
unknown: normalize (its proof rests on the tables of Unicode 17.0.0, and the Go toolchain's are of Unicode 16.0.0, so what was proved may not hold of the program Go builds)
```

What a proof about these functions needs that the solver would find only by
induction is told to it, as lemmas of every string, the way it is told of the
functions over lists: trimming twice is trimming once; a string is trimmed
exactly when it is empty or its first rune, and the last one Go decodes from its
end, are not trimmed; `ToLower`, `ToUpper` and `ToTitle` give back what they
are given the second time, and trimming the spaces of a string they mapped is
mapping the trimmed string; `Join(Split(s, sep), sep)` is `s`. Each holds of
Go's functions, not only of the models, and is checked so: on strings of every
kind, invalid UTF-8 among them, and, where it rests on what a mapping does to
each rune, on every rune.

A model is compared with Go the way a function of your module is: each function
above, on strings with invalid UTF-8, empty strings and separators, matches
that overlap, spaces of more than one byte and letters whose case changes their
length; each classification and case mapping of `unicode`, on every rune.

The solver seldom builds, through these models, a string that breaks a
contract, and answers `unknown` where a short one would. So when a contract of
a function whose parameters are all strings is not decided, verify tries a few
inputs of its own: short strings (`""`, `"a"`, `" "`, `"a "`, ...), strings
the patterns of `regexp` it matches with match (below), and the short strings
the proof names, alone and between two letters. An input that
breaks the contract is a counterexample. When the function reads Go, it is run
in Go before it is reported, as any other counterexample of such a function; a
function that reads no Go, string builtins alone, has nothing to run. If no
input breaks the contract, the answer stays `unknown`.

Where the Go it reads uses `encoding/json`, parameters of other kinds are given
values too: every one empty or zero, and then one of them another value, `"a"`,
`1` or `true`, or, for a string, JSON of the types the Go decodes, with one field
(`{"amount":-1}`). Not where a parameter is a struct, a sum type, a tuple or a
`Dict`.

Once z3 has not decided the contract in a few steps, these inputs are tried
beside it rather than after it, unless what is proved rests on the contract of
another function or on a call of itself, or a regular expression is matched and
the function was tried on inputs first. One that breaks the contract is the
answer whatever z3 comes to, so which of the two ends first changes nothing.
Where a run of the program does not break on it, the function is verified again
without these inputs, so that one it does break on is still found.

###### `regexp`

Of `regexp`, matching is read, with a pattern that is a constant: `MatchString`
and `Match` of a `Regexp`, and the functions `regexp.MatchString` and
`regexp.Match`. A `Regexp` is not a value that is read: where one is matched
with, it is traced back to the pattern it was compiled from, which is one of

- ``regexp.MustCompile(`...`)`` itself, as ``regexp.MustCompile(`^a+$`).MatchString(s)``;
- a variable set once in the function, by ``re := regexp.MustCompile(`...`)``,
  ``var re = regexp.MustCompile(`...`)`` or ``re, err := regexp.Compile(`...`)``,
  and never assigned again;
- a package variable of your module declared ``var re =
  regexp.MustCompile(`...`)``, which nothing in the module assigns, as a
  sentinel error is read (below).

The pattern is parsed with `regexp/syntax` when the Go is read, as
`regexp.Compile` parses it, so the match is Go's: a partial match unless the
pattern is anchored; a class matched against each rune Go decodes, a byte that
is not UTF-8 being `U+FFFD` of one byte; `\pL` and `(?i)` by the Unicode
tables; and `^`, `$`, `\A`, `\z`, `(?m)`, `(?s)`, `\b` and `\B` as Go reads
them. A pattern that does not compile is read only in ``re :=
regexp.MustCompile(`...`)`` in a function, as the panic it is, with Go's
message; anywhere else it is refused, since the error `regexp.Compile` gives
is no sentinel error. `regexp.Compile` of a pattern that compiles gives a nil
error. The match is translated in one of three ways, each what Go does:

- a pattern whose classes and literals are ASCII, asserting only `^` (`\A`)
  at the start of an alternative and `$` (`\z`) at its end, is a regular
  expression of the solver's over the bytes of the string, which it decides
  quickly: an ASCII byte is always a rune of its own, and no other byte
  decodes to an ASCII rune. What a string it matches is besides (its length,
  and the class of each byte up to the first part of the pattern that repeats)
  is told to the solver as numbers, which it reasons about faster;
- `^C+$` and `^C*$`, of one class `C`, are said of the runes of the string:
  each is in `C`, and with `+` there is one. A class that is one of the
  `unicode` package's, `\pL` say, is that function's model, so such a pattern
  is compared directly with a loop over `unicode.IsLetter`;
- any other pattern is its program, as `syntax.Compile` makes it, run over the
  runes of the string as a set of states, the assertions checked at each
  position as Go checks them. It is exact, and the solver is slower on it.

A string a pattern anchored at both ends matches is valid UTF-8, each of its
runes in a class of the pattern, when no class holds `U+FFFD`; so where
`strings.ToUpper` (or `ToLower`, `ToTitle`) leaves each rune of the classes
as it is, the solver is told that it leaves each string the pattern matches as
it is. A proof whose pattern has a class beyond ASCII, or folds case, rests on
the tables of Unicode, as one through `unicode` does (above). Each way is
compared with `regexp` on strings made from each pattern of the tests, the
same broken a little, invalid UTF-8 and random bytes.

Everything else of `regexp` is refused with its reason: a pattern made as the
program runs, the methods that find, take submatches, give an index, replace
or split (`FindString`, `FindStringSubmatch`, `ReplaceAllString`, `Split`,
...), `Longest`, `MatchReader`, `CompilePOSIX` and `MustCompilePOSIX`
(leftmost-longest is not modeled), `QuoteMeta`, and a `Regexp` given to a
function or kept in a field. `Match` takes a `[]byte`, which is not read
yet, so it is refused with that reason.

###### `encoding/json`

Of `encoding/json`, `json.Marshal`, `json.MarshalIndent`, `json.Unmarshal` and
`json.Valid` are read. Go 1.27 builds `encoding/json` on `encoding/json/v2`
(the experiment `jsonv2` is on by default): the model is what that does with
the options `encoding/json` gives it, byte for byte and error message for
error message, compared with Go on each type of the tests and on JSON texts
valid and not, broken a little and at random. A program built with
`GOEXPERIMENT=nojsonv2` (or `none`) runs the `encoding/json` of Go 1.24, whose
error messages differ, so then no call of it is read (`go env GOEXPERIMENT`
says what the build has). The API of `encoding/json/v2` and
`encoding/json/jsontext` themselves is not read.

The types read are `bool`, the integer types, `string`, the structs of your
module, slices and arrays of these, pointers to them as the reader reads
pointers, maps from strings to them as the reader reads maps, and the types of
your module whose underlying type is one of them.
A nil map is written `null`, and any other as an object of its keys in the
order of their bytes, each written as a string is (a key that is not valid
UTF-8 has U+FFFD in its place, so two keys may be written alike), and
`omitempty` leaves out a map with no keys, nil or not. Read back, `null` makes
a map nil, and an object puts each member's value, read into a zero value,
under its key, in the map it holds or in one made where it is nil: a key read
twice holds the second value, and a map read twice keeps the keys of the
first. A nil pointer is written `null`, and `omitempty` leaves out only a nil one;
read back, `null` makes a pointer nil, and anything else is read into what it
points at, made first, from a zero value, where it is nil (so a value of the
wrong kind still leaves one made). `json.Unmarshal(data, &p)` of a pointer `p`
is read as of any other variable. Of a struct, the exported fields are read in the order they are
declared, with their tags: a name, which must need no escaping, `-`, and the
options `omitempty` and `string`. The option `string` writes a `bool` or an
integer inside a JSON string, and a `string` as a JSON string written again as
one (`"\"a\""`); read back, the text inside has to be that and no more,
checked strictly as Go does (a surrogate escape not in a pair is an error), and
`null` keeps the field. Inside the string, what keeps it changed in Go 1.27.1,
and the model follows the Go that builds the module (`go env GOVERSION`): with
Go 1.27.0, a string inside whose text is `null` (`"\"null\""`) keeps it and the
bare text `null` (`"null"`) is an error; from Go 1.27.1, the bare text keeps
it and `"\"null\""` is the string `null`. With a Go that is not 1.27, the
option `string` on a `string` field that is read back is refused. A struct type of
your module with a `MarshalJSON` or `MarshalText` method of a value receiver is
written by the method, read as any function is, when it has no loop and does
not call itself; the bytes it gives are checked and written as Go does. A
struct type of your module with an `UnmarshalJSON` or `UnmarshalText` method of
a pointer receiver is read back by the method (`UnmarshalJSON` where it has
both), under the same conditions, which `json.Unmarshal` alone calls: the
method is read as a function of what its receiver points at, which gives what
that is when it returns, so it may write `*r = v`, `r.F = v` and `r.F.G = v`
(no field reached through a pointer or of an embedded struct, and one field
in an assignment), and uses the receiver `r` only so, as `*r` or `r.F`. The
model is the method's, for every receiver and every bytes, so a method that may
panic, or whose model holds of each value only, such as one that indexes the
bytes or takes their length, is refused. `UnmarshalJSON` is given the bytes of
the value as they are in the text, `null` included, and called on what the
field holds, so a member named twice calls it twice; `UnmarshalText` is given
the bytes a JSON string says, `null` leaves the value, and anything else is the
error `json: cannot unmarshal K into Go struct field S.x of type T: JSON value
must be string type`, where `K` is the kind of the value: `number`, `bool`,
`array` or `object`. The error a method gives is the error
`json.Unmarshal` gives, as it is (a sentinel error stays one), when it is the
first; decoding goes on past it, and what the method wrote before it returned
the error is kept. The rest is refused with its reason: `any` and the other interfaces, floating point, a `[]byte` (which is
written in base64; an array of bytes is written as numbers, and is read), a
slice or an array of slices or of arrays, a type of another package
(`time.Time`, `json.Number`, `json.RawMessage`, ...) and so its `MarshalJSON`,
such a method of a type that is not a struct or of an embedded field,
`MarshalJSON` or `MarshalText` of a pointer receiver and `UnmarshalJSON` or
`UnmarshalText` of a value receiver, an embedded field, two fields of one name, any other option, and `Encoder`, `Decoder`, `Compact`,
`Indent`, `HTMLEscape` and the methods of the package's types.

`json.Unmarshal(data, &x)` is read where `x` is a local variable declared with
no value (`var x T`) or as `T{}`, which nothing names between its declaration
and the call: it decodes into the zero value, as Go does, so that a field the
JSON does not name keeps it. `data` is checked whole first, and a syntax error
is the error; then each value is decoded, `null` leaving what it is decoded
into (and making a slice nil), an array decoded element by element into the
elements it holds, the ones past the end of the JSON array set to zero and the
values past its last element skipped, a value of another kind than the field's an
error that is kept if it is the first, and members matched to fields by name,
then by case folding. A string that is not valid UTF-8 is written with each
invalid byte as U+FFFD, as Go does, so it is not read back as it was.

A slice that is a field of a Go struct read in Whisker crosses as a list. A
nil slice would cross as `()`, so where Whisker reads such a field, that it is
not nil is an obligation, which `Unmarshal` of an array or `[]` meets and of
`null` does not.

What a proof needs of JSON written and read back, the solver would find only
by induction over the bytes. So for each type, verify states and proves
lemmas before the obligations: what a value written starts with, that it is
bytes, that it is scanned as one JSON value, and that it is read back as it
was, its strings valid UTF-8, with what JSON does not write (a field tagged
`-` or unexported, whether an empty slice was nil where `omitempty` leaves it
out) zero. Each is proved from the lemmas of the types it is made of, and of a
slice's elements by induction on the list; a lemma not proved is left out.
They rest on lemmas of the model, of escaping, unquoting and the digits of a
number, each proved by induction in verify's tests, but one, which is
assumed: that `utf8.ValidString` of a string is the model's validity of its
bytes, which a test checks on sample strings, valid and not. Types have lemmas when
their names are plain ASCII, their slices of `bool` or integers, and they have
no method and no option `string`; others are proved, if at all, from the model
alone.

###### `time`

Of `time`, the calendar is read: the instant a `time.Time` stands for, the
location it is read in, and the arithmetic on both. A time is a number of
seconds and of nanoseconds, as Go keeps it, and a location that is `nil`,
`time.UTC`, a zone made by `time.FixedZone`, or `time.Local`; every step of the
calendar is Go's own, on integers: a date is split into a year, month and day
as Go splits it, a date out of range (`February 30`, month 13, day 0) is
normalized as `time.Date` normalizes it, and where Go wraps around or saturates,
so does the model. What is read:

- the functions `time.Date`, `time.Unix`, `time.UnixMilli`, `time.UnixMicro` and
  `time.FixedZone`, the variable `time.UTC`, the zero `time.Time{}`, and the
  constants of `Duration`, `Month` and `Weekday`;
- the methods of `Time`: `Add`, `AddDate`, `Sub`, `Truncate`, `Round`, `Before`,
  `After`, `Equal`, `Compare`, `IsZero`, `Year`, `Month`, `Day`, `Hour`,
  `Minute`, `Second`, `Nanosecond`, `Weekday`, `YearDay`, `Date`, `Clock`,
  `ISOWeek`, `Unix`, `UnixMilli`, `UnixMicro`, `UnixNano`, `In`, `UTC`,
  `Location` and `Zone`;
- the methods of `Duration` that give an integer: `Milliseconds`,
  `Microseconds`, `Nanoseconds`, `Truncate`, `Round` and `Abs`; a `Duration` is
  an `int64`, and its arithmetic is that of one.

`time.Date` with a `nil` location panics in Go, and is an obligation, as is
`In(nil)`. Of `time.Local`, nothing is known: its offset at each instant, and the
name of its zone, are a function the solver does not know, so a proof about a
time in `Local` holds whatever zone the program runs in. `time.Local` itself is
not read, as a value: a time comes to be in `Local` only through `time.Unix` and
its kind.

A Go `time.Time` reaches Whisker as a `String`, the text the bridge writes,
`t.Format(time.RFC3339)`, and that formatting is part of the model: the year
in four digits (and a year out of range as Go writes it), the offset as `Z` or
`±hh:mm`, and no fraction of a second. A String that came from a Go time keeps
that time: passed back to Go, it is the time itself, with its nanoseconds and
its location, as the bridge does at run time. It keeps it through a binding
of the call itself (`at := member.at(sec, 0)`), and through nothing else: a
copy of a typed binding, an `if` that chooses between two of them, or a
Whisker function that returns one, gives a Go `string` in the compiled
program, which loses the time; and verify carries the time through no copy of
a binding, no function's or lambda's parameter or result (its `ensures`
included), and out of no list. A String that came from anywhere else, a literal, one Whisker built, or the same text given back by a Go
function that takes and returns a `string`, is passed to Go by `time.Parse`,
which the model does not read, so the proof is refused there.

What reads the clock or waits is an effect: `time.Now`, `Since`, `Until`,
`Sleep`, `After`, `Tick`, `NewTimer`, `NewTicker` and `AfterFunc`. A Go function
that calls one is not pure, and a pure `fn` that calls it does not compile:

```text
main.wsk:5:10: error: function age is pure, so it cannot call lib.age, which has side effects (lib/lib.go:7: a call of time.Now is not read: it reads the clock, which is an effect: a Go function that calls it is not pure, and is called only from an effect fn); declare it as effect fn to let it have side effects
```

A function that takes the current time as a parameter instead is read, and can
be proved (see the [guardrails guide](guardrails.md)). Refused, each with its
reason: formatting and parsing (`Format`, `AppendFormat`, `String`, `Parse`,
`ParseInLocation`, `ParseDuration`), named zones (`LoadLocation`,
`LoadLocationFromTZData`) and `Time.Local`, `ZoneBounds`, the methods of
`Duration` that give a float (`Hours`, `Minutes`, `Seconds`) or text, the
methods that serialize a time (`MarshalJSON`, `MarshalText`, `MarshalBinary`,
`GobEncode` and their kind), and comparing two `time.Time` with `==` or `!=`,
or in a `switch`: Go compares their locations by address, where `Equal`
compares the instants.

The model is compared with Go's `time`, function by function, on dates that
include February 29, January 31 plus a month, the turn of a year, year 0 and
negative years, times near the ends of what an `int64` of seconds holds, and
durations near the ends of a `Duration`. A theorem that counts with dates
fixes what it can: the solver decides a date it can work out quickly, and one
it must find among all dates slowly, if at all. `February 29` of a year the
theorem names, at any time of day and in any fixed zone, is decided; of every
leap year at once, it is not.

###### Package variables that are read

A package variable of your module is read as the value written for it when
nothing writes it, so that it holds that value from the start of a run to its end:

```go
var units = map[string]int{"kb": 1000, "mb": 1000000}

func Unit(s string) int {
	if n, ok := units[s]; ok {
		return n
	}
	return 1
}
```

A contract on what `Unit` gives is proved over what `units` holds, and `verify`
names it (`reads Go: lib.Unit (lib/lib.go:5), lib.units (lib/lib.go:3)`). Three
things are asked of the variable, and the reason a function is not read says
which one fails, and where:

- its value is written out of constants alone: a number or a `bool`, or a
  slice, an array, a map, a struct or a pointer to a struct of a type that is
  read (`[]tier{{100, 5}, {1000, 3}}`). It holds at most 1024 constants in all, the zero values of
  the fields and elements left out counted. A variable set by a call, by
  another variable or by an `init` is not read. Nor is one of type `string`,
  which `go build -ldflags -X` can set; a string inside a value is fine;
- every use of it in the module is a read. The uses in its own package are
  looked at, and those of an exported one in every package of the module, in
  the files that the build compiles (a `_test.go` file is not one). A value that holds no reference (a number, a struct
  or an array of numbers) may be copied. One that holds a slice, a map or a
  pointer may be indexed, ranged over, compared with `nil`, handed to `len`,
  and handed to a function of the module whose parameter is itself used only
  so. An assignment to it or through it, its address, slicing an array, a method
  with a pointer receiver, and handing it to anything else (`sort.Ints`, a
  `return`, a field) refuse it, whether or not they are ever run;
- an exported variable, which the program that imports the package can name
  too, holds nothing through which it could be changed: its type has, all the
  way down (through the named types, the fields, the elements of arrays and
  what is embedded), no slice, map, pointer, interface, func or channel, and no
  named type with a method that has a pointer receiver. So `var Limit = 40` and
  `var Grid = [2][3]int{...}` are read, and `var Units = map[string]int{...}`
  is not: name it `units`.

What is not seen is code outside the module, `unsafe`, `go:linkname` and
assembly that writes the variable: see the [threat model](threat-model.md).

A loop over a table is decided element by element, so a proof that goes over a
long one is slow: over some hundreds of rows it may end `unknown`. An index or
a lookup in one is fast at any size.

###### Sentinel errors and what else is read

A *sentinel error* is the other package variable that is read:
`var ErrX = errors.New("message")` at the top level of a package of your
module, with a constant string, that nothing in the module assigns, takes the
address of, or ranges into: no package of the module, and none the program
builds in, one under `testdata` that a package imports included. A local name
that hides the package's name is not the sentinel. A Go function whose last
result is an `error` crosses as a `Result[T, error]`, as every one does:
`return v, nil` is `Ok(v)`, and `return T{}, ErrX` is `Err` of the error
`ErrX`. The sentinel itself is written `pkg.errX` in Whisker, and is the Go
error it names, read as its message (see [Errors held from
Go](#errors-held-from-go)). So a pure `fn` may read it, since it never
changes, and compares the error of a `Result` with it by identity, as the
example there does.

A package variable may also be another name of an error of the standard
library, `var ErrBadPattern = path.ErrBadPattern`, where the standard library
declares that one as `errors.New` of a constant string. It is that error, not
one of its own: two names of it are one error, and `path.ErrBadPattern`
written in the Go is the same. Nothing in the module may assign either name or
take its address. What a package outside the module does to it is not looked
at.

In `verify` a Go error is a number and a message: nil is 0, each sentinel has a
number of its own, and an error a modeled function of the standard library
makes has one that is no sentinel's. The Go the reader reads wraps no error,
so `errors.Is` of a sentinel is whether the error is that sentinel, which its
number says, and two sentinels of one package with the same message are told
apart. An error the standard library made may wrap one (`json.Marshal` wraps
what a `MarshalJSON` returned), so whether it is a sentinel is left open: no
theorem is proved that rests on it either way. In a function given to `map`,
`filter` or `fold`, which `verify` says once for every element, what is left
open would be the same for every element, so such a comparison is refused
there, unless both sides are sentinels named in the code, which leave nothing
open. As the program does not call the `Is` or `Unwrap` of the module's own
types, an error of such a type is no sentinel unless it is that sentinel. Which error a value holds is known where it is bound straight from a
Go call's `Result`: a `match` of its `Err`, and a binding of the call, or of
that `Err`, by name. Elsewhere, such as through a function's parameter or result, a binding
written `String`, an `if` that chooses between
two calls or a function the error was handed to, `verify` refuses the
comparison rather than compare messages: `e == twin.errA is not supported:
which Go error e holds is known only where it is bound straight from a Go
call's Result`.

A value of a named Go string type
that is an error (`type TextError string` with an `Error() string` method) is
read as a String, but it is a Go error: it goes where Go wants one, called
directly, as a method value or through a generic function. Its `Error` must be
the value's own, not a pointer's. Only a value held from Go is such an error, so
a String is not one even where the type is written: `x sink.TextError := "held"`
is a compile error, as is a String returned as one, or put as one in a list, a
tuple, an `Option` or any other value, and a list of such a value and a String
is a list of String;
`sink.TextError("held")` converts it, and the value it gives is one. A Go
method held as a value takes what a call of it takes, so `f := sink.has` then
`f("a")` is the same compile error, and `f(())` and `f(pkg.errX)` are fine;
given to a generic function, it takes an error held from Go, or a value of a Go
type that is one, and not a String. A package variable of type `error` that is
not a sentinel, or one of a package outside your module, is what it was
before: a value of Go's type.

A package of your module is not read when Go would compile other files than
the ones on disk: with `-overlay` in `GOFLAGS`, no function of the module is
read, and the error says so. Nor is one that uses a named type of the module
together with a package from outside the module that imports that type's
package (a module replaced by a directory, say): that package's types come
from what Go compiled, the module's from its source, and the two copies of the
type are told apart, so the package does not type check and the error gives
Go's reason, such as `cannot use ext.C (constant 3 of int type shared.N) as
shared.N value`. A package of another module whose path is under your module's
(a `go.mod` of its own, reached with `replace`) is read only for its types and
constants; none of its functions is read.

###### Errors made and text

`errors.New(e)` of a string, and `fmt.Errorf` of a [format that is
read](#formats), make a new error in the body of a function. It is not `nil`, it is no sentinel,
and its message is the string. Two errors made so are never equal in Go, though
their messages are, and `verify` does not tell one from another: a comparison of
two errors, with `==`, `!=` or in a `switch`, is read only where one side is
`nil` or a sentinel. `%w` is not read, and neither are `errors.Is`, `As`,
`Unwrap` and `Join`. In Whisker, whether such an error is a sentinel
(`e == pkg.errX`) is left open, as for any error the standard library made.

These functions of `strconv` are read too: `Itoa`, `FormatInt` and
`FormatUint` with the constant base 10, `FormatBool`, `ParseBool`, `Atoi`, and
`ParseInt` and `ParseUint` with the constant base 10 and a constant bit size of
0, 8, 16, 32 or 64. What each gives is Go's exactly, on failure too: a parse
out of range gives the nearest limit of the bit size, one of what is not a
number 0, each with an error whose text is `strconv`'s
(`strconv.Atoi: parsing "4x": invalid syntax`). That text quotes the input as
`strconv.Quote` does, which is modeled only for printable ASCII without `"`
and `\`: of any other input, the quoted part is some string of which nothing is
known, so what is proved of the message holds whatever it is, and a
counterexample that rests on it is reported only when a run breaks too (the
`requires` clauses of a type are not run, so for them such a counterexample is
not reported: the type is `skipped`). Where
the model is run against Go, input by input, the text is `strconv.Quote`'s of
every string, so that what the Go code does with it is compared too. Another
base (0, which reads prefixes and underscores, among them), a base or a bit
size that is not a constant, and the other functions of `strconv` are not read.

<a id="formats"></a>`fmt.Sprintf`, and `fmt.Fprintf` into a buffer of the
function (a statement, or the value of an assignment: it writes what `Sprintf`
gives), are read with a constant format of the verbs `%s`, `%v`, `%d` and `%%`,
without flags, width, precision or argument index, with one operand for each
verb. An operand is a string (`%s`, `%v`), an integer (`%d`, `%v`: a `byte` and
a `rune` are their numbers), a `bool` (`%v`) or an `error` (`%s`, `%v`: its
message, and of `nil` what `fmt` writes, `<nil>` or `%!s(<nil>)`). A value of a
type that has a `String`, `Error`, `Format` or `GoString` method would be
written by it, and is refused unless its type is `error`. `%q` of a string is
read in `fmt.Errorf` alone, quoted as `strconv.Quote` does, as above. Any other
verb or operand, `%w`, a slice passed with `...`, and `Sprint`, `Sprintln`,
`Fprint` and a `Fprintf` elsewhere are not read.

The steps do not bound what z3 takes to work out a long text, so some are
not translated, and the contract is tried: one a function builds that is
longer than 65,536 bytes written out (a string added to itself again and
again); in a contract that translates a buffer, or another of the [forms that
are only tried where not decided](#contracts-over-go-that-is-only-run),
anywhere in it, one a loop makes of more than one copy of what it carries (a
buffer written with its own content), whichever function the loop is in; and
one given to a function of `strings` other than `Contains`,
`HasPrefix`, `HasSuffix`, `Index`, `Cut`, `CutPrefix`, `CutSuffix`,
`TrimPrefix`, `TrimSuffix` and `Clone` where a part of it is quoted as above.
These are not all the texts z3 is slow on. Over the others it is stopped by
its steps or [its memory](#how-much-z3-is-given), however long the steps take.

A call of these from Whisker is not changed: it is Go that is not read. A Go
function that calls one is [hard to
prove](#contracts-over-go-that-is-only-run), and Lean has no model of them, so
`export lean` leaves such a function out. A
contract that translates one, is not decided and is not broken by a run is
reported as skipped where no input can be generated to try it, as while such Go
was not read.

##### Go that is only run

A Go function that is not read, of your module or of any other (a library that
`import go "github.com/..."` names), may be called from a pure `fn` when it is
shown to do nothing but give a result that its arguments alone decide. Its source
is gone over, with every function it can reach, in every module, and it is refused
where it, or one of those:

- reads a package variable that `//go:embed` fills, or that an `init` gives the
  address of, as a call of a method with a pointer receiver does;
- writes to a package variable, or to memory that a package variable or an
  argument holds, or keeps an argument there;
- reads a package variable that a function of its package, or the code that reads
  it, may write after the program has started, or what that variable leads to;
- starts a goroutine, or uses a channel, `select`, `recover`, `unsafe`, a
  `//go:linkname`, cgo or assembly;
- ranges over a map, whose order differs from run to run;
- calls a function of the standard library that is not among those known to do
  nothing else (the clock, files, the network, random numbers and locks are not;
  most of `strings`, `strconv`, `math`, `sort`, `slices`, `regexp`, `errors` and
  `fmt.Sprintf` are), or prints an address;
- takes an interface or a function from the caller, whose code is not known;
- gives a value that Whisker cannot read without running a method that does one
  of these: the `Error` of the error it ends with, or what `fmt` writes of the key
  of a map, wherever in the value the map is. A package variable that a pure
  `fn` reads, of your module or of a library, is held to this too.

So is one of a package whose initialization does more than set variables of the
packages of the modules, its own or an exported one of another; that it ends is
not checked. What is not known is refused, never assumed.

Such a function is code like any other when the program runs. `verify` cannot
prove a thing of it: the contract of a function that calls it is
[tried on generated inputs](#contracts-over-go-that-is-only-run) and reported as `not
proved`, and so is the contract of each function that calls that one. `export
lean` and `prove` skip them.

When a pure `fn` calls a Go function that is neither read nor shown to have no
side effects, the error names the Go
file, the line and the reason of both, as well as the usual message. When the reason is
in a function that the one you called calls, the error names both, as
`(in loop.Sum, which viaLoop.Twice calls)`; through more calls it shows the
path, as `(in loop.Sum, reached by top.K → viaLoop.Twice → loop.Sum)`:

```text
error: function total is pure, so it cannot call loop.sum, which has side effects (loop/loop.go:10: a range over anything but an integer or a slice is not read: a loop is read only as for init; cond; post { ... }, for i := range n, or for i, x := range xs; loop/loop.go:13: it changes the package variable calls); declare it as effect fn to let it have side effects
```

A Go change that makes a function unreadable (a loop that is now written with `goto`) makes
the contracts over it `not proved` where they were proved, which `check` counts in
its last line and `check -since` refuses. One that gives it a side effect makes the
Whisker that calls it from a pure `fn` fail to compile, with that message.

Go's meaning is kept for what is read: `int` and `uint` are as wide as the
build's `GOARCH` says (64 bits on amd64 and arm64, 32 on 386 and arm; a
no function is read when the architecture is not known, since Go would
fold constants with another one's sizes), and
arithmetic wraps at the width of the type, so `MinInt64 / -1` is `MinInt64`; dividing by zero, a negative shift count
and reaching a `panic` are the faults.

`whisker verify` proves things about a function that is read: a call of it is
expanded into what it does, and what it calls too, so a theorem about the
`fn` that calls it rests on the Go code itself, not on a contract. Each fault
above is something to prove cannot happen, and a counterexample to one names
the Go file and line. So is the boundary: a Whisker `Int` handed to a narrower
Go parameter (an `int8`, a `uint32`, an `int` on a 32-bit target) has to fit
it, since the bridge stops a program whose number does not. What a Go function
returns is read back as the bridge reads it, and several results are a tuple.
See [Verify](#verify) for how the report names the Go it read. Nothing in your
module is written.

A Go `string` is the solver's `String`, as a Whisker one is, so `len(s)`
counts bytes on both sides, and `s[i]` in Go and `toBytes(s)` in Whisker are
the same bytes. `s[i]` asks whether `0 <= i < len(s)` and `s[i:j]` whether
`0 <= i <= j <= len(s)`, as Go panics otherwise. A struct is a value of its
fields, and a pointer nil or the value it points at, since nothing else reaches
what is written through one and nothing compares two. A Go pointer to a struct that Whisker is
given is the struct, the same Go type, so that it is not nil is asked
(`lib.make gives a Go pointer that is not nil`), and a struct Whisker hands
to a pointer parameter is a pointer to it. A slice is a `List` of its elements, and a nil slice the empty
one: a slice that is written to shares its array with no other, so two slices
that do cannot be told apart. `xs[i]` asks whether `0 <= i < len(xs)`, and so
does `xs[i] = v`, after it has evaluated `xs`, `i` and `v`; `append(xs, a)` is
the list with `a` at its end. `xs[i:j]` asks whether `0 <= i <= j <= len(xs)`:
Go allows `j` up to the capacity of `xs`, which may be more than its length,
but a slice that comes from Whisker has no room past its elements, and asking
more than Go does may only withhold a proof. So these are two questions:
whether the bounds are in order (`0 <= i <= j`), which Go panics on, and
whether `j` is within the length, which it may not; an input that breaks the
second is `unknown`, not a counterexample, and the other questions are still
asked of it. The comparison with Go does not compare such an input, or one
that asks a `make` for more than the model allows, since Go may not panic
there. That the list is then as long, or one longer,
with the same elements but the one written or added, is given to the solver
as lemmas, which it would only find by induction; the script is asked with
them and without them at once, since with them it proves more and without
them it finds counterexamples more readily. The facts are said as well of
each slice the function makes, which the solver takes at once: of a slice the
program has, which is far shorter than 2^62 elements, as every one is.
`export lean` assumes a length below 2^47 where a theorem reaches a loop or a
`make` of Go ([above](#prove)).
`make([]T, n)` asks whether `0 <= n` and `n` is at most the longest slice Go
allocates on every target of the architecture: Go panics on a length whose
bytes pass what it may allocate, which is 2^40 bytes or more on a 64-bit target
and 2^31 - 1 or more on a 32-bit one and WebAssembly, depending on the
operating system. The question is `n <= 2^32` or fewer, `n <= 268435455` for a
`[]int64` on `386` say: a longer slice is asked not to be made, even where the
target would make it. These are two questions as well: a negative length, on
which Go panics, and a length past that bound, which Go may make,
so an input that breaks it is `unknown`. Running
out of memory, as a slice that may be allocated can, is outside the model, as
it is for a Whisker program. With the lemmas, the list of `n` elements is left undefined but for
what they say, since the solver would otherwise unfold it `n` times; so it
proves, and the script without them finds the counterexamples. The
comparison with Go works out the list on each input, which takes long for a
long one: with a length that may be in the thousands, it may not finish, and
the proof is then `unknown`. A `List[Int]` is handed to a
`[]int` or `[]int64` parameter as it is; one whose elements the bridge would
have to narrow, `[]int32` say, is not supported. A Go result that holds a
slice is not supported either: a nil slice comes back to Whisker as `()`, not
as an empty list. An `error` is `nil` or a sentinel. A search loop is the first
index at which its body returns, or none, said once for every index rather
than unrolled, so a theorem about every byte of a string of any length is
proved; a broken `ensures` that went through a `return` in it names the loop,
`in Go: password.NewPassword returned in the loop at
password/password.go:13`. A loop that assigns variables declared outside it
is a fold: each of them is a function of the index the loop has reached,
defined by recursion from its value before the loop, and what the body asks
(a divisor that is not zero, an index in range) is asked at every index in
range, with the variables as the loop has left them there. The solver
has no induction, so a fact about a fold over a slice it does not know
(`total >= 0` over prices that are not negative) is `unknown`, as for
`fold`; over a list written out, or up to an integer bound it can count to
(`requires n <= 4`), it is proved. A variable of a fold that goes up by the
same amount at each index, as a count does (`n++`, `n += 2`, the amount read
neither from the index nor from a variable the loop changes), is said in closed
form as well, its start plus the amount times the number of indexes, wrapping
as Go's integer does: so `for range s { n++ }` is proved to be
`len(toRunes(s))` for every string. A
fold whose body also returns or panics is not supported yet (`the loop in
lib.F assigns s, declared outside it, and also returns or panics, which is not
supported yet`), and neither is a search inside a fold, which returns from
the fold, nor a loop that returns and that a `break` or a `continue` of a loop
around it leaves (`the loop in lib.F leaves a loop around it, and also ...`). A loop inside a loop is said of where the loops around it are: each
of its functions takes, after its own index, the index of each loop around it
and the variables they carry. A search inside a loop, or one that holds a
loop, is said by recursion, the first index from the start at which its body
returns, rather than with quantifiers, which the solver would instantiate
with the inner loop's functions without end: such a search over a list
written out is proved, and over one the solver does not know it is
`unknown`. What the body of an inner loop asks is asked at every index of
each loop the run reaches, with the variables as the loops have left them;
the comparison with Go works out every inner loop on the input. A
`continue` ends an iteration with the variables as they are there, and what
comes after it in the body is asked only where the iteration gets there. A
fold that breaks is said with one more function, whether an iteration before
an index broke, after which the variables stay as that one left them, and
nothing is asked of an iteration after it; a search that breaks is said by
recursion, and stops at the first index where its body returns or breaks,
having found what it returns only where it returns. The comparison with Go runs the loop: one whose bound is far
beyond what the inputs hold (`for i := 0; i < n; i++` with `n` near 2^63)
runs as long in Go, and the proof is then `unknown`. So is one whose
model the solver cannot work out on an input in its steps, as for loops that write a
slice one after another over a long range of indexes (a list filled and then
reversed in place over a `uint8` count). A loop may read a slice of strings, or of
structs that hold one (`for _, s := range xs { if len(s) == 0 { ... } }`): the
solver gives up on the quantifiers that say what such a loop is when a string
is in them, so the comparison with Go, which has the input in hand, says the
loop at each index of the input instead, and a proof that holds is made as for
any loop, while a broken one, whose counterexample the solver cannot build, is
`unknown`.

A loop with only a condition (`for n > 0 { n /= 2; c++ }`), as any loop that
does not count up to a bound is read (`for i := len(xs) - 1; i >= 0; i--`), is a fold over the
count of its iterations, which nothing bounds: each variable it carries is a
function of the count, and the loop halts at the first count where the
iteration returns, panics or breaks, `cond` failing among them. What the
body asks is asked at every count up to that one. That the loop ends is an
obligation of its own: a measure that falls at every iteration that runs on
to another is looked for among simple ones, `b - a` for a condition `a < b`
(`a <= b`, and `a - b` for `a > b`, both for `a != b`, in a conjunction too),
each integer the loop carries, and the length of each slice or string it
carries, and the solver shows that one of them falls. The comparisons in the
conditions of the body's `if`s give both differences too, so that `if i >=
len(xs) { return -1 }` gives `len(xs) - i`. Each is a fixed-width
integer, which cannot fall for ever in its order: a difference and an unsigned
integer fall as unsigned numbers, a signed integer and a length as signed
ones, so `n--` down to a negative bound is a measure too. Where it cannot, the loop may not end, and what rests on it is not
proved: the answer is `unknown`, naming the loop (`the loop of lib.Spin at
lib/lib.go:33 ends`, with `it may not end` where the solver found an
iteration that falls by none of them). Each obligation after the loop may
assume that it ends, so a counterexample is a run that ends. Without an
[invariant](#an-invariant-of-a-go-loop) the solver knows nothing of the
variables after a loop over an input it does not know, so a fact about them
is `unknown`; on an input it can work out (`lib.halve(8)`, `lib.find([5, 7,
9], 7)`), the loop is run through and the fact is proved. A loop with no
condition, `for { ... }`, is one whose condition is `true`: it is worked out,
asked to end and given an invariant in the same way, its measure coming from
the `if`s that `return` or `break`:

```go
func Index(xs []int, v int) int {
	i := 0
	for { // ends: len(xs) - i falls at each iteration that runs on
		if i >= len(xs) {
			return -1
		}
		if xs[i] == v {
			return i
		}
		i++
	}
}
```

Whether a slice a loop carries is nil is carried beside it, in this loop and in
a `range` or index loop, so `json.Marshal` after the loop writes `[]` or `null`
as Go does. Where no iteration changes it (`xs = xs[1:]`, or an `append` to a
slice that is not nil), it is known after a loop over an input the solver does
not know too.

A loop with only a condition, or read as one, is supported in no loop and holds none, in its
body or in a function its body calls (`a loop (in lib.F) inside a loop with
only a condition is not supported yet`). The comparison with Go runs such a loop as it runs the
others.

The loop is said once, so it is not said for each
element where a function is given to `map`, `filter` or `fold`: a Go loop
reached there, through a lambda or a named function, is refused (`a loop of Go
(in lib.HasA, lib/lib.go:4) in a function given to map, filter or fold is not
supported`). A parameter of the function being proved that is, or holds, a Go
struct is refused too, since what a caller passes may be a nil pointer from
Go, which the model does not hold; so is a parameter that is a function whose
result is, or holds, a Go struct (`make fn() lib.S`), for what that function
returns. See [Verify](#verify) for how a proof that reads
bytes is decided.

A Go function that calls itself, directly or through others, is read, but a
proof cannot expand it into what it does, since the expansion would not end.
What it does is said by its **lemmas**: a lemma of `lib.Depth` is a pure `fn`
whose body is a call of `lib.depth` alone, on the fn's own parameters in order.

```whisker
import go "example.com/app/lib"

// func Depth(i int) int { if i <= 0 { return 0 }; return Depth((i-1)/2) + 1 }
fn depth(i Int) Int
  requires i >= 0
  ensures result >= 0 && result <= i
{
  lib.depth(i)
}

fn twice(i Int) Int
  requires i >= 0 && i < 1000
  ensures result <= 2 * i
{
  lib.twice(i)    // func Twice(i int) int { return Depth(i) * 2 }
}
```

```
proved: depth
  reads Go: lib.Depth (lib/lib.go:5)
  a lemma of lib.Depth, by induction on i
proved: twice
  reads Go: lib.Twice (lib/lib.go:12), lib.Depth (lib/lib.go:5)
  uses lemmas: depth (of lib.Depth)
```

A lemma is proved by induction. The Go function's body is expanded once, and
each call of itself in it, met directly or through the functions of its cycle,
is the step:

- its arguments satisfy the lemma's `requires`, an obligation;
- a measure falls, an obligation too: the measure tried first is the first
  parameter, a number, a slice or a string, whose argument at the first such
  call is not what the function was given (another, as for a Whisker function, is looked
  for where that one does not fall at every call), and it falls when the number is smaller in
  its type, or the slice or string is shorter. A number of a type has finitely
  many below it, so the calls cannot go on for ever. A call on exactly what
  the function was given never stops, and is an obligation that fails;
- what it returns satisfies the lemma's `ensures`, which is assumed where the
  measure falls, and only there: that is the induction. A call where it does
  not is the failed obligation above, and what the lemma would say of it is
  not assumed, so it cannot make the path to that call one no run takes.

A function of the cycle other than the one the lemma is of is expanded where
it is called; one that calls itself again without going through that one is
refused. Elsewhere, a call of the Go function asks that its arguments satisfy
the `requires` of one of its lemmas, and what it returns is taken to satisfy
the `ensures` of each lemma whose `requires` they satisfy: the proof rests on
the lemmas, and is proved only when they are (`uses lemmas:` names them). A
function with no lemma is expanded once, and a call of it met again inside
that is refused (`lib.Depth calls itself, and no fn is a lemma of it`). A
lemma speaks of a function with one result that is not an error, and its
`requires` and `ensures` call no Go function that calls itself, its own
included (such a lemma is skipped). A call of a function that calls itself,
directly or through a function it calls, inside a loop is not supported
either: what a lemma says of it would be said at one iteration only. What the
function returns is otherwise unknown, so a counterexample that rests on it
is confirmed with the calls expanded up to 32 deep; otherwise it is
`unknown`. How deep Go's stack lets the calls go is outside the model, as it
is for a Whisker program: a lemma proved of a function that calls itself once
per unit of its measure says what it returns, and a run on a large enough
argument still stops with Go's stack overflow. The comparison with Go expands the calls up to 32
deep, fewer when they branch, and compares only the inputs within that,
running Go on those alone.

Generics, channels, and functions taking functions are not reached this way.

##### An invariant of a Go loop

What a loop with only a condition, with none, or of another form that does not count up
to a bound, leaves is known, on an input the solver does
not know, from an **invariant**: a condition that holds every time the loop's
condition is tested. It is written in the program, at the top level, not in
the Go source, which stays as it is:

```whisker
import go "example.com/app/lib"

invariant lib.countPos at "lib/lib.go:5"
  c >= 0 && c <= i && i >= 0 && i <= len(xs)

fn positives(xs List[Int]) Int
  ensures result >= 0 && result <= len(xs)
{
  lib.countPos(xs)
}
```

```go
func CountPos(xs []int) int {
	c, i := 0, 0
	for i < len(xs) { // lib/lib.go:5
		if xs[i] > 0 {
			c++
		}
		i++
	}
	return c
}
```

`invariant` names the function as a call of it is written (`lib.countPos`),
and `at` the file, relative to the module's root, and the line where the
loop's `for` is. The condition, on the lines below it, is a pure `Bool` of the
variables in scope there, the parameters among them, by their Go names, each
the Whisker value of its type that the bridge makes (see [Importing a Go
package](#importing-a-go-package)); a function's contract-free calls may be in it, as in
a clause. A line where no loop with only a condition or none of the function
starts is an error (`invariant lib.countPos at "lib/lib.go:6": no loop with
only a condition or none (for cond { ... } or for { ... }) of lib.CountPos
starts at lib/lib.go:6`), so an
edit of the Go file that moves the loop has the program say so where it is
checked; so are a condition that is not a `Bool`, a name not in scope there,
and a second invariant of the same loop (write both in one, joined with
`&&`). The words mean something only there: `invariant` is an ordinary name
everywhere else. An invariant does nothing when the program runs, and `whisker
export lean` does not write it.

The invariant is not trusted, but proved with the function, as two
obligations of their own: that it holds before the loop (`the invariant of
the loop of lib.CountPos at lib/lib.go:5 (...) holds before it`), broken with
a counterexample as any other; and that an iteration from a state it holds
of, which runs on to another, leaves a state it holds of (`... is kept by an
iteration`). Where that is not shown, the answer is `unknown`, with `it is not
kept`: the state the iteration starts from may be one no run reaches, so it is
no counterexample, and an invariant that says more may be kept where a weaker
one is not (`c == 0 && i >= 0` is not kept by `CountPos`, though it holds
before the loop).

With an invariant, the loop is asked to end from the states it holds of, what
the body asks is asked of those states as well as of the run, and what holds
after the loop is asked of any state it holds of where the loop halts. Where
that is not shown, it is asked of the run as it is, as without an invariant,
so a counterexample is still an input the loop runs on: a weak invariant costs
a proof, not a wrong answer. `whisker guard` reports an invariant that was
removed or written otherwise (see [Guard](#guard)). The comparison with Go
does not read invariants.

##### What a proof rests on

A proof is about the program as Go builds it, and it is only as good as what
stands between the two. `verify` trusts, and does not prove:

- **`go/types`.** The Go a theorem reads is type checked by Go's own
  `go/types`, with the build's `GOARCH`, Go version and `GOEXPERIMENT`, so
  names, integer widths, constants and which method is called are what Go
  settled. A package that does not type check is an error, not a guess.
- **The Go reader.** Whisker's reader turns each Go function it reads into
  what the solver is asked about, and refuses what it does not model (see [Go
  functions that are pure](#go-functions-that-are-pure)). It is checked, not
  trusted blindly: each function a proof reads is built and run against its
  model on the same inputs, and a difference makes the proof `unknown` (see
  [Verify](#verify)). The exception is a function that takes a [modeled
  interface](#a-model-of-a-go-interface), which is not compared so.
- **What is said of lists.** z3 has no induction, so facts that take one are
  written into what it is asked: what `len` and an index give of a list that
  `append` made, and that a `map`, `filter` or `fold` of it is that of the list
  added to and then of the element added. Each follows from the definitions by
  induction on the list, and Whisker's tests compare what is proved of them
  with runs; z3 does not check them.
- **z3.** A `proved` is z3's answer that no input breaks the contract, or, of a
  `map`, a `filter` or a `fold`, its answers that no case of [an induction over
  the list](#induction-over-a-list) fails. That the cases make the induction is
  `verify`'s own reasoning, which z3 does not check.
  `unknown` and a time-out fail. A counterexample through Go is reported only
  when a run of the built program breaks on it too.
- **The Go compiler.** The program that runs is what `go build` makes of the
  generated Go and of your module's Go. The proof is about the Go source; that
  the compiler compiles it as Go's specification says is assumed.
- **The bridge.** What crosses between Whisker and Go is read as the runtime's
  bridge converts it: an `Int` handed to a narrower Go integer has to fit (an
  obligation), a `[]byte` is a `String`, a struct a value of its fields, a
  trailing `error` a `Result[T, error]`, and a Go error is its message and, to
  `==` with a sentinel, its identity (see [Errors held from
  Go](#errors-held-from-go)).
- **The models of the standard library.** The standard library is not read;
  what a proof says of a call into it rests on a model written for verify, each
  compared with Go by Whisker's own tests: `strings`, `unicode` and
  `unicode/utf8` (on strings of every kind and on every rune; the Unicode
  tables are checked against the toolchain's version), `regexp` (the patterns
  it supports, against Go's matcher), `encoding/json` (`Marshal`, `Unmarshal`
  and `Valid` of the types it supports, on the tests' types and texts), and
  `time` (dates, durations and zones it supports, function by function, on
  dates that cross the edges of months, years and leap years). What a model
  leaves out is refused, never assumed.
- **The models of your Go interfaces.** A [model of a Go
  interface](#a-model-of-a-go-interface) is taken as it is written: no
  implementation is checked against it. Each result that rests on one names it.

A contract that is only [tried](#go-that-is-only-run) has no proof, and is not
reported as one.

Two things are outside every proof: what the solver is not asked (a function
skipped, under `-strict` a failure), and whether the contract is the rule that
was wanted, which a person decides.

The playground has no Go toolchain, so it reaches only the Go packages built
into it: `strings`, `strconv`, `math`, `unicode`, `unicode/utf8`, `regexp`,
`encoding/json` and `time`. They are called as above, through the same bridge,
but it reads no Go, so every call of one is an effect there: a pure `fn` that
calls `strings.toUpper`, which `whisker run` takes, is refused. Any other `import go`, a pinned one
(`@version`) included, is refused before the program runs, so that nothing it
printed comes first; the refusal lists the packages the playground has and the
command that runs the program with them all, `whisker run file.wsk`.

#### A model of a Go interface

A Go function that takes an interface calls methods whose Go may be a database or
a network. A `model` says, with Whisker functions, what those methods do, and the
function can then be called with no implementation at all:

```ebnf
ModelDecl   = "model" identifier "." identifier "for" TypeExpr newline
              ModelMethod { ModelMethod } .
ModelMethod = identifier "=" identifier newline .
```

`model` is written at the start of a line of the top level, names an interface of
a package imported with `import go`, and the type of the model's state. Each line
below it names a method, spelled as Whisker spells a Go name (`Get` is `get`),
and the function that stands for it.

```go
package counter

import "errors"

type Counter interface {
	Get() int
	Add(n int) error
}

var ErrNegative = errors.New("cannot add a negative number")

func Bump(c Counter, n int) (int, error) {
	if err := c.Add(n); err != nil {
		return 0, err
	}
	return c.Get(), nil
}
```

```whisker
import go "example.com/app/counter"

type Tally struct {
  total Int
}

model counter.Counter for Tally
  get = tallyGet
  add = tallyAdd

fn tallyGet(t Tally) (Tally, Int) {
  (t, t.total)
}

fn tallyAdd(t Tally, n Int) (Tally, Result[Unit, error]) {
  if n < 0 {
    (t, Err(counter.errNegative))
  } else {
    ({t | total: t.total + n}, Ok(()))
  }
}

effect fn show() {
  match counter.bump(Tally(1), 2) {
    (after, Ok(total)) => print(toString(total) + " " + toString(after.total)), // 3 3
    (_, Err(e)) => print(e)
  }
}
```

**A model function** takes the state and then what the method takes, and gives
`(State, R)`: the state afterwards and the method's result. A method that only
reads gives the state it was given. `R` is what a call of a Go function with the
same results has: a `(T, error)` is `Result[T, error]`, an `error` alone is
`Result[Unit, error]`, no result is `Unit`, and several are a tuple. A leading
`context.Context` is not passed to the model. The function is a function of the
program, not generic and with no side effects, and all its parameters and its
result are written; the checker holds them to the method.

**`error`** is the type of a Go error, as the `Err` of a Go call holds it (see
[Errors held from Go](#errors-held-from-go)). A program with a model may write
it. An `Err` a model answers has to hold a Go error, such as a sentinel
`pkg.errX`: a `String` is not one.

**A call** of a Go function that takes the interface passes a state where the
interface goes, and answers `(the state afterwards, what the call answers)`. So
the type of `counter.bump` in a program with this model is
`(Tally, Int) (Tally, Result[Int, error])`. Without a model it is what it always
was. The call is a call of Go like any other: it has side effects unless the Go function is [pure](#go-functions-that-are-pure), and then a pure function, and so a contract, may call it. The function
passes `Bump` a Go value that implements `Counter` by calling the model
functions, each call replacing the state the next one is given; the state
answered is the one when the function returned. Such a function can only be
called, also through a pipe, not held as a value.

**An interface in a field of a struct** works as it does in Go: a constructor
that takes the interface is called with a state, like any function that takes
it, and the struct it answers holds the model. The struct does not hold the
state, since a value does not change: a call of one of its methods, or of a
function that takes the struct, is given the state as an argument of its own,
right after the struct, and answers `(the state afterwards, what the call
answers)`:

```go
type Service struct { repo Repo }

func NewService(r Repo) *Service { return &Service{repo: r} }

func (s *Service) Owner(ctx context.Context, id string) (string, error) { return s.repo.Get(ctx, id) }

func OwnerOf(s *Service, id string) (string, error) { return s.repo.Get(context.Background(), id) }
```

```whisker
(st, s) := svc.newService(Shelf({"a": "kim"}))
(st1, r1) := s.owner(st, "a")          // a method: the state comes first
(st2, r2) := svc.ownerOf(s, st1, "a")  // a function: the state comes after the struct
```

This holds of every call of a method of a struct with a field, exported or not,
whose type is an interface the program has a model of, one that does not use
the field too, and of every function that takes the struct or a pointer to it.
A field left `nil` is `nil`: calling it is Go's panic, and the state comes back
as it was. A struct that holds another implementation (one the Go code made, or
a wrapper around the model) ends the program with a defect that names the
field, since there is no state to follow there; so does Go calling the model
outside a call that was given a state. The field is looked at when the call
starts: Go code that puts another implementation in it during the call is
stopped by the next call, not by that one. Calls at the same time on one struct
each have their own state, one after the other. Such a method or function can
only be called, not held as a value or named after a `|>`.

**Methods not listed** need no line. Go calling one of them ends the program with
a defect that names the method.

Not supported: a call that is given two interfaces that have a model, each a
parameter or a field of a struct; a method of a Go value that takes a modeled
interface, where the value does not hold one; an interface in a field of a
struct that is itself in another value (a field, an embedded struct, a slice),
or of a struct type with no name (`func Read(s struct{ Repo Repo })`);
and a model of a method that is variadic or takes an `error`, or of an
interface that is generic or has a method or type that is not exported. `export
go` refuses a program whose functions write `error`, as it cannot hand a Go
error out.

`whisker run` and `whisker test` call Go with the model. The playground does not
run a program with a model.

**`verify` reads Go against the model.** A Go function whose parameter is a
modeled interface is read like any other (see [Go functions that are
pure](#go-functions-that-are-pure)): the model's state is a variable of the
function, and each call of a method is a call of the model function, in Go's
order, which replaces the state. The function may hand the interface on to
another function of the module that takes it, or put it in a field of a struct,
and a function given such a struct is read in the same way: that the field is
not `nil` is an obligation of each call through it. A contract or a property about
such a call is proved, or broken by a counterexample that a run confirms. The
model function is expanded where it is called, so its `requires` is an
obligation there and its `ensures` is not assumed; it has to verify itself too.
Every result that rests on a model says so, and so does each caller that uses
such a function's contract:

```text
proved: property propAddsOnlyOwnFile
  reads Go: media.AddToList (media/media.go:18)
  rests on model: media.Store for Shelf (main.wsk:8); no implementation is checked against it
```

Such a proof counts as proved, under `-strict` and in `check`. What `verify`
does not follow is refused with its reason, and the property or function is
skipped, which `-strict` fails:

- a method the Go code calls that the model does not list;
- a call through the interface in a loop, or in the bound of one;
- a function that takes two interfaces that have a model, one that a struct
  holds counted, or that calls itself and takes one;
- using the interface other than by calling a method, comparing it with `nil`,
  putting it in a field or handing it on (kept in a variable, compared with
  another, type asserted or returned);
- a struct that holds the interface inside another value, a struct with a field
  that is not read (a `*sql.DB`, a `sync.Mutex`), and a value of a type of the
  module's put in the field or handed over as the interface;
- a context handed to a method that is not the context the function is given,
  `context.Background()` or `context.TODO()`, and an `error` handed to a method;
- an `Err` whose Go error is not known, when Go then uses it: write it with a
  sentinel `pkg.errX` or with the error a Go call gave;
- a method of a Go value that takes a modeled interface.

A call through an interface that has no model is refused as before. A Go function
that takes a modeled interface is not compared with Go compiled on drawn inputs,
as other Go functions that are read are (see [Verify](#verify)); a
counterexample is still run before it is reported. `export lean` does not read
models: it skips what uses one.

**Nothing checks an implementation against its model**, so a proof says what the
Go code does *if* every implementation behaves as the model says. A store that
can fail needs a model that can fail (a flag in the state, say): a model that
never fails proves nothing about the error paths. Concurrent calls, and one
value changed behind the interface by another holder of it, are not modeled.

#### Out-parameters: `_`

Some Go functions do not return what they find; they write it through a pointer
the caller made, as `json.Unmarshal(data, &v)` does. A program has no pointer to
make, so an argument written `_` stands for one: the bridge makes the target,
hands the function a pointer to it, and after the call gives the target's value
back as the result of the call.

```whisker
import go "encoding/json"

effect fn nameOf(text String) Result[String, String] {
  cat := json.unmarshal(text, _)?
  Ok(cat["name"])
}

print(nameOf("{\"name\": \"Tama\", \"age\": 3}"))   // Ok(Tama)
print(nameOf("{\"name\": "))                          // Err(unexpected end of JSON input)
```

What gets made depends on the Go parameter `_` lands on:

- A pointer, `*T`: a `T` is made and a pointer to it passed. What comes back is
  that `T`, read the way any Go value is.
- `any`, `interface{}`: an `any` is made and a pointer to it passed, which is
  what `json.Unmarshal`, `gob` and the decoders like them want. What was
  written is read as Go's plain values are: a `map[string]any` is a `Dict`, a
  `[]any` a `List`, a `string` a `String`, a `bool` a `Bool`, a `float64` a
  `Float` and `nil` is `()`. A JSON number is always a `Float`, as Go reads it.
- Anything else is a defect: `_ marks where a Go function writes its result, so
  the parameter has to be a pointer or any; this one is int`.

What the call answers is the out-value together with whatever the function
returns itself:

| The Go function returns | The call answers |
|-------------------------|------------------|
| nothing | the out-value |
| only an `error` | `Result[out, error]`: `Ok` of the out-value, or `Err` of Go's error |
| results `R...` | the tuple `(out, R...)` |
| results `R...` and an `error` | `Result[(out, R...), error]` |

With more than one `_` in a call, the out-values come back as a tuple in the
order they are written, ahead of the function's own results. The type of an
out-value is that of what the parameter points to (`*T` gives `T`), and a `Dynamic`
for an `any`. `_` is only an
argument of a Go call, a function of a package taken in with `import go` or a
member of a Go value; anywhere else it is a compile error: `_ marks a Go
out-parameter, so it only goes in a call to a Go function`. A Go call is an
effect, so it is made in `effect` code, as any other is.

A function field of a record or sum type the program declares is not a Go
function, so `_` is refused in a call of one as well, and the error names the
field and its record: `h.run(_)` where `run` is a field of `Handler` is a compile
error. The checker settles this from the receiver's type where it knows it; a
receiver whose type it does not know keeps the run-time check.

### Type Declarations

```ebnf
TypeDecl      = "type" identifier [ TypeParams ] ( AliasDecl | NewTypeDecl | StructDecl ) .
AliasDecl     = "=" TypeExpr newline .
NewTypeDecl   = TypeExpr newline .
StructDecl    = "struct" "{" ( { Field [ "," ] newline } | { Variant [ "," ] newline } ) "}" { TypeClause } .
TypeClause    = [ newline ] "requires" [ string ":" ] Expr .
Field         = identifier TypeExpr .
Variant       = identifier [ "=" ( [ "-" ] integer | string ) | "(" [ VariantField { "," VariantField } ] ")" ] .
VariantField  = identifier [ TypeExpr ] .
```

| Form | Meaning |
|------|---------|
| `type A = Int` | `A` is another name for `Int` |
| `type A Int` | `A` is a new type, distinct from `Int` |
| `type P struct { x Int }` | a struct |
| `type S struct { Circle(r Float), Dot }` | a sum type |
| `type Pair[A, B] struct { first A, second B }` | a generic struct (see [Generics](#generics)) |
| `type Pred[T] = fn(T) Bool` | a generic alias |

An alias is the same type as what it names, interchangeable with it everywhere,
and leaves no trace in the generated code:

```whisker
type Nickname = String
name Nickname := "Tama"
print(name + " chan")           // Tama chan
```

A new type is not interchangeable with the type it is made from: passing an
`Age` where an `Int` is wanted is a compile error. `Age(3)` makes one, and
`.value` reads the value inside. Two new types made from the same type are
still different types (see [equality](#unary-and-binary-expressions)). The
constructor is a function, so it can be bound and passed to another function,
as in `map(xs, Age)`.

```whisker
type UserId Int
id := UserId(42)
print(id.value)                 // 42
print(id)                       // UserId{value: 42}
```

A struct makes a constructor of the same name that takes the fields in order:

```whisker
type Point struct {
  x Int
  y Int
}

p := Point(3, 7)
print(p.x)          // 3
```

The constructor is a function, so it can be bound, passed to another function
and applied to some of its arguments first, as in `map(xs, Box)`.

A struct may be followed by `requires` clauses, which every value of it meets
(see [Clauses of a type](#clauses-of-a-type)). A sum type takes none.

#### Sum Types

A struct body whose first entry is a name without a type lists variants, and
the type is a sum type: each value is exactly one of the variants. Each variant
is a constructor of its own, taking its fields in parentheses; a variant with
no fields is a value rather than a function. The sum type's own name is a type,
which can annotate a parameter or a result, but not a constructor. A variant's
field may leave its type out, as a lambda parameter may.

```whisker
type Shape struct {
  Circle(radius Float)
  Rect(w Float, h Float)
  Dot
}

fn area(s Shape) Float {
  match s {
    Circle(r) => 3.0 * r * r,
    Rect(w, h) => w * h,
    Dot => 0.0
  }
}

print(area(Rect(2.0, 3.0)))   // 6
print(Circle(1.5))            // Circle(1.5)
```

A variant prints the way it is written and compares by value; two variants of
the same sum type are always comparable, and different variants are unequal. A
variant's name shares the namespace of types. [Constructor
patterns](#constructor-patterns) reach what a variant carries; a field may also
be read with `.` when every variant has it.

#### Sum types with values

A variant may stand for an `Int` or a `String`, written after `=`. A sum type
whose variants stand for values has two functions made for it, named after the
type with its first letter in lower case:

| Function | Type | |
|----------|------|---|
| `levelCode` | `fn(Level) Int` | the value a variant stands for; total |
| `levelFrom` | `fn(Int) Option[Level]` | the variant a value stands for; `None` when none does |

```whisker
type Level struct {
  Debug = 0
  Info            // 1
  Warn = 10
  Error           // 11
}

print(levelCode(Error))    // 11
print(levelFrom(1))        // Some(Info)
print(levelFrom(2))        // None

type Color struct {
  Red = "red"
  Green = "green"
}
print(colorFrom("red"))    // Some(Red)
```

A sum is one that stands for values when at least one of its variants says a
value; a list of names alone (`type Level struct { Debug, Info }`) is an
ordinary sum and gets no functions. In one that does, a variant written without
a value is the number after the one before it, and the first is 0. A `String`
has no next one: in a sum of strings every variant says its own. These
are errors:

- two variants that stand for the same value, which would leave `from` with two
  answers;
- a sum that mixes `Int` and `String` values, or whose variants carry fields;
- a value that is not an integer or a string literal, or a variant after the
  largest `Int` without a value of its own;
- a type whose functions would read as tests: a type called `Test…`, `Prop…`,
  `Fuzz…` or `Example…` would be given `testXCode`, which the test runner takes
  for a test.

Both functions are pure, and `levelFrom(levelCode(x))` is always `Some(x)`. The
numbers are the order written, so inserting a variant in the middle renumbers
the ones after it; write the value (`Warn = 10`) wherever it is stored or sent.

### No methods or interfaces

The language has no methods and no interfaces. Everything is a plain function:
a value's behaviour is a function that takes the value as its first argument.
`x.field` reads a field, and a field that holds a function is called with a
dot, `h.run(x)`; a member of a value held from Go is Go's, and is called with a
dot as before.

Writing a method, `fn (c T) name(...)`, or an interface, `type T interface {
... }`, is a compile error that says what to write:

```text
methods are gone: write a function that takes the value as its first argument, e.g. fn area(s Shape) Float, and call it as area(s) or s |> area
interfaces are gone: use a sum type for a closed set of cases, or pass the function itself (a parameter of type fn(T) R)
```

A call such as `c.show()` on a value of a type the program declares, where
`show` is not a field, gives the first. The forms to use instead:

```whisker
type Cat struct { name String, age Int }

// A function over the value, called plainly or with the pipe.
fn show(c Cat) String { c.name + " (age " + toString(c.age) + ")" }
print(show(Cat("tama", 2)))     // tama (age 2)
print(Cat("tama", 2) |> show)   // tama (age 2)

// A sum type for a closed set of cases, taken apart with match.
type Shape struct { Circle(r Float), Rect(w Float, h Float) }
fn area(s Shape) Float {
  match s { Circle(r) => 3.14 * r * r, Rect(w, h) => w * h }
}

// The function itself, when the behaviour is the caller's to choose.
fn describe(label fn(Cat) String, c Cat) String { label(c) }
print(describe(show, Cat("tama", 2)))
```

### Generics

A function, a struct or sum type, and an alias may take *type parameters*, in
brackets after the name. A type parameter stands for one type, chosen at each
use.

```ebnf
TypeParams = "[" TypeParam { "," TypeParam } "]" .
TypeParam  = identifier [ Constraint ] .
Constraint = "comparable" | "ordered" .
```

```whisker
type Option[T] struct {
  Some(value T)
  None
}

type Pair[A, B] struct { first A, second B }
type Pred[T] = fn(T) Bool

fn id[T](x T) T { x }

fn mapOption[A, B](o Option[A], f fn(A) B) Option[B] {
  match o {
    Some(x) => Some(f(x)),
    None => None,
  }
}

fn maxOf[T ordered](a T, b T) T { if a > b { a } else { b } }

print(mapOption(Some(20), fn(x) { x + 1 }))   // Some(21)
```

**Inference.** There is no way to write the type arguments of a call: `f[Int](x)`
would be an index. They are inferred, at each call, from the arguments, from
the first to the last: each parameter's type is matched against the type of the
argument given for it, and the first argument to fix a type parameter decides
it. A lambda written as an argument takes the types of its unannotated
parameters from what is known by then, so `mapOption(o, fn(x) { x + 1 })` has
an `x` of whatever `o` holds. A constructor of a generic type infers its type
arguments from its fields: `Some(1)` is an `Option[Int]`, `Pair(1, "a")` a
`Pair[Int, String]`. A type parameter nothing determines (`None` alone, an
argument of unknown type) is left unknown, and the type is then as the
gradual rules make it: an unknown type fits anything, so `None` is an
`Option[Int]` wherever one is wanted. Inference never fails, it falls back to
unknown. A call whose arguments disagree, `f(1, "a")` for `fn f[T](a T, b T)`,
is an error at the argument that disagrees.

**Opaque type parameters.** Inside a generic function a type parameter is
exactly that: a type nothing is known about. A value of type `T` can be passed,
returned, stored in a struct, and handed to another function, and that is all.
It has no operators. `==` and `!=` need the constraint `comparable`, the
ordering operators need `ordered`, which is `comparable` as well; the numbers
`Int` and `Float` are `ordered`, and a function is not `comparable`. A call is
refused when the type inferred for a constrained parameter does not satisfy it:

```whisker
fn same[T](a T, b T) Bool { a == b }
// error: cannot use == on T: a type parameter allows no operators unless it
// is constrained; write [T comparable]
```

`comparable` and `ordered` mean this only after a type parameter's name; they
are ordinary names anywhere else.

**Types.** Type arguments nest and combine with every other type form:
`List[Option[T]]`, `fn(A) B`, `Dict[T]`. `List[Int]` fits `List` and the other
way round, as an unknown type fits anything; `List[Int]` does not fit
`List[String]`, nor `Option[Int]` an `Option[String]`. Matching on an
`Option[Int]` binds the variant's fields at `Int`, and the match must still
cover every variant. A generic alias is a template: `Pred[Int]` is `fn(Int) Bool`.
A type parameter stands for no effect: a function type with type parameters
keeps its `effect` marker as written.

**Erasure.** Type parameters exist only while the program is checked. A generic
function is generated once, and takes and gives values of no known type, so
every instantiation behaves as the same function would if no types were
written; where typed code calls one, the arguments and the result are converted
at the call. A generic function is not translated by `export lean` or checked
by `verify`; both say it is skipped, and why.

The list functions have generic signatures that the checker uses for their
results: `map(xs, f)` is a `List[B]` for an `f` from `A` to `B`, `filter` and
`tail`, `append`, `reverse` and `sort` give a `List[A]` back, `fold` gives what
its accumulator is, `head` and `find` give an `Option[A]`, and `unwrapOr` gives
the `A` of an `Option[A]`.

### Prelude

Two types are predeclared, which a program uses without importing or declaring them. They are written here as the sum types a program could declare itself, and the checker, the code generator and the interpreter know them as they know any other:

```whisker
type Option[T] struct {
  Some(value T)
  None
}

type Result[T, E] struct {
  Ok(value T)
  Err(error E)
}
```

`Option[T]` is a value that may be missing, in place of a nil: `head(xs)` and `find(xs, f)` give one, and `unwrapOr(opt, default)` takes the value out of it (see [Built-in Functions](#built-in-functions)). `Result[T, E]` holds a value or an error of type `E`. Both are matched, constructed and inferred as any [generic sum type](#generics): `Some(1)` is an `Option[Int]`, `Ok(1)` a `Result[Int, _]` and `Err("no")` a `Result[_, String]`, with the unknown part filling in from where they are used, and a `match` must cover every variant.

```whisker
fn firstEven(xs List[Int]) Option[Int] {
  find(xs, fn(x) { x % 2 == 0 })
}

print(match firstEven([1, 3, 4]) { Some(n) => n, None => -1 })   // 4
print(unwrapOr(head([]), 0))                                      // 0
print(head([7, 8]))                                                // Some(7)
```

`Result[T, E]` is one ordinary sum, whatever `E` is, and there is no other result type. `?` works on it and on an `Option` (see [Try](#try)).

```whisker
fn parseAge(s String) Result[Int, String] {
  if s == "" { Err("empty") } else {
    Ok(len(s))
  }
}

fn describe(r Result[Int, String]) String {
  match r {
    Ok(n) => "age " + toString(n),
    Err(why) => "no age: " + why,
  }
}
```

**Names a program may declare.** The two types are held under internal names (`__Option` and `__Result`, with `__Some`, `__None`, `__Ok` and `__Err`) that a program cannot write: a name that starts with `__` is refused. They are shown as `Option`, `Some`, `None`, `Result`, `Ok` and `Err`. A program may therefore declare a type called `Option` or `Result`, or variants called `Some`, `None`, `Ok` and `Err`, without touching the built-in ones: its own `Option` and the built-in one are two different types, and `head` answers the built-in `Option` whatever the program declares. Inside such a program the program's own names are what `Option` and `Some` mean; a built-in is reached through a function that returns one (`head`, `find`, `get`, `parseInt`).

### Expression Statement

Any expression can stand as a statement, but its value must not be left
unused. In every block (a function body, a lambda body, the branches of an `if`,
the arms of a `match`, and the top level of a program) each expression statement
except the block's last has to have type `Unit`; the last one is the block's
value (see [Function Declaration](#function-declaration)). An expression statement of any other type is a
compile error that names the type and the two ways out:

```text
error: this Result[Int, String] is never used: use it, or write _ := … to discard it
```

Use the value (bind it, pass it on with `?`, take it apart with `match` or
`unwrapOr`), or discard it on purpose with `_ := …`. `_` binds nothing, so it may
be written as often as is wanted in one scope, and it cannot be read. A
statement `f(x)?` is judged by the type the `?` unwraps to.

The rule has these edges:

- A program has no value, so at the top level the last expression is not
  exempt: every top-level expression statement must be `Unit`.
- A function that declares no result type, or declares `Unit` (so an `effect fn`
  with none), has no value either, so its last expression is checked like the
  others. A function that declares a result returns its last expression.
- An expression of unknown type (gradual typing) is not refused; only a known
  type other than `Unit` is.
- Assertions (`assert`, `assertEq`, ...), `seed` and `each` give `Unit`, so they
  may stand as statements. `assertViolates` answers with the report of a broken
  contract, which is a value: use it or discard it.

```whisker
fn check(x Int) Result[Int, String] {
  if x < 0 { Err("negative") } else {
    Ok(x)
  }
}

effect fn runChecks(x Int) Result[Int, String] {
  v := check(x)? // a failure ends runChecks here
  print("checked")
  Ok(v)
}
```

## Built-in Functions

Built-ins are [predeclared identifiers](#predeclared-identifiers) and can be
rebound. The [standard library reference](stdlib.md) describes each one.

| Function | Purpose |
|----------|---------|
| `print(args...)` | print values |
| `exit([status])` | end the program |
| `len(v)` | length of a string, list or dict |
| `head(list)` | the first element as an `Option`: `Some(first)`, or `None` for an empty list |
| `tail(list)` | everything after the first element |
| `find(list, fn)` | the first element `fn` accepts as an `Option`: `Some(element)`, or `None` |
| `get(dict, key)` | the value under `key` as an `Option`: `Some(value)`, or `None` when the key is not there |
| `put(dict, key, value)`, `remove(dict, key)` | a new dict with `value` under `key`; a new dict without `key` |
| `unwrapOr(opt, default)` | the value in `Some(value)`, or `default` for `None` |
| `append(list, value)` | a new list with `value` at the end |
| `map(list, fn)` | transform each element |
| `filter(list, fn)` | keep the elements `fn` accepts |
| `fold(list, init, fn)` | fold a list into one value |
| `flatMap(list, fn)` | map, then join the lists `fn` gives |
| `each(list, fn)` | call `fn` on each element for its effects |
| `range(start, end)` | the integers from `start` up to, but not including, `end` |
| `keys(dict)` | the keys of a dict, sorted |
| `parMap(list, fn)`, `par2(f1, f2)` ... `par8(f1, ..., f8)` | `map` on several cores; two to eight functions run at once, as a tuple |
| `sort(list)`, `reverse(list)` | a sorted copy; a reversed copy |
| `partition(results)` | a list of `Result`s split into `(values, errors)`, each in order |
| `upper(s)`, `lower(s)`, `trim(s)` | change case; strip whitespace |
| `toBytes(s)` | the bytes of a string, each 0 to 255, as a `List[Int]` |
| `toRunes(s)`, `runesToString(cs)` | the code points of a string as a `List[Rune]`; the runes as a string |
| `runeToInt(c)`, `intToRune(n)` | a `Rune` as an `Int`; an `Int` as an `Option[Rune]`, `None` when it is not a code point |
| `replace(s, old, new)`, `pad(s, width)` | replace text; pad with spaces |
| `contains(s, sub)` | whether `s` contains `sub` |
| `indexOf(s, sub)` | character offset of `sub` in `s`, or `-1` |
| `split(s, sep)` | split `s` around `sep` |
| `join(list, sep)` | join strings with `sep` |
| `slice(s, start, end)` | substring by character position |
| `parseInt(s)` `parseFloat(s)` | text to an `Option[Int]` or `Option[Float]` |
| `toString(v)` | any value as it prints |
| `toFloat(n)` `truncate(x)` | `Int` or `UInt` to `Float`, `Float` to `Int` |
| `toUInt(n)` `toInt(u)` | `Int` to an `Option[UInt]`, `UInt` to an `Option[Int]` |
| `decode(d, v)`, `asInt`, `field(name, d)`, ... | read a `Dynamic` with a decoder (see [Decoders](#decoders)) |
| `assert(cond [, msg])` | test assertion |
| `assertEq(got, want [, msg])` | test assertion |
| `assertNot(cond [, msg])` | test assertion |
| `assertViolates(fn)` | passes when `fn()` breaks a contract, and gives the report (see [Looking at a violation](#looking-at-a-violation)) |
| `test(name, body)`, `describe(name, tests)` | a test, a group of tests, in a test file (see [Tests](#tests)) |
| `seed(values...)` | an example input for a property or fuzz test |

The members of an imported Go package are named after the package:
`strings.toUpper`, `os.readFile`, `http.get`, ... An initialism is lowercase
with its word (`time.rfc3339`, `json.htmlEscape`): the compiler matches the spelling against
the package's exported names.

### Tests

In a `*_test.wsk` file, a test is a value of type `Test`. `test(name, body)`
makes one from a `String` name and a function that takes nothing, and
`describe(name, tests)` makes one from a name and a `List[Test]`, whose tests
are shown under it as `group / test`. Making a test runs nothing, so it is
pure, and a test can be made in the function given to `map`:

```whisker
gutter := test("ガターだけなら 0 点", fn() {
  assertEq(score([0, 0]), 0)
})

pinsBecomePoints := describe("倒したピンの数が点数になる", map([(1, 1), (5, 5), (10, 10)], fn(c) {
  (pins, want) := c
  test("{pins} 本倒すと {want} 点", fn() {
    assertEq(score([pins]), want)
  })
}))
```

- `whisker test` runs the file's top level, then every value of type `Test`
  bound to a name there, in the order they are bound, and the tests of a
  `describe` in the order of its list. One test that fails does not stop the
  others. A `describe` is not counted; each `test` is.
- A test made and not bound is a compile error (`this Test is never used: bind
  it, as name := test(...)`), and so is a `List[Test]` bound at the top level,
  which nothing would run, whether it is bound by name or taken out of a tuple:
  put it in a `describe`. `_ := test(...)` discards a
  test.
- The body is an effect context. It fails through `assert`, `assertEq`,
  `assertNot`, `assertViolates`, a failure that `?` meets in it, or a defect,
  never through a value it returns other than a `Result` or an `Option`: a body
  whose last expression has any other value is a compile error. A body that
  ends in a `Result` or an `Option`, as one whose `?` makes it, fails on an
  `Err` or a `None` and passes on an `Ok` or a `Some`.
- In a name written as a string literal directly as the first argument of
  `test` or `describe`, `{x}` is replaced by the value of the binding `x` in
  sight where the call is written, as `toString` writes it, so a `String` comes
  without quotes. `{{` and `}}` are `{` and `}`. Any other brace, a name not in
  sight (`unknown name {x} in test name`) and an empty name are compile errors.
  A placeholder that names a function is a compile error too. A name given in
  any other way, a binding or `toString(n) + "..."`, is taken as it is. A name
  that comes out empty when the test is run, given that way or as a literal
  such as `"{x}"` with `x` bound to `""`, fails the test without running its
  body.
- A character that cannot be seen, such as a newline, is shown as its escape,
  so each test keeps to one line. When two tests of a file are shown with the
  same name, the second and later ones get ` #2`, ` #3`, ..., skipping a number
  another test's name already has.
- `test`, `describe` and `Test` are only for test files. They are predeclared,
  not reserved: a binding named `test` hides the builtin.
- A function named `testXxx` (followed by a capital or a digit) is a compile
  error that shows the test to write instead: `testScore is no longer run as a
  test: write score := test("testScore", fn() { ... })`.

A function of a test file that the runner calls, one whose name starts with
`prop`, `fuzz` or `example` (followed by a capital or a digit), fails through
`assert`, `assertEq`, `assertNot` or an error that `?` passes up, never through
a value it returns, so writing a return type on it (`Bool`, or even `Unit`) is a
compile error: `example function exampleEq returns nothing: state what it checks
with assert`. Without a return type, a last value that is not used is the usual
"never used" error.

### Property tests

In a `*_test.wsk` file, a function named `propXxx` is a property. `whisker test`
runs it on generated inputs and reports the first that makes it fail.
`whisker verify` proves it for every input, where it can; see
[Proving properties](#proving-properties).

- Every parameter needs a type annotation, and there must be at least one. The
  types that can be generated are `Int`, `Float`, `Bool`, `String`, `UInt`, `Rune`,
  `Unit` and `List`, and, built from the generators of their parts, `Dict[T]`,
  `Option[T]`, `Result[T, E]`, tuples, and the types the program declares: a
  record, a sum type, a new type and an alias, generic ones at the arguments
  written. A `List[T]` is made of elements of type `T`, which may be any of these
  types, a `List` included (`List[String]`, `List[List[UInt]]`), and a failing list is shrunk
  by shrinking its elements too; a `List` with no type argument is a list of
  Ints. A type that holds a function, a `Dynamic`, a bare `Dict`, a type of a Go
  package, a type parameter or a variant field written without a type, that
  has no value that ends (a record that holds itself), or that is never done
  being written out (an alias that holds itself, `type A = List[A]`, or a
  generic type that holds itself at larger arguments, `type Nest[T] struct {
  next List[Nest[List[T]]] }`), is refused, with the part that cannot be
  generated: `parameter b has a type (Box, which holds fn(Int) Int) that cannot
  be generated`. A fuzz function takes only `Int`, `Float`,
  `Bool`, `String`, `UInt` and `Rune`. The generated ints include the smallest and the largest `Int`, so a
  property that adds or multiplies them meets the overflow defect; the generated `UInt`s cover 0 to 2^64-1, with the largest as an edge. The generated `Rune`s are code points, never a surrogate (the generator's choice, not a limit of the type).
- A record is generated field by field. A sum type is generated a variant, then
  its values: the variants that do not hold the type itself come first, then
  those with fewer values, so `None` is the first `Option`, and in a recursive
  type such as `type Tree struct { Leaf, Node(left Tree, value Int, right Tree)
  }` a value goes at most four declared types deep, past which a `List` or a
  `Dict` is empty and a sum takes only the variants that lead to an end. A
  `Dict` has 0 to 20 keys, the empty one first, and a tuple is generated element
  by element. Each part starts at its edges, as an `Int` does: a sum walks
  through every edge of each variant's values, in the order of the variants,
  before it draws (`None`, `Some(0)`, `Some(-1)`, ... up to `Some` of the
  largest `Int`).
- A failing value of these kinds is shrunk: a variant toward one with fewer
  values (`Some(x)` toward `None`) and toward a value of its own type that it
  holds, then its values; a record field by field, a tuple element by element,
  and a `Dict` by dropping keys and shrinking what they hold.
- An input is shown as the program writes the value: a string quoted wherever it
  is, a record and a variant as their constructor is called, `Order(0,
  [Line(1, 2)])`, `Some(3)`, `None`, a tuple `(1, "a")` and a `Dict` by its keys
  in order, `{"a": 1}`.
- An input passes when the body returns with no failed assertion or error that
  `?` passed up to it. A defect and a panic fail it too.
- It runs on 100 inputs, or `-prop-count <n>` (1 or more). Edge values come
  first. A generated string or list has 0 to 20 elements.
- `-seed <n>` fixes the inputs; a failure always prints the seed.
- A failing input is shrunk, each argument on its own, in at most 1,000
  attempts. The report shows the shrunk input, the original and the seed.
- `seed(values...)` as a statement of the body adds an example that runs first
  and is not counted. It is worked out before the generated inputs and before
  the body, so its values may not use a parameter or a name the body binds at
  its top level; a top-level name of the file may be used.
- A seed takes one value for each parameter, of exactly that parameter's
  type: `Int`, `UInt` and `Float` are never mixed, so `seed(7)` for a `UInt` is
  an error that says to write `7u`, and `seed(7.0)` for an `Int` says to
  write `7`; a `Rune` takes a rune literal, `seed('a')`. These are checked when the program is checked, so `whisker test`
  finds them without `-fuzz`.

### Fuzz targets

A function named `fuzzXxx` is a target for `whisker test -fuzz`, which hands it
to Go's fuzzer.

- There must be at least one parameter, and each needs a type annotation of
  `Int`, `UInt`, `Rune`, `Float`, `String` or `Bool`: the types Go's fuzzer makes
  (a `Rune` is made from an `int32`, and what is not a code point is mapped to
  one, so a fuzz test is given code points). Any other type, including `List`, is an error.
- `seed(values...)` as a statement of the body adds an entry to the corpus.
  The corpus is fixed before the fuzzer starts, so every value must be a
  literal: a number (with a leading `-` where it has one), a rune, a string,
  `true` or `false`. `seed(x)` and `seed(1 + 2)` are errors. Each value has exactly its
  parameter's type, as in a property.
- The bindings of the top level that the targets reach, directly or through the
  functions and bindings they use, are made before the first case. The other
  bindings and statements of the top level are not run.

## Error Model

A program meets two kinds of failure, and the language treats them differently.

An *error* is something the outside world does to a program: a missing file, text that is not a number, a server that does not answer. A correct program meets errors, so an error is a value the program can handle, and a function that can fail says so in its signature, with a `Result[T, E]` or an `Option[T]`. A *defect* is a mistake in the program itself: a function called in a way it said it would not accept, an operation that cannot be done, or an answer that breaks the function's own promise. A correct program does not make one, so nothing in the language handles it: the program stops with a report that says whose mistake it was. An error that nothing handled is reported as `error: ...`; a defect as `contract violated: ...` or by what it was.

There is no built-in type of error. An error is a value of a type the program, or a package, names. That is what lets the type of a failure say how a call can fail, and lets `match` check that every way is handled.

### Making errors

`Err(e)` makes an error from any value `e`, and `None` says that there is nothing to give. Both are plain values: building one fails nothing until it is handled or passed on. A function fails by giving one back as its last expression, or with `?` (see [Try](#try)).

A type of the program's own is the usual `e`: a type with a variant for each way the call can fail, each carrying what a handler needs to know. A message is a `String`.

What comes from outside the program is a `Result` or an `Option` as well: `parseInt` and `parseFloat` give an `Option`, and a Go function whose last result is an `error` gives a `Result[T, error]` whose `Err` is the Go error, read as `err.Error()` (a function that returns only an `error` gives a `Result[Unit, error]`, and a method that returns only an `error` gives `Ok(receiver)` on success). A conversion of something known to be a number, `truncate(3.7)`, cannot fail and is not an `Option`.

### Declaring errors

A function says which failures it has in its result type. The checker holds a function that declares a result type to it: a `?` in a body whose function does not return a `Result` or an `Option` is a compile error, and so is a failure given where another error type is declared. A function with no result type, a lambda and the top level are not held to a declaration, but `?` works in them all. A failure an operation causes, such as a division by zero or an index out of range, is not an error: it is a defect.

### Handling errors

A `Result` or an `Option` is a value like any other and is handled by what handles any sum:

- `match` takes it apart, and has to cover every variant;
- `unwrapOr(x, fallback)` takes the value out of an `Option` or a `Result`, or gives `fallback`;
- `x?` passes the failure on, and `x ? f` turns it into the error of the function that passes it on (see [Try](#try)).

There is no test of whether a value is a failure apart from handling it where it is used.

Three tools look at failures, and they differ in how many results they look at:

- `?` looks at one result and stops at the first failure: the function gives that failure back and the rest does not run.
- A `match` of a tuple, `match (a, b) { ... }`, looks at a fixed number of results together, and has an arm for each combination of them.
- `partition` looks at a list of results of any length, and gives back every `Ok` value and every `Err` error, so no failure is lost:

```whisker
fn checkAge(n Int) Result[Int, String] {
  if n < 0 { Err("negative age") } else { Ok(n) }
}
(ages, problems) := partition(map([30, -1, 41, -5], checkAge))
print(ages)      // [30, 41]
print(problems)  // [negative age, negative age]
```

```whisker
fn divide(a Int, b Int) Result[Int, String] {
  if b == 0 { Err("division by zero") } else { Ok(a / b) }
}

print(unwrapOr(divide(10, 0), 0)) // 0
print(match divide(10, 0) { Ok(n) => toString(n), Err(why) => "no: " + why })
// no: division by zero
fn twice(a Int, b Int) Result[Int, String] {
  h := divide(a, b)?
  Ok(h * 2)
}
print(unwrapOr(twice(8, 2), 0)) // 8
print(unwrapOr(twice(8, 0), -1)) // -1
```

### Reporting errors

An error that nothing handles and that reaches the top of the program, through a `?` there, ends it, and is written to standard error prefixed with the position of the statement that was running, in the same `file:line:column` form the compiler's own errors use:

```text
probe.wsk:12:3: error: open /no/such/file.txt: no such file or directory
```

An `Err` of a `String` reports the text, an `Err` of a value of another type reports it as it is written, with its type's name and its fields, and a `None` reports that `?` met a `None` with no reason to give.

### Defects

A *defect* is a mistake in the program itself, which a correct program does not make. It is not a value: nothing handles it, and it ends the program with exit status 3 and a report. There is no form that catches a defect and carries on; the test runner and the playground are the places that stop at one without ending the process. The defects are:

- a broken `requires` or `ensures` (see [Contracts](#contracts)), reported as `contract violated: ...` with a report that says whose mistake it was;
- an operation that cannot be done: a division by zero, an integer overflow (a result that does not fit in an `Int`), an index out of range (or a key of the wrong kind), recursion that is too deep, a number that has no integer to give;
- a builtin used wrongly: `len(42)`, a `sort` of mixed kinds, `replace` with an empty `old`, a call into a Go package made with the wrong kind of value or a method it does not have;
- a name read before it is bound.

A failed `assert`, `assertEq` or `assertNot` is not a defect: it fails the test it is in, and ends a program with status 1.

What an error is and what a defect is decides how a condition is written: a condition that depends on outside input is checked and given back as an `Err`, and a contract guards what lies behind that check. See [Contracts or errors](#contracts-or-errors).

A program's exit status says how it ended:

| Status | Meaning |
|--------|---------|
| 0 | ran to the end, or `exit(0)` |
| 1 | an error nothing handled (a `?` at the top of the program, a failed `assert`), a build that failed, or a test run with a failure |
| 3 | a defect: a contract was broken, an operation could not be done, a builtin was misused |
| any other 0 to 255 | what the program gave to `exit` |
| 2 | never used by Whisker: the Go runtime ends a program with 2 for a panic of its own, for example one in a goroutine of a package taken in with `import go` |

## Truthiness

There is none. A condition is a `Bool`: the condition of `if`, the guard of a
`match` arm, and the operands of `!`, `&&` and `||`. Where the checker can tell
that one is not, the program is rejected, so write the comparison out
(`n != 0`, `len(s) > 0`). Where the type is not known until the program runs
(an unannotated lambda parameter, say), the value is checked when it is used,
and one that is not a `Bool` is a defect: `error: condition must be Bool, got Int`.
`&&` and `||` always give a `Bool`.

The assertions `assert` and `assertNot` are the one
place a value stands for a condition without being a `Bool`: they pass for any
value except `false`, `()`, zero, `""`, an empty list or dict
(and the reverse).

## Program Structure

A Whisker program is a single `.wsk` file holding a sequence of top-level
statements: imports, type declarations, functions, bindings,
expression statements, [models of Go interfaces](#a-model-of-a-go-interface) and
[invariants of Go loops](#an-invariant-of-a-go-loop), which say something to
`whisker verify` and do nothing when the program runs. There is no `main` function: the top-level statements
run in order, from the top of the file. Functions and types may be used above
the line that declares them; a top-level binding may be read by a function
above it, but has its value only once its line has run (see
[Binding](#binding)).

The `whisker` command transpiles the program to a Go `package main`: functions
and types become Go declarations, and the top-level statements become the body
of Go's `main`. `whisker transpile` shows that Go source, and `whisker build`
compiles it into a native binary. `whisker export go` writes it as a package
for a Go module to import instead (see [A Go package](#a-go-package)).

A file named `foo_test.wsk` is a test file; `whisker test` reads `foo.wsk`
alongside it, and runs the tests bound at its top level and its
`exampleXxx`, `propXxx` and `fuzzXxx` functions (see the [standard library reference](stdlib.md#test-files)).

### A Go package

`whisker export go <file> -o <dir> [-package name]` writes a `.wsk` file as a
Go package, one file in `<dir>`, for the Go module `<dir>` is in to import: its
import path is that directory's within the module. The package is named after
the file, lower-cased, with everything that is not a letter or a digit left out
(`order-rules.wsk` is `package orderrules`); `-package` names it otherwise. A
name that is not a Go identifier, is a Go keyword, or is `main` is refused, and
so is `init`, which Go builds but cannot import unless the import renames it
(`init` must be a func); so is a file name that makes none, with a message
saying to give `-package`.
The package is written to `<name>.go`, so a name the go command would not
build as the package is refused too: one that starts with `_`, ends in `_test`
(a test file), or ends in `_` and a system or an architecture, such as
`rules_windows` or `rules_arm64` (built only there).

The file is type-checked with purity checked strictly, as `verify -strict` does
(see [Pure Functions and Effects](#pure-functions-and-effects)), and a file
with an error is refused with it. Contracts are not verified here: run
`whisker check` (or `whisker verify`) for that, as CI does. So a function that cannot be shown
to have no side effects, because it calls a method of a Go value or a value
whose type is not known, has to be declared `effect fn`: left unmarked it is an
error that names it (`function note is pure, so it cannot call
os.stdout.writeString, ...; declare it as effect fn`), and declared, it is
skipped as any `effect fn` is. Nothing new is written in the language to export
a function:

- **Every pure top-level function is exported**, under its name with the first
  letter upper-cased: `checkPassword` is `CheckPassword`. A function that cannot
  be, because its name has no upper-case first letter, fails the command.
- **An `effect fn` is not exported**, and is named on standard error as
  `skipped: f (has side effects, which stay in the Go service)`: effects belong
  to the Go service, and what is exported is what can be proved. Its code is
  still in the package, unexported.
- **A generic function is not exported** either, since its type parameter is
  no one Go type: it is named on standard error as `skipped: pick (is generic,
  and its type parameter T is no one Go type)`, and it does not fail the
  command. Its code is in the package, so the exported functions that call it
  work as they do in Whisker (`fn clamp(n Int) Int { pick(n > 100, 100, n) }`
  is exported as `Clamp`).
- **The top level.** Its bindings, which the functions may read, run once, in
  the package's `func init`, in the order of the file. A binding whose value
  has side effects (it calls an `effect fn`, `print`, a Go function that is not
  pure, or a method of a Go value, say) would have them in the Go service as it
  imports the package, so it fails the command, naming the binding and what has
  the effect:
  `error: Cannot export the binding base to Go: it is run as the package is
  loaded, and it would call loud, which has side effects`. Every other
  top-level statement (a `print`) is left out and named on standard error as
  `skipped: the statement at line N (...)`, and so is a test, a property, a
  fuzz target or an example (`exampleXxx`): `skipped: exampleAdd (is a test,
  which a package does not run)`.
- **Names.** A function, binding or parameter may have a name Go predeclares
  (`make`, `len`, `panic`, `any`, `int64`) or `fmt`: its unexported code is
  renamed in the package, and the exported function keeps its upper-cased name
  (`fn make` is `Make`). So is a type or variant named `rt` (the runtime the
  package imports), `fmt` or as Go predeclares: `type rt struct` is the Go
  type `rt_kw_rt`. A type parameter is given a fresh name, so that one named as
  Go predeclares or as a type of the package hides nothing: `type Box[any]` is
  `type Box[__T1 any]`.

Values cross between Go and Whisker as the bridge of `import go` converts them,
and the package converts at the boundary of each exported function:

| Whisker | Go |
|---------|----|
| `Int`, `UInt`, `Float`, `Bool`, `String`, `Rune` | `int64`, `uint64`, `float64`, `bool`, `string`, `rune` |
| `Unit` | no result, or just `error` for `Result[Unit, E]`; `struct{}` inside a struct, a tuple, a list or a parameter |
| `List[T]` | `[]T` |
| `Dict[V]` | `map[string]V` |
| a tuple `(A, B)` | `Tuple2[A, B]`, with fields `V0`, `V1`; up to `Tuple8` |
| a record `type Order struct { total Int }` | `type Order struct { Total int64 }`: the fields upper-cased |
| a new type `type UserId Int` | `type UserId int64` |
| a sum type `type Shape struct { Circle(radius Float), Dot }` | `type Shape interface { ... }`, and `type Circle struct { Radius float64 }`, `type Dot struct{}` |
| `Option[T]` | the sum type `Option[T]`, of `Some[T]{Value}` and `None[T]{}` |
| an alias | the type it names |

The Go types are generated in the package, for the types its exported functions
reach, and a generic record or sum is a generic Go type (`Pair[A, B]`). A sum
type's interface has one unexported method, so its variant structs are the only
types that satisfy it: a Go caller takes a value apart with a type switch,
`case rules.Circle:`, and cannot make one that is none of the variants. A
variant may also be handed in by pointer; a nil one, or a nil interface, is a
defect.

**`Result[T, E]`** returned by an exported function is `(T, error)`. An `Ok(v)`
is `v` and a nil error. An `Err(e)` is the zero `T` and an `*Error[E]`, a type
generated in the package whose `Value` is `e` and whose `Error()` is `e` as the
program writes it. `errors.As` gives it back given a pointer to an
`*Error[E]`, whatever `E` is: `var e *rules.Error[string]; errors.As(err, &e)`,
and `e.Value` is the `e`. When `E` is a sum type, which is a Go interface,
`errors.As` also gives the `e` itself, given a pointer to the sum type (`var pe
rules.PasswordError`). It cannot be given a pointer to any other `E` (a
`string`, a record, or one variant's struct): Go's `errors.As` takes only a
pointer to an interface or to a type that is an error, and `go vet` refuses the
call. Anywhere else, a `Result` is an ordinary sum, `Result[T, E]` of `Ok[T,
E]` and `Err[T, E]`.

**`Unit`** is written as Go writes it. A `Result[Unit, E]` returned by an
exported function is just `error`: `nil` for `Ok(())`, and an `*Error[E]` for
an `Err(e)` (`fn validate(n Int) Result[Unit, String]` is `func Validate(n
int64) error`). A function whose result is `Unit` returns nothing (`fn
mustBePositive(n Int) Unit` is `func MustBePositive(n int64)`). Where Go has to
have a type for it, inside a record, a variant, a tuple, a `List`, a `Dict`, an
`Option` or the `E` of a `Result`, or as a parameter, a `Unit` is `struct{}`:
`List[Unit]` is `[]struct{}`.

**A defect** (a broken `requires` or `ensures`, an overflow, a division by
zero) panics with a `*rt.Defect`, from `github.com/135yshr/whisker/runtime/rt`,
as a Whisker program stops there: its `Error()` is the report the program would
print, naming the clause and the values. A broken `requires`, and a defect
raised converting what Go handed in (a nil variant), name the line of Go that
made the call. The signatures stay as the functions declare them,
and a caller that wants to go on recovers the panic. Where a report says the
program was is kept for the whole process, so calls from several goroutines at
once can name each other's lines; what is checked is not affected.

**What Go cannot be handed.** A pure function that takes or gives a function, a
`Dynamic`, a `Decoder`, a value held from Go, a tuple of more than eight, or a
variant field declared without a type fails the command: each is named on
standard error with the type, `error: Cannot export apply to Go: its parameter
f is fn(Int) Int, which Go cannot be handed`, and nothing is written. So do two
things that would have one Go name, such as `fn order` and `type Order`.

**The runtime.** The package imports `github.com/135yshr/whisker/runtime/rt`,
which the importing module requires at the version of the `whisker` that wrote
the package; the package's comment says which. **Proofs**: `verify`, `prove`
and `check` prove the `.wsk`, and the package is written from the same file, so
what was proved is what is imported. Write the package again when the file
changes.

```whisker
// order-rules.wsk
type PasswordError struct {
  TooShort(min Int)
  NoDigit
}

fn unitPrice(total Int, count Int) Int
  requires count > 0
  requires total >= 0
  ensures result <= total
{
  total / count
}

fn checkPassword(p String) Result[String, PasswordError] {
  if len(p) < 8 { Err(TooShort(8)) } else { Ok(p) }
}
```

```text
whisker verify order-rules.wsk
whisker export go order-rules.wsk -o internal/rules -package rules
```

```go
price := rules.UnitPrice(1200, 3) // 400
_, err := rules.CheckPassword("short")
var pe rules.PasswordError
if errors.As(err, &pe) {
	switch e := pe.(type) {
	case rules.TooShort:
		fmt.Println("at least", e.Min) // at least 8
	case rules.NoDigit:
		fmt.Println("needs a digit")
	}
}
rules.UnitPrice(1200, 0) // panics with a *rt.Defect: unitPrice requires count > 0
```

When `E` is not a sum type, the error is read as an `*Error[E]`:

```whisker
fn half(n Int) Result[Int, String] {
  if n % 2 == 0 { Ok(n / 2) } else { Err("odd") }
}
```

```go
_, err := rules.Half(3)
var e *rules.Error[string]
if errors.As(err, &e) {
	fmt.Println(e.Value) // odd
}
```
