#!/bin/sh
# Builds a guardrail for the hooks: .claude/guardrail/$1.wsk into
# .claude/hooks/.bin/$1, with whisker built from this repository (./cmd/whisker)
# into the same folder. Both are built only when missing, and the guardrail
# again when its .wsk is newer. Exits non-zero, with the reason on standard
# error, when either cannot be built.

name="$1"
root="${CLAUDE_PROJECT_DIR:-$(git rev-parse --show-toplevel 2>/dev/null)}"
bin="$root/.claude/hooks/.bin"
src="$root/.claude/guardrail/$name.wsk"

if [ -x "$bin/$name" ] && [ ! "$src" -nt "$bin/$name" ]; then
  exit 0
fi

mkdir -p "$bin" || exit 1
tmp="$bin/build.$$"
mkdir -p "$tmp" || exit 1
if [ ! -x "$bin/whisker" ]; then
  if ! (cd "$root" && go build -o "$tmp/whisker" ./cmd/whisker) >&2; then
    echo "whisker could not be built (go build ./cmd/whisker)" >&2
    exit 1
  fi
  mv -f "$tmp/whisker" "$bin/whisker"
fi
if ! (cd "$tmp" && "$bin/whisker" build "$src" -o "$tmp/$name") >&2; then
  echo "the guardrail could not be built (whisker build .claude/guardrail/$name.wsk)" >&2
  exit 1
fi
mv -f "$tmp/$name" "$bin/$name"
rmdir "$tmp" 2>/dev/null
exit 0
