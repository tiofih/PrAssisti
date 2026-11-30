package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// MediaType distingue filme de série na mesma tabela de obras.
const (
	MediaMovie  = "movie"
	MediaSeries = "series"
)

// Season agrupa os episódios de uma temporada.
type Season struct {
	Number       int
	Name         string
	AirDate      string
	EpisodeCount int
	WatchedCount int
	Episodes     []Episode
}

// Episode é um episódio de série.
type Episode struct {
	Season   int
	Number   int
	Name     string
	AirDate  string
	Runtime  int
	Overview string
	Watched  bool
	Rating   int
	Review   string
	Spoiler  bool
}

// SeriesInput é o que vem do TMDB para criar uma série.
type SeriesInput struct {
	TMDBID       int64
	Title        string
	Overview     string
	FirstAirDate string
	Poster       string
	Genres       []string
	Seasons      []Season
}

// CreateSeries grava a série como uma obra + temporadas + episódios.
// Idempotente por tmdb_id: readicionar atualiza os episódios em vez de duplicar.
func (s *Store) CreateSeries(ctx context.Context, userID int64, in SeriesInput) (int64, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return 0, ErrTitleRequired
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id int64
	if err := tx.QueryRow(ctx, `
INSERT INTO movies (original_title, overview_pt, poster_path, release_year, tmdb_id, media_type)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (tmdb_id) DO UPDATE SET media_type = EXCLUDED.media_type, updated_at = now()
RETURNING id`,
		title, nullIfEmpty(in.Overview), nullIfEmpty(in.Poster), yearOf(in.FirstAirDate),
		nullIfZero64(in.TMDBID), MediaSeries).Scan(&id); err != nil {
		return 0, fmt.Errorf("insert series: %w", err)
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO movie_titles (movie_id, locale, title) VALUES ($1, 'pt-BR', $2)
ON CONFLICT (movie_id, locale) DO UPDATE SET title = EXCLUDED.title`, id, title); err != nil {
		return 0, fmt.Errorf("insert title: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO user_movies (user_id, movie_id, status) VALUES ($1, $2, 'planned')
ON CONFLICT (user_id, movie_id) DO NOTHING`, userID, id); err != nil {
		return 0, fmt.Errorf("insert user series: %w", err)
	}
	if err := linkGenresAndTags(ctx, tx, id, in.Genres); err != nil {
		return 0, err
	}

	if _, err := tx.Exec(ctx, `DELETE FROM episodes WHERE series_id = $1`, id); err != nil {
		return 0, fmt.Errorf("clear episodes: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM seasons WHERE series_id = $1`, id); err != nil {
		return 0, fmt.Errorf("clear seasons: %w", err)
	}

	for _, season := range in.Seasons {
		if _, err := tx.Exec(ctx, `
INSERT INTO seasons (series_id, number, name, air_date, episode_count)
VALUES ($1, $2, $3, $4, $5)`,
			id, season.Number, season.Name, dateOrNil(season.AirDate), season.EpisodeCount); err != nil {
			return 0, fmt.Errorf("insert season: %w", err)
		}
		for _, ep := range season.Episodes {
			if _, err := tx.Exec(ctx, `
INSERT INTO episodes (series_id, season, number, name, air_date, runtime, overview)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (series_id, season, number) DO UPDATE SET
    name = EXCLUDED.name,
    air_date = EXCLUDED.air_date,
    runtime = EXCLUDED.runtime,
    overview = EXCLUDED.overview`,
				id, ep.Season, ep.Number, ep.Name, dateOrNil(ep.AirDate),
				nullIfZero(ep.Runtime), nullIfEmpty(ep.Overview)); err != nil {
				return 0, fmt.Errorf("insert episode: %w", err)
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit: %w", err)
	}
	s.invalidateLookups()
	return id, nil
}

// Seasons devolve as temporadas com episódios e o que o usuário já viu.
func (s *Store) Seasons(ctx context.Context, userID, seriesID int64) ([]Season, error) {
	rows, err := s.pool.Query(ctx, `
SELECT se.number, se.name, COALESCE(se.air_date::text, ''), se.episode_count,
       COALESCE(ep.number, 0), COALESCE(ep.name, ''), COALESCE(ep.air_date::text, ''),
       COALESCE(ep.runtime, 0), COALESCE(ep.overview, ''),
       (ue.watched_at IS NOT NULL) AS watched,
       COALESCE(ue.rating, 0) AS rating
FROM seasons se
LEFT JOIN episodes ep
       ON ep.series_id = se.series_id AND ep.season = se.number
LEFT JOIN user_episodes ue
       ON ue.series_id = se.series_id AND ue.season = ep.season
      AND ue.number = ep.number AND ue.user_id = $2
WHERE se.series_id = $1
ORDER BY se.number, ep.number`, seriesID, userID)
	if err != nil {
		return nil, fmt.Errorf("list seasons: %w", err)
	}
	defer rows.Close()

	var seasons []Season
	for rows.Next() {
		var (
			season Season
			ep     Episode
			hasEp  bool
		)
		if err := rows.Scan(&season.Number, &season.Name, &season.AirDate, &season.EpisodeCount,
			&ep.Number, &ep.Name, &ep.AirDate, &ep.Runtime, &ep.Overview, &ep.Watched, &ep.Rating); err != nil {
			return nil, fmt.Errorf("scan season: %w", err)
		}
		hasEp = ep.Number > 0
		if len(seasons) == 0 || seasons[len(seasons)-1].Number != season.Number {
			seasons = append(seasons, season)
		}
		if hasEp {
			ep.Season = season.Number
			last := &seasons[len(seasons)-1]
			last.Episodes = append(last.Episodes, ep)
		}
	}
	return seasons, rows.Err()
}

// yearOf extrai o ano de uma data ISO do TMDB.
func yearOf(date string) any {
	if len(date) < 4 {
		return nil
	}
	var year int
	if _, err := fmt.Sscanf(date[:4], "%d", &year); err != nil || year == 0 {
		return nil
	}
	return year
}

// dateOrNil converte "YYYY-MM-DD" em time.Time, ou nil quando vazio/inválido.
func dateOrNil(date string) any {
	if len(date) < 10 {
		return nil
	}
	t, err := time.Parse("2006-01-02", date[:10])
	if err != nil {
		return nil
	}
	return t
}

// ErrNotSeries é devolvida ao pedir temporadas de algo que não é série.
var ErrNotSeries = errors.New("não é uma série")

// SetEpisodeWatched marca ou desmarca um episódio como visto.
func (s *Store) SetEpisodeWatched(ctx context.Context, userID, seriesID int64, season, number int, watched bool) error {
	if watched {
		_, err := s.pool.Exec(ctx, `
INSERT INTO user_episodes (user_id, series_id, season, number, watched_at)
VALUES ($1, $2, $3, $4, now())
ON CONFLICT (user_id, series_id, season, number) DO UPDATE SET watched_at = now()`,
			userID, seriesID, season, number)
		if err != nil {
			return fmt.Errorf("watch episode: %w", err)
		}
		return nil
	}
	// Desmarcar não pode apagar nota/resenha: só limpa o watched_at e remove a
	// linha se ela ficar vazia de fato.
	if _, err := s.pool.Exec(ctx, `
UPDATE user_episodes SET watched_at = NULL
WHERE user_id = $1 AND series_id = $2 AND season = $3 AND number = $4`,
		userID, seriesID, season, number); err != nil {
		return fmt.Errorf("unwatch episode: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `
DELETE FROM user_episodes
WHERE user_id = $1 AND series_id = $2 AND season = $3 AND number = $4
  AND watched_at IS NULL AND rating IS NULL AND review IS NULL AND NOT review_spoiler`,
		userID, seriesID, season, number); err != nil {
		return fmt.Errorf("cleanup unwatched episode: %w", err)
	}
	return nil
}

// Episode carrega um episódio com o estado do usuário.
func (s *Store) Episode(ctx context.Context, userID, seriesID int64, season, number int) (Episode, error) {
	var ep Episode
	err := s.pool.QueryRow(ctx, `
SELECT ep.season, ep.number, ep.name, COALESCE(ep.air_date::text, ''),
       COALESCE(ep.runtime, 0), COALESCE(ep.overview, ''),
       (ue.watched_at IS NOT NULL) AS watched,
       COALESCE(ue.rating, 0), COALESCE(ue.review, ''), COALESCE(ue.review_spoiler, false)
FROM episodes ep
LEFT JOIN user_episodes ue
       ON ue.series_id = ep.series_id AND ue.season = ep.season
      AND ue.number = ep.number AND ue.user_id = $2
WHERE ep.series_id = $1 AND ep.season = $3 AND ep.number = $4`,
		seriesID, userID, season, number).Scan(
		&ep.Season, &ep.Number, &ep.Name, &ep.AirDate, &ep.Runtime, &ep.Overview,
		&ep.Watched, &ep.Rating, &ep.Review, &ep.Spoiler)
	if errors.Is(err, pgx.ErrNoRows) {
		return Episode{}, ErrNotFound
	}
	if err != nil {
		return Episode{}, fmt.Errorf("get episode: %w", err)
	}
	return ep, nil
}

// SaveEpisodeState grava nota/resenha/spoiler sem mexer no "visto".
func (s *Store) SaveEpisodeState(ctx context.Context, userID, seriesID int64, season, number, rating int, review string, spoiler bool) error {
	if rating < 0 || rating > 10 {
		return ErrInvalidRating
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO user_episodes (user_id, series_id, season, number, rating, review, review_spoiler)
VALUES ($1, $2, $3, $4, NULLIF($5, 0), NULLIF($6, ''), $7)
ON CONFLICT (user_id, series_id, season, number) DO UPDATE SET
    rating = EXCLUDED.rating,
    review = EXCLUDED.review,
    review_spoiler = EXCLUDED.review_spoiler`,
		userID, seriesID, season, number, rating, strings.TrimSpace(review), spoiler)
	if err != nil {
		return fmt.Errorf("save episode state: %w", err)
	}
	return nil
}

// ContinueItem é uma série em andamento com o próximo episódio a assistir.
type ContinueItem struct {
	MovieID     int64
	Title       string
	Poster      string
	Season      int
	Number      int
	EpisodeName string
	Watched     int
	Total       int
}

// ContinueWatching devolve as séries começadas e não terminadas, da mexida
// mais recente para a mais antiga, com o próximo episódio de cada uma.
func (s *Store) ContinueWatching(ctx context.Context, userID int64, limit int) ([]ContinueItem, error) {
	if limit <= 0 {
		limit = 6
	}
	rows, err := s.pool.Query(ctx, `
WITH watched AS (
    SELECT ep.series_id,
           count(*) AS total,
           count(ue.watched_at) AS seen,
           max(ue.watched_at) AS last_seen
    FROM episodes ep
    LEFT JOIN user_episodes ue
           ON ue.series_id = ep.series_id AND ue.season = ep.season
          AND ue.number = ep.number AND ue.user_id = $1
    JOIN movies m ON m.id = ep.series_id AND m.media_type = 'series'
    GROUP BY ep.series_id
)
SELECT w.series_id,
       COALESCE(mt.title, m.original_title) AS title,
       COALESCE(m.poster_path, '') AS poster,
       nxt.season, nxt.number, COALESCE(nxt.name, ''),
       w.seen, w.total
FROM watched w
JOIN movies m ON m.id = w.series_id
LEFT JOIN movie_titles mt ON mt.movie_id = m.id AND mt.locale = 'pt-BR'
LEFT JOIN user_movies um ON um.movie_id = m.id AND um.user_id = $1
JOIN LATERAL (
    SELECT ep.season, ep.number, ep.name
    FROM episodes ep
    LEFT JOIN user_episodes ue
           ON ue.series_id = ep.series_id AND ue.season = ep.season
          AND ue.number = ep.number AND ue.user_id = $1
    WHERE ep.series_id = w.series_id AND ue.watched_at IS NULL
    ORDER BY ep.season, ep.number
    LIMIT 1
) nxt ON true
WHERE w.seen > 0 AND w.seen < w.total
  AND COALESCE(um.status, '') NOT IN ('dropped', 'watched')
ORDER BY w.last_seen DESC NULLS LAST, m.updated_at DESC
LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("continue watching: %w", err)
	}
	defer rows.Close()

	var out []ContinueItem
	for rows.Next() {
		var it ContinueItem
		if err := rows.Scan(&it.MovieID, &it.Title, &it.Poster, &it.Season, &it.Number,
			&it.EpisodeName, &it.Watched, &it.Total); err != nil {
			return nil, fmt.Errorf("scan continue: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetSeasonWatched marca ou desmarca a temporada inteira.
func (s *Store) SetSeasonWatched(ctx context.Context, userID, seriesID int64, season int, watched bool) error {
	if watched {
		_, err := s.pool.Exec(ctx, `
INSERT INTO user_episodes (user_id, series_id, season, number, watched_at)
SELECT $1, ep.series_id, ep.season, ep.number, now()
FROM episodes ep
WHERE ep.series_id = $2 AND ep.season = $3
ON CONFLICT (user_id, series_id, season, number) DO UPDATE SET watched_at = now()`,
			userID, seriesID, season)
		if err != nil {
			return fmt.Errorf("watch season: %w", err)
		}
		return nil
	}

	// Desmarcar preserva nota/resenha: limpa só watched_at e remove o que ficar
	// vazio (mesma regra do toggle individual).
	if _, err := s.pool.Exec(ctx, `
UPDATE user_episodes SET watched_at = NULL
WHERE user_id = $1 AND series_id = $2 AND season = $3`,
		userID, seriesID, season); err != nil {
		return fmt.Errorf("unwatch season: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `
DELETE FROM user_episodes
WHERE user_id = $1 AND series_id = $2 AND season = $3
  AND watched_at IS NULL AND rating IS NULL AND review IS NULL AND NOT review_spoiler`,
		userID, seriesID, season); err != nil {
		return fmt.Errorf("cleanup season: %w", err)
	}
	return nil
}
