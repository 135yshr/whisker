# Whisker

[Whisker](https://whisker.oreha.dev/) is a plain-spoken, purely functional programming language with Go-like syntax. The `whisker` command transpiles a `.wsk` program to Go and builds a native binary with the Go toolchain.

This repository holds both the Whisker compiler and the website at [whisker.oreha.dev](https://whisker.oreha.dev/).

Whisker began as a dialect of [Meow](https://github.com/135yshr/meow) and shared its compiler. It is now maintained here on its own, so a change to Whisker no longer has to go through Meow, and the other way round.

## Install

`whisker` builds programs with the Go toolchain, so you need Go 1.27 or later either way.

With Homebrew:

```sh
brew install --cask 135yshr/tap/whisker
whisker version
```

With Go:

```sh
go install github.com/135yshr/whisker-site/cmd/whisker@latest
```

Archives for Linux, macOS and Windows are on the [releases page](https://github.com/135yshr/whisker-site/releases). How a release is made is in [docs/releasing.md](docs/releasing.md).

## Layout

| Path | What it is |
|---|---|
| `cmd/whisker` | the `whisker` command |
| `cmd/playground` | the interpreter the site's Playground runs as WebAssembly |
| `compiler`, `internal`, `pkg` | the compiler: lexer, parser (`pkg/whisker`), checker, code generator, interpreter, formatter, linter, verifier |
| `runtime` | Go code linked into every compiled program |
| `testdata` | golden tests (`testdata/whisker`) and the programs the compiler tests run |
| `docs` | the specification, quick reference and standard library reference, and how a release is made (`releasing.md`) |
| `examples` | the programs on the home page and in the Playground, each with a `.out` file |
| `content`, `layouts`, `static`, `data`, `hugo.toml` | the website, built with [Hugo](https://gohugo.io/) |

The compiler came over from Meow with its internals as they were: some packages and tests still contain the Meow dialect (`.nyan`), which the shared parts were tested through. Only Whisker is offered to users: there is no `meow` command here.

## Develop the compiler

```sh
make build        # go build -o whisker ./cmd/whisker
make test         # go test ./...
make test-update  # regenerate the golden files
make lint         # golangci-lint run ./...
make generate     # after changing the token types
make test-wasm    # the playground's tests, as WebAssembly (needs node)
```

Run a program without installing:

```sh
go run ./cmd/whisker run examples/hello.wsk
go run ./cmd/whisker transpile examples/hello.wsk
```

## Build the site

You need Hugo extended 0.155 or later, Go 1.27 or later, and Node.js.

```sh
scripts/sync-docs.sh    # docs/ into content/doc
scripts/build-wasm.sh   # cmd/playground into static/playground
hugo server
```

Neither output is committed. The deploy workflow regenerates both on every push and publishes the site with GitHub Pages.

## Examples

The programs on the home page and in the Playground's menu are the files in `examples/`. Each `.wsk` has a `.out` file holding what it prints. `node scripts/check-examples.js` runs them all in the playground's WebAssembly and compares, and `go test ./internal/gotable/` runs them on the interpreter. To change an example, change both files.

The Playground menu is `data/playground.yaml`; the home page FAQ is `data/faq.yaml`.
