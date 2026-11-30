//go:build integration

package dedupe

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tiofih/PrAssisti/internal/db"
)

func TestDedupeAgainstPostgres(t *testing.T) {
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
	defer resetSequences(t, pool)

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, genres, people, lists, tags, import_jobs RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	seedDuplicates(t, ctx, pool)

	store := New(pool, "pt-BR")
	dry, err := store.Run(ctx, false)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if len(dry.Groups) != 1 || dry.WouldMerge != 1 || dry.Skipped != 0 {
		t.Fatalf("dry-run = %+v", dry)
	}
	var total int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM movies`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Fatalf("dry-run não deveria alterar: %d filmes", total)
	}

	report, err := store.Run(ctx, true)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Merged != 1 {
		t.Fatalf("apply = %+v", report)
	}

	var id, tmdbID int64
	var filePath, overview, poster string
	if err := pool.QueryRow(ctx, `
SELECT id, COALESCE(tmdb_id,0), COALESCE(file_path,''), COALESCE(overview_pt,''), COALESCE(poster_path,'')
FROM movies`).Scan(&id, &tmdbID, &filePath, &overview, &poster); err != nil {
		t.Fatalf("filme fundido: %v", err)
	}
	if id != 1 || tmdbID != 42 || filePath != "Filmes/X (2019).md" || overview != "Sinopse" || poster != "poster" {
		t.Fatalf("filme fundido = %d/%d/%q/%q/%q", id, tmdbID, filePath, overview, poster)
	}

	var status, review string
	var rating int
	if err := pool.QueryRow(ctx, `
SELECT status, COALESCE(rating,0), COALESCE(review,'')
FROM user_movies WHERE user_id=1 AND movie_id=1`).Scan(&status, &rating, &review); err != nil {
		t.Fatalf("estado user1: %v", err)
	}
	if status != "watched" || rating != 9 || review != "review do vault" {
		t.Fatalf("estado user1 = %s/%d/%q", status, rating, review)
	}
	if err := pool.QueryRow(ctx, `
SELECT status, COALESCE(rating,0) FROM user_movies WHERE user_id=2 AND movie_id=1`).Scan(&status, &rating); err != nil {
		t.Fatalf("estado user2: %v", err)
	}
	if status != "watched" || rating != 8 {
		t.Fatalf("estado user2 = %s/%d", status, rating)
	}

	for table, want := range map[string]int{"movie_tags": 2, "list_items": 1, "queue_items": 1, "plays": 1} {
		var n int
		if err := pool.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM %s WHERE movie_id=1`, table)).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if n != want {
			t.Fatalf("%s em movie 1 = %d, want %d", table, n, want)
		}
	}
}

func TestDedupeSkipsConflictingNotes(t *testing.T) {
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
	defer resetSequences(t, pool)

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, genres, people, lists, tags, import_jobs RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	for i, path := range []string{"Filmes/A (2019).md", "Filmes/B (2019).md"} {
		if _, err := pool.Exec(ctx, `
INSERT INTO movies (id, original_title, release_year, file_path, kind, media_type)
VALUES ($1, 'X', 2019, $2, 'filmes', 'movie')`, i+1, path); err != nil {
			t.Fatalf("insert movie: %v", err)
		}
		if _, err := pool.Exec(ctx, `
INSERT INTO movie_titles (movie_id, locale, title) VALUES ($1, 'pt-BR', 'X')`, i+1); err != nil {
			t.Fatalf("insert title: %v", err)
		}
	}

	report, err := New(pool, "pt-BR").Run(ctx, true)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Skipped != 1 || report.Merged != 0 {
		t.Fatalf("report = %+v", report)
	}
	var total int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM movies`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Fatalf("conflito não deveria apagar: %d filmes", total)
	}
}

func seedDuplicates(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, query)
		}
	}
	mustExec(`INSERT INTO users (id, username) VALUES (1, 'dono'), (2, 'outro')`)
	mustExec(`INSERT INTO movies (id, original_title, release_year, overview_pt, poster_path, file_path, kind, media_type)
VALUES (1, 'X', 2019, '', '', 'Filmes/X (2019).md', 'filmes', 'movie')`)
	mustExec(`INSERT INTO movies (id, tmdb_id, original_title, release_year, overview_pt, poster_path, kind, media_type)
VALUES (2, 42, 'X', 2019, 'Sinopse', 'poster', 'filmes', 'movie')`)
	mustExec(`INSERT INTO movie_titles (movie_id, locale, title) VALUES (1, 'pt-BR', 'X'), (2, 'pt-BR', 'X')`)
	mustExec(`INSERT INTO tags (id, name) VALUES (1, 'Drama'), (2, 'Noir')`)
	mustExec(`INSERT INTO movie_tags (movie_id, tag_id) VALUES (1, 1), (2, 2)`)
	mustExec(`INSERT INTO lists (id, user_id, name) VALUES (1, 1, 'Cult')`)
	mustExec(`INSERT INTO list_items (list_id, movie_id, position) VALUES (1, 2, 1)`)
	mustExec(`INSERT INTO queue_items (user_id, movie_id, kind, position) VALUES (1, 2, 'current', 1)`)
	mustExec(`INSERT INTO plays (user_id, movie_id, watched_on) VALUES (1, 2, now())`)
	mustExec(`INSERT INTO user_movies (user_id, movie_id, status, rating, review) VALUES
(1, 1, 'planned', NULL, 'review do vault'),
(1, 2, 'watched', 9, NULL),
(2, 2, 'watched', 8, NULL)`)
}

func resetSequences(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, table := range []string{"movies", "users", "genres", "people", "lists", "tags"} {
		query := fmt.Sprintf(
			`SELECT setval(pg_get_serial_sequence('%s', 'id'), COALESCE((SELECT MAX(id) FROM %s), 0) + 1, false)`,
			table, table)
		if _, err := pool.Exec(ctx, query); err != nil {
			t.Errorf("reset sequence de %s: %v", table, err)
		}
	}
}

func TestDedupeMatchesOriginalTitle(t *testing.T) {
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
	defer resetSequences(t, pool)

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, genres, people, lists, tags, import_jobs RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	for i, title := range []string{"Cidade de Deus", "City of God"} {
		if _, err := pool.Exec(ctx, `
INSERT INTO movies (id, original_title, release_year, kind, media_type)
VALUES ($1, 'Cidade de Deus', 2002, 'filmes', 'movie')`, i+1); err != nil {
			t.Fatalf("insert movie: %v", err)
		}
		if _, err := pool.Exec(ctx, `
INSERT INTO movie_titles (movie_id, locale, title) VALUES ($1, 'pt-BR', $2)`, i+1, title); err != nil {
			t.Fatalf("insert title: %v", err)
		}
	}

	report, err := New(pool, "pt-BR").Run(ctx, false)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(report.Groups) != 1 || report.WouldMerge != 1 {
		t.Fatalf("título original deveria agrupar: %+v", report)
	}
}
