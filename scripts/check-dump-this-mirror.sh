#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SRC_OVERRIDE="${1:-}"

claude_ref="$(jq -r '.plugins[] | select(.name=="dump-this") | .source.ref' "$ROOT/.claude-plugin/marketplace.json")"
codex_ref="$(jq -r '.plugins[] | select(.name=="dump-this") | .source.ref' "$ROOT/.agents/plugins/marketplace.json")"
claude_url="$(jq -r '.plugins[] | select(.name=="dump-this") | .source.url' "$ROOT/.claude-plugin/marketplace.json")"
codex_url="$(jq -r '.plugins[] | select(.name=="dump-this") | .source.url' "$ROOT/.agents/plugins/marketplace.json")"

[[ "$claude_ref" == "$codex_ref" && "$claude_url" == "$codex_url" ]] || { echo "drift: os dois marketplaces apontam para pins diferentes ($claude_url@$claude_ref x $codex_url@$codex_ref)" >&2; exit 1; }
[[ "$claude_ref" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "drift: o pin '$claude_ref' não é uma tag vX.Y.Z" >&2; exit 1; }

work="$(mktemp -d "${TMPDIR:-/tmp}/dumps-mirror.XXXXXX")"
trap 'rm -rf "$work"' EXIT
git clone -q --depth 1 --branch "$claude_ref" "${SRC_OVERRIDE:-$claude_url}" "$work/src"

if ! diff -r "$work/src/skills/dump-this" "$ROOT/agents/plugins/dump-this/skills/dump-this" >"$work/diff"; then
  echo "drift: agents/plugins/dump-this/skills/dump-this difere de $claude_ref em dump-this:" >&2
  head -20 "$work/diff" >&2
  exit 1
fi
diff -q "$work/src/chatgpt/instructions.md" "$ROOT/agents/chatgpt/instructions.md" >/dev/null || { echo "drift: instruções do ChatGPT diferem de $claude_ref" >&2; exit 1; }
diff -q "$work/src/commands/dump-this.md" "$ROOT/agents/commands/dump-this.md" >/dev/null || { echo "drift: comando legado difere de $claude_ref" >&2; exit 1; }
echo "espelho == dump-this@$claude_ref"
