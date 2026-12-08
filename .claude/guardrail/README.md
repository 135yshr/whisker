# The agent guardrails

A coding agent working in this repository (Claude Code, through
`.claude/settings.json`) is held by two guardrails, both written in Whisker and
built the way `docs/guardrails.md` describes:

- **The edit guardrail** (`guard.wsk`) judges each edit and each shell command
  before it runs.
- **The domain guardrail** (`domain.wsk`) judges the change as a whole: the
  files that differ from `main`. It runs when the agent says it is done, and on
  every pull request.

Each has three parts:

| Part | Edit guardrail | Domain guardrail | How it is checked |
|---|---|---|---|
| The facts | `areaOf`, `commandOf`, `actionOf`: which area a path is in, what a command does | `findingsOf`: which rule each changed file breaks | tests (`guard_test.wsk`, `domain_test.wsk`) |
| The policy | `decide`: what is allowed, asked or refused | `severityOf`, `verdictOf`: what a finding means, and what the change's answer is | proved by z3 (`whisker check`) |
| The effect | `hook`, run by `.claude/hooks/guard.sh` (PreToolUse) | `stop` and `ci`, run by `.claude/hooks/domain.sh` (Stop) and the Guardrail workflow | by hand, and by the tests of the parts they call |

## The edit policy

| | Allow | Ask a person | Deny |
|---|---|---|---|
| Edit | source, docs, tests, the site | the guardrails themselves, `go.mod`/`go.sum`, release and workflow files | generated files (`content/doc/*.md`, `*_string.go`, `*.golden`, `static/playground/`, `public/`, `dist/`), secrets (`.env`, `*.pem`, `*.key`, credentials), anything outside the repository |
| Command | everything else | `go get`, history rewrites (`git rebase`, `reset --hard`, `commit --amend`), recursive deletes, `gh pr merge`, releases, pushing tags | force pushes, pushes to `main`, `--no-verify` |

"Allow" only means the guardrail has no objection: Claude Code's own
permissions still apply. The guardrail never grants more than they do.

A golden file (`*.golden`) counts as generated: rebuild it with
`make test-update` rather than editing it.

## The domain policy

The rules of this repository that a change must keep, from `CLAUDE.md`:

| Rule | The change breaks it when | Severity |
|---|---|---|
| An example comes with what it prints | a new `examples/*.wsk` has no `.out` | violation |
| A golden file is regenerated, not edited | a `*.golden` changed, and neither its `.wsk`/`.nyan` nor any compiler code did | violation |
| The runtime takes no third-party module | `go.mod` gains a `require`, or `go.sum` changes | violation |
| The documents change with the language | `pkg/dialect/whisker.go` or `pkg/builtins` changed, and `docs/spec.md`, `reference.md` and `stdlib.md` did not | violation |
| | the parser (`pkg/whisker`) changed, and the documents did not | confirm |
| A change to what a program means goes into both backends | `pkg/codegen` changed and `pkg/interpreter` did not, or the other way | confirm |
| An example still prints its `.out` | an example changed and its `.out` did not | confirm |

A violation fails the pull request. A confirm is a warning on it: a refactor of
the parser, or a fix to codegen alone, can be meant, and the reviewer decides.
Tests (`_test.go`) and `testdata` are not compiler code here. Names are not
checked: Whisker's own checker refuses a name that is not camelCase.

When the agent stops with a finding, the Stop hook sends it back once with the
list of what is still missing, each with the file it is about. The second time
it stops, it is let stop, so a rule it cannot keep does not hold it forever; the
pull request still fails.

## Proved, not only tested

Each row of both policy tables is an `ensures`, so z3 proves the code keeps it.
Relax a rule, say `Release => Allow` in `decide` or `GoldenByHand => Confirm` in
`severityOf`, and `whisker check` fails with the case that breaks it. Remove an
`ensures` instead, and `whisker check -since origin/main` fails, because a
promise the policy made on `main` is gone. The Guardrail workflow runs both,
with the tests.

## What they do not do

The edit guardrail reads a command as words. A command built at run time
(`sh -c "$x"`, a script file, an alias) is judged by the words it was given, not
by what it ends up running.

The domain guardrail reads which files changed, not what changed in them. It
knows the documents changed with the language, not that they now say the right
thing.

Both guard against mistakes, not against an agent set on getting round them.

When the edit hook cannot be built (no Go, a compile error), it asks a person
about every call rather than letting them through. When the call it is given
cannot be read, it refuses it. When the domain hook cannot be built, it lets the
agent stop, and the pull request is still checked.

## Running them

```bash
go run ./cmd/whisker check .claude/guardrail/guard.wsk
go run ./cmd/whisker check .claude/guardrail/domain.wsk
go run ./cmd/whisker test .claude/guardrail/guard_test.wsk
go run ./cmd/whisker test .claude/guardrail/domain_test.wsk
echo '{"tool_name":"Bash","tool_input":{"command":"git push --force"},"cwd":"'"$PWD"'"}' | .claude/hooks/guard.sh
echo '{"hook_event_name":"Stop","cwd":"'"$PWD"'"}' | .claude/hooks/domain.sh
```

`.claude/hooks/build.sh` builds `whisker` and each guardrail into
`.claude/hooks/.bin` the first time, and a guardrail again whenever its `.wsk`
changes. `.claude/hooks/changes.sh` writes the change the domain guardrail
reads.
