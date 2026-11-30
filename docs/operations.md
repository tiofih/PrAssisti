# Operações

Guia de deploy, rollback, backup e proteção da branch `main`. Os comandos assumem um host Linux com Docker Compose e o repositório clonado.

## Deploy na VPS

```bash
cp .env.example .env   # APP_PORT, ADMIN_PASSWORD, VAULT_PATH...
docker compose up -d --build
```

- App em `http://<host>:${APP_PORT}` (padrão 8080).
- Postgres publicado apenas em `127.0.0.1`.
- Com vault: `docker compose --profile vault up -d --build` sobe também o `vaultsync`.
- Sem vault: `VAULT_ENABLED=0` no `.env`; só db + app.

O serviço `app` roda como **uid 10000** (dono do vault) para ler `Projetos/assets/posters`. Sem isso, o servidor de pôsteres devolve 403.

## CI/CD

Pipeline em `.github/workflows/ci-cd.yml`:

- **PR e push**: `gofmt`, `go vet`, testes unitários e de integração (Postgres 16 como service), `golangci-lint`, `govulncheck` (CVE alcançável) e `gosec` (HIGH+).
- **push na `main`** (após test+lint+security): SSH no host e execução de `/usr/local/bin/prassisti-deploy`, que faz `git reset --hard origin/main`, `docker compose up -d --build` e healthcheck em `/login`.

Secrets do repositório (Settings → Secrets and variables → Actions):

| Secret | Valor |
|---|---|
| `VPS_HOST` | host da VPS |
| `VPS_USER` | usuário do deploy |
| `VPS_SSH_KEY` | chave dedicada, com forced command |
| `VPS_PORT` | porta SSH (opcional, padrão 22) |

> A chave de deploy usa `command=` no `authorized_keys`: mesmo que vaze, só executa o script de deploy.
> Atenção: o deploy faz `git reset --hard origin/main` no host — mudanças locais em arquivos versionados são descartadas.

## Rollback

Actions → **Rollback** → Run workflow → informe o SHA.

O runner entra no host (chave restrita) e executa `prassisti-rollback <sha>`, que faz `git revert --no-edit`, push na `main`; o CI/CD roda de novo e deploya o revert.

Manual:

```bash
git revert <sha> && git push origin main   # a pipeline deploya
```

Log: `/var/log/prassisti-deploy.log`.

## Proteção da main

```bash
GITHUB_TOKEN=ghp_... ./scripts/protect-main.sh
```

- Exige os checks `test` e `lint`, bloqueia force push e deleção.
- Admins podem bypassar (`enforce_admins: false`) — necessário para o rollback.
- Em repositório privado no plano Free a proteção clássica pode não estar disponível; nesse caso use **Rulesets** na UI com os mesmos checks.

## Backup

```bash
make backup
make restore DUMP=.../db-....dump VAULT_TAR=.../vault-....tar.gz
```

- Destino padrão: `/opt/data/backups/prassisti` (fora do repositório e do Syncthing).
- Conteúdo: `db-<stamp>.dump` (`pg_dump -Fc`), `vault-<stamp>.tar.gz` (`Filmes.md` + `Filmes/`; pôsteres ficam de fora) e `checksums-<stamp>.txt`.
- Retenção: 14 dias (`RETENTION_DAYS`).
- Agendado no cron do host: `15 3 * * *` → log em `/var/log/prassisti-backup.log`.
- Restauração validada em banco scratch (contagens idênticas) antes de entrar no ar.
