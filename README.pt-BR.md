<p align="center">
  <img src="docs/assets/hero.jpg" alt="PrAssisti — uma sala de cinema quente e escura" width="100%">
</p>

<h1 align="center">
  <img src="docs/assets/icon.svg" width="40" alt=""> PrAssisti
</h1>

<p align="center">
  <strong>Seu cinema particular.</strong><br>
  Uma biblioteca self-hosted de filmes e séries, com metadados do TMDB, sync em Markdown e uma fila que sai do papel.
</p>

<p align="center">
  <a href="README.md">English</a> ·
  <a href="#rodar">Rodar</a> ·
  <a href="docs/">Documentação</a> ·
  <a href="brand/README.md">Marca</a>
</p>

<p align="center">
  <a href="https://github.com/tiofih/PrAssisti/actions/workflows/ci-cd.yml"><img src="https://github.com/tiofih/PrAssisti/actions/workflows/ci-cd.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white" alt="Go 1.27">
  <img src="https://img.shields.io/badge/PostgreSQL-16-4169E1?logo=postgresql&logoColor=white" alt="PostgreSQL 16">
  <img src="https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker&logoColor=white" alt="Docker Compose">
  <img src="https://img.shields.io/badge/PWA-instalável-e8b163" alt="PWA">
  <img src="https://img.shields.io/badge/i18n-pt--BR%20%2F%20en-b3a99b" alt="pt-BR / en">
  <img src="https://img.shields.io/badge/license-AGPL--3.0-1f6feb" alt="AGPL-3.0">
</p>

## Por que o PrAssisti

O streaming deixou a biblioteca infinita e a decisão mais difícil. Suas listas moram em cinco serviços, o progresso das séries se perde e os dados não são seus.

O PrAssisti é o contrário: uma sala quieta e self-hosted para os filmes e séries que você realmente acompanha. Ele guarda os pôsteres, a fila, as notas, as resenhas e o episódio em que você parou. Roda no seu servidor, escreve no seu Postgres e pode espelhar tudo em Markdown no seu vault do Obsidian.

Sem anúncios. Sem feed. Sem conta em tracker de terceiros.

## Por dentro

<p align="center">
  <img src="docs/assets/library.pt-BR.jpg" alt="Biblioteca com pôsteres, status e filtros" width="100%">
</p>
<p align="center"><em>A biblioteca: pôsteres, status, filtros e rolagem infinita.</em></p>

<table>
  <tr>
    <td width="50%"><img src="docs/assets/movie.pt-BR.jpg" alt="Ficha do filme"></td>
    <td width="50%"><img src="docs/assets/series.pt-BR.jpg" alt="Progresso da série"></td>
  </tr>
  <tr>
    <td><em>Ficha do filme: sinopse, tags, nota e resenha.</em></td>
    <td><em>Série: temporadas, episódios e progresso.</em></td>
  </tr>
</table>

## O que ele faz

- **Uma biblioteca que é sua.** Postgres como fonte da verdade, sync opcional em Markdown/Obsidian, sem lock-in.
- **Sempre um próximo.** Fila atual e backup, arrastar para reordenar, desfazer, continuar assistindo e “me surpreenda”.
- **Metadados sem trabalho.** Busca no TMDB, pôster, sinopse, gêneros e tags. Ressync de um título sem apagar e recadastrar.
- **Séries que acompanham.** Temporadas, episódios, progresso, próximo episódio e nota/resenha por episódio.
- **Importa seu histórico.** `ViewingActivity.csv` da Netflix, watchlist do IMDb e do Letterboxd, ou CSV genérico.
- **Parece um app.** PWA instalável, pôsteres offline, foco de teclado e interface pt-BR/en.

## Rodar

```bash
git clone https://github.com/tiofih/PrAssisti.git
cd PrAssisti
cp .env.example .env
# obrigatório no primeiro start: ADMIN_PASSWORD
# opcional: TMDB_API_KEY (ou configure depois em /settings)
docker compose up -d
```

Abra <http://localhost:8080>, entre com `ADMIN_USER` / `ADMIN_PASSWORD` e configure a chave do TMDB em **Configurações**.

