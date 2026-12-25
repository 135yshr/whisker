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

# verify takes z3 4.13.3 or a later 4.13 only (see SolverVersions in pkg/verify), and a
# distribution's z3 is often another series.
want=4.13.3
z3dir="$HOME/.cache/whisker-z3"

# supported says whether the z3 at $1 is 4.13.3 or a later 4.13.
supported() {
  local v
  v=$("$1" --version 2>/dev/null | awk '{print $3}') || return 1
  [[ $v =~ ^4\.13\.([3-9]|[1-9][0-9]) ]]
}

if z3=$(command -v z3) && supported "$z3"; then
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
