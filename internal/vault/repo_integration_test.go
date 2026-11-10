//go:build integration

package vault

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tiofih/PrAssisti/internal/db"
)

func TestRepositoryImportAndExport(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, sync_files RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	repo := NewRepository(pool)
	userID, err := repo.EnsureUser(ctx, "tester")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	film := Film{
		Path:     "Filmes/Cidade de Deus (2002).md",
		Title:    "Cidade de Deus",
		Year:     2002,
		Poster:   "p.jpg",
		Synopsis: "Buscapé e o crime.",
		Type:     "filmes",
		Assisted: true,
		Hash:     "hash-arquivo",
	}
	if _, err := repo.UpsertFromFilm(ctx, userID, film); err != nil {
		t.Fatalf("UpsertFromFilm: %v", err)
	}

	st, err := repo.GetByPath(ctx, film.Path, userID)
	if err != nil || st == nil {
		t.Fatalf("GetByPath: %v (%+v)", err, st)
	}
	if !st.Assisted || st.Year != 2002 {
		t.Fatalf("estado = %+v", st)
	}
	base, err := repo.GetBase(ctx, film.Path)
	if err != nil || !base.Exists || base.Hash != film.Hash {
		t.Fatalf("base = %+v (%v)", base, err)
	}

	// Simula edição no banco (app) depois de uma base antiga.
	if _, err := pool.Exec(ctx, `UPDATE sync_files SET synced_at = now() - interval '10 minutes' WHERE path = $1`, film.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE movies SET overview_pt = 'Nova sinopse', updated_at = now() WHERE file_path = $1`, film.Path); err != nil {
		t.Fatal(err)
	}

	st2, _ := repo.GetByPath(ctx, film.Path, userID)
	base2, _ := repo.GetBase(ctx, film.Path)
	rendered, err := st2.RenderHash()
	if err != nil {
		t.Fatal(err)
	}
	decision := Decide(
		FileState{Exists: true, Hash: film.Hash},
		DBState{Exists: true, Hash: rendered, UpdatedAt: st2.UpdatedAt},
		base2,
	)
	if decision.Action != ActionExportFile {
		t.Fatalf("Decide() = %s (%s), want export-file", decision.Action, decision.Reason)
	}

	root := t.TempDir()
	rel, hash, err := WriteNote(root, *st2)
	if err != nil {
		t.Fatalf("WriteNote: %v", err)
	}
	if err := repo.MarkSynced(ctx, rel, hash); err != nil {
		t.Fatalf("MarkSynced: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("read exported: %v", err)
	}
	exported, err := ParseNote(rel, data)
	if err != nil {
		t.Fatalf("ParseNote(exported): %v", err)
	}
	if exported.Synopsis != "Nova sinopse" || exported.Title != "Cidade de Deus" || !exported.Assisted {
		t.Fatalf("exported = %+v", exported)
	}

	// Depois do MarkSynced, arquivo == banco -> noop.
	base3, _ := repo.GetBase(ctx, rel)
	st3, _ := repo.GetByPath(ctx, rel, userID)
	rendered3, _ := st3.RenderHash()
	if got := Decide(FileState{Exists: true, Hash: hash}, DBState{Exists: true, Hash: rendered3, UpdatedAt: st3.UpdatedAt}, base3); got.Action != ActionNoop {
		t.Fatalf("pós-sync Decide() = %s (%s), want noop", got.Action, got.Reason)
	}
}

func TestRepositoryListIndex(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, sync_files RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	repo := NewRepository(pool)
	userID, _ := repo.EnsureUser(ctx, "index")
	if _, err := repo.UpsertFromFilm(ctx, userID, Film{
		Path: "Filmes/Nimona.md", Title: "Nimona", Year: 2023, Type: "animacoes", Assisted: true, Hash: "h1",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UpsertFromFilm(ctx, userID, Film{
		Path: "Filmes/Bacurau (2019).md", Title: "Bacurau", Year: 2019, Type: "filmes", Hash: "h2",
	}); err != nil {
		t.Fatal(err)
	}

	entries, err := repo.ListIndex(ctx, userID)
	if err != nil {
		t.Fatalf("ListIndex: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("len = %d, want 2 (%+v)", len(entries), entries)
	}
	byTitle := map[string]IndexEntry{}
	for _, e := range entries {
		byTitle[e.Title] = e
	}
	if !byTitle["Nimona"].Watched || byTitle["Nimona"].Section != "Animações" {
		t.Fatalf("Nimona = %+v", byTitle["Nimona"])
	}
	if byTitle["Bacurau"].Watched || byTitle["Bacurau"].Section != "Filmes" {
		t.Fatalf("Bacurau = %+v", byTitle["Bacurau"])
	}
}
