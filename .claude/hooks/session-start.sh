#!/bin/bash
# Prepares a Claude Code cloud session: turns on the git pre-push hook that
# runs make test (.githooks/pre-push), and puts on the PATH a z3 the proofs
# can use, since the hook stops a push without one.
set -euo pipefail

if [ "${CLAUDE_CODE_REMOTE:-}" != "true" ]; then
  exit 0
fi

cd "${CLAUDE_PROJECT_DIR:-.}"

git config core.hooksPath .githooks

# z3 4.12 or later reads the overflow checks verify writes; a distribution's
# z3 can be older (Ubuntu 22.04 has 4.8). This one is CI's runner's version.
want=4.13.3
z3dir="$HOME/.cache/whisker-z3"

# recent says whether the z3 at $1 is 4.12 or later.
recent() {
  local v major rest minor
  v=$("$1" --version 2>/dev/null | awk '{print $3}') || return 1
  major=${v%%.*}
  rest=${v#*.}
  minor=${rest%%.*}
  [ -n "$major" ] && [ -n "$minor" ] || return 1
  [ "$major" -gt 4 ] || { [ "$major" -eq 4 ] && [ "$minor" -ge 12 ]; }
}

if z3=$(command -v z3) && recent "$z3"; then
  exit 0
fi

# z3-solver's wheel carries the z3 command. It goes in a venv of its own, and
# only z3 is put on the PATH, so that the venv's python does not hide the
# system's.
if [ "$("$z3dir/venv/bin/z3" --version 2>/dev/null | awk '{print $3}')" != "$want" ]; then
  python3 -m venv "$z3dir/venv"
  "$z3dir/venv/bin/python" -m pip install --quiet --disable-pip-version-check "z3-solver==$want.0"
fi
mkdir -p "$z3dir/bin"
ln -sf "$z3dir/venv/bin/z3" "$z3dir/bin/z3"
if [ -n "${CLAUDE_ENV_FILE:-}" ]; then
  echo "export PATH=\"$z3dir/bin:\$PATH\"" >> "$CLAUDE_ENV_FILE"
fi
