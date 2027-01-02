# Whisker

[Whisker](https://whisker.oreha.dev/) is a plain-spoken, purely functional programming language with Go-like syntax. You write what a function promises next to the function. `whisker check` proves that promise for every input, and `whisker build` transpiles the program to Go and builds a native binary. The two are separate steps: building a program does not prove it.

```whisker
fn clamp(x Int, lo Int, hi Int) Int
  requires lo <= hi
  ensures result >= lo
  ensures result <= hi
{
  if x < lo { lo } else if x > hi { hi } else { x }
}

print(clamp(15, 0, 10))
```

```sh
$ whisker run clamp.wsk
10
$ whisker check clamp.wsk
proved: clamp
All checks passed
```

Change the last branch to `x + 1` and the proof fails, with an input that shows why:

```sh
$ whisker check clamp.wsk
counterexample: clamp (x = 0, lo = 0, hi = 0)
  at: clamp.wsk:1
  breaks: ensures result <= hi
error: check refused this change
```

## What Whisker is

- **Functions are pure unless you say otherwise.** A function only computes a value. One that prints, reads a file or calls the network is written `effect fn`, and a pure function may not call it.
- **Contracts are part of a function.** `requires` is what the caller must give, `ensures` is what the result is. They are checked when the program runs. For a pure function, `whisker verify` proves them with the [z3](https://github.com/Z3Prover/z3) solver, so nobody writes a proof. Not everything is proved: `verify` does not prove the contract of an `effect fn`, and a pure function it cannot translate (one that calls `sort`, say) is reported as skipped. `verify` alone still exits 0 on a skipped function; `whisker check` fails on one that has a contract. A contract over a Go library that Whisker cannot translate is run on up to 10,000 generated inputs instead: `check` fails when one breaks it or too few could be run, and otherwise passes and says that the contract is not proved.
- **It is Go underneath.** A program compiles to one native binary, and `import go "net/http"` brings in any Go package.
- **A program can be several files.** `import "money"` reads `money.wsk` beside the file.
- **One command does the rest.** `whisker` runs, builds, tests, formats and lints a program.

Because a contract is short to read, Whisker suits code written by an AI agent: a person reviews the `requires` and `ensures` lines, and the machine checks the rest. A function body that breaks its contract fails the proof. The proof reads the contract as it is now, though, so deleting an `ensures` passes it; `whisker check -since <rev>` also compares the contracts with that git revision and refuses one that was removed or loosened. [Guardrails](https://whisker.oreha.dev/doc/guardrails/) explains how, and [`.claude/guardrail`](.claude/guardrail) is the guardrail this repository uses on itself.

## Try it

**In the browser.** The [Playground](https://whisker.oreha.dev/playground/) runs Whisker with nothing to install. It runs programs but does not prove contracts.

**On your machine.** `whisker` builds programs with the Go toolchain, so you need [Go](https://go.dev/dl/) 1.27 or later.

With Homebrew, which installs Go along with `whisker` unless Homebrew's Go is already there:

```sh
brew install --cask 135yshr/tap/whisker
```

With Go:

```sh
go install github.com/135yshr/whisker/cmd/whisker@latest
```

Archives for Linux, macOS and Windows are on the [releases page](https://github.com/135yshr/whisker/releases).

To prove contracts (`whisker verify` and `whisker check`) you also need z3 4.13.3 or a later 4.13 on your `PATH`: `pip install z3-solver==4.13.3.0` (in a virtual environment where the system Python refuses it), or [download z3 4.13.3](https://github.com/Z3Prover/z3/releases/tag/z3-4.13.3). Other versions are refused, and a package manager's z3 is often one of them. The other commands work without it; `whisker guard` then compares changed contracts as text, so it reports a rewritten one even when it is stricter.

Then save this as `hello.wsk` and run it:

```whisker
fn greet(name String) String {
  "Hello, " + name + "!"
}

print(greet("World"))
```

```sh
whisker run hello.wsk
# Hello, World!
```

## Commands

| Command | What it does |
|---|---|
| `whisker run <file.wsk>` | Run a program. `whisker <file.wsk>` does the same |
| `whisker build <file.wsk> [-o name]` | Build a native binary |
| `whisker transpile <file.wsk>` | Show the Go that Whisker writes |
| `whisker test [files...]` | Run the tests in `_test.wsk` files |
| `whisker fmt [-w] <files...>` | Format source files |
| `whisker lint [files...]` | Run static analysis |
| `whisker verify [files...]` | Prove the contracts of pure functions with z3 |
| `whisker guard -since <rev>` | Report contracts, effects and the Go the proofs read loosened since a git revision |
| `whisker check [-since <rev>]` | `verify -strict`, with `-since` also `guard`, and `prove -check` of each committed proof file: the one command for CI or an agent hook |
| `whisker suggest <package> [func...]` | Write candidate contracts for a Go package and try them on generated inputs; nothing is proved |
| `whisker export lean <file.wsk>` | Write pure functions and their contracts as Lean 4 |
| `whisker export go <file.wsk> -o <dir>` | Write the file as a Go package that a Go service imports, its contracts checked on every call |
| `whisker prove <file.wsk>` | Have an AI prove those contracts in Lean 4, every proof checked by Lean |
| `whisker compare <package> <old> <new>` | Show where two versions of a Go library give different results, before upgrading it |
| `whisker prove -check <proofs.lean> <file.wsk>` | Check the proofs `prove -o` wrote again, with no AI, against the source as it is |

`whisker help <command>` describes each one.

## Learn more

- [Getting Started](https://whisker.oreha.dev/learn/getting-started/): install, run, build, test and format your first program
- [Tour](https://whisker.oreha.dev/learn/tour/): the language, one feature at a time
- [Quick reference](https://whisker.oreha.dev/doc/reference/), [specification](https://whisker.oreha.dev/doc/spec/) and [standard library](https://whisker.oreha.dev/doc/stdlib/)
- [Guardrails](https://whisker.oreha.dev/doc/guardrails/): contracts and `whisker check` as a guardrail for AI-written code
- [`examples/`](examples): the programs shown on the home page and in the Playground
- [`editors/nvim/`](editors/nvim): syntax highlighting for Neovim and Vim

## Contributing

The rest of this page is for people who change Whisker itself. This repository holds both the compiler and the website at [whisker.oreha.dev](https://whisker.oreha.dev/).

### Layout

| Path | What it is |
|---|---|
| `cmd/whisker` | the `whisker` command |
| `cmd/playground` | the interpreter the site's Playground runs as WebAssembly |
| `compiler`, `internal`, `pkg` | the compiler: lexer, parser (`pkg/whisker`), checker, code generator, interpreter, formatter, linter, verifier |
| `runtime` | Go code linked into every compiled program |
| `testdata` | golden tests (`testdata/whisker`) and the programs the compiler tests run |
| `docs` | the specification, quick reference and standard library reference, and how a release is made (`releasing.md`) |
| `examples` | the programs on the home page and in the Playground, each with a `.out` file |
| `editors` | editor support: syntax highlighting for Neovim (`editors/nvim`) |
| `content`, `layouts`, `static`, `data`, `hugo.toml` | the website, built with [Hugo](https://gohugo.io/) |

Whisker was forked from [Meow](https://github.com/135yshr/meow).

### Develop the compiler

```sh
make hooks        # once: git push then runs make test first
make build        # go build -o whisker ./cmd/whisker
make test         # all the tests  (needs z3 4.13.3 or a later 4.13)
make test-update  # regenerate the golden files
make lint         # golangci-lint run ./...
make generate     # after changing the token types
make test-wasm    # the playground's tests, as WebAssembly (needs node)
```

CI runs the quick tests (`go test -short`, without z3) and the proofs, but not all of the slow tests or those that need Lean. All of them run in `make test`, so run `make hooks` once: every `git push` then runs `make test` first, and stops when it fails or when z3 is missing or not 4.13.3 or a later 4.13. A push that changes the Lean export or `prove` needs [Lean](https://lean-lang.org/install) 4.37.1 too, as CI does not run the tests that use it.

Run a program without installing:

```sh
go run ./cmd/whisker run examples/hello.wsk
go run ./cmd/whisker transpile examples/hello.wsk
```

What a change is held to is in [docs/product.md](docs/product.md), [docs/design.md](docs/design.md) and [docs/threat-model.md](docs/threat-model.md). How a release is made is in [docs/releasing.md](docs/releasing.md).

### Build the site

You need Hugo extended 0.155 or later, Go 1.27 or later, and Node.js.

```sh
scripts/sync-docs.sh    # docs/ into content/doc
scripts/build-wasm.sh   # cmd/playground into static/playground
hugo server
```

Neither output is committed. The deploy workflow regenerates both and, on a push to `main`, publishes the site with GitHub Pages.

### Examples

The programs on the home page and in the Playground's menu are the files in `examples/`. Each `.wsk` has a `.out` file holding what it prints. `node scripts/check-examples.js` runs them all in the playground's WebAssembly and compares, and `go test ./internal/gotable/` runs them on the interpreter. To change an example, change both files.

The Playground menu is `data/playground.yaml`; the home page FAQ is `data/faq.yaml`.
