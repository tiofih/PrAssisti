package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials = errors.New("credenciais inválidas")
	ErrInvalidSession     = errors.New("sessão inválida")
)

const SessionDuration = 30 * 24 * time.Hour

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// EnsureUser cria o usuário se não existir e define a senha se ainda não houver.
func (s *Store) EnsureUser(ctx context.Context, username, password string, admin bool) (int64, error) {
	if username == "" {
		return 0, errors.New("usuário vazio")
	}
	var (
		id   int64
		hash *string
	)
	err := s.pool.QueryRow(ctx, `SELECT id, password_hash FROM users WHERE username = $1`, username).Scan(&id, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		if password == "" {
			return 0, errors.New("senha obrigatória para criar usuário")
		}
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return 0, err
		}
		err = s.pool.QueryRow(ctx, `
INSERT INTO users (username, password_hash, is_admin) VALUES ($1, $2, $3) RETURNING id`,
			username, string(h), admin).Scan(&id)
		if err != nil {
			return 0, fmt.Errorf("insert user: %w", err)
		}
		return id, nil
	}
	if err != nil {
		return 0, fmt.Errorf("select user: %w", err)
	}

	if hash == nil || *hash == "" {
		if password == "" {
			return id, nil
		}
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return 0, err
		}
		if _, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = $2, is_admin = $3 WHERE id = $1`, id, string(h), admin); err != nil {
			return 0, err
		}
	}
	return id, nil
}

func (s *Store) Authenticate(ctx context.Context, username, password string) (int64, error) {
	var (
		id   int64
		hash *string
	)
	err := s.pool.QueryRow(ctx, `SELECT id, password_hash FROM users WHERE username = $1`, username).Scan(&id, &hash)
	if errors.Is(err, pgx.ErrNoRows) || hash == nil || *hash == "" {
		return 0, ErrInvalidCredentials
	}
	if err != nil {
		return 0, err
	}
	if bcrypt.CompareHashAndPassword([]byte(*hash), []byte(password)) != nil {
		return 0, ErrInvalidCredentials
	}
	return id, nil
}

func (s *Store) CreateSession(ctx context.Context, userID int64) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf)
	_, _ = s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	_, err := s.pool.Exec(ctx, `INSERT INTO sessions (token, user_id, expires_at) VALUES ($1, $2, now() + $3)`,
		token, userID, SessionDuration)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

func (s *Store) UserForSession(ctx context.Context, token string) (int64, error) {
	var userID int64
	err := s.pool.QueryRow(ctx, `SELECT user_id FROM sessions WHERE token = $1 AND expires_at > now()`, token).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrInvalidSession
	}
	if err != nil {
		return 0, err
	}
	return userID, nil
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token = $1`, token)
	return err
}

func (s *Store) HasPassword(ctx context.Context, username string) (bool, error) {
	var hash *string
	err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE username = $1`, username).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return hash != nil && *hash != "", nil
}
