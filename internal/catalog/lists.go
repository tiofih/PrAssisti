package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ErrListNotFound é devolvida quando a lista não existe ou é de outro usuário.
var ErrListNotFound = errors.New("lista não encontrada")

// ErrEmptyListName recusa lista sem nome.
var ErrEmptyListName = errors.New("nome da lista é obrigatório")

// List é uma lista curada do usuário.
type List struct {
	ID    int64
	Name  string
	Count int
	Items []Movie
}

// CreateList cria uma lista e devolve o id.
func (s *Store) CreateList(ctx context.Context, userID int64, name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, ErrEmptyListName
	}
	var id int64
	if err := s.pool.QueryRow(ctx,
		`INSERT INTO lists (user_id, name) VALUES ($1, $2) RETURNING id`,
		userID, name).Scan(&id); err != nil {
		return 0, fmt.Errorf("create list: %w", err)
	}
	return id, nil
}

// Lists devolve as listas do usuário com a contagem de filmes.
func (s *Store) Lists(ctx context.Context, userID int64) ([]List, error) {
	rows, err := s.pool.Query(ctx, `
SELECT l.id, l.name, count(li.movie_id) AS n
FROM lists l
LEFT JOIN list_items li ON li.list_id = l.id
WHERE l.user_id = $1
GROUP BY l.id, l.name
ORDER BY l.name`, userID)
	if err != nil {
		return nil, fmt.Errorf("list lists: %w", err)
	}
	defer rows.Close()

	var out []List
	for rows.Next() {
		var l List
		if err := rows.Scan(&l.ID, &l.Name, &l.Count); err != nil {
			return nil, fmt.Errorf("scan list: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// GetList carrega a lista com os filmes, na ordem de inclusão.
func (s *Store) GetList(ctx context.Context, locale string, userID, listID int64) (List, error) {
	var l List
	err := s.pool.QueryRow(ctx, `SELECT id, name FROM lists WHERE id = $1 AND user_id = $2`,
		listID, userID).Scan(&l.ID, &l.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return List{}, ErrListNotFound
	}
	if err != nil {
		return List{}, fmt.Errorf("get list: %w", err)
	}

	rows, err := s.pool.Query(ctx, `
SELECT`+movieColumns+`
FROM list_items li
JOIN movies m ON m.id = li.movie_id
LEFT JOIN movie_titles mt ON mt.movie_id = m.id AND mt.locale = $1
LEFT JOIN user_movies um ON um.movie_id = m.id AND um.user_id = NULLIF($2, 0)
WHERE li.list_id = $3
ORDER BY li.position, li.movie_id`, locale, userID, listID)
	if err != nil {
		return List{}, fmt.Errorf("list items: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		m, err := scanMovie(rows)
		if err != nil {
			return List{}, fmt.Errorf("scan item: %w", err)
		}
		l.Items = append(l.Items, m)
	}
	if err := rows.Err(); err != nil {
		return List{}, fmt.Errorf("iterate items: %w", err)
	}
	l.Count = len(l.Items)
	return l, nil
}

// RenameList troca o nome da lista.
func (s *Store) RenameList(ctx context.Context, userID, listID int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrEmptyListName
	}
	tag, err := s.pool.Exec(ctx, `UPDATE lists SET name = $3 WHERE id = $1 AND user_id = $2`, listID, userID, name)
	if err != nil {
		return fmt.Errorf("rename list: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrListNotFound
	}
	return nil
}

// DeleteList apaga a lista (os filmes continuam na biblioteca).
func (s *Store) DeleteList(ctx context.Context, userID, listID int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM lists WHERE id = $1 AND user_id = $2`, listID, userID)
	if err != nil {
		return fmt.Errorf("delete list: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrListNotFound
	}
	return nil
}

// AddToList põe o filme no fim da lista. Idempotente.
func (s *Store) AddToList(ctx context.Context, userID, listID, movieID int64) error {
	var owned bool
	if err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM lists WHERE id = $1 AND user_id = $2)`,
		listID, userID).Scan(&owned); err != nil {
		return fmt.Errorf("check list owner: %w", err)
	}
	if !owned {
		return ErrListNotFound
	}

	_, err := s.pool.Exec(ctx, `
INSERT INTO list_items (list_id, movie_id, position)
SELECT $1, $2, COALESCE(MAX(position), 0) + 1 FROM list_items WHERE list_id = $1
ON CONFLICT (list_id, movie_id) DO NOTHING`, listID, movieID)
	if err != nil {
		return fmt.Errorf("add to list: %w", err)
	}
	return nil
}

// RemoveFromList tira o filme da lista (não da biblioteca).
func (s *Store) RemoveFromList(ctx context.Context, userID, listID, movieID int64) error {
	_, err := s.pool.Exec(ctx, `
DELETE FROM list_items
WHERE list_id = (SELECT id FROM lists WHERE id = $1 AND user_id = $2) AND movie_id = $3`,
		listID, userID, movieID)
	if err != nil {
		return fmt.Errorf("remove from list: %w", err)
	}
	return nil
}
