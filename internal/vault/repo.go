package vault

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tiofih/PrAssisti/internal/db"
	"github.com/tiofih/PrAssisti/internal/poster"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

type MovieState struct {
	ID          int64
	Title       string
	Year        int
	Poster      string
	Synopsis    string
	SourceLabel string
	SourceURL   string
	Kind        string
	MediaType   string
	Seasons     []SeasonState
	Assisted    bool
	Rating      int
	Review      string
	Spoiler     bool
	FileHash    string
	UpdatedAt   time.Time
}

func (r *Repository) EnsureUser(ctx context.Context, username string) (int64, error) {
	var id int64
	err := r.pool.QueryRow(ctx, `
INSERT INTO users (username) VALUES ($1)
ON CONFLICT (username) DO UPDATE SET username = EXCLUDED.username
RETURNING id`, username).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("ensure user: %w", err)
	}
	return id, nil
}

const movieStateQuery = `
SELECT m.id,
       COALESCE(mt.title, m.original_title) AS title,
       COALESCE(m.release_year, 0) AS release_year,
       COALESCE(m.poster_path, '') AS poster_path,
       COALESCE(m.overview_pt, '') AS overview_pt,
       COALESCE(m.source_label, '') AS source_label,
       COALESCE(m.source_url, '') AS source_url,
       COALESCE(m.kind, 'filmes') AS kind,
       COALESCE(m.file_hash, '') AS file_hash,
       m.updated_at,
       COALESCE(m.media_type, 'movie') AS media_type,
       (` + db.StatusExpr + `) AS status,
       COALESCE(um.rating, 0) AS rating,
       COALESCE(um.review, '') AS review,
       COALESCE(um.review_spoiler, false) AS review_spoiler
FROM movies m
LEFT JOIN movie_titles mt ON mt.movie_id = m.id AND mt.locale = 'pt-BR'
LEFT JOIN user_movies um ON um.movie_id = m.id AND um.user_id = $2
WHERE m.file_path = $1`

// SeasonState é uma temporada com os episódios e o que já foi visto.
type SeasonState struct {
	Number   int
	Name     string
	Episodes []EpisodeState
}

// EpisodeState é um episódio na visão do vault.
type EpisodeState struct {
	Season  int
	Number  int
	Name    string
	Watched bool
}

func (r *Repository) GetByPath(ctx context.Context, path string, userID int64) (*MovieState, error) {
	var (
		s      MovieState
		status string
	)
	err := r.pool.QueryRow(ctx, movieStateQuery, path, userID).Scan(
		&s.ID, &s.Title, &s.Year, &s.Poster, &s.Synopsis, &s.SourceLabel,
		&s.SourceURL, &s.Kind, &s.FileHash, &s.UpdatedAt, &s.MediaType, &status,
		&s.Rating, &s.Review, &s.Spoiler,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get movie by path: %w", err)
	}
	s.Assisted = status == "watched"
	if s.MediaType == "series" {
		seasons, err := r.seasonsFor(ctx, userID, s.ID)
		if err != nil {
			return nil, err
		}
		s.Seasons = seasons
	}
	return &s, nil
}

// seasonsFor carrega temporadas e episódios com o estado de "visto" do usuário.
func (r *Repository) seasonsFor(ctx context.Context, userID, seriesID int64) ([]SeasonState, error) {
	rows, err := r.pool.Query(ctx, `
SELECT se.number, COALESCE(se.name, ''),
       COALESCE(ep.number, 0), COALESCE(ep.name, ''),
       (ue.watched_at IS NOT NULL) AS watched
FROM seasons se
LEFT JOIN episodes ep
       ON ep.series_id = se.series_id AND ep.season = se.number
LEFT JOIN user_episodes ue
       ON ue.series_id = se.series_id AND ue.season = ep.season
      AND ue.number = ep.number AND ue.user_id = $2
WHERE se.series_id = $1
ORDER BY se.number, ep.number`, seriesID, userID)
	if err != nil {
		return nil, fmt.Errorf("seasons for vault: %w", err)
	}
	defer rows.Close()

	var seasons []SeasonState
	for rows.Next() {
		var (
			number  int
			name    string
			epNum   int
			epName  string
			watched bool
		)
		if err := rows.Scan(&number, &name, &epNum, &epName, &watched); err != nil {
			return nil, fmt.Errorf("scan season: %w", err)
		}
		if len(seasons) == 0 || seasons[len(seasons)-1].Number != number {
			seasons = append(seasons, SeasonState{Number: number, Name: name})
		}
		if epNum > 0 {
			last := &seasons[len(seasons)-1]
			last.Episodes = append(last.Episodes, EpisodeState{Season: number, Number: epNum, Name: epName, Watched: watched})
		}
	}
	return seasons, rows.Err()
}

