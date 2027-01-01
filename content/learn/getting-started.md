---
title: "Getting Started with Whisker"
linkTitle: "Getting Started"
description: "Install the whisker command, then write, run, build, test and format your first Whisker program."
weight: 1
---

## Install

Whisker needs the [Go toolchain](https://go.dev/dl/), version 1.27 or later: `whisker` turns your program into Go and asks Go to compile it.

With [Homebrew](https://brew.sh/), which installs Go along with `whisker` unless Homebrew's Go is already there:

```sh
brew install 135yshr/tap/whisker
```

With Go:

```sh
go install github.com/135yshr/whisker/cmd/whisker@latest
```

Or download an archive from the [releases page](https://github.com/135yshr/whisker/releases/latest), unpack it and put `whisker` on your `PATH`. There is one for Linux and macOS (`amd64` and `arm64`, `.tar.gz`) and one for Windows (`amd64`, `.zip`), with a file of checksums beside them. Go is still needed, as above.

Check the install with:

```sh
whisker version
```

To prove contracts with `whisker verify` or `whisker check` you also need the [z3](https://github.com/Z3Prover/z3) solver, version 4.13.3 or a later 4.13, on your `PATH`: `pip install z3-solver==4.13.3.0` (in a virtual environment where the system Python refuses it). Other versions are refused. Running, building, testing and formatting do not need it.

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

A function whose parameters and result are all `Int`, `UInt`, `Float`, `String` or `Bool` gets a plain Go signature and works on Go values directly; its `Int` arithmetic is still checked, so an overflow stops the program as it does anywhere else. Everything else is carried in the runtime's `Value` type.

## Test

A file named `foo_test.wsk` holds tests for `foo.wsk`. `test` makes a test from a name and a function, and every test bound at the top level of the file is run:

```whisker
// math_test.wsk
adds := test("1 + 2 is 3", fn() {
  assertEq(1 + 2, 3)
})
```

To run the same check on several inputs, make the tests with `map` and group them with `describe`. In the name, `{x}` is the value of `x`:

```whisker
// math_test.wsk
doubles := describe("double", map([(1, 2), (5, 10)], fn(c) {
  (n, want) := c
  test("{n} doubled is {want}", fn() {
    assertEq(n * 2, want)
  })
}))
```

```text
  PASS: double / 1 doubled is 2
  PASS: double / 5 doubled is 10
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

[Tools](/learn/tools/) lists what `whisker lint` warns about, and covers mutation testing, coverage, editor colors and calling Whisker from Go.

## Next steps

- Take the [Tour of Whisker](../tour/): functions and effects, iteration without loops, sum types, `Result` for failures, and [contracts](../tour/#contracts), which are checked as a function runs and can be proved with `whisker verify`.
- Keep the [Quick Reference](/doc/reference/) open while you write.
- Try programs in the [Playground](/playground/) without installing anything.
