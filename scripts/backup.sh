#!/usr/bin/env bash
set -euo pipefail

PROJECT_DIR="${PROJECT_DIR:-/opt/data/sync/backlog-filmes}"
BACKUP_DIR="${BACKUP_DIR:-/opt/data/backups/prassisti}"
VAULT_DIR="${VAULT_DIR:-/opt/data/sync/Filmes}"
RETENTION_DAYS="${RETENTION_DAYS:-14}"
DB_USER="${DB_USER:-backlog}"
DB_NAME="${DB_NAME:-backlog}"

log() { printf '%s %s\n' "$(date -Is)" "$*"; }

mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"
cd "$PROJECT_DIR"

STAMP="$(date +%Y%m%d-%H%M%S)"
DB_OUT="$BACKUP_DIR/db-$STAMP.dump"
VAULT_OUT="$BACKUP_DIR/vault-$STAMP.tar.gz"
SUM_OUT="$BACKUP_DIR/checksums-$STAMP.txt"

log "iniciando backup $STAMP"

docker compose exec -T db pg_dump -U "$DB_USER" -d "$DB_NAME" -Fc > "$DB_OUT"
if [ ! -s "$DB_OUT" ] || [ "$(head -c 5 "$DB_OUT")" != "PGDMP" ]; then
  log "ERRO: dump inválido em $DB_OUT"
  rm -f "$DB_OUT"
  exit 1
fi

tar -czf "$VAULT_OUT" -C "$VAULT_DIR" Filmes.md Filmes

sha256sum "$DB_OUT" "$VAULT_OUT" > "$SUM_OUT"

find "$BACKUP_DIR" -maxdepth 1 -type f \
  \( -name 'db-*.dump' -o -name 'vault-*.tar.gz' -o -name 'checksums-*.txt' \) \
  -mtime +"$RETENTION_DAYS" -delete

log "ok: $(basename "$DB_OUT") ($(du -h "$DB_OUT" | cut -f1)), $(basename "$VAULT_OUT") ($(du -h "$VAULT_OUT" | cut -f1)); retenção ${RETENTION_DAYS}d"
