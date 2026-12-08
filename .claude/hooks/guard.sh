#!/bin/sh
# Runs the agent guardrail (.claude/guardrail/guard.wsk) on one Claude Code tool
# call: the call comes as JSON on standard input, and the answer goes to
# standard output. See .claude/guardrail/README.md.
#
# build.sh builds the guardrail from this repository. When it cannot, the call
# is put to a person rather than let through.

root="${CLAUDE_PROJECT_DIR:-$(git rev-parse --show-toplevel 2>/dev/null)}"

if ! "$root/.claude/hooks/build.sh" guard; then
  printf '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"whisker guardrail: %s"}}\n' "the guardrail could not be built: see the hook's output"
  exit 0
fi

exec "$root/.claude/hooks/.bin/guard" hook
