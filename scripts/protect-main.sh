#!/usr/bin/env bash
set -euo pipefail

: "${GITHUB_TOKEN:?defina GITHUB_TOKEN (token com permissão de admin no repo)}"
REPO="${REPO:-tiofih/PrAssisti}"
BRANCH="${BRANCH:-main}"

# Proteção de verdade: PR obrigatório, checks obrigatórios, admins NÃO
# bypassam. O rollback abre um PR de revert (.github/workflows/rollback.yml),
# então não precisa de exceção de push.
echo "Aplicando proteção em $REPO@$BRANCH (PR obrigatório; checks: test, lint, security)"
curl -fsS -X PUT \
  -H "Authorization: Bearer $GITHUB_TOKEN" \
  -H "Accept: application/vnd.github+json" \
  -H "X-GitHub-Api-Version: 2022-11-28" \
  "https://api.github.com/repos/$REPO/branches/$BRANCH/protection" \
  -d '{
    "required_status_checks": {
      "strict": true,
      "contexts": ["test", "lint", "security"]
    },
    "enforce_admins": true,
    "required_pull_request_reviews": {
      "dismiss_stale_reviews": true,
      "require_code_owner_reviews": false,
      "required_approving_review_count": 0
    },
    "restrictions": null,
    "required_conversation_resolution": true,
    "allow_force_pushes": false,
    "allow_deletions": false
  }' | python3 -m json.tool
