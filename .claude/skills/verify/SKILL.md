---
name: verify
description: Check a change to Whisker by running whisker itself, not only its tests. Use before reporting a change done, before opening or merging a pull request, and when asked whether something works.
---

# Verify a change

A change is checked when the `whisker` built from it has done the thing the
change is about. Tests passing is part of that, not all of it.

## 1. Set up

z3 4.13.3 or a later 4.13 must be on the PATH: without it the proofs skip themselves and
a pass means nothing. A cloud session installs it as it starts, in this
repository's folder. When it did not (`z3 --version` fails):

```sh
CLAUDE_CODE_REMOTE=true .claude/hooks/session-start.sh   # also turns on the pre-push hook
export PATH="$HOME/.cache/whisker-z3/bin:$PATH"          # in each new shell
```

## 2. Smoke test

```sh
.claude/skills/verify/smoke.sh
```

About half a minute. It builds `whisker`, runs every example compiled, proves,
breaks and loosens a contract, and checks the repository's own guardrails. No line may
say `FAIL`, and the last is `smoke: all passed`.

## 3. Try the change itself

Write a small `try.wsk` in the scratchpad that uses what you changed, including
one input that should be refused, and run it with the built binary:

```sh
SCRATCH=$(mktemp -d)                # write try.wsk here
make build                          # ./whisker, which git ignores
./whisker run "$SCRATCH/try.wsk"
./whisker check "$SCRATCH/try.wsk"
```

Keep the binary inside the checkout. It then links this checkout's runtime into
the programs it builds, wherever they are. A binary built elsewhere takes the
released runtime for a `.wsk` outside the checkout (it prints
`found github.com/135yshr/whisker/runtime/rt in ... v0.x`), so a change to the
runtime is not tried at all. Use a built binary rather than `go run` when the
exit status matters: `go run` turns every failing status into 1 (a defect is 3).

Then, by what changed:

| Changed | Also do |
|---|---|
| Semantics (lexer, parser, checker, codegen, interpreter, runtime, builtins) | Run `try.wsk` interpreted too: `scripts/build-wasm.sh && node .claude/skills/verify/interpret.js "$SCRATCH/try.wsk"`, and compare. Then `node scripts/check-examples.js`, `make test-wasm` (see below) and `go test ./internal/gotable/` |
| Generated Go | `./whisker transpile "$SCRATCH/try.wsk"` and read it |
| Program output | `go test ./compiler/ -run TestWhiskerGoldenFiles` |
| `pkg/verify`, contracts, `guard`, `check` | Section 4 |
| `lean/`, `pkg/leanexport`, `pkg/leanprove`, `pkg/leandiff`, `pkg/goreader`, `export`, `prove` | Needs Lean 4.37.1 on the PATH; no CI runs these tests (see `.githooks/pre-push`). Without it, say they were not run |
| Guardrails (`.claude/guardrail`) | The commands in `.claude/guardrail/README.md` |
| Documents (`docs/`) | Run each command and example you changed, and paste what it really prints |

`make test-wasm` can stop with `total length of command line and environment
variables exceeds limit` in a shell with a large environment, as a cloud
session's is. Run it with a small one:

```sh
env -i PATH="$PATH:$(go env GOROOT)/lib/wasm" HOME="$HOME" GOOS=js GOARCH=wasm go test ./cmd/playground/
```

## 4. Same answer every time

`verify` must report the same for the same code, however loaded the machine is.
For a change that can affect a proof, compare repeated runs, with the machine
idle and busy:

```sh
for i in $(seq 1 10); do ./whisker verify "$SCRATCH/try.wsk" 2>&1 | sha256sum; done | sort | uniq -c
```

First run it once with `-strict` and see `proved` for the function in question:
ten identical skips or failures compare equal too. Then one line means every run
agreed. More than one is a bug, even when each answer looks reasonable. Larger `-steps` or a longer
`-timeout` is not a fix for it. `undecided` says that something stopped z3, or a run of the
program, before it had made its steps (see "How much z3 is given" and "How much a
run is given" in `docs/spec.md`).

## 5. Tests

```sh
go test -short -timeout 30m ./...   # CI's tests, plus the proofs, as z3 is here
make lint
make test              # everything, over ten minutes
```

With z3 on the PATH `-short` still runs the proofs, and `pkg/verify` alone
passes Go's default limit of ten minutes, hence `-timeout`.

`git push` runs `make test` through the pre-push hook, once `make hooks` has turned
it on (`git config core.hooksPath` says `.githooks`), so there is no need to
run it by hand just before pushing. Run the push in the background: it takes
longer than a foreground command may.

## Report

Say what you ran and what it printed, and name what you did not run and why.
