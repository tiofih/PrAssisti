# PrAssisti

Catálogo de filmes self-hosted (nome do repo: `tiofih/PrAssisti`).

App self-hosted de catálogo/fila de filmes, em Go + Postgres, com Markdown como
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
docker compose up -d db
go run ./cmd/server
```

## Testes

```bash
make test              # unitários, sem banco
make test-integration  # precisa de Postgres em TEST_DATABASE_URL
```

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

## Próximos passos

1. CRUD de filmes + filtros reais no Postgres
2. Parser/importador do vault + plano de sync (hash/etag, conflito)
3. Auth multiusuário e fila (atual/backup)
4. Scrobble (fase 4) e integrações Radarr/Seerr
