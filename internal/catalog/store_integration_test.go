//go:build integration

package catalog

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tiofih/PrAssisti/internal/db"
)

func TestStoreAgainstPostgres(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, genres, people, lists, tags, import_jobs RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO movies (id, original_title, release_year, runtime, overview_pt, poster_path)
		VALUES (1, 'Cidade de Deus', 2002, 130, 'Buscapé e o crime.', 'cdd.jpg')`); err != nil {
		t.Fatalf("insert movie: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_movies (user_id, movie_id, status, rating) VALUES (1, 1, 'watched', 9)`); err != nil {
		t.Fatalf("insert user_movie: %v", err)
	}

	store := NewStore(pool)

	list, err := store.List(ctx, "pt-BR", 1, Filter{Query: "cidade", Sort: "title", Limit: 10})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(list) != 1 || list[0].Title != "Cidade de Deus" || list[0].Rating != 9 {
		t.Fatalf("List() = %+v", list)
	}

	movie, err := store.Get(ctx, "pt-BR", 1, 1)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if movie.Status != "watched" || movie.Year != 2002 {
		t.Fatalf("Get() = %+v", movie)
	}

	if _, err := store.Get(ctx, "pt-BR", 1, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(999) error = %v, want ErrNotFound", err)
	}
}

func TestStoreCRUD(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	store := NewStore(pool)
	userID, err := store.EnsureUser(ctx, "crud")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	id, err := store.Create(ctx, userID, MovieInput{Title: "Bacurau", Year: 2019})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := store.Update(ctx, id, MovieInput{Title: "Bacurau", Year: 2019, Runtime: 132, Overview: "Sertão distópico."}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if err := store.SetUserState(ctx, userID, id, UserState{Status: "watched", Rating: 9, Review: "ótimo"}); err != nil {
		t.Fatalf("SetUserState: %v", err)
	}

	m, err := store.Get(ctx, "pt-BR", userID, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if m.Title != "Bacurau" || m.Runtime != 132 || m.Status != "watched" || m.Rating != 9 || m.Review != "ótimo" {
		t.Fatalf("movie = %+v", m)
	}

	if err := store.Delete(ctx, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Get(ctx, "pt-BR", userID, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after delete = %v, want ErrNotFound", err)
	}
}
