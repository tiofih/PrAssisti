#!/usr/bin/env bash
set -euo pipefail

: "${GITHUB_TOKEN:?defina GITHUB_TOKEN (token com permissão de admin no repo)}"
REPO="${REPO:-tiofih/PrAssisti}"
BRANCH="${BRANCH:-main}"

echo "Aplicando proteção em $REPO@$BRANCH (checks: test, lint)"
curl -fsS -X PUT \
  -H "Authorization: Bearer $GITHUB_TOKEN" \
  -H "Accept: application/vnd.github+json" \
  -H "X-GitHub-Api-Version: 2022-11-28" \
  "https://api.github.com/repos/$REPO/branches/$BRANCH/protection" \
  -d '{
    "required_status_checks": {"strict": true, "contexts": ["test", "lint"]},
    "enforce_admins": false,
    "required_pull_request_reviews": null,
    "restrictions": null,
    "allow_force_pushes": false,
    "allow_deletions": false
  }' | python3 -m json.tool
