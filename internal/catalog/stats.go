package catalog

import (
	"context"
	"fmt"
)

type StatCount struct {
	Label string
	Count int
}

type Stats struct {
	Total          int
	Watched        int
	Planned        int
	Watching       int
	Dropped        int
	WatchedMinutes int
	WatchedHours   float64
	Rated          int
	AvgRating      float64
	ByDecade       []StatCount
	ByKind         []StatCount
	Ratings        []StatCount
	TopRated       []Movie
	QueueCurrent   int
	QueueBackup    int
}

func (s *Store) Stats(ctx context.Context, userID int64) (Stats, error) {
	var st Stats

	rows, err := s.pool.Query(ctx, `SELECT status, count(*) FROM user_movies WHERE user_id = $1 GROUP BY status`, userID)
	if err != nil {
		return st, fmt.Errorf("stats status: %w", err)
	}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			rows.Close()
			return st, err
		}
		st.Total += n
		switch status {
		case "watched":
			st.Watched = n
		case "planned":
			st.Planned = n
		case "watching":
			st.Watching = n
		case "dropped":
			st.Dropped = n
		}
	}
	rows.Close()

	if err := s.pool.QueryRow(ctx, `
SELECT COALESCE(SUM(m.runtime), 0)
FROM user_movies um JOIN movies m ON m.id = um.movie_id
WHERE um.user_id = $1 AND um.status = 'watched'`, userID).Scan(&st.WatchedMinutes); err != nil {
		return st, fmt.Errorf("stats runtime: %w", err)
	}
	st.WatchedHours = float64(st.WatchedMinutes) / 60

	if err := s.pool.QueryRow(ctx, `
SELECT COUNT(rating), COALESCE(AVG(rating), 0)
FROM user_movies WHERE user_id = $1 AND rating IS NOT NULL`, userID).Scan(&st.Rated, &st.AvgRating); err != nil {
		return st, fmt.Errorf("stats rating: %w", err)
	}

	decades, err := s.grouped(ctx, `
SELECT (m.release_year / 10) * 10 AS decade, count(*)
FROM user_movies um JOIN movies m ON m.id = um.movie_id
WHERE um.user_id = $1 AND um.status = 'watched' AND m.release_year IS NOT NULL
GROUP BY decade ORDER BY decade`, userID)
	if err != nil {
		return st, err
	}
	for _, d := range decades {
		label := d.Label + "s"
		st.ByDecade = append(st.ByDecade, StatCount{Label: label, Count: d.Count})
	}

	st.ByKind, err = s.grouped(ctx, `
SELECT COALESCE(m.kind, 'filmes'), count(*)
FROM user_movies um JOIN movies m ON m.id = um.movie_id
WHERE um.user_id = $1
GROUP BY m.kind ORDER BY 2 DESC`, userID)
	if err != nil {
		return st, err
	}

	st.Ratings, err = s.grouped(ctx, `
SELECT rating, count(*) FROM user_movies
WHERE user_id = $1 AND rating IS NOT NULL
GROUP BY rating ORDER BY rating`, userID)
	if err != nil {
		return st, err
	}

	st.QueueCurrent, st.QueueBackup, err = s.queueCounts(ctx, userID)
	if err != nil {
		return st, err
	}

	st.TopRated, err = s.topRated(ctx, userID)
	if err != nil {
		return st, err
	}
	return st, nil
}

func (s *Store) grouped(ctx context.Context, query string, userID int64) ([]StatCount, error) {
	rows, err := s.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []StatCount
	for rows.Next() {
		var (
			raw any
			n   int
		)
		if err := rows.Scan(&raw, &n); err != nil {
			return nil, err
		}
		out = append(out, StatCount{Label: fmt.Sprint(raw), Count: n})
	}
	return out, rows.Err()
}

func (s *Store) queueCounts(ctx context.Context, userID int64) (int, int, error) {
	var current, backup int
	err := s.pool.QueryRow(ctx, `
SELECT
  COALESCE(SUM(CASE WHEN kind = 'current' THEN 1 ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN kind = 'backup' THEN 1 ELSE 0 END), 0)
FROM queue_items WHERE user_id = $1`, userID).Scan(&current, &backup)
	return current, backup, err
}

func (s *Store) topRated(ctx context.Context, userID int64) ([]Movie, error) {
	rows, err := s.pool.Query(ctx, `
SELECT m.id,
       COALESCE(mt.title, m.original_title),
       COALESCE(m.release_year, 0),
       COALESCE(m.runtime, 0),
       COALESCE(m.poster_path, ''),
       COALESCE(m.overview_pt, m.overview_en, ''),
       COALESCE(um.status, ''),
       um.rating,
       COALESCE(um.review, '')
FROM user_movies um
JOIN movies m ON m.id = um.movie_id
LEFT JOIN movie_titles mt ON mt.movie_id = m.id AND mt.locale = 'pt-BR'
WHERE um.user_id = $1 AND um.rating IS NOT NULL
ORDER BY um.rating DESC, COALESCE(mt.title, m.original_title) ASC
LIMIT 5`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Movie
	for rows.Next() {
		var (
			m                        Movie
			year, runtime, rating    int
			poster, overview, status string
			review                   string
		)
		if err := rows.Scan(&m.ID, &m.Title, &year, &runtime, &poster, &overview, &status, &rating, &review); err != nil {
			return nil, err
		}
		m.Year, m.Runtime, m.Rating, m.Poster, m.Overview, m.Status, m.Review = year, runtime, rating, poster, overview, status, review
		out = append(out, m)
	}
	return out, rows.Err()
}
