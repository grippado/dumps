#!/usr/bin/env bash
set -uo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
new="https://grippado.github.io/dump-this/"
page="$root/site/skill/index.html"
ok=0; bad=0
check() { if [ "$2" = "0" ]; then echo "ok   $1"; ok=$((ok+1)); else echo "FAIL $1"; bad=$((bad+1)); fi; }

grep -q "http-equiv=\"refresh\" content=\"0; url=$new\"" "$page" && grep -q "rel=\"canonical\" href=\"$new\"" "$page"; check "old skill page redirects to the standalone site and declares it canonical" "$?"
[ "$(grep -rl 'http-equiv="refresh"' "$root/site" | wc -l | tr -d ' ')" = "2" ] && grep -q "http-equiv=\"refresh\" content=\"0; url=${new}style-packs/\"" "$root/site/style-packs/index.html"; check "only the old skill and style pack pages redirect" "$?"
grep -qF "href=\"${new}" "$root/site/index.html" && ! grep -Eq 'plugin (marketplace )?(add|install)|install-agent|href="(skill|style-packs)/"' "$root/site/index.html"; check "the landing links out to dump-this and carries no install tutorial" "$?"
grep -q 'location.replace' "$page"; check "redirect does not depend on script" "$((1 - $? ))"
grep -q "href=\"${new}#install\"" "$page"; check "redirect page links the new install section" "$?"
grep -q 'claude plugin install dump-this@dumps' "$page" && grep -q 'codex plugin marketplace add grippado/dumps' "$page"; check "legacy install commands stay readable on the redirect page" "$?"
grep -q 'href="../dump-this.zip"' "$page" && grep -q 'href="../dump-this-chatgpt.txt"' "$page" && grep -q 'href="../style-packs/schema/v1.json"' "$page"; check "redirect page links the legacy downloads" "$?"
grep -q 'site/dump-this.zip' "$root/.github/workflows/pages.yml" && grep -q 'site/dump-this-chatgpt.txt' "$root/.github/workflows/pages.yml" && grep -q 'style-packs/schema/v1.json' "$root/.github/workflows/pages.yml" && grep -q 'style-packs/pack.json' "$root/.github/workflows/pages.yml"; check "legacy ZIP, txt, pack and schema URLs are still built" "$?"
grep -q '"name": "dumps"' "$root/.claude-plugin/marketplace.json" && grep -q '"name": "dump-this"' "$root/.claude-plugin/marketplace.json" && grep -q '"name": "dumps"' "$root/.agents/plugins/marketplace.json"; check "dump-this@dumps marketplaces are untouched" "$?"
for f in docs/agent.md docs/pt-BR/agent.md; do
  grep -q 'dump-this@dump-this' "$root/$f" && grep -q 'dump-this@dumps' "$root/$f" && grep -q '60' "$root/$f"; check "$f teaches the standalone install and the compatibility window" "$?"
done
python3 -I - "$root/docs/agent.md" "$root/docs/pt-BR/agent.md" "$root/scripts/migration/REDIRECT.txt" "$page" "$root/README.md" "$root/README.pt-BR.md" <<'PY'
import sys
sys.exit(1 if any(c in open(f, encoding="utf-8").read() for f in sys.argv[1:] for c in "\u2014\u2013") else 0)
PY
check "no em or en dash in the text" "$?"
echo "$ok ok, $bad failed"
[ "$bad" = 0 ]
