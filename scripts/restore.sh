#!/usr/bin/env bash
set -euo pipefail

PROJECT_DIR="${PROJECT_DIR:-/opt/data/sync/backlog-filmes}"
VAULT_DIR="${VAULT_DIR:-/opt/data/sync/Filmes}"
DB_USER="${DB_USER:-backlog}"
DB_NAME="${DB_NAME:-backlog}"

log() { printf '%s %s\n' "$(date -Is)" "$*"; }

DUMP="${1:-}"
if [ -z "$DUMP" ] || [ ! -f "$DUMP" ]; then
  echo "uso: $0 <arquivo.dump> [vault.tar.gz]" >&2
  exit 2
fi
VAULT_TAR="${2:-}"

cd "$PROJECT_DIR"
log "parando app e sync"
docker compose stop app sync

log "recriando banco $DB_NAME"
docker compose exec -T db dropdb -U "$DB_USER" --if-exists "$DB_NAME"
docker compose exec -T db createdb -U "$DB_USER" "$DB_NAME"
docker compose exec -T db pg_restore -U "$DB_USER" -d "$DB_NAME" --no-owner < "$DUMP"

if [ -n "$VAULT_TAR" ] && [ -f "$VAULT_TAR" ]; then
  log "restaurando vault de $VAULT_TAR"
  tar -xzf "$VAULT_TAR" -C "$VAULT_DIR"
fi

log "subindo app e sync"
docker compose start app sync
log "restauração concluída"
