package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tiofih/PrAssisti/internal/poster"
)

// lookupCacheTTL é quanto tempo gêneros/tags ficam em memória. A escrita no
// próprio app invalida na hora; o TTL cobre escrita de fora (sync do vault).
const lookupCacheTTL = 60 * time.Second

type Store struct {
	pool *pgxpool.Pool

	// Gêneros e tags alimentam autocomplete e mudam raramente: cache curto
	// evita 2 SELECTs por visita em /movies.
	mu       sync.Mutex
	genres   []string
	genresAt time.Time
	tags     []string
	tagsAt   time.Time
}

// invalidateLookups derruba o cache de gêneros/tags depois de qualquer escrita
// que possa criar ou remover um deles.
func (s *Store) invalidateLookups() {
	s.mu.Lock()
	s.genres, s.tags = nil, nil
	s.genresAt, s.tagsAt = time.Time{}, time.Time{}
	s.mu.Unlock()
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

type scannable interface {
	Scan(dest ...any) error
}

func scanMovie(row scannable) (Movie, error) {
	var (
		m                            Movie
		year, runtime, rating        int
		posterPath, overview, status string
		review                       string
		spoiler                      bool
	)
	if err := row.Scan(&m.ID, &m.Title, &year, &runtime, &posterPath, &overview, &status, &rating, &review, &spoiler, &m.MediaType, &m.Tags, &m.TMDBID); err != nil {
		return Movie{}, err
	}
	m.Year = year
	m.Runtime = runtime
	m.Rating = rating
	m.Status = status
	m.Review = review
	m.Spoiler = spoiler
	// Pôster só existe em /posters/ ou no TMDB: valor estranho vindo do banco
	// ou do sync vira vazio em vez de <img src> apontando para fora.
	m.Poster = poster.Normalize(posterPath)
	m.Overview = overview
	return m, nil
}

func (s *Store) List(ctx context.Context, locale string, userID int64, f Filter) ([]Movie, error) {
	query, args := f.ListQuery(locale, userID)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list movies: %w", err)
	}
	defer rows.Close()

	movies := make([]Movie, 0, f.Limit)
	for rows.Next() {
		m, err := scanMovie(rows)
		if err != nil {
			return nil, fmt.Errorf("scan movie: %w", err)
		}
		movies = append(movies, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate movies: %w", err)
	}
	return movies, nil
}

// Random devolve uma obra sorteada entre as que casam com o filtro. É o "não
// sei o que assistir": sorteio puro, mas nunca fora do filtro ativo.
func (s *Store) Random(ctx context.Context, locale string, userID int64, f Filter) (Movie, error) {
	// "Me surpreenda" é sobre o que falta ver: sem status explícito, já
	// assistidos ficam fora do sorteio.
	if f.Status == "" {
		f.excludeWatched = true
	}
	f.Limit, f.Offset, f.Sort = 1, 0, "random"
	query, args := f.ListQuery(locale, userID)
	m, err := scanMovie(s.pool.QueryRow(ctx, query, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return Movie{}, ErrNotFound
	}
	if err != nil {
		return Movie{}, fmt.Errorf("random movie: %w", err)
	}
	return m, nil
}

// Genres lista os gêneros cadastrados, em ordem alfabética. Alimenta o
// autocomplete do filtro de gênero.
func (s *Store) Genres(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	cached, at := s.genres, s.genresAt
	s.mu.Unlock()
	if cached != nil && time.Since(at) < lookupCacheTTL {
		return cached, nil
	}

	rows, err := s.pool.Query(ctx, `SELECT name FROM genres ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list genres: %w", err)
	}
	defer rows.Close()

	var genres []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan genre: %w", err)
		}
		genres = append(genres, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate genres: %w", err)
	}

	s.mu.Lock()
	s.genres, s.genresAt = genres, time.Now()
	s.mu.Unlock()
	return genres, nil
}

const getQuery = `
SELECT` + movieColumns + `
FROM movies m
LEFT JOIN movie_titles mt ON mt.movie_id = m.id AND mt.locale = $1
LEFT JOIN user_movies um ON um.movie_id = m.id AND um.user_id = NULLIF($2, 0)
WHERE m.id = $3`

func (s *Store) Get(ctx context.Context, locale string, userID, id int64) (Movie, error) {
	m, err := scanMovie(s.pool.QueryRow(ctx, getQuery, locale, userID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Movie{}, ErrNotFound
	}
	if err != nil {
		return Movie{}, fmt.Errorf("get movie: %w", err)
	}
	return m, nil
}

func (s *Store) EnsureUser(ctx context.Context, username string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `
INSERT INTO users (username) VALUES ($1)
ON CONFLICT (username) DO UPDATE SET username = EXCLUDED.username
RETURNING id`, username).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("ensure user: %w", err)
	}
	return id, nil
}

func (s *Store) Create(ctx context.Context, userID int64, in MovieInput) (int64, error) {
	in = in.Normalize()
	if err := in.Validate(); err != nil {
		return 0, err
	}

	countries := in.Countries
	if countries == nil {
		countries = []string{}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id int64
	err = tx.QueryRow(ctx, `
INSERT INTO movies (original_title, original_language, production_countries, release_year, runtime, overview_pt, poster_path, tmdb_id, imdb_id, kind)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (tmdb_id) DO UPDATE SET updated_at = movies.updated_at
RETURNING id`,
		in.OriginalTitle, in.Language, countries, nullIfZero(in.Year), nullIfZero(in.Runtime),
		nullIfEmpty(in.Overview), nullIfEmpty(in.Poster), nullIfZero64(in.TMDBID), nullIfEmpty(in.IMDbID), in.Kind,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert movie: %w", err)
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO movie_titles (movie_id, locale, title) VALUES ($1, 'pt-BR', $2)
ON CONFLICT (movie_id, locale) DO UPDATE SET title = EXCLUDED.title`, id, in.Title); err != nil {
		return 0, fmt.Errorf("insert title: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO user_movies (user_id, movie_id, status) VALUES ($1, $2, 'planned')
ON CONFLICT (user_id, movie_id) DO NOTHING`, userID, id); err != nil {
		return 0, fmt.Errorf("insert user movie: %w", err)
	}

	// Gêneros do TMDB viram gênero (alimenta o filtro) e tag (alimenta o
	// auto-taggeamento): o mesmo dado serve aos dois, sem digitação.
	if err := linkGenresAndTags(ctx, tx, id, in.Genres); err != nil {
		return 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit: %w", err)
	}
	s.invalidateLookups()
	return id, nil
}

func (s *Store) Update(ctx context.Context, id int64, in MovieInput) error {
	in = in.Normalize()
	if err := in.Validate(); err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
UPDATE movies SET
    original_title = $2,
    release_year   = $3,
    runtime        = $4,
    overview_pt    = $5,
    poster_path    = $6,
    kind           = $7,
    updated_at     = now()
WHERE id = $1`,
		id, in.OriginalTitle, nullIfZero(in.Year), nullIfZero(in.Runtime),
		nullIfEmpty(in.Overview), nullIfEmpty(in.Poster), in.Kind)
	if err != nil {
		return fmt.Errorf("update movie: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO movie_titles (movie_id, locale, title) VALUES ($1, 'pt-BR', $2)
ON CONFLICT (movie_id, locale) DO UPDATE SET title = EXCLUDED.title`, id, in.Title); err != nil {
		return fmt.Errorf("update title: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	s.invalidateLookups()
	return nil
}

// ApplyTMDB atualiza a ficha com dados do TMDB sem apagar o filme.
// Campos vazios do TMDB não apagam o que já estava salvo.
func (s *Store) ApplyTMDB(ctx context.Context, id int64, in MovieInput) error {
	in = in.Normalize()
	if err := in.Validate(); err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
UPDATE movies SET
    original_title    = COALESCE(NULLIF($2, ''), original_title),
    original_language = COALESCE(NULLIF($3, ''), original_language),
    release_year      = COALESCE(NULLIF($4, 0), release_year),
    runtime           = COALESCE(NULLIF($5, 0), runtime),
    overview_pt       = COALESCE(NULLIF($6, ''), overview_pt),
    poster_path       = COALESCE(NULLIF($7, ''), poster_path),
    tmdb_id           = COALESCE(NULLIF($8, 0), tmdb_id),
    updated_at        = now()
WHERE id = $1`,
		id, in.OriginalTitle, in.Language, in.Year, in.Runtime,
		in.Overview, in.Poster, in.TMDBID)
	if err != nil {
		return fmt.Errorf("apply tmdb: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO movie_titles (movie_id, locale, title) VALUES ($1, 'pt-BR', $2)
ON CONFLICT (movie_id, locale) DO UPDATE SET title = EXCLUDED.title`, id, in.Title); err != nil {
		return fmt.Errorf("apply tmdb title: %w", err)
	}

	// Gêneros do TMDB viram gênero e tag (mesmo caminho da criação): filmes
	// antigos ganham as tags sem perder as que o usuário já tinha.
	if err := linkGenresAndTags(ctx, tx, id, in.Genres); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	s.invalidateLookups()
	return nil
}

func (s *Store) Delete(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM movies WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete movie: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetUserState(ctx context.Context, userID, movieID int64, st UserState) error {
	if err := st.Validate(); err != nil {
		return err
	}
	status := st.Status
	if status == "" {
		status = "planned"
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO user_movies (user_id, movie_id, status, rating, review, review_spoiler, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, now())
ON CONFLICT (user_id, movie_id) DO UPDATE SET
    status = EXCLUDED.status,
    rating = EXCLUDED.rating,
    review = EXCLUDED.review,
    review_spoiler = EXCLUDED.review_spoiler,
    updated_at = now()`,
		userID, movieID, status, nullIfZero(st.Rating), nullIfEmpty(st.Review), st.Spoiler)
	if err != nil {
		return fmt.Errorf("set user state: %w", err)
	}
	return nil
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

func nullIfZero64(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

// AddMovieTag cria a tag se ainda não existir e associa ao filme.
func (s *Store) AddMovieTag(ctx context.Context, movieID int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var tagID int64
	if err := tx.QueryRow(ctx, `
INSERT INTO tags (name) VALUES ($1)
ON CONFLICT (name) DO UPDATE SET name = tags.name
RETURNING id`, name).Scan(&tagID); err != nil {
		return fmt.Errorf("upsert tag: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO movie_tags (movie_id, tag_id) VALUES ($1, $2)
ON CONFLICT DO NOTHING`, movieID, tagID); err != nil {
		return fmt.Errorf("link tag: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	s.invalidateLookups()
	return nil
}

// RemoveMovieTag desassocia a tag do filme (a tag em si continua existindo).
func (s *Store) RemoveMovieTag(ctx context.Context, movieID int64, name string) error {
	_, err := s.pool.Exec(ctx, `
DELETE FROM movie_tags
WHERE movie_id = $1 AND tag_id = (SELECT id FROM tags WHERE name = $2)`, movieID, strings.TrimSpace(name))
	if err != nil {
		return fmt.Errorf("unlink tag: %w", err)
	}
	s.invalidateLookups()
	return nil
}

// AllTags lista todas as tags cadastradas, em ordem alfabética.
func (s *Store) AllTags(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	cached, at := s.tags, s.tagsAt
	s.mu.Unlock()
	if cached != nil && time.Since(at) < lookupCacheTTL {
		return cached, nil
	}

	rows, err := s.pool.Query(ctx, `SELECT name FROM tags ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	defer rows.Close()

	var tags []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan tag: %w", err)
		}
		tags = append(tags, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tags: %w", err)
	}

	s.mu.Lock()
	s.tags, s.tagsAt = tags, time.Now()
	s.mu.Unlock()
	return tags, nil
}

// linkGenresAndTags grava os gêneros do filme e os espelha como tags.
func linkGenresAndTags(ctx context.Context, tx pgx.Tx, movieID int64, names []string) error {
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}

		var genreID int64
		if err := tx.QueryRow(ctx, `
INSERT INTO genres (name) VALUES ($1)
ON CONFLICT (name) DO UPDATE SET name = genres.name
RETURNING id`, name).Scan(&genreID); err != nil {
			return fmt.Errorf("upsert genre: %w", err)
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO movie_genres (movie_id, genre_id) VALUES ($1, $2)
ON CONFLICT DO NOTHING`, movieID, genreID); err != nil {
			return fmt.Errorf("link genre: %w", err)
		}

		var tagID int64
		if err := tx.QueryRow(ctx, `
INSERT INTO tags (name) VALUES ($1)
ON CONFLICT (name) DO UPDATE SET name = tags.name
RETURNING id`, name).Scan(&tagID); err != nil {
			return fmt.Errorf("upsert tag from genre: %w", err)
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO movie_tags (movie_id, tag_id) VALUES ($1, $2)
ON CONFLICT DO NOTHING`, movieID, tagID); err != nil {
			return fmt.Errorf("link tag from genre: %w", err)
		}
	}
	return nil
}

// ByTMDBID busca o filme pelo id do TMDB. Devolve ErrNotFound quando não está
// no catálogo.
func (s *Store) ByTMDBID(ctx context.Context, locale string, userID, tmdbID int64) (Movie, error) {
	query := `
SELECT` + movieColumns + `
FROM movies m
LEFT JOIN movie_titles mt ON mt.movie_id = m.id AND mt.locale = $1
LEFT JOIN user_movies um ON um.movie_id = m.id AND um.user_id = NULLIF($2, 0)
WHERE m.tmdb_id = $3`
	m, err := scanMovie(s.pool.QueryRow(ctx, query, locale, userID, tmdbID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Movie{}, ErrNotFound
	}
	if err != nil {
		return Movie{}, fmt.Errorf("get movie by tmdb id: %w", err)
	}
	return m, nil
}
