package vault

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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
       COALESCE(um.status, '') AS status,
       COALESCE(um.rating, 0) AS rating,
       COALESCE(um.review, '') AS review,
       COALESCE(um.review_spoiler, false) AS review_spoiler
FROM movies m
LEFT JOIN movie_titles mt ON mt.movie_id = m.id AND mt.locale = 'pt-BR'
LEFT JOIN user_movies um ON um.movie_id = m.id AND um.user_id = $2
WHERE m.file_path = $1`

func (r *Repository) GetByPath(ctx context.Context, path string, userID int64) (*MovieState, error) {
	var (
		s      MovieState
		status string
	)
	err := r.pool.QueryRow(ctx, movieStateQuery, path, userID).Scan(
		&s.ID, &s.Title, &s.Year, &s.Poster, &s.Synopsis, &s.SourceLabel,
		&s.SourceURL, &s.Kind, &s.FileHash, &s.UpdatedAt, &status,
		&s.Rating, &s.Review, &s.Spoiler,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get movie by path: %w", err)
	}
	s.Assisted = status == "watched"
	return &s, nil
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
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id int64
	err = tx.QueryRow(ctx, `
INSERT INTO movies (original_title, release_year, poster_path, overview_pt, file_path, file_hash, kind, source_label, source_url)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (file_path) DO UPDATE SET
    original_title = EXCLUDED.original_title,
    release_year   = EXCLUDED.release_year,
    poster_path    = EXCLUDED.poster_path,
    overview_pt    = EXCLUDED.overview_pt,
    file_hash      = EXCLUDED.file_hash,
    kind           = EXCLUDED.kind,
    source_label   = EXCLUDED.source_label,
    source_url     = EXCLUDED.source_url,
    updated_at     = now()
RETURNING id`,
		f.Title, nullIfZero(f.Year), nullIfEmpty(f.Poster), nullIfEmpty(f.Synopsis),
		f.Path, f.Hash, f.Type, nullIfEmpty(f.SourceLabel), nullIfEmpty(f.SourceURL),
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
INSERT INTO user_movies (user_id, movie_id, status) VALUES ($1, $2, $3)
ON CONFLICT (user_id, movie_id) DO UPDATE SET status = EXCLUDED.status, updated_at = now()`,
		userID, id, status); err != nil {
		return 0, fmt.Errorf("upsert user movie: %w", err)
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
ORDER BY title`, userID)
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
