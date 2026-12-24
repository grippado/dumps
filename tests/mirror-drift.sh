#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
UPSTREAM="${1:?uso: tests/mirror-drift.sh <repo dump-this local>}"
tag="$(jq -r '.plugins[0].source.ref' "$ROOT/.claude-plugin/marketplace.json")"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/dumps-drift.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT
pass=0
fail=0
ok() { pass=$((pass + 1)); echo "  ok   $1"; }
bad() { fail=$((fail + 1)); echo "  FAIL $1"; }

copy() { rm -rf "$WORK/r"; mkdir -p "$WORK/r"; tar --exclude=.git -cf - -C "$ROOT" . | tar -xf - -C "$WORK/r"; }
run() { bash "$WORK/r/scripts/check-dump-this-mirror.sh" "file://$UPSTREAM" 2>&1; }

copy
if run | grep -q "espelho == dump-this@$tag"; then ok "espelho íntegro passa"; else bad "espelho íntegro passa"; fi

copy
echo "x" >> "$WORK/r/agents/plugins/dump-this/skills/dump-this/SKILL.md"
if out="$(run)"; then bad "mudança no espelho deveria falhar"; elif grep -q "drift: agents/plugins" <<<"$out"; then ok "mudança no espelho falha"; else bad "mensagem errada: $out"; fi

copy
jq '.plugins[0].source.ref="v9.9.9"' "$WORK/r/.agents/plugins/marketplace.json" > "$WORK/m" && mv "$WORK/m" "$WORK/r/.agents/plugins/marketplace.json"
if out="$(run)"; then bad "pins divergentes deveriam falhar"; elif grep -q "pins diferentes" <<<"$out"; then ok "pins divergentes falham"; else bad "mensagem errada: $out"; fi

copy
for f in .claude-plugin/marketplace.json .agents/plugins/marketplace.json; do
  jq '.plugins[0].source.ref="main"' "$WORK/r/$f" > "$WORK/m" && mv "$WORK/m" "$WORK/r/$f"
done
if out="$(run)"; then bad "pin móvel deveria falhar"; elif grep -q "não é uma tag" <<<"$out"; then ok "pin que não é tag falha"; else bad "mensagem errada: $out"; fi

echo "resultado: $pass ok, $fail falhas"
[[ "$fail" -eq 0 ]]
