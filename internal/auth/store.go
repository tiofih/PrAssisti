package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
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

// bcryptCost é o custo do hash de senha. Hashes antigos (custo 10) continuam
// válidos e são regravados no próximo login (ver Authenticate).
const bcryptCost = 12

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
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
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
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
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
	// Hash de custo antigo é regravado agora que a senha está em mãos, sem
	// derrubar ninguém no login.
	if cost, err := bcrypt.Cost([]byte(*hash)); err == nil && cost < bcryptCost {
		if h, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost); err == nil {
			_, _ = s.pool.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, id, string(h))
		}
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
	// A tabela guarda o hash: vazamento do banco não vira sessão válida.
	_, err := s.pool.Exec(ctx, `INSERT INTO sessions (token, user_id, expires_at) VALUES ($1, $2, now() + $3)`,
		hashToken(token), userID, SessionDuration)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

// hashToken é o que fica no banco: SHA-256 basta porque o token já são 32
// bytes aleatórios (não é senha de baixa entropia).
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Store) UserForSession(ctx context.Context, token string) (int64, error) {
	var userID int64
	err := s.pool.QueryRow(ctx, `SELECT user_id FROM sessions WHERE token = $1 AND expires_at > now()`, hashToken(token)).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrInvalidSession
	}
	if err != nil {
		return 0, err
	}
	return userID, nil
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token = $1`, hashToken(token))
	return err
}

// DeleteUserSessions derruba todas as sessões do usuário: troca de senha,
// reset administrativo e "sair de todos os dispositivos".
func (s *Store) DeleteUserSessions(ctx context.Context, userID int64) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("delete user sessions: %w", err)
	}
	return nil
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

// User é quem está autenticado na sessão atual.
type User struct {
	ID       int64
	Username string
	IsAdmin  bool
}

// ErrWeakPassword recusa senha curta demais.
var ErrWeakPassword = errors.New("senha muito curta")

// ErrInvalidUsername recusa nome de usuário vazio ou curto demais.
var ErrInvalidUsername = errors.New("nome de usuário inválido")

// MinPasswordLength é o mínimo aceito ao trocar senha.
const MinPasswordLength = 8

// User carrega o usuário pelo id.
func (s *Store) User(ctx context.Context, id int64) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx, `SELECT id, username, is_admin FROM users WHERE id = $1`, id).
		Scan(&u.ID, &u.Username, &u.IsAdmin)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrInvalidSession
	}
	if err != nil {
		return User{}, fmt.Errorf("load user: %w", err)
	}
	return u, nil
}

// ChangePassword troca a senha conferindo a atual.
func (s *Store) ChangePassword(ctx context.Context, userID int64, current, next string) error {
	if len(next) < MinPasswordLength {
		return ErrWeakPassword
	}
	var hash *string
	err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, userID).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) || hash == nil || *hash == "" {
		return ErrInvalidCredentials
	}
	if err != nil {
		return fmt.Errorf("load hash: %w", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(*hash), []byte(current)) != nil {
		return ErrInvalidCredentials
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(next), bcryptCost)
	if err != nil {
		return err
	}

	// Senha nova invalida o que estava logado com a antiga: token roubado não
	// sobrevive à troca. Quem trocou recebe uma sessão nova do handler.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, userID, string(newHash)); err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// EnsureAdmin garante que o usuário de bootstrap seja admin. Sem isso, quem
// já existia antes da coluna is_admin nunca é promovido.
func (s *Store) EnsureAdmin(ctx context.Context, username string) error {
	if username == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `UPDATE users SET is_admin = true WHERE username = $1 AND NOT is_admin`, username)
	if err != nil {
		return fmt.Errorf("ensure admin: %w", err)
	}
	return nil
}

// ErrUserExists recusa criar conta com nome já usado por alguém com senha.
var ErrUserExists = errors.New("usuário já existe")

const minUsernameLength = 2

// ListUsers devolve todos os usuários, em ordem alfabética.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, username, is_admin FROM users ORDER BY username`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.IsAdmin); err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// CreateUser cria uma conta com senha. Se o nome já existir sem senha (linha
// criada pelo catálogo ou pelo sync), ela é adotada em vez de dar erro.
func (s *Store) CreateUser(ctx context.Context, username, password string, admin bool) error {
	username = strings.TrimSpace(username)
	if len([]rune(username)) < minUsernameLength {
		return ErrInvalidUsername
	}
	if len(password) < MinPasswordLength {
		return ErrWeakPassword
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return err
	}

	var existingHash *string
	err = s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE username = $1`, username).Scan(&existingHash)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if _, err := s.pool.Exec(ctx, `
INSERT INTO users (username, password_hash, is_admin) VALUES ($1, $2, $3)`,
			username, string(hash), admin); err != nil {
			return fmt.Errorf("insert user: %w", err)
		}
		return nil
	case err != nil:
		return fmt.Errorf("select user: %w", err)
	}

	if existingHash != nil && *existingHash != "" {
		return ErrUserExists
	}
	if _, err := s.pool.Exec(ctx, `
UPDATE users SET password_hash = $2, is_admin = $3 WHERE username = $1`,
		username, string(hash), admin); err != nil {
		return fmt.Errorf("adopt user: %w", err)
	}
	return nil
}

// SetPassword redefine a senha sem exigir a atual (uso administrativo).
func (s *Store) SetPassword(ctx context.Context, userID int64, next string) error {
	if len(next) < MinPasswordLength {
		return ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(next), bcryptCost)
	if err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, userID, string(hash)); err != nil {
		return fmt.Errorf("set password: %w", err)
	}
	// Reset administrativo derruba o que estava logado com a senha antiga.
	if err := s.DeleteUserSessions(ctx, userID); err != nil {
		return err
	}
	return nil
}
