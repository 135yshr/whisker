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
fn greet(name String) String {
  "Hello, " + name + "!"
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

A function whose parameters and result are all `Int`, `Float`, `String` or `Bool` gets a plain Go signature and works on Go values directly; its `Int` arithmetic is still checked, so an overflow stops the program as it does anywhere else. Everything else is carried in the runtime's `Value` type.

## Test

A file named `foo_test.wsk` holds tests for `foo.wsk`. A function whose name starts with `test` is a test:

```whisker
// math_test.wsk
fn testAdd() {
  assertEq(1 + 2, 3)
}
```

```sh
whisker test
```

`whisker test` finds every `_test.wsk` file in the current directory. It can also run fuzz tests (`-fuzz`), measure coverage (`-cover`) and mutation-test your tests (`-mutate`).

A function named `propXxx` is a property: it runs on generated inputs instead of one you chose, and a failing input is shrunk to a small one. Every parameter needs a type annotation.

```whisker
// math_test.wsk
fn propUpperIsIdempotent(s String) {
  assertEq(upper(upper(s)), upper(s))
}
```

`whisker test` runs a property on 100 inputs. `-prop-count <n>` changes that, and a failure prints a seed that `-seed <n>` replays.

## Format and lint

```sh
whisker fmt -w hello.wsk
whisker lint ./...
```

## Next steps

- Take the [Tour of Whisker](../tour/): functions and effects, iteration without loops, sum types, `Result` for failures, and [contracts](../tour/#contracts), which are checked as a function runs and can be proved with `whisker verify`.
- Keep the [Quick Reference](/doc/reference/) open while you write.
- Try programs in the [Playground](/playground/) without installing anything.