func (r *Repository) GetBase(ctx context.Context, path string) (BaseState, error) {
	var (
		hash     string
		syncedAt time.Time
	)
	var content string
	err := r.pool.QueryRow(ctx, `SELECT content_hash, synced_at, COALESCE(content, '') FROM sync_files WHERE path = $1`, path).Scan(&hash, &syncedAt, &content)
	if errors.Is(err, pgx.ErrNoRows) {
		return BaseState{}, nil
	}
	if err != nil {
		return BaseState{}, fmt.Errorf("get base: %w", err)
	}
	return BaseState{Exists: true, Hash: hash, SyncedAt: syncedAt, Content: content}, nil
}

func (r *Repository) ListSyncedPaths(ctx context.Context) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT path FROM sync_files ORDER BY path`)
	if err != nil {
		return nil, fmt.Errorf("list synced paths: %w", err)
	}
	defer rows.Close()

	var paths []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, rows.Err()
}

func (r *Repository) UpsertFromFilm(ctx context.Context, userID int64, f Film) (int64, error) {
	// O frontmatter é editável por qualquer coisa que escreva no vault: pôster
	// fora de /posters/ ou do TMDB não entra no banco.
	if !poster.Valid(f.Poster) {
		f.Poster = ""
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id int64
	err = tx.QueryRow(ctx, `
INSERT INTO movies (original_title, release_year, poster_path, overview_pt, file_path, file_hash, kind, source_label, source_url, media_type)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (file_path) DO UPDATE SET
    original_title = EXCLUDED.original_title,
    release_year   = EXCLUDED.release_year,
    poster_path    = EXCLUDED.poster_path,
    overview_pt    = EXCLUDED.overview_pt,
    file_hash      = EXCLUDED.file_hash,
    kind           = EXCLUDED.kind,
    source_label   = EXCLUDED.source_label,
    source_url     = EXCLUDED.source_url,
    media_type     = EXCLUDED.media_type,
    updated_at     = now()
RETURNING id`,
		f.Title, nullIfZero(f.Year), nullIfEmpty(f.Poster), nullIfEmpty(f.Synopsis),
		f.Path, f.Hash, f.Type, nullIfEmpty(f.SourceLabel), nullIfEmpty(f.SourceURL), mediaTypeOrMovie(f),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("upsert movie: %w", err)
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO movie_titles (movie_id, locale, title) VALUES ($1, 'pt-BR', $2)
ON CONFLICT (movie_id, locale) DO UPDATE SET title = EXCLUDED.title`, id, f.Title); err != nil {
		return 0, fmt.Errorf("upsert title: %w", err)
	}

	status := "planned"
	if f.Assisted {
		status = "watched"
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO user_movies (user_id, movie_id, status, rating, review, review_spoiler)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id, movie_id) DO UPDATE SET
    status = EXCLUDED.status,
    rating = COALESCE(user_movies.rating, EXCLUDED.rating),
    review = COALESCE(NULLIF(user_movies.review, ''), EXCLUDED.review),
    review_spoiler = CASE
        WHEN NULLIF(user_movies.review, '') IS NULL
        THEN user_movies.review_spoiler OR EXCLUDED.review_spoiler
        ELSE user_movies.review_spoiler
    END,
    updated_at = now()`,
		userID, id, status, nullIfZero(f.Rating), nullIfEmpty(f.Review), f.Spoiler); err != nil {
		return 0, fmt.Errorf("upsert user movie: %w", err)
	}

	// Série: a nota é a fonte do "visto" dos episódios. Só aplica quando a nota
	// lista todos os episódios que o banco conhece — uma nota parcial (podada à
	// mão) não pode zerar o progresso.
	if f.MediaType == "series" && len(f.Episodes) > 0 {
		if err := applyEpisodeMarks(ctx, tx, userID, id, f.Episodes); err != nil {
			return 0, err
		}
	}

	// As tags da nota deixam de ser descartadas: viram tags do filme.
	for _, raw := range f.Tags {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		var tagID int64
		if err := tx.QueryRow(ctx, `
