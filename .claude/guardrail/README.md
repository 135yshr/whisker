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
| The facts | `areaOf`, `commandOf`, `writeTargets`, `actionsOf`: which area a path is in, what a command does, which files it writes | `findingsOf`: which rule each changed file breaks | tests (`guard_test.wsk`, `domain_test.wsk`) |
| The policy | `decide`, `strictest`: what is allowed, asked or refused, and the strictest answer when one call does several things | `severityOf`, `verdictOf`: what a finding means, and what the change's answer is | proved by z3 (`whisker check`) |
| The effect | `hook`, run by `.claude/hooks/guard.sh` (PreToolUse) | `stop` and `ci`, run by `.claude/hooks/domain.sh` (Stop) and the Guardrail workflow | by hand, and by the tests of the parts they call |

## The edit policy

| | Allow | Ask a person | Deny |
|---|---|---|---|
| Edit | source, docs, tests, the site | everything under `.claude/` (the guardrails, `settings.json` and `settings.local.json`, which can turn hooks off), `.git/`, `.githooks/` and the `Makefile` (with `GNUmakefile` and `makefile`, which make reads first; the pre-push hook runs `make test`, the rest of the tests CI leaves out), `go.mod`/`go.sum`, release and workflow files, a path written as a shell pattern or expansion (`*`, `?`, `[`, `{`, `$`, backquotes) | generated files (`content/doc/*.md`, `*_string.go`, `*.golden`, `static/playground/`, `public/`, `dist/`), secrets (`.env*`, `*.pem`, `*.key`, `*.p12`, `id_rsa` and other SSH keys, `.netrc`, credentials), anything outside the repository |
| Command | everything else | `go get`, `go mod edit -require`/`-replace`, history rewrites (`git rebase`, `reset --hard`, `commit --amend`, `branch -f`, `update-ref`), recursive deletes (`rm -r` in any flag order, `git clean -f`, `find -delete`), merging (`gh pr merge`, the merge and auto-merge APIs, GraphQL `mergePullRequest`), releases, pushing tags | force pushes (`-f`, `--force*`, `--mirror`, `+refspec`), pushes to `main`, skipping hooks (`--no-verify`, `commit -n`, `core.hooksPath`) |

"Allow" only means the guardrail has no objection: Claude Code's own
permissions still apply. The guardrail never grants more than they do.

A golden file (`*.golden`) counts as generated: rebuild it with
`make test-update` rather than editing it.

A command is read part by part (`;`, `&&`, `||`, `|`, `$(...)`), without its
quotes, and wherever `git` starts in it: after `sh -c`, `sudo` or a path
(`/usr/bin/git`), and past git's own options (`-C dir`, `-c key=value`). The
files a command writes (`> file`, `tee`, `sed -i`, `cp`, `mv` and `install`,
with `-t DIR` too, `truncate`, `chmod`, `chown`, `chgrp`) and the files it
removes (`rm`, `unlink`, `rmdir`) are judged like an edit when they are in the
repository, so `echo x > content/doc/spec.md` is refused like writing it and
`chmod -x .githooks/pre-push` is asked about. Removing a generated file is
not: it is made again. A path is read with `.`, `..` and empty parts resolved,
so `./content//doc/spec.md` is the generated file it names. A path written as
a shell pattern (`Make*`, `.githooks*/pre-push`, `{a,b}`, and `../rep*/Makefile`,
which comes back into the repository) or with an expansion (`$DIR/Makefile`,
`$(...)`, backquotes) names its files only when the shell expands it;
`chmod -R`, `chown -R` and `chgrp -R` reach every file under a directory, the
repository's own files when it holds them (`..`, `/`), and `cp -r dir/. .`
writes whatever is in `dir`; so for all of these a person decides.
`install -d` writes each directory it names. A `cd` moves where later paths
are read from, but it may fail (`cd x || rm Makefile`) or be in a subshell
(`(cd /tmp); rm Makefile`), so a later path is read both from where the `cd`
went and from where the command started; a redirection on the `cd` itself is
read from where it was. Past 16 such directories, every relative path after
them is read as a pattern, and a person decides.

This reading is of the command's words, not of what the shell will do, so it
cannot see everything. A command can still reach a protected file by a way the
words do not show: a `cp` whose source is a command substitution and whose
destination comes after it (`` cp `...` Makefile ``), a symbolic link the
command makes and then writes through, a script it writes and then runs, or a
program that writes files itself. The guardrail catches the common ways and
asks when it cannot tell; for the rest, Claude Code's own permissions and the
person who approves a command are the safeguard. The pre-push hook refuses a
push from a working tree with uncommitted changes, so a changed Makefile has to
be committed to take effect there, and then shows in the pull request's diff.
The hook itself runs from the working tree, so a change to it takes effect at
once: that is why every way of writing it named above asks.

## The domain policy

The rules of this repository that a change must keep, from `CLAUDE.md`:

| Rule | The change breaks it when | Severity |
|---|---|---|
| An example comes with what it prints | a new `examples/*.wsk` has no `.out` | violation |
| | an example is removed and its `.out` is left behind | violation |
| A golden file is regenerated, not edited | a `*.golden` changed, and neither its `.wsk` nor the code that makes a program's output (the lexer, parser, checker, codegen, interpreter, runtime, builtins, ...) did | violation |
| The runtime takes no third-party module | `go.mod` gains a `require`, or `go.sum` changes | violation |
| The documents change with the language | `pkg/dialect/whisker.go` or `pkg/builtins` changed, and `docs/spec.md`, `reference.md` and `stdlib.md` did not, beyond blank lines and spacing. A file changed only in its import declarations does not count | violation |
| | the parser (`pkg/whisker`) changed, beyond its import declarations, and the documents did not | confirm |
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
(`sh -c "$x"`, a script file, an alias, a program that writes files itself)
is judged by the words it was given, not by what it ends up running. It reads
on the safe side: `echo git push -f` is taken for a force push.

The domain guardrail reads which files changed, for the documents whether
more than blank lines and spacing did, and for the Go code of the keywords,
builtins and parser whether more than the import declarations did. It knows the documents changed with the
language, not that they now say the right thing: one added word passes.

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
