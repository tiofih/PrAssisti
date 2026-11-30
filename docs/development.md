# Desenvolvimento

## Stack

- **Go 1.27**, `net/http` com roteamento nativo, `html/template` + JS vanilla em `internal/web/static` (zero build step, sem dependência externa, PWA offline).
- **Postgres 16** (`pgx/v5`), migrations SQL embutidas.
- **i18n** com `go-i18n` (pt-BR padrão + en).
- **Markdown** com `goldmark` + frontmatter YAML.
- **TMDB** para busca, ficha, temporadas e episódios.

## Estrutura

```
cmd/server          entrada
cmd/vaultsync       sync do vault Obsidian
cmd/import          importação de CSV (Netflix/IMDb/Letterboxd)
cmd/dedupe          fusão de filmes duplicados (título+ano)
cmd/adduser         criação de conta pela CLI
internal/config     env
internal/db         pool + migrations embutidas
internal/catalog    modelo, filtros e SQL
internal/importer   parser CSV + casamento com TMDB
internal/markdown   parser/render das notas do vault
internal/i18n       catálogos pt-BR/en
internal/tmdb       cliente TMDB
internal/vault      sync, índice e conflitos
internal/web        rotas, handlers, templates e assets
brand/              identidade, voz e mensagem
docs/               guias técnicos
```

## Testes

```bash
make test              # unitários, sem banco
make test-integration  # cria e usa o banco backlog_test (roda com -p 1)
```

Os testes de integração dão `TRUNCATE` nas tabelas e inserem ids explícitos. Por isso rodam contra um banco **dedicado** (`backlog_test`, criado pelo target) e não contra o de desenvolvimento: além de apagar os dados, deixariam as sequences atrás dos ids e o próximo filme adicionado pela interface falharia com `duplicate key`. A URL é validada — nome de banco que não termine em `_test` é recusado.

Para apontar para outro banco: `make test-integration TEST_DB_URL=...`.

## i18n

- Catálogos em `internal/i18n/catalogs/` (**pt-BR** padrão + en).
- Precedência: `?lang=` → cookie `lang` → `Accept-Language` (por q-value) → `DEFAULT_LOCALE`.
- Seletor **PT / EN** no header, persistido em cookie por 1 ano.
- Cobertura: strings de UI (templates, atributos e mensagens de erro) passam pelo catálogo; ficam de fora símbolos (↑ ↓ ✕) e unidades (`min`, `h`).

## Auth

- Bootstrap no primeiro start: `ADMIN_USER` + `ADMIN_PASSWORD`. Sem `ADMIN_PASSWORD` o boot falha com erro explícito — a senha nunca é gerada nem vai para o log. Depois disso, a troca é em `/settings`.
- Novos usuários: `go run ./cmd/adduser -user nome -password senha [-admin]`.
- Sessões ficam no Postgres (cookie `HttpOnly`, 30 dias); `COOKIE_SECURE=1` atrás de HTTPS.
- Público apenas `/login`, `/lang/{code}` e os assets da PWA; o resto, inclusive `/posters/`, exige sessão.
- **CSRF**: POSTs com `Origin`/`Referer` de outro host são bloqueados (403); cookies são `SameSite=Lax`.
- **Rate limit**: 5 tentativas de login por IP+usuário a cada 15 min; depois responde 429.

## Migrations

- Arquivos em `internal/db/migrations/`, embutidos no binário.
- `db.Migrate` aplica em ordem, uma vez cada, com advisory lock de sessão — app e sync podem subir juntos sem correr um contra o outro.

## Assets

CSS/JS são embutidos e servidos com ETag + gzip. As URLs levam `?v=<hash do conteúdo>`, então um deploy muda a URL e fura o cache do navegador e do service worker.
