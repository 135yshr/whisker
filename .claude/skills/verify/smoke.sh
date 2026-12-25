#!/bin/bash
# Runs the whisker built from this checkout the way a user would, and fails when
# it does not answer as it should. See SKILL.md beside this file.
#
#   .claude/skills/verify/smoke.sh
#
# Needs Go and z3 4.12 or later. It builds ./whisker, as make build does: a
# whisker inside the checkout links this checkout's runtime into the programs it
# builds, wherever they are, while one elsewhere takes the released runtime for
# a program outside the checkout. Its other files go in a new temporary
# directory, which is left there and printed.
set -uo pipefail

root="$(cd "$(dirname "$0")/../../.." && pwd)"
work="$(mktemp -d)"
w="$root/whisker"
failed=0

say() { printf '%s\n' "$*"; }
ok() { say "ok   $1"; }
bad() {
  say "FAIL $1"
  [ -n "${2:-}" ] && printf '%s\n' "$2" | sed 's/^/     /'
  failed=1
}

# expect <name> <exit status> <text the output holds> <command...>
expect() {
  local name="$1" status="$2" text="$3" out rc
  shift 3
  out=$("$@" 2>&1 </dev/null)
  rc=$?
  if [ "$rc" = "$status" ] && grep -qF -- "$text" <<<"$out"; then
    ok "$name"
  else
    bad "$name (exit $rc, want $status with: $text)" "$out"
  fi
}

version=$(z3 --version 2>/dev/null | awk '{print $3}')
if ! awk -F. '{ exit !($1 > 4 || ($1 == 4 && $2 >= 12)) }' <<<"${version:-0.0}"; then
  say "z3 4.12 or later must be on the PATH (found: ${version:-none})." >&2
  say "In a cloud session: CLAUDE_CODE_REMOTE=true .claude/hooks/session-start.sh," >&2
  say "then export PATH=\"\$HOME/.cache/whisker-z3/bin:\$PATH\"." >&2
  exit 1
fi
say "z3 $version, work directory $work"

(cd "$root" && go build -o "$w" ./cmd/whisker) || exit 1

# The examples, compiled (scripts/check-examples.js runs them interpreted). A
# .out that ends in "ERROR: ..." is a program that stops on a defect: exit 3,
# with the report on standard error.
cd "$root" || exit 1
for f in examples/*.wsk; do
  out_file="${f%.wsk}.out"
  want=$(sed '/^ERROR: /,$d' "$out_file")
  status=0
  grep -q '^ERROR: ' "$out_file" && status=3
  got=$("$w" run "$f" 2>"$work/stderr" </dev/null)
  rc=$?
  # The report of a defect, without the file and position the .out gives it.
  report=$(sed -n 's/^ERROR: [^ ]*:[0-9]*:[0-9]*: //p' "$out_file")
  if [ "$rc" = "$status" ] && [ "$got" = "$want" ] && { [ -z "$report" ] || grep -qF -- "$report" "$work/stderr"; }; then
    ok "run $f"
  else
    bad "run $f (exit $rc, want $status)" "$(diff <(say "$want") <(say "$got"); cat "$work/stderr")"
  fi
done

# The promise of the language: a contract is proved, a broken one is refused
# with an input, and a removed one is refused by guard.
mkdir "$work/proof" && cd "$work/proof" || exit 1
cat >clamp.wsk <<'WSK'
fn clamp(x Int, lo Int, hi Int) Int
  requires lo <= hi
  ensures result >= lo
  ensures result <= hi
{
  if x < lo { lo } else if x > hi { hi } else { x }
}

print(clamp(15, 0, 10))
WSK
g() { git -c user.name=smoke -c user.email=smoke@example.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null "$@"; }
g init -q . && g add clamp.wsk && g commit -qm base || exit 1

# prints <name> <what standard output is> <command...>
prints() {
  local name="$1" want="$2" out rc
  shift 2
  out=$("$@" 2>"$work/stderr" </dev/null)
  rc=$?
  if [ "$rc" = 0 ] && [ "$out" = "$want" ]; then
    ok "$name"
  else
    bad "$name (exit $rc, want to print $want)" "$out$(cat "$work/stderr")"
  fi
}

prints "run clamp" 10 "$w" run clamp.wsk
expect "build clamp" 0 "Build complete!" "$w" build clamp.wsk -o "$work/clamp-bin"
prints "run the built binary" 10 "$work/clamp-bin"
expect "check proves clamp" 0 "proved: clamp" "$w" check -since HEAD clamp.wsk
expect "export lean writes a theorem" 0 "theorem clamp_ensures_1" "$w" export lean clamp.wsk

sed -i 's/else { x }/else { x + 1 }/' clamp.wsk
expect "check refuses a broken body" 1 "counterexample: clamp" "$w" check clamp.wsk

g checkout -q -- clamp.wsk && sed -i '/ensures result <= hi/d' clamp.wsk
expect "check -since refuses a removed ensures" 1 "ensures removed or changed: result <= hi" "$w" check -since HEAD clamp.wsk

# What passes without a proof, or with the clause kept, has to be said.
cat >small.wsk <<'EOF'
fn small(n Int) Bool { n <= 100 }

fn cap(x Int) Int
  ensures small(result)
{
  if x > 100 { 100 } else { x }
}

effect fn show(x Int) Int
  ensures small(result)
{
  cap(x)
}
EOF
g add small.wsk && g commit -qm small || exit 1
expect "check names an unproved contract" 0 "All checks passed, but 1 contract is not proved" "$w" check small.wsk
sed -i 's/n <= 100 }/n <= 1000 }/' small.wsk
expect "check -since refuses a weakened helper" 1 "small changed, which is used by the contract of cap" "$w" check -since HEAD small.wsk

# The two guardrails this repository runs on itself: real programs to prove.
cd "$root" || exit 1
for name in guard domain; do
  expect "check $name.wsk" 0 "All checks passed" "$w" check ".claude/guardrail/$name.wsk"
  out=$("$w" test ".claude/guardrail/${name}_test.wsk" 2>&1)
  rc=$?
  if [ "$rc" = 0 ] && grep -qE 'All [1-9][0-9]* tests passed' <<<"$out"; then
    ok "test ${name}_test.wsk"
  else
    bad "test ${name}_test.wsk (exit $rc)" "$out"
  fi
done

[ "$failed" = 0 ] && say "smoke: all passed" || say "smoke: FAILED (files in $work)"
exit "$failed"