INSERT INTO tags (name) VALUES ($1)
ON CONFLICT (name) DO UPDATE SET name = tags.name
RETURNING id`, name).Scan(&tagID); err != nil {
			return 0, fmt.Errorf("upsert tag: %w", err)
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO movie_tags (movie_id, tag_id) VALUES ($1, $2)
ON CONFLICT DO NOTHING`, id, tagID); err != nil {
			return 0, fmt.Errorf("link tag: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO sync_files (path, content_hash, synced_at, content) VALUES ($1, $2, now(), $3)
ON CONFLICT (path) DO UPDATE SET content_hash = EXCLUDED.content_hash, synced_at = now(), content = EXCLUDED.content`,
		f.Path, f.Hash, nullIfEmpty(f.Content)); err != nil {
		return 0, fmt.Errorf("upsert sync file: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit: %w", err)
	}
	return id, nil
}

// FillReview preenche nota/resenha/spoiler do usuário só onde ainda estão
// vazios. Serve para o sync trazer de volta o que só existia no .md (por
// exemplo, depois que um resync do TMDB mudou o updated_at e forçou um export).
func (r *Repository) FillReview(ctx context.Context, userID, movieID int64, f Film) error {
	_, err := r.pool.Exec(ctx, `
UPDATE user_movies SET
    rating = COALESCE(rating, $3),
    review = COALESCE(NULLIF(review, ''), $4),
    review_spoiler = CASE
        WHEN NULLIF(review, '') IS NULL THEN review_spoiler OR $5
        ELSE review_spoiler
    END,
    updated_at = now()
WHERE user_id = $1 AND movie_id = $2`,
		userID, movieID, nullIfZero(f.Rating), nullIfEmpty(f.Review), f.Spoiler)
	if err != nil {
		return fmt.Errorf("fill review: %w", err)
	}
	return nil
}

// MarkSynced grava o hash do arquivo exportado no banco e na base de sync.
func (r *Repository) MarkSynced(ctx context.Context, path, hash string, content []byte) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `UPDATE movies SET file_hash = $2, updated_at = now() WHERE file_path = $1`, path, hash); err != nil {
		return fmt.Errorf("update movie hash: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO sync_files (path, content_hash, synced_at, content) VALUES ($1, $2, now(), $3)
ON CONFLICT (path) DO UPDATE SET content_hash = EXCLUDED.content_hash, synced_at = now(), content = EXCLUDED.content`,
		path, hash, nullIfEmpty(string(content))); err != nil {
		return fmt.Errorf("upsert sync file: %w", err)
	}
	return tx.Commit(ctx)
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullIfZero(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

// ListIndex devolve as entradas do índice (Filmes.md) a partir do banco.
func (r *Repository) ListIndex(ctx context.Context, userID int64) ([]IndexEntry, error) {
	rows, err := r.pool.Query(ctx, `
SELECT COALESCE(mt.title, m.original_title) AS title,
       COALESCE(m.release_year, 0) AS release_year,
       COALESCE(m.kind, 'filmes') AS kind,
       COALESCE(um.status, '') AS status
FROM movies m
LEFT JOIN movie_titles mt ON mt.movie_id = m.id AND mt.locale = 'pt-BR'
LEFT JOIN user_movies um ON um.movie_id = m.id AND um.user_id = $1
ORDER BY lower(unaccent(COALESCE(mt.title, m.original_title)))`, userID)
	if err != nil {
		return nil, fmt.Errorf("list index: %w", err)
	}
	defer rows.Close()

	var entries []IndexEntry
	for rows.Next() {
		var (
			title  string
			year   int
			kind   string
			status string
		)
		if err := rows.Scan(&title, &year, &kind, &status); err != nil {
			return nil, err
		}
		entries = append(entries, IndexEntry{
			Title:   title,
			Year:    year,
			Section: SectionForKind(kind),
			Watched: status == "watched",
		})
	}
	return entries, rows.Err()
}

// BackfillContent popula o snapshot base em registros antigos.
func (r *Repository) BackfillContent(ctx context.Context, path, content string) error {
	if content == "" {
		return nil
	}
	_, err := r.pool.Exec(ctx, `UPDATE sync_files SET content = $2 WHERE path = $1 AND (content IS NULL OR content = '')`, path, content)
	return err
}

// mediaTypeOrMovie normaliza o media_type vindo da nota.
func mediaTypeOrMovie(f Film) string {
	if f.MediaType == "series" {
		return "series"
	}
	return "movie"
}

// applyEpisodeMarks espelha o estado dos checkboxes da nota em user_episodes.
func applyEpisodeMarks(ctx context.Context, tx pgx.Tx, userID, seriesID int64, marks []EpisodeState) error {
	var total int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM episodes WHERE series_id = $1`, seriesID).Scan(&total); err != nil {
		return fmt.Errorf("count episodes: %w", err)
	}
	if total == 0 || len(marks) != total {
		// Nota não bate com o banco (episódio novo no TMDB, nota podada, etc.):
		// não mexe, para não perder progresso silenciosamente.
		return nil
	}

	for _, mark := range marks {
		if mark.Watched {
			if _, err := tx.Exec(ctx, `
INSERT INTO user_episodes (user_id, series_id, season, number, watched_at)
VALUES ($1, $2, $3, $4, now())
ON CONFLICT (user_id, series_id, season, number) DO UPDATE SET watched_at = now()`,
				userID, seriesID, mark.Season, mark.Number); err != nil {
				return fmt.Errorf("mark episode: %w", err)
			}
			continue
		}
		// Desmarcado na nota: limpa só o watched_at, preservando nota/resenha.
		if _, err := tx.Exec(ctx, `
UPDATE user_episodes SET watched_at = NULL
WHERE user_id = $1 AND series_id = $2 AND season = $3 AND number = $4`,
			userID, seriesID, mark.Season, mark.Number); err != nil {
			return fmt.Errorf("unmark episode: %w", err)
		}
	}
	return nil
}
