---
title: "Whisker for Meow Users"
linkTitle: "From Meow"
description: "Whisker and Meow are two spellings of one language. What changes when you move from .nyan to .wsk, and what stays the same."
weight: 3
---

Whisker shares its compiler with [Meow](https://meow.oreha.dev/). The `whisker` command is the Meow compiler reading a second dialect: the same type checker, the same code generator and the same runtime. A Meow program and its Whisker translation print the same output, and the project's tests check that they do.

What changes is how the program is spelled, plus one addition: sized integers.

## Side by side

```nyan
nyan names = ["Hoge", "Fugafuga"]

meow shout(s string) string {
  bring upper(s) + "!"
}

purr name (names) {
  sniff (len(name) > 6) {
    nya(shout(name))
  } scratch {
    nya(name)
  }
}
```

```whisker
let names = ["Hoge", "Fugafuga"]

fn shout(s string) string { upper(s) + "!" }

for name in names {
  if len(name) > 6 {
    print(shout(name))
  } else {
    print(name)
  }
}
```

## Keywords

| Meow | Whisker |
|------|---------|
| `nyan` | `let` |
| `meow` | `fn` |
| `bring` | `return` |
| `sniff` / `scratch` | `if` / `else` |
| `purr` | `for` |
| `bolt` / `slink` | `break` / `continue` |
| `peek` | `match` |
| `nab` | `import` |
| `paw(x) { … }` | `fn(x) { … }` |
| `kitty User { … }` | `type User struct { … }` |
| `pose Showable { … }` | `type Showable interface { … }` |
| `breed Name = T` | `type Name = T` |
| `collar Name = T` | `type Name T` |
| `groom User { meow show() … }` | `fn (u User) show() …` |
| `trill meow` | `pure fn` |
| `beg` / `vow` / `prey` | `requires` / `ensures` / `result` |

Whisker has 11 reserved words. Everything else Meow reserves is a predeclared name in Whisker, such as `print`, `true`, `nil` and `error`, or a contextual keyword, such as `struct`, `interface`, `pure`, `in`, `go`, `requires`, `ensures` and `result`. A program may bind those names again.

The [specification](/doc/spec/#correspondence-with-meow) maps every one of Meow's 37 keywords.

## Builtins

| Meow | Whisker |
|------|---------|
| `nya` | `print` |
| `hiss` | `fail` |
| `lick` / `picky` / `curl` | `map` / `filter` / `reduce` |
| `gag` / `is_furball` | `try` / `is_error` |
| `scram` | `exit` |
| `whiff` / `track` | `contains` / `index_of` |
| `shred` / `tangle` / `nibble` | `split` / `join` / `slice` |
| `judge` / `expect` / `refuse` | `assert` / `assert_eq` / `assert_not` |
| `catnap` / `yarn` / `hairball` | `nil` / `true` / `false` |
| `furball` / `litter` / `basket` | `error` / `list` / `dict` |
| `to_int` / `to_float` / `to_string` | `int` / `float` / `string` |

A conversion in Whisker is always the target type's name, as in Go: `int("42")`, `float(x)`, `string(n)`, `uint8(x)`.

Builtins that already have plain names, such as `len` and `upper`, are the same in both. Packages keep their members' Meow names: `file.snoop`, `http.pounce`.

## Syntax

- Comments are `//` and `/* … */`, not `#` and `-~ … ~-`.
- The pipe is `|>`, not `|=|`.
- Catching an error is `recover(x, fallback)` or `x |> recover(fallback)`, not `x ~> fallback`.
- `if`, `for` and `match` take no parentheses: `if x > 0 {`, `for i in 1..10 {`.
- A method's receiver is named in the signature, `fn (u User) show()`, instead of `self`.
- A function or method with a result type whose body is one expression returns it without `return`: `fn double(x int) int { x * 2 }`. Meow always writes `bring`.

## Sized integers

Meow has `int` and `float`. Whisker adds `int8` to `int64`, `uint` and `uint8` to `uint64`, `byte`, `rune` and `float32`. They wrap around and convert as Go's do. See [Sized integers](../tour/#sized-integers) in the Tour.

## What stays the same

- Error messages keep Meow's voice: `Hiss! Division by zero, nya~`.
- `nil` prints as `catnap`.
- The standard library is the same library, and `whisker test`, `fmt` and `lint` work as `meow test`, `fmt` and `lint` do.
- `whisker` refuses a `.nyan` file and `meow` refuses a `.wsk` one, so each file says which language it is in.
