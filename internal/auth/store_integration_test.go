//go:build integration

package auth

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tiofih/PrAssisti/internal/db"
)

func TestStoreAuth(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL não definido")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE sessions, users RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	store := NewStore(pool)
	has, err := store.HasPassword(ctx, "alice")
	if err != nil || has {
		t.Fatalf("HasPassword antes = %v, %v", has, err)
	}

	id, err := store.EnsureUser(ctx, "alice", "segredo", true)
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}
	has, _ = store.HasPassword(ctx, "alice")
	if !has {
		t.Fatal("esperava senha definida")
	}

	if _, err := store.Authenticate(ctx, "alice", "segredo"); err != nil {
		t.Fatalf("Authenticate ok: %v", err)
	}
	if _, err := store.Authenticate(ctx, "alice", "errada"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Authenticate errada = %v", err)
	}

	token, err := store.CreateSession(ctx, id)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	uid, err := store.UserForSession(ctx, token)
	if err != nil || uid != id {
		t.Fatalf("UserForSession = %d, %v", uid, err)
	}
	if err := store.DeleteSession(ctx, token); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := store.UserForSession(ctx, token); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("após logout = %v", err)
	}
}

func TestChangePasswordAgainstPostgres(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL não definido")
	}
	if err := db.CheckTestDatabase(url); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE users RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	store := NewStore(pool)
	if _, err := store.EnsureUser(ctx, "dono", "senha-antiga", true); err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	// senha curta é recusada
	if err := store.ChangePassword(ctx, 1, "senha-antiga", "curta"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("esperava ErrWeakPassword, veio %v", err)
	}
	// senha atual errada é recusada
	if err := store.ChangePassword(ctx, 1, "errada", "senha-nova-boa"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("esperava ErrInvalidCredentials, veio %v", err)
	}
	// troca válida
	if err := store.ChangePassword(ctx, 1, "senha-antiga", "senha-nova-boa"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	// a antiga não autentica mais, a nova sim
	if _, err := store.Authenticate(ctx, "dono", "senha-antiga"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("senha antiga ainda autentica")
	}
	if id, err := store.Authenticate(ctx, "dono", "senha-nova-boa"); err != nil || id != 1 {
		t.Fatalf("senha nova falhou: %v", err)
	}
}

func TestEnsureAdminPromotesExistingUser(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL não definido")
	}
	if err := db.CheckTestDatabase(url); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE users RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	// usuário criado antes da coluna existir: sem admin
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'dono')`); err != nil {
		t.Fatalf("insert: %v", err)
	}

	store := NewStore(pool)
	if err := store.EnsureAdmin(ctx, "dono"); err != nil {
		t.Fatalf("EnsureAdmin: %v", err)
	}
	user, err := store.User(ctx, 1)
	if err != nil {
		t.Fatalf("User: %v", err)
	}
	if !user.IsAdmin {
		t.Fatalf("usuário de bootstrap deveria virar admin")
	}
}
