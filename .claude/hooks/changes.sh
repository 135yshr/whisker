#!/bin/sh
# Writes the change the domain guardrail reads: how the working tree in the
# current directory differs from where it left main (git merge-base with $1,
# origin/main by default), committed or not.
#
#   A<TAB>path   for each changed file (A, M or D; untracked files are A)
#   +<TAB>text   for each line added to go.mod
#   =<TAB>path   for each document under docs/ whose change is only blank
#                lines and spacing
#
# Writes nothing when there is no base to compare with.

base_ref="${1:-origin/main}"
base=$(git merge-base "$base_ref" HEAD 2>/dev/null) || exit 0

git diff --name-status --no-renames "$base" --
git ls-files --others --exclude-standard | awk '{ print "A\t" $0 }'
git diff -U0 --no-renames "$base" -- go.mod | awk '/^\+\+\+/ { next } /^\+/ { print "+\t" substr($0, 2) }'
git diff --name-only --diff-filter=M --no-renames "$base" -- 'docs/*.md' | while read -r doc; do
  if [ -z "$(git diff -w --ignore-blank-lines "$base" -- "$doc")" ]; then
    printf '=\t%s\n' "$doc"
  fi
done
