#!/bin/sh
# Writes the change the domain guardrail reads: how the working tree in the
# current directory differs from where it left main (git merge-base with $1,
# origin/main by default), committed or not.
#
#   A<TAB>path   for each changed file (A, M or D; untracked files are A)
#   +<TAB>text   for each line added to go.mod
#   =<TAB>path   for each file whose change says nothing: a document under
#                docs/ changed only in blank lines and spacing, or the Go code
#                of the keywords, builtins and parser changed only in its
#                import declarations (a module or package renamed)
#
# Writes nothing when there is no base to compare with.

# A Go file without the import declarations at its top. Lines are dropped only
# before the first other declaration, so nothing inside a function or a string
# is taken for an import.
without_imports() {
  awk '
    past { print; next }
    block { if ($0 ~ /^\)/) block = 0; next }
    /^import \($/ { block = 1; next }
    /^import / { next }
    /^(func|var|const|type) / { past = 1 }
    { print }
  '
}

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
git diff --name-only --diff-filter=M --no-renames "$base" -- pkg/dialect/whisker.go 'pkg/builtins/*.go' 'pkg/whisker/*.go' | while read -r src; do
  [ -f "$src" ] || continue
  before=$(git show "$base:$src" | without_imports)
  after=$(without_imports < "$src")
  if [ "$before" = "$after" ]; then
    printf '=\t%s\n' "$src"
  fi
done