- **Sem Obsidian?** `VAULT_ENABLED=0` no `.env`. O app roda só com Postgres; os pôsteres vêm do TMDB.
- **Com Obsidian?** `docker compose --profile vault up -d` sobe também o watcher `vaultsync`.
- **Desenvolvimento local:** `docker compose up -d db && go run ./cmd/server`.

## Importar histórico

Netflix, IMDb e Letterboxd não têm API pública de histórico. Exporte um CSV e importe em **`/import`** ou pela CLI:

```bash
go run ./cmd/import --file ViewingActivity.csv            # dry-run
go run ./cmd/import --file ViewingActivity.csv --apply    # grava
```

Filmes são casados por título e ano, com fallback sem acento. Séries são criadas com temporadas e episódios, e o episódio assistido é marcado quando dá para identificar. Títulos existentes são pulados, nunca sobrescritos. Duplicados antigos podem ser fundidos com `go run ./cmd/dedupe` (ou `docker compose exec app /dedupe` no deploy Docker), depois `--apply`.

[Guia completo de importação →](docs/import.md)

## Stack

- **Go 1.27** com `net/http`, `html/template` e JS vanilla. Sem build step, sem framework de frontend.
- **Postgres 16** com `pgx/v5` e migrations SQL embutidas.
- **TMDB** para busca, pôster, sinopse, temporadas e episódios.
- **Markdown** com `goldmark` e frontmatter YAML para o sync opcional com o vault.
- **PWA** com service worker para pôsteres offline.
- **CI** com testes unitários e de integração, `golangci-lint`, `govulncheck` e `gosec`.

```mermaid
flowchart LR
  B[Navegador / PWA] --> W[Servidor Go]
  W --> P[(Postgres 16)]
  W --> T[API do TMDB]
  W -->|pôsteres| V[Vault Obsidian]
  S[vaultsync] <--> P
  S <--> V
  C[Importação CSV] --> W
```

## Configuração

| Variável | Padrão | Para quê |
|---|---|---|
| `DATABASE_URL` | `postgres://backlog:backlog@localhost:5432/backlog` | Conexão com o Postgres |
| `PORT` | `8080` | Porta HTTP |
| `ADMIN_USER` | `tiofih` | Conta admin criada no primeiro boot |
| `ADMIN_PASSWORD` | — | Obrigatória no primeiro boot; nunca vai para o log |
| `DEFAULT_USER` | `tiofih` | Dono do catálogo padrão |
| `TMDB_API_KEY` | — | Só bootstrap; a chave em `/settings` manda |
| `POSTER_DIR` | — | Diretório de pôsteres do vault (`/posters/`) |
| `VAULT_ENABLED` | `1` | `0` roda sem Obsidian |
| `COOKIE_SECURE` | `0` | `1` atrás de HTTPS |
| `APP_PORT` / `DB_PORT` | `8080` / `5432` | Portas do Docker Compose |

Veja [`.env.example`](.env.example) para a lista completa.

## Documentação

- [Importar de streamings](docs/import.md)
- [Sync com o vault Obsidian](docs/vault-sync.md)
- [Rotas HTTP](docs/routes.md)
- [Operações: deploy, rollback e backup](docs/operations.md)
- [Desenvolvimento: testes, i18n e auth](docs/development.md)
- [Marca](brand/README.md)

## Desenvolvimento

```bash
make test              # unitários, sem banco
make test-integration  # banco dedicado backlog_test
```

Os testes de integração dão `TRUNCATE` no banco, então só rodam contra um banco cujo nome termina em `_test`.

## Contribuindo

Issues e pull requests são bem-vindos. Mantenha as mudanças pequenas, rode os testes e siga a [voz da marca](brand/voice.md). Decisões de arquitetura ficam em [`contributing/decisions/`](contributing/decisions/README.md).

## Licença

O PrAssisti é licenciado sob a [GNU Affero General Public License v3.0](LICENSE). Se você rodar uma versão modificada como serviço de rede, a AGPL exige oferecer o código correspondente.

---

<p align="center"><sub>Feito com Go, Postgres, TMDB e muitas sessões da tarde.</sub></p>
