#!/usr/bin/env bash
set -uo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
new="https://grippado.github.io/dump-this/"
ok=0; bad=0
check() { if [ "$2" = "0" ]; then echo "ok   $1"; ok=$((ok+1)); else echo "FAIL $1"; bad=$((bad+1)); fi; }

grep -q "id=\"moved\"" "$root/site/skill/index.html" && grep -q "$new" "$root/site/skill/index.html"; check "old skill page is marked as moved and links the new site" "$?"
grep -q 'claude plugin install dump-this@dumps' "$root/site/skill/index.html" && grep -q 'codex plugin marketplace add grippado/dumps' "$root/site/skill/index.html" && grep -q 'install-agent all' "$root/site/skill/index.html"; check "legacy install commands are preserved on the old page" "$?"
grep -rq 'http-equiv="refresh"' "$root/site"; check "no redirect is active under site/" "$((1 - $? ))"
grep -q 'location.replace' "$root/site/skill/index.html"; check "old page does not redirect by script" "$((1 - $? ))"
grep -q "url=$new" "$root/scripts/migration/skill-redirect.html" && grep -q "canonical\" href=\"$new" "$root/scripts/migration/skill-redirect.html"; check "prepared redirect targets the standalone site" "$?"
grep -q 'site/dump-this.zip' "$root/.github/workflows/pages.yml" && grep -q 'site/dump-this-chatgpt.txt' "$root/.github/workflows/pages.yml" && grep -q 'style-packs/schema/v1.json' "$root/.github/workflows/pages.yml"; check "legacy ZIP, txt and schema URLs are still built" "$?"
for f in docs/agent.md docs/pt-BR/agent.md; do
  grep -q 'dump-this@dump-this' "$root/$f" && grep -q 'dump-this@dumps' "$root/$f" && grep -q '60' "$root/$f"; check "$f teaches the standalone install and the compatibility window" "$?"
done
python3 -I - "$root/docs/agent.md" "$root/docs/pt-BR/agent.md" "$root/scripts/migration/ACTIVATE.txt" "$root/scripts/migration/skill-redirect.html" <<'PY'
import sys
sys.exit(1 if any(c in open(f, encoding="utf-8").read() for f in sys.argv[1:] for c in "\u2014\u2013") else 0)
PY
check "no em or en dash in the new text" "$?"
echo "$ok ok, $bad failed"
[ "$bad" = 0 ]
