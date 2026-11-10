package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

type scannable interface {
	Scan(dest ...any) error
}

func scanMovie(row scannable) (Movie, error) {
	var (
		m                        Movie
		year, runtime, rating    int
		poster, overview, status string
	)
	err := row.Scan(&m.ID, &m.Title, &year, &runtime, &poster, &overview, &status, &rating)
	if err != nil {
		return Movie{}, err
	}
	m.Year = year
	m.Runtime = runtime
	m.Rating = rating
	m.Poster = poster
	m.Overview = overview
	m.Status = status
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

const getQuery = `
SELECT m.id,
       COALESCE(mt.title, m.original_title) AS title,
       COALESCE(m.release_year, 0) AS release_year,
       COALESCE(m.runtime, 0) AS runtime,
       COALESCE(m.poster_path, '') AS poster_path,
       COALESCE(m.overview_pt, m.overview_en, '') AS overview,
       COALESCE(um.status, '') AS status,
       COALESCE(um.rating, 0) AS rating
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
