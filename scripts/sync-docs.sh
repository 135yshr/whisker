#!/usr/bin/env bash
# Copy Whisker's documents from docs/ into content/doc, with the front matter
# Hugo needs in place of each document's "# Title" line.
#
#   scripts/sync-docs.sh
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
src="$root/docs"
dst="$root/content/doc"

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

page spec 1 "The Whisker language specification: lexical elements, types, declarations, expressions and statements."
page reference 2 "A quick reference of Whisker's reserved words, operators, types, syntax and command line."
page stdlib 3 "Every Whisker builtin function and standard library package."
page guardrails 4 "Using contracts, whisker verify and whisker check as a guardrail for AI-written code and for what an AI agent does."
page proving-loops 5 "How to prove with Lean that a loop ends and meets its contract."

echo "synced spec, reference, stdlib, guardrails and proving-loops from $src"
