package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

type QueueItem struct {
	MovieID  int64
	Title    string
	Year     int
	Poster   string
	Position int
}

const (
	QueueCurrent = "current"
	QueueBackup  = "backup"
)

func ValidQueueKind(kind string) bool {
	return kind == QueueCurrent || kind == QueueBackup
}

func (s *Store) ListQueue(ctx context.Context, userID int64) ([]QueueItem, []QueueItem, error) {
	rows, err := s.pool.Query(ctx, `
SELECT m.id,
       COALESCE(mt.title, m.original_title) AS title,
       COALESCE(m.release_year, 0) AS release_year,
       COALESCE(m.poster_path, '') AS poster_path,
       q.position,
       q.kind
FROM queue_items q
JOIN movies m ON m.id = q.movie_id
LEFT JOIN movie_titles mt ON mt.movie_id = m.id AND mt.locale = 'pt-BR'
WHERE q.user_id = $1
ORDER BY q.kind, q.position`, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("list queue: %w", err)
	}
	defer rows.Close()

	var current, backup []QueueItem
	for rows.Next() {
		var (
			item QueueItem
			kind string
		)
		if err := rows.Scan(&item.MovieID, &item.Title, &item.Year, &item.Poster, &item.Position, &kind); err != nil {
			return nil, nil, err
		}
		if kind == QueueBackup {
			backup = append(backup, item)
		} else {
			current = append(current, item)
		}
	}
	return current, backup, rows.Err()
}

func (s *Store) AddToQueue(ctx context.Context, userID, movieID int64, kind string) error {
	if !ValidQueueKind(kind) {
		return fmt.Errorf("tipo de fila inválido: %s", kind)
	}
	_, err := s.pool.Exec(ctx, `
WITH next AS (
    SELECT COALESCE(MAX(position), 0) + 1 AS pos
    FROM queue_items WHERE user_id = $1 AND kind = $3
)
INSERT INTO queue_items (user_id, movie_id, kind, position)
SELECT $1, $2, $3, pos FROM next
ON CONFLICT (user_id, movie_id) DO UPDATE
SET kind = EXCLUDED.kind, position = EXCLUDED.position`,
		userID, movieID, kind)
	if err != nil {
		return fmt.Errorf("add to queue: %w", err)
	}
	return nil
}

// RemoveFromQueue apaga o item e devolve o tipo e a posição que ele ocupava,
// para que o desfazer consiga recolocá-lo no lugar.
func (s *Store) RemoveFromQueue(ctx context.Context, userID, movieID int64) (kind string, position int, err error) {
	err = s.pool.QueryRow(ctx, `
DELETE FROM queue_items
WHERE user_id = $1 AND movie_id = $2
RETURNING kind, position`, userID, movieID).Scan(&kind, &position)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, fmt.Errorf("remove from queue: %w", err)
	}
	return kind, position, nil
}

// AddToQueueAt insere o filme numa posição específica, empurrando o resto.
func (s *Store) AddToQueueAt(ctx context.Context, userID, movieID int64, kind string, position int) error {
	if !ValidQueueKind(kind) {
		return fmt.Errorf("tipo de fila inválido: %s", kind)
	}
	if position < 1 {
		return s.AddToQueue(ctx, userID, movieID, kind)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
UPDATE queue_items SET position = position + 1
WHERE user_id = $1 AND kind = $2 AND position >= $3`, userID, kind, position); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO queue_items (user_id, movie_id, kind, position)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, movie_id) DO UPDATE
SET kind = EXCLUDED.kind, position = EXCLUDED.position`,
		userID, movieID, kind, position); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// SetQueueOrder reescreve as posições de uma fila na ordem recebida.
func (s *Store) SetQueueOrder(ctx context.Context, userID int64, kind string, ids []int64) error {
	if !ValidQueueKind(kind) {
		return fmt.Errorf("tipo de fila inválido: %s", kind)
	}
	if len(ids) == 0 {
		return nil
	}

	args := make([]any, 0, len(ids)*2+2)
	args = append(args, userID, kind)
	values := make([]string, 0, len(ids))
	for i, id := range ids {
		args = append(args, id, i+1)
		values = append(values, fmt.Sprintf("($%d::bigint, $%d::int)", len(args)-1, len(args)))
	}

	query := fmt.Sprintf(`
UPDATE queue_items AS q
SET position = v.pos
FROM (VALUES %s) AS v(movie_id, pos)
WHERE q.user_id = $1 AND q.kind = $2 AND q.movie_id = v.movie_id`, strings.Join(values, ", "))
	if _, err := s.pool.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("set queue order: %w", err)
	}
	return nil
}

// MoveQueueItem troca a posição com o vizinho anterior (dir < 0) ou seguinte (dir > 0).
func (s *Store) MoveQueueItem(ctx context.Context, userID, movieID int64, dir int) error {
	if dir != -1 && dir != 1 {
		return errors.New("direção inválida")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		kind     string
		position int
	)
	err = tx.QueryRow(ctx, `SELECT kind, position FROM queue_items WHERE user_id = $1 AND movie_id = $2`, userID, movieID).Scan(&kind, &position)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	var neighborPos int
	query := `SELECT position FROM queue_items
WHERE user_id = $1 AND kind = $2 AND position < $3
ORDER BY position DESC LIMIT 1`
	if dir > 0 {
		query = `SELECT position FROM queue_items
WHERE user_id = $1 AND kind = $2 AND position > $3
ORDER BY position ASC LIMIT 1`
	}
	err = tx.QueryRow(ctx, query, userID, kind, position).Scan(&neighborPos)
	if errors.Is(err, pgx.ErrNoRows) {
		return tx.Commit(ctx)
	}
	if err != nil {
		return err
	}

	// Troca em 3 passos usando posição temporária negativa para não colidir.
	temp := -position
	if _, err := tx.Exec(ctx, `UPDATE queue_items SET position = $4 WHERE user_id = $1 AND kind = $2 AND position = $3`,
		userID, kind, position, temp); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE queue_items SET position = $4 WHERE user_id = $1 AND kind = $2 AND position = $3`,
		userID, kind, neighborPos, position); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE queue_items SET position = $4 WHERE user_id = $1 AND kind = $2 AND position = $3`,
		userID, kind, temp, neighborPos); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// QueueKind devolve "current" ou "backup" quando o filme está numa fila, e ""
// quando não está. A página do filme usa isso para mostrar o estado real em
// vez de oferecer um "remover" que não remove nada.
func (s *Store) QueueKind(ctx context.Context, userID, movieID int64) (string, error) {
	var kind string
	err := s.pool.QueryRow(ctx,
		`SELECT kind FROM queue_items WHERE user_id = $1 AND movie_id = $2`,
		userID, movieID).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("queue kind: %w", err)
	}
	return kind, nil
}
