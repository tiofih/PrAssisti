//go:build integration

package settings

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tiofih/PrAssisti/internal/db"
)

func TestSettingsRoundTrip(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `DELETE FROM settings`); err != nil {
		t.Fatalf("limpar: %v", err)
	}

	store := NewStore(pool)

	// chave ausente devolve vazio, sem erro
	if got, err := store.Get(ctx, TMDBKey); err != nil || got != "" {
		t.Fatalf("Get vazio = %q / %v", got, err)
	}

	if err := store.Set(ctx, TMDBKey, "  abc-123  "); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got, _ := store.Get(ctx, TMDBKey); got != "abc-123" {
		t.Fatalf("Get = %q, want aparado", got)
	}

	// sobrescreve
	if err := store.Set(ctx, TMDBKey, "def-456"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got, _ := store.Get(ctx, TMDBKey); got != "def-456" {
		t.Fatalf("Get = %q", got)
	}

	// vazio remove
	if err := store.Set(ctx, TMDBKey, "   "); err != nil {
		t.Fatalf("Set vazio: %v", err)
	}
	if got, _ := store.Get(ctx, TMDBKey); got != "" {
		t.Fatalf("Get após remover = %q", got)
	}
}
