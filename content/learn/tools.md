---
title: "Whisker Tools"
linkTitle: "Tools"
description: "What the whisker command does beyond running and proving: lint rules, mutation testing, coverage, calling Whisker from Go, and editor support."
weight: 3
---

Beyond running, testing and proving a program, the `whisker` command finds weak spots in code and tests, and hands your functions to a Go program. The [reference](/doc/reference/#command-line) lists every command.

## Lint rules

`whisker lint` warns as `file:line:column: warning[rule]: message`, and exits 1 when it warns.

| Rule | Warns about |
|------|-------------|
| `unused-var` | a binding that is never used. Parameters, names bound by a pattern, and top-level bindings of a file that only declares things are not reported |
| `empty-block` | a function or an `if` with an empty body |
| `unreachable-arm` | a `match` arm that the arms before it already cover |
| `shadows-builtin` | a binding, a parameter or a function that takes the name of a builtin, or of a constructor the program declares |
| `shadows-outer` | a `:=` that hides a name of an outer block of the same function |

## Mutation testing

`whisker test -mutate` asks whether the tests would notice a mistake. It changes the code of `foo.wsk` in one place at a time, a *mutant*, and runs the tests of `foo_test.wsk` on each. A test that fails *kills* the mutant; one that all tests pass on *survives*, and shows something no test looks at. Name the two files, or a pattern such as `./...` to find the pairs.

The changes are: `+` and `-` swapped, `*` and `/`, `==` and `!=`, `<` and `<=`, `>` and `>=`, `&&` and `||`; a `-` or `!` removed; `true` and `false` flipped; an `Int` or `UInt` literal made 0, and 0 made 1 (`Float` literals are left as written); a string made empty, and an empty one not; an `if` condition negated; a function's value replaced with `()`; a pipe step removed; and a list pattern made to match other lengths.

With `price.wsk`:

```whisker
fn total(price Int, qty Int) Int
  requires price >= 0
  requires qty >= 0
{
  if qty >= 10 { price * qty - price } else { price * qty }
}
```

and `price_test.wsk`:

```whisker
// price_test.wsk, beside price.wsk
bulk := test("ten or more gets one free", fn() {
  assertEq(total(100, 12), 1100)
})
```

`whisker test -mutate price.wsk price_test.wsk` reports:

```text
Found 8 mutations

=== Mutation Test Results ===
Total mutants: 8
Killed: 4
Survived: 4
Mutation score: 50.0%

--- Surviving Mutants ---
  [0] swap GTE→GT at price.wsk:5:10 (price.wsk:5:10)
  [1] int 10→0 at price.wsk:5:13 (price.wsk:5:13)
  [6] replace return with nil at price.wsk:5:53 (price.wsk:5:53)
  [7] swap STAR→SLASH at price.wsk:5:53 (price.wsk:5:53)
```

No test asks about exactly 10, where `>=` and `>` differ, or about fewer than 10, the `else` branch. Surviving mutants do not change the exit status.

## Coverage

`whisker test -cover` prints the share of statements the tests ran, after the results:

```text
=== Testing price_test.wsk ===
  PASS: ten or more gets one free
coverage: 75.0% of statements
```

`-coverprofile=<file>` writes which ones ran, in the format of Go's cover profiles: each line is a file, the start and end of a stretch of code, the number of statements in it, and whether it ran (`1`) or not (`0`).

```text
mode: set
price.wsk:5.3,6.1 1 1
price.wsk:5.30,5.31 1 1
price.wsk:5.53,5.54 1 0
price_test.wsk:2.1,2.2 1 1
```

## Use it from a Go service

`whisker export go` writes the pure functions of a file as a Go package, so a Go program can call rules written and proved in Whisker. In a Go module `example.com/shop`, save this as `order.wsk`:

```whisker
fn total(price Int, qty Int) Int
  requires price >= 0
  requires qty >= 0
{
  price * qty
}
```

Write the package, and add the module its code imports, at the same version as your `whisker`. `whisker version` prints it (put `v` in front if it is not there); a `whisker` built with `go install` prints `dev`, so give the version you installed, such as `latest`.

```sh
whisker export go order.wsk -o internal/order
go get github.com/135yshr/whisker@v0.158.5   # the version of your whisker
```

Then call it from Go. Each function is exported with its first letter upper-cased, and still checks its contract on every call:

```go
package main

import (
	"fmt"

	"example.com/shop/internal/order"
)

func main() {
	fmt.Println(order.Total(120, 3)) // 360
}
```

An `effect fn` and a generic function are left out. The [specification](/doc/spec/#a-go-package) and `whisker help export` say how each type crosses to Go.

## Editor support

Syntax highlighting for Neovim and Vim is in [`editors/nvim`](https://github.com/135yshr/whisker/tree/main/editors/nvim), with the commands that install it. There is no language server.
