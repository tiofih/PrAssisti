<p align="center">
  <img src="docs/assets/hero.jpg" alt="PrAssisti — a warm, dark private cinema" width="100%">
</p>

<h1 align="center">
  <img src="docs/assets/icon.svg" width="40" alt=""> PrAssisti
</h1>

<p align="center">
  <strong>Your private cinema.</strong><br>
  A self-hosted movie and TV library with TMDB metadata, Markdown sync, and a queue that actually gets used.
</p>

<p align="center">
  <a href="README.pt-BR.md">Português</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="docs/">Docs</a> ·
  <a href="brand/README.md">Brand</a>
</p>

<p align="center">
  <a href="https://github.com/tiofih/PrAssisti/actions/workflows/ci-cd.yml"><img src="https://github.com/tiofih/PrAssisti/actions/workflows/ci-cd.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white" alt="Go 1.27">
  <img src="https://img.shields.io/badge/PostgreSQL-16-4169E1?logo=postgresql&logoColor=white" alt="PostgreSQL 16">
  <img src="https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker&logoColor=white" alt="Docker Compose">
  <img src="https://img.shields.io/badge/PWA-installable-e8b163" alt="PWA">
  <img src="https://img.shields.io/badge/i18n-pt--BR%20%2F%20en-b3a99b" alt="pt-BR / en">
  <img src="https://img.shields.io/badge/license-AGPL--3.0-1f6feb" alt="AGPL-3.0">
</p>

## Why PrAssisti

Streaming made the library infinite and the decision harder. Your watchlists live in five services, your series progress is scattered, and the data isn't yours.

PrAssisti is the opposite: a quiet, self-hosted room for the films and series you actually care about. It keeps the posters, the queue, the ratings, the reviews and the episode you stopped at. It runs on your server, writes to your Postgres, and can mirror everything to Markdown in your Obsidian vault.

No ads. No feed. No account on someone else's tracker.

## A look inside

<p align="center">
  <img src="docs/assets/library.en.jpg" alt="Library with posters, status and filters" width="100%">
</p>
<p align="center"><em>The library: posters, status, filters and infinite scroll.</em></p>

<table>
  <tr>
    <td width="50%"><img src="docs/assets/movie.en.jpg" alt="Movie detail"></td>
    <td width="50%"><img src="docs/assets/series.en.jpg" alt="Series progress"></td>
  </tr>
  <tr>
    <td><em>Movie detail: synopsis, tags, rating and review.</em></td>
    <td><em>Series: seasons, episodes and progress.</em></td>
  </tr>
</table>

## What it does

- **A library that is yours.** Postgres as the source of truth, optional Markdown/Obsidian sync, no lock-in.
- **Always a next watch.** Current and backup queues, drag to reorder, undo, continue watching, and “surprise me”.
- **Metadata without busywork.** TMDB search, posters, synopsis, genres and tags. Resync a title without deleting it.
- **Series that keep up.** Seasons, episodes, progress, next episode, and per-episode ratings and reviews.
- **Import your history.** Netflix `ViewingActivity.csv`, IMDb and Letterboxd watchlists, or a generic CSV.
- **Feels like an app.** Installable PWA, offline posters, keyboard focus, and a pt-BR/en interface.

## Quick start

```bash
git clone https://github.com/tiofih/PrAssisti.git
cd PrAssisti
cp .env.example .env
# required on first boot: ADMIN_PASSWORD
# optional: TMDB_API_KEY (or set it later in /settings)
docker compose up -d
```

Open <http://localhost:8080>, sign in with `ADMIN_USER` / `ADMIN_PASSWORD`, then set the TMDB key in **Settings**.

- **No Obsidian?** Set `VAULT_ENABLED=0` in `.env`. The app runs with Postgres only; posters come from TMDB.
- **With Obsidian?** `docker compose --profile vault up -d` also starts the `vaultsync` watcher.
- **Local development:** `docker compose up -d db && go run ./cmd/server`.

## Import your history

Netflix, IMDb and Letterboxd don't offer public history APIs. Export a CSV and import it in **`/import`** or with the CLI:

```bash
go run ./cmd/import --file ViewingActivity.csv            # dry-run
go run ./cmd/import --file ViewingActivity.csv --apply    # write
```

Movies are matched by title and year, with an accent-insensitive fallback. Series are created with seasons and episodes, and the watched episode is marked when it can be identified. Existing titles are skipped, never overwritten. Already duplicated entries can be merged with `go run ./cmd/dedupe` (or `docker compose exec app /dedupe` on a Docker deploy), then `--apply`.

[Full import guide →](docs/import.md)

## Stack

- **Go 1.27** with `net/http`, `html/template` and vanilla JS. No build step, no frontend framework.
- **Postgres 16** with `pgx/v5` and embedded SQL migrations.
- **TMDB** for search, posters, synopsis, seasons and episodes.
- **Markdown** with `goldmark` and YAML frontmatter for the optional vault sync.
- **PWA** with a service worker for offline posters.
- **CI** with unit and integration tests, `golangci-lint`, `govulncheck` and `gosec`.

```mermaid
flowchart LR
  B[Browser / PWA] --> W[Go web server]
  W --> P[(Postgres 16)]
  W --> T[TMDB API]
  W -->|posters| V[Obsidian vault]
  S[vaultsync] <--> P
  S <--> V
  C[CSV import] --> W
```

## Configuration

| Variable | Default | Purpose |
|---|---|---|
| `DATABASE_URL` | `postgres://backlog:backlog@localhost:5432/backlog` | Postgres connection |
| `PORT` | `8080` | HTTP port |
| `ADMIN_USER` | `tiofih` | Admin account created on first boot |
| `ADMIN_PASSWORD` | — | Required on first boot; never logged |
| `DEFAULT_USER` | `tiofih` | Owner of the default catalog |
| `TMDB_API_KEY` | — | Bootstrap only; the key in `/settings` wins |
| `POSTER_DIR` | — | Directory with vault posters (`/posters/`) |
| `VAULT_ENABLED` | `1` | `0` runs without Obsidian |
| `COOKIE_SECURE` | `0` | `1` behind HTTPS |
| `APP_PORT` / `DB_PORT` | `8080` / `5432` | Docker Compose ports |

See [`.env.example`](.env.example) for the full list.

## Documentation

- [Importing from streamings](docs/import.md)
- [Obsidian vault sync](docs/vault-sync.md)
- [HTTP routes](docs/routes.md)
- [Operations: deploy, rollback and backup](docs/operations.md)
- [Development: tests, i18n and auth](docs/development.md)
- [Brand kit](brand/README.md)

<sub>Technical guides are in Portuguese for now; the two READMEs are in English and Portuguese.</sub>

## Development

```bash
make test              # unit tests, no database
make test-integration  # dedicated backlog_test database
```

Integration tests truncate the database, so they only run against a database whose name ends in `_test`.

## Contributing

Issues and pull requests are welcome. Keep changes small, run the tests, and follow the [brand voice](brand/voice.md). Architecture decisions live in [`contributing/decisions/`](contributing/decisions/README.md).

## License

PrAssisti is licensed under the [GNU Affero General Public License v3.0](LICENSE). If you run a modified version as a network service, the AGPL requires you to offer the corresponding source.

---

<p align="center"><sub>Built with Go, Postgres, TMDB and a lot of film nights.</sub></p>
