#!/bin/sh
# Runs the agent guardrail (.claude/guardrail/guard.wsk) on one Claude Code tool
# call: the call comes as JSON on standard input, and the answer goes to
# standard output. See .claude/guardrail/README.md.
#
# The guardrail is built from this repository: whisker from ./cmd/whisker, then
# guard.wsk with it. Both are kept in .claude/hooks/.bin and built again when
# guard.wsk changes. When they cannot be built, the call is put to a person
# rather than let through.

root="${CLAUDE_PROJECT_DIR:-$(git rev-parse --show-toplevel 2>/dev/null)}"
bin="$root/.claude/hooks/.bin"
src="$root/.claude/guardrail/guard.wsk"

ask() {
  printf '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"whisker guardrail: %s"}}\n' "$1"
  exit 0
}

if [ ! -x "$bin/guard" ] || [ "$src" -nt "$bin/guard" ]; then
  mkdir -p "$bin" || ask "could not make $bin"
  tmp="$bin/build.$$"
  mkdir -p "$tmp" || ask "could not make $tmp"
  if [ ! -x "$bin/whisker" ]; then
    (cd "$root" && go build -o "$tmp/whisker" ./cmd/whisker) >&2 || ask "whisker could not be built (go build ./cmd/whisker)"
    mv -f "$tmp/whisker" "$bin/whisker"
  fi
  (cd "$tmp" && "$bin/whisker" build "$src" -o "$tmp/guard") >&2 || ask "the guardrail could not be built (whisker build .claude/guardrail/guard.wsk)"
  mv -f "$tmp/guard" "$bin/guard"
  rmdir "$tmp" 2>/dev/null
fi

exec "$bin/guard" hook
