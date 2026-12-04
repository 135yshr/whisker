---
title: "Getting Started with Whisker"
linkTitle: "Getting Started"
description: "Install the whisker command, then write, run, build, test and format your first Whisker program."
weight: 1
---

## Install

Whisker needs the [Go toolchain](https://go.dev/dl/), version 1.27 or later: `whisker` turns your program into Go and asks Go to compile it.

With [Homebrew](https://brew.sh/):

```sh
brew install 135yshr/tap/whisker
```

With Go:

```sh
go install github.com/135yshr/meow/cmd/whisker@latest
```

Or download an archive for macOS, Linux or Windows from the [releases page](https://github.com/135yshr/meow/releases). Check the install with:

```sh
whisker version
```

## Your first program

Save this as `hello.wsk`:

```whisker
fn greet(name string) string {
  return "Hello, " + name + "!"
}

print(greet("World"))
```

Run it:

```sh
whisker run hello.wsk
# Hello, World!
```

`whisker hello.wsk` does the same.

## Build a binary

```sh
whisker build hello.wsk -o hello
./hello
```

The binary needs nothing else to run: no Whisker, no Go.

To see the Go that Whisker writes, without building it:

```sh
whisker transpile hello.wsk
```

A function whose parameters and result are all `int`, `float`, `string` or `bool` gets a plain Go signature, and its arithmetic is Go arithmetic. Everything else is carried in the runtime's `Value` type.

## Test

A file named `foo_test.wsk` holds tests for `foo.wsk`. A function whose name starts with `test_` is a test:

```whisker
// math_test.wsk
fn test_add() {
  assert_eq(1 + 2, 3)
}
```

```sh
whisker test
```

`whisker test` finds every `_test.wsk` file in the current directory. It can also run fuzz tests (`-fuzz`), measure coverage (`-cover`) and mutation-test your tests (`-mutate`).

A function named `prop_…` is a property: it runs on generated inputs instead of one you chose, and a failing input is shrunk to a small one. Every parameter needs a type annotation.

```whisker
// math_test.wsk
fn prop_add_commutative(a int, b int) {
  assert(a + b == b + a)
}
```

`whisker test` runs a property on 100 inputs. `-prop-count <n>` changes that, and a failure prints a seed that `-seed <n>` replays.

## Format and lint

```sh
whisker fmt -w hello.wsk
whisker lint ./...
```

## Next steps

- Take the [Tour of Whisker](../tour/), which ends with [contracts](../tour/#contracts): what a function needs and promises, checked as it runs, with the line between an error and a broken contract, and proved with `whisker verify`.
- Keep the [Quick Reference](/doc/reference/) open while you write.
- Try programs in the [Playground](/playground/) without installing anything.
