# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

Whisker is a plain-spoken, purely functional language whose `.wsk` files **transpile to Go**, then compile to native binaries via the Go toolchain. This repository holds the compiler (Go) and the website whisker.oreha.dev (Hugo). Standard library only — the runtime has no third-party dependencies, and none should be added. A program that needs one reaches it with `import go "path"`.

Whisker was forked from Meow (github.com/135yshr/meow). The two are maintained separately: do not change Meow from here, and do not make Whisker depend on Meow. Only Whisker is offered to users.

**Requires Go 1.27+.** The module path is `github.com/135yshr/whisker`; use it in imports.

## Before a change, and after

- What the change is held to: `docs/product.md` (what matters now), `docs/design.md` (principles), `docs/threat-model.md` (what `proved` rests on and what is not defended against).
- How to check it: the `verify` skill (`.claude/skills/verify/`), which runs the built `whisker` as well as the tests.

## Common commands

```bash
make build            # go build -o whisker ./cmd/whisker
make test             # everything, internal/cli last and alone (needs z3 4.13.3 or a later 4.13); git push runs it, see below
go test -short ./...  # CI's quick job, on a runner with no z3: -short skips the tests that call short.Skip (internal/short), and the missing z3 the proofs (with z3 on the PATH they run)
make hooks            # git config core.hooksPath .githooks — git push then runs make test first
make test-update      # go test ./compiler/ -update    — regenerate golden files
make lint             # golangci-lint run ./...  (v2, config in .golangci.yml)
make generate         # go install stringer, then go generate ./...  — after changing token types
make test-wasm        # the playground's tests as WebAssembly (needs node)
make examples         # build the wasm, then check examples/*.wsk against their .out files

go test ./compiler/ -run TestWhiskerGoldenFiles             # one test
go test ./compiler/ -run TestWhiskerGoldenFiles/alias       # one golden case
go test ./compiler/ -run TestWhiskerGoldenFiles -update     # regenerate just those goldens

go run ./cmd/whisker run examples/hello.wsk
go run ./cmd/whisker transpile examples/hello.wsk

# The site
scripts/sync-docs.sh && scripts/build-wasm.sh && hugo server
node scripts/check-examples.js    # examples/*.wsk against their .out files
```

Every job that checks a pull request or a push ends within three minutes (`timeout-minutes: 3`; the release workflows and the jobs that only report a failure are not held to it). When one does not, share its tests out among more jobs (`scripts/testshard`, whose `weights.txt` says which tests are slow) or move it to a scheduled workflow; do not raise the limit.

CI on Linux does not see what differs on another system: a pull request only tries whisker on macOS and Windows, and `.github/workflows/os.yml` compares the watched answers and runs all the tests there once a day, or when started by hand. Write what is held to on every system, as `goenv.Exe` for the name of a program built.

CI runs `go test -short` with no z3, and its `proofs` job runs the tests of the packages that ask z3, but not all of `make test`, so every push runs `make test` first: `.githooks/pre-push` stops the push when it fails, or when z3 is missing or not 4.13.3 or a later 4.13 (`verify.SolverVersions`; other releases fail some proofs). On Linux the tests that need Lean run in the daily Verification watch alone, not on a pull request: a push that changes what they test (`lean/`, `pkg/leanexport`, `pkg/leanprove`, `pkg/leandiff`, `pkg/goreader`, `internal/leantest`, and the `prove`, `export` and `lean` files of `internal/cli`) also stops when there is no `lean` of the supported range on the PATH (4.37.1 up to 4.38.0; about 660 MB to download, and a cloud session does not install it), and any other push only skips them. A cloud session turns the hook on and puts z3 on the PATH as it starts (`.claude/hooks/session-start.sh`). `make test` takes over ten minutes, longer than a foreground command may run, so run `git push` in the background.

Commit messages use gitmoji prefixes (e.g. `✨ feat: ...`, `📝 docs: ...`). Open pull requests ready for review, not as drafts.

Releases are automatic: a push to `main` runs semantic-release, which reads the gitmoji of the commits since the last tag (`.releaserc.json`: 💥 major, ✨/🚀 minor, most others patch), tags, and hands the tag to GoReleaser (`.goreleaser.yaml`) for the archives and the Homebrew cask. A push that changes only the site does not run the release, but its commits still count toward the next one: the highest gitmoji among all commits since the last tag sets the version, so a squash-merged pull request's title does not always decide it alone. Details and the secrets it needs: `docs/releasing.md`.

## Architecture

Pipeline: `.wsk → lexer → parser (pkg/whisker) → link (pkg/link) → checker → codegen → .go → go build → binary`, orchestrated by `compiler/compiler.go`. The playground (`cmd/playground`, built to `static/playground/whisker.wasm`) runs the same AST on `pkg/interpreter` instead. A language change that touches semantics generally must be reflected in **both** codegen and the interpreter.

- `pkg/dialect/whisker.go` — Whisker's keywords, test prefixes, retired names, comment syntax, pipe and the words its messages use.
- `pkg/whisker` — Whisker's parser.
- `pkg/link` — puts the files a program imports together into one AST before the checker, with the names of an imported file qualified (`money·addTax`, see `dialect.LabelSep`). `pkg/scope` finds what binds a name.
- `pkg/builtins` — the one builtin table (canonical name, arity, Go function, purity).
- `pkg/checker`, `pkg/types` — gradual type checker and effect checking (`effect fn`).
- `pkg/codegen` — AST → Go source. `runtime/` (the core is `runtime/rt`) is linked into generated programs.
- `cmd/whisker` is a thin entry point; the subcommands (`check`, `verify`, `export`, `fmt` writing, …) live in `internal/cli`.
- `pkg/formatter`, `pkg/linter`, `pkg/mutation`, `pkg/verify`, `pkg/leanexport`, `pkg/leanprove` — `whisker fmt`, `lint`, `test -mutate`, `verify`, `export lean`, `prove`.

## Naming conventions

Keywords are lowercase plain English (`fn`, `if`, `match`, `effect`). Builtin functions are camelCase English (`map`, `filter`, `fold`, `flatMap`). Built-in types are PascalCase (`Int`, `String`, `Option[T]` = `Some`/`None`, `Result[T, E]` = `Ok`/`Err`). Functions, bindings, parameters and fields are camelCase; types and constructors PascalCase; no underscores. Never add a second way to do something the language already does. Design notes: `docs/functional-redesign.md`.

## Docs and site

- `docs/spec.md`, `docs/reference.md`, `docs/stdlib.md` are the language documents; `scripts/sync-docs.sh` copies them into `content/doc` (not committed). Change the documents in the same pull request as the language.
- `examples/*.wsk` are shown on the site; each has a `.out` file with what it prints. Change both together.
- Golden tests are `testdata/whisker/*.wsk` + `.golden` (`TestWhiskerGoldenFiles`, one subtest per file basename); each `.golden` is what the compiled program prints (`_test.wsk` files are built as tests), not the generated Go. A `.wsk` without a `.golden` is skipped unless `-update` is given. `make test-update` rewrites them; review the whole diff.
