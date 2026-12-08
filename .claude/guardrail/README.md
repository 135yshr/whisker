# The agent guardrail

A coding agent working in this repository (Claude Code, through
`.claude/settings.json`) asks this guardrail before each edit and each shell
command. The guardrail is written in Whisker and built the way
`docs/guardrails.md` describes:

| Part | Where | How it is checked |
|---|---|---|
| The facts: which area a path is in, what a command does | `areaOf`, `commandOf`, `actionOf` in `guard.wsk` | `guard_test.wsk` |
| The policy: what is allowed, asked or refused | `decide` in `guard.wsk` | proved by z3 (`whisker check`) |
| The effect: reading the call, writing the answer | `hook` in `guard.wsk`, run by `.claude/hooks/guard.sh` | by hand, and by the tests of the parts it calls |

## The policy

| | Allow | Ask a person | Deny |
|---|---|---|---|
| Edit | source, docs, tests, the site | the guardrail itself, `go.mod`/`go.sum`, release and workflow files | generated files (`content/doc/*.md`, `*_string.go`, `*.golden`, `static/playground/`, `public/`, `dist/`), secrets (`.env`, `*.pem`, `*.key`, credentials), anything outside the repository |
| Command | everything else | `go get`, history rewrites (`git rebase`, `reset --hard`, `commit --amend`), recursive deletes, `gh pr merge`, releases, pushing tags | force pushes, pushes to `main`, `--no-verify` |

"Allow" only means the guardrail has no objection: Claude Code's own
permissions still apply. The guardrail never grants more than they do.

Each row is an `ensures` on `decide`, so z3 proves the code keeps it. Relax a
rule, say `Release => Allow`, and `whisker check` fails with the action that
breaks it. Remove an `ensures` instead, and `whisker check -since origin/main`
fails, because a promise the policy made on `main` is gone. The Guardrail
workflow runs both, with the tests, on every change under `.claude/`.

A golden file (`*.golden`) counts as generated: rebuild it with
`make test-update` rather than editing it.

## What it does not do

It reads a command as words. A command built at run time (`sh -c "$x"`, a script
file, an alias) is judged by the words it was given, not by what it ends up
running. It is a guard against mistakes, not against an agent set on getting
round it.

When the hook cannot be built (no Go, a compile error), it asks a person about
every call rather than letting them through. When the call it is given cannot be
read, it refuses it.

## Running it

```bash
go run ./cmd/whisker check .claude/guardrail/guard.wsk
go run ./cmd/whisker test .claude/guardrail/guard_test.wsk
echo '{"tool_name":"Bash","tool_input":{"command":"git push --force"},"cwd":"'"$PWD"'"}' | .claude/hooks/guard.sh
```

The hook builds `whisker` and the guardrail into `.claude/hooks/.bin` the first
time, and again whenever `guard.wsk` changes.
