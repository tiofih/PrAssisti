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
