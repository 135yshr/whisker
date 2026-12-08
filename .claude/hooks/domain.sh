#!/bin/sh
# Claude Code's Stop hook: runs the domain guardrail
# (.claude/guardrail/domain.wsk) on the change in the directory the agent works
# in, before it says it is done. See .claude/guardrail/README.md.
#
# When the change breaks a rule, the agent is sent back once with what is
# missing. The second time it stops, it is let stop (stop_hook_active), so a
# rule it cannot keep does not hold it forever: the Guardrail workflow still
# fails the pull request. When the guardrail cannot be built, the agent is let
# stop and the reason goes to standard error.

root="${CLAUDE_PROJECT_DIR:-$(git rev-parse --show-toplevel 2>/dev/null)}"
input=$(cat)

if printf '%s' "$input" | grep -q '"stop_hook_active" *: *true'; then
  exit 0
fi

# The agent may work in a worktree under .claude/worktrees: read the change
# where it is.
dir=$(printf '%s' "$input" | sed -n 's/.*"cwd" *: *"\([^"]*\)".*/\1/p')
[ -d "$dir" ] || dir="$root"

"$root/.claude/hooks/build.sh" domain || exit 0

cd "$dir" || exit 0
"$root/.claude/hooks/changes.sh" | "$root/.claude/hooks/.bin/domain" stop
