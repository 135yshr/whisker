#!/usr/bin/env bash
# Copy Whisker's documents from a meow checkout into content/doc, with the
# front matter Hugo needs in place of each document's "# Title" line.
#
#   scripts/sync-docs.sh <path-to-meow-checkout>
set -euo pipefail

meow="${1:?usage: scripts/sync-docs.sh <path-to-meow-checkout>}"
src="$meow/docs/whisker"
dst="$(cd "$(dirname "$0")/.." && pwd)/content/doc"

page() {
  local name="$1" weight="$2" description="$3"
  local file="$src/$name.md"
  [ -f "$file" ] || { echo "missing $file" >&2; exit 1; }
  local title
  title="$(head -n 1 "$file" | sed -n 's/^# //p')"
  [ -n "$title" ] || { echo "$file does not open with a # title" >&2; exit 1; }
  {
    printf -- '---\n'
    printf 'title: "%s"\n' "$title"
    printf 'description: "%s"\n' "$description"
    printf 'weight: %s\n' "$weight"
    printf -- '---\n'
    # Drop the title line and the blank line after it.
    tail -n +2 "$file" | sed '1{/^$/d;}'
  } > "$dst/$name.md"
}

page spec 1 "The Whisker language specification: lexical elements, types, declarations, expressions, statements, and how each corresponds to Meow."
page reference 2 "A quick reference of Whisker's reserved words, operators, types, syntax and command line."
page stdlib 3 "Every Whisker builtin function and standard library package, with the Meow name of each."

echo "synced spec, reference and stdlib from $src"
