# PrAssisti

![CI/CD](https://github.com/tiofih/PrAssisti/actions/workflows/ci-cd.yml/badge.svg)

Catálogo de filmes self-hosted (nome do repo: `tiofih/PrAssisti`).

App self-hosted de biblioteca/fila de filmes, em Go + Postgres, com Markdown como
formato de dados e sync bidirecional com o vault Obsidian.

## Stack

- Go 1.22, `net/http` (roteamento nativo), templates `html/template` + HTMX
- Postgres 16 (`pgx/v5`), migrations SQL embutidas
- i18n com `go-i18n` (pt-BR padrão + en)
- Markdown com `goldmark` + frontmatter YAML
- Testes: `go test ./...` (unitários) e `-tags=integration` (Postgres)

## Rodar

```bash
cp .env.example .env
docker compose up -d          # caddy (80/443) + app (127.0.0.1:8080) + db + sync
# ou só o banco e o server local:
docker compose up -d db
go run ./cmd/server
```

No compose completo a app fica atrás do Caddy em `https://localhost` (ou no
`DOMAIN` configurado); `http://localhost:8080` só responde da própria máquina.

O serviço `sync` roda `vaultsync --watch --index` com o vault em `${VAULT_PATH}`
(padrão `/opt/data/sync/Filmes`). Pôsteres são servidos em `/posters/` a partir
de `POSTER_DIR` (no compose, o diretório do vault montado como read-only).

## HTTPS (produção)

O serviço `caddy` do compose emite e renova o certificado (Let's Encrypt) e
redireciona `http://` para `https://`. A app escuta só em
`127.0.0.1:${APP_PORT}`, então não responde direto da internet nem por IP.

```bash
# .env no VPS
DOMAIN=prassisti.seudominio.com
COOKIE_SECURE=1
```

1. DNS `A`/`AAAA` do domínio apontando para o VPS.
2. Portas 80 e 443 liberadas no firewall (a 80 só serve ao desafio do
   certificado e ao redirect).
3. `docker compose up -d --build`.

Sem `DOMAIN` o Caddy cai em `localhost` com CA interna (certificado
self-signed): serve para testar o compose na máquina, não para produção.

HSTS fica desligado de propósito. Depois de algumas semanas com certificado
renovando sem erro, descomente o `header Strict-Transport-Security` no
`Caddyfile` — o navegador memoriza o HSTS, então é um passo consciente.

## Configuração em runtime

Login, contas e a chave do TMDB são editados em **`/settings`** (só admin).
A chave fica na tabela `settings`, não no ambiente.

`TMDB_API_KEY` no `.env` serve só de **bootstrap**: no primeiro start, se o
banco ainda não tem chave, o valor do ambiente é copiado para lá. Depois disso,
quem manda é o banco — trocar a chave pela tela não exige redeploy. O mesmo vale
para o `ADMIN_USER`, que é promovido a admin a cada start.

## Deploy (VPS)

```bash
cp .env.example .env   # DOMAIN, ADMIN_PASSWORD...
docker compose up -d --build
```

App em `https://${DOMAIN}`, atrás do Caddy. `app` publica apenas em
`127.0.0.1:${APP_PORT}` e `db` apenas em `127.0.0.1:5432`; o serviço `sync`
roda o watcher do vault.

O serviço `app` roda como **uid 10000** (dono do vault) para ler
`Projetos/assets/posters` (diretório `770 10000:10000`); sem isso o
`FileServer` devolve 403.

## CI/CD

Pipeline em `.github/workflows/ci-cd.yml`:

- **PR e push**: `gofmt`, `go vet`, testes unitários e de integração (Postgres 16 como service) e `golangci-lint`.
- **push na main** (após test+lint): SSH na VPS e executa `/usr/local/bin/prassisti-deploy`,
  que faz `git reset --hard origin/main`, `docker compose up -d --build` e healthcheck em `/login`.

Secrets do repositório (Settings → Secrets and variables → Actions):

| Secret | Valor |
|---|---|
| `VPS_HOST` | `72.61.27.39` |
| `VPS_USER` | `root` |
| `VPS_SSH_KEY` | conteúdo de `/root/.ssh/prassisti_deploy` (chave dedicada, com forced command) |
| `VPS_PORT` | `22` (opcional) |

> A chave de deploy usa `command=` no `authorized_keys`: mesmo que vaze, só executa o script de deploy.
> Atenção: o deploy faz `git reset --hard origin/main` na VPS — mudanças locais em arquivos versionados são descartadas.

## Rollback

Actions → **Rollback** → Run workflow → informe o SHA.

O runner entra na VPS (chave restrita) e executa `prassisti-rollback <sha>`, que faz
`git revert --no-edit`, push na `main`; o CI/CD roda de novo e deploya o revert.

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
- Em repositório privado no plano Free a proteção clássica pode não estar
  disponível; nesse caso use **Rulesets** na UI com os mesmos checks.

## Backup

```bash
make backup                      # pg_dump + tar do vault
make restore DUMP=.../db-....dump VAULT_TAR=.../vault-....tar.gz
```

- Destino: `/opt/data/backups/prassisti` (fora do repositório e do Syncthing).
- Conteúdo: `db-<stamp>.dump` (`pg_dump -Fc`), `vault-<stamp>.tar.gz`
  (`Filmes.md` + `Filmes/`; pôsteres ficam de fora) e `checksums-<stamp>.txt`.
- Retenção: 14 dias (`RETENTION_DAYS`).
- Agendado no cron do host: `15 3 * * *` → log em `/var/log/prassisti-backup.log`.
- Restauração validada em banco scratch (contagens idênticas) antes de entrar no ar.

## i18n

- Catálogos em `internal/i18n/catalogs/` (**pt-BR** padrão + en), 79 chaves cada.
- Precedência: `?lang=` → cookie `lang` → `Accept-Language` (por q-value) → `DEFAULT_LOCALE`.
- Seletor **PT / EN** no header, persistido em cookie por 1 ano.
- Cobertura: 100% das strings de UI (templates, atributos e mensagens de erro) passam
  pelo catálogo; ficam de fora apenas símbolos (↑ ↓ ✕) e unidades (`min`, `h`).

## Auth

- Bootstrap no primeiro start: `ADMIN_USER` + `ADMIN_PASSWORD`. Se `ADMIN_PASSWORD`
  ficar vazio, uma senha é gerada e logada uma única vez.
- Novos usuários: `go run ./cmd/adduser -user nome -password senha [-admin]`.
- Sessões ficam no Postgres (cookie `HttpOnly`, 30 dias); `COOKIE_SECURE=1` atrás de HTTPS.
- Público apenas `/login`, `/posters/` e os assets do PWA; o resto exige sessão.
- **CSRF**: POSTs com `Origin`/`Referer` de outro host são bloqueados (403); cookies são `SameSite=Lax`.
- **Rate limit**: 5 tentativas de login por IP+usuário a cada 15 min; depois responde 429.

## Testes

```bash
make test              # unitários, sem banco
make test-integration  # cria e usa o banco backlog_test (roda com -p 1)
```

Os testes de integração dão `TRUNCATE` nas tabelas e inserem ids explícitos.
Por isso rodam contra um banco **dedicado** (`backlog_test`, criado pelo
target) e não contra o de desenvolvimento: além de apagar os dados, eles
deixariam as sequences atrás dos ids e o próximo filme adicionado pela
interface falharia com `duplicate key`. A URL é validada — nome de banco que
não termine em `_test` é recusado.

Para apontar para outro banco: `make test-integration TEST_DB_URL=...`.

## Estrutura

```
cmd/server          entrada
internal/config     env
internal/db         pool + migrations embutidas
internal/catalog    modelo de filtros + SQL
internal/markdown   parser/render das notas do vault
internal/i18n       catálogos pt-BR/en
internal/tmdb       cliente TMDB (language=pt-BR)
internal/web        rotas, handlers e templates
```

## Rotas

| Método | Rota | Ação |
|---|---|---|
| GET | `/movies` | lista com filtros (q, genre, year_from, year_to, min_rating, sort) |
| GET | `/movies/new` | formulário + busca TMDB (`?q=`) |
| POST | `/movies` | cria (manual ou `tmdb_id`) |
| GET | `/movies/{id}` | detalhe + estado do usuário |
| GET | `/movies/{id}/edit` | formulário de edição |
| POST | `/movies/{id}` | atualiza |
| POST | `/movies/{id}/delete` | exclui |
| POST | `/movies/{id}/state` | status/nota/resenha |
| GET | `/queue` | fila atual + backup |
| POST | `/movies/{id}/queue` | entra na fila (`kind=current|backup`) |
| POST | `/queue/{id}/move` | reordena (`dir=up|down`) |
| POST | `/queue/{id}/remove` | sai da fila |
| GET/POST | `/login` | login (público) |
| POST | `/logout` | encerra a sessão |
| GET | `/stats` | estatísticas do usuário |
| GET | `/manifest.webmanifest` · `/sw.js` · `/icon.svg` | PWA (públicos) |

## Sync com o vault

```bash
# dry-run (não grava nada)
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes
# aplica
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --apply

# exporta o índice Filmes.md a partir do banco (seções gerenciadas)
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --index --apply
```

Frontmatter da nota:

| chave | direção | observação |
|---|---|---|
| `assistido` | ⇄ | `true` vira status `watched`, `false` vira `planned` |
| `tipo` | ⇄ | filmes / animacoes |
| `ano` | ⇄ | |
| `poster` | ⇄ | caminho no vault ou URL |
| `nota` | → | 1–10, **só exportação** |
| `resenha` | → | Markdown, **só exportação** |
| `spoiler` | → | **só exportação** |
| `media_type` | ⇄ | `series` marca a nota como série |
| `- [x] T1E2` | ⇄ | checkbox de episódio no corpo: ida e volta |

`nota`, `resenha` e `spoiler` são escritos ao gerar a nota a partir do banco,
mas o import ignora: resenha é texto longo editado no app, e mesclar os dois
lados exigiria um editor de resenha no Obsidian. O status, por ser um booleano,
continua indo e voltando.

Série guarda o progresso no **corpo** da nota, como checkbox do Obsidian:

```markdown
## Temporadas

### Temporada 1
- [x] T1E1 — Os Herdeiros do Dragão
- [ ] T1E2 — O Príncipe Canalha
```

O import só aplica esse bloco quando ele lista **todos** os episódios que o
banco conhece — uma nota podada à mão não zera progresso.

Nota: a exportação acontece quando a nota é criada ou recriada. Editar nota e
resenha no app **não** reescreve uma nota existente no vault.

- A classificação das notas vem da **seção do `Filmes.md`** (Filmes, Animações, Filmes de Natal, Barbie, Séries, Animes).
- Entradas do índice sem nota no banco (**órfãs**) são preservadas.
- Ordenação alfabética acento-insensível, com `✅` para assistidos.

Conflitos (mudou nos dois lados ou sem base) nunca são sobrescritos:

```bash
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --list-conflicts
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --resolve "Filmes/X (2001).md" --take db    # banco vence
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --resolve "Filmes/X (2001).md" --take file  # nota vence
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --resolve "Filmes/X (2001).md" --take merge # merge por campo
```

O `--take merge` usa o snapshot base guardado no banco: só grava se os lados
mudaram campos diferentes; se o mesmo campo divergiu, lista os campos e não grava.

Sync automático ao salvar (watcher, aplica sempre):

```bash
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --watch --index
```

Regra 3-way por hash (arquivo × banco × base sincronizada):

| Ação | Quando |
|---|---|
| `create` | nota nova, sem registro no banco |
| `update-db` | nota mudou depois do último sync |
| `export-file` | banco mudou (ou nota ausente): reescreve a nota |
| `conflict` | mudou nos dois lados ou sem base: não sobrescreve, só reporta |
| `noop` | hash igual |

## Próximos passos

1. CRUD de filmes + filtros reais no Postgres
2. Parser/importador do vault + plano de sync (hash/etag, conflito)
3. Auth multiusuário e fila (atual/backup)
4. Scrobble (fase 4) e integrações Radarr/Seerr
