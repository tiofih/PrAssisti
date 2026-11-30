//go:build integration

package vault

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/db"
)

func TestRepositoryImportAndExport(t *testing.T) {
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
	rel, hash, data, err := WriteNote(root, *st2)
	if err != nil {
		t.Fatalf("WriteNote: %v", err)
	}
	if err := repo.MarkSynced(ctx, rel, hash, data); err != nil {
		t.Fatalf("MarkSynced: %v", err)
	}

	data, err = os.ReadFile(filepath.Join(root, rel))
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

func TestConflictResolution(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, sync_files RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	repo := NewRepository(pool)
	userID, _ := repo.EnsureUser(ctx, "conflict")
	path := "Filmes/Alvo (2000).md"
	if _, err := repo.UpsertFromFilm(ctx, userID, Film{
		Path: path, Title: "Alvo", Year: 2000, Type: "filmes", Hash: "h1",
	}); err != nil {
		t.Fatal(err)
	}

	// Base antiga + edição no banco; arquivo também muda (h2) -> conflito.
	if _, err := pool.Exec(ctx, `UPDATE sync_files SET synced_at = now() - interval '10 minutes' WHERE path = $1`, path); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE movies SET overview_pt = 'versao do banco', updated_at = now() WHERE file_path = $1`, path); err != nil {
		t.Fatal(err)
	}
	st, _ := repo.GetByPath(ctx, path, userID)
	base, _ := repo.GetBase(ctx, path)
	rendered, _ := st.RenderHash()
	d := Decide(FileState{Exists: true, Hash: "h2"}, DBState{Exists: true, Hash: rendered, UpdatedAt: st.UpdatedAt}, base)
	if d.Action != ActionConflict {
		t.Fatalf("Decide() = %s (%s), want conflict", d.Action, d.Reason)
	}

	// Resolve com "db venceu": exporta do banco e marca sincronizado.
	root := t.TempDir()
	rel, hash, data, err := WriteNote(root, *st)
	if err != nil {
		t.Fatal(err)
	}
	if rel != path {
		t.Fatalf("rel = %q, want %q", rel, path)
	}
	if err := repo.MarkSynced(ctx, rel, hash, data); err != nil {
		t.Fatal(err)
	}
	st2, _ := repo.GetByPath(ctx, rel, userID)
	base2, _ := repo.GetBase(ctx, rel)
	rendered2, _ := st2.RenderHash()
	if got := Decide(FileState{Exists: true, Hash: hash}, DBState{Exists: true, Hash: rendered2, UpdatedAt: st2.UpdatedAt}, base2); got.Action != ActionNoop {
		t.Fatalf("após resolver com db, Decide() = %s (%s)", got.Action, got.Reason)
	}

	// Resolve com "arquivo venceu": upsert do arquivo h3.
	if _, err := repo.UpsertFromFilm(ctx, userID, Film{
		Path: path, Title: "Alvo", Year: 2000, Type: "filmes", Hash: "h3",
	}); err != nil {
		t.Fatal(err)
	}
	st3, _ := repo.GetByPath(ctx, path, userID)
	base3, _ := repo.GetBase(ctx, path)
	rendered3, _ := st3.RenderHash()
	if got := Decide(FileState{Exists: true, Hash: "h3"}, DBState{Exists: true, Hash: rendered3, UpdatedAt: st3.UpdatedAt}, base3); got.Action != ActionNoop {
		t.Fatalf("após resolver com file, Decide() = %s (%s)", got.Action, got.Reason)
	}
}

func TestSeriesNoteRoundTrip(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, genres, people, lists, tags, import_jobs RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	repo := NewRepository(pool)
	userID, err := repo.EnsureUser(ctx, "dono")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	// cria a série direto no banco (como o app faria)
	store := catalog.NewStore(pool)
	seriesID, err := store.CreateSeries(ctx, userID, catalog.SeriesInput{
		TMDBID: 1399, Title: "A Casa do Dragão",
		Seasons: []catalog.Season{{Number: 1, EpisodeCount: 2, Episodes: []catalog.Episode{
			{Season: 1, Number: 1, Name: "Herdeiros"},
			{Season: 1, Number: 2, Name: "A Princesa"},
		}}},
	})
	if err != nil {
		t.Fatalf("CreateSeries: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE movies SET file_path = $2 WHERE id = $1`,
		seriesID, "Filmes/A Casa do Dragão (2022).md"); err != nil {
		t.Fatalf("set path: %v", err)
	}
	if err := store.SetEpisodeWatched(ctx, userID, seriesID, 1, 1, true); err != nil {
		t.Fatalf("marcar: %v", err)
	}

	// exporta a nota
	state, err := repo.GetByPath(ctx, "Filmes/A Casa do Dragão (2022).md", userID)
	if err != nil || state == nil {
		t.Fatalf("GetByPath: %v / %v", state, err)
	}
	if state.MediaType != "series" || len(state.Seasons) != 1 || !state.Seasons[0].Episodes[0].Watched {
		t.Fatalf("estado da série = %+v", state)
	}
	data, err := vaultRender(*state)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(string(data), "- [x] T1E1 — Herdeiros") {
		t.Fatalf("nota sem o episódio visto:\n%s", data)
	}

	// edita a nota no Obsidian: marca o episódio 2
	edited := strings.Replace(string(data), "- [ ] T1E2 — A Princesa", "- [x] T1E2 — A Princesa", 1)
	film, err := ParseNote("Filmes/A Casa do Dragão (2022).md", []byte(edited))
	if err != nil {
		t.Fatalf("ParseNote: %v", err)
	}
	if len(film.Episodes) != 2 || !film.Episodes[1].Watched {
		t.Fatalf("marcas lidas = %+v", film.Episodes)
	}
	if _, err := repo.UpsertFromFilm(ctx, userID, film); err != nil {
		t.Fatalf("UpsertFromFilm: %v", err)
	}

	seasons, err := store.Seasons(ctx, userID, seriesID)
	if err != nil {
		t.Fatalf("Seasons: %v", err)
	}
	if !seasons[0].Episodes[1].Watched {
		t.Fatalf("marcação da nota não chegou ao banco")
	}

	// série com todos os episódios vistos conta como assistida no vault, mesmo
	// sem o usuário ter mexido no status da obra.
	state, err = repo.GetByPath(ctx, "Filmes/A Casa do Dragão (2022).md", userID)
	if err != nil {
		t.Fatalf("GetByPath: %v", err)
	}
	if !state.Assisted {
		t.Fatalf("série completa deveria sair como assistida")
	}
	data, err = vaultRender(*state)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(string(data), "assistido: true") {
		t.Fatalf("nota sem assistido: true:\n%s", data)
	}

	// nota parcial não pode zerar progresso
	partial := strings.SplitAfter(string(data), "- [x] T1E1 — Herdeiros")[0]
	pf, err := ParseNote("Filmes/A Casa do Dragão (2022).md", []byte(partial))
	if err != nil {
		t.Fatalf("ParseNote: %v", err)
	}
	if _, err := repo.UpsertFromFilm(ctx, userID, pf); err != nil {
		t.Fatalf("UpsertFromFilm: %v", err)
	}
	seasons, _ = store.Seasons(ctx, userID, seriesID)
	if !seasons[0].Episodes[0].Watched || !seasons[0].Episodes[1].Watched {
		t.Fatalf("nota parcial apagou progresso: %+v", seasons[0].Episodes)
	}
}

func vaultRender(m MovieState) ([]byte, error) { return RenderFilm(m) }

// Pôster do frontmatter é editável por qualquer coisa que escreva no vault:
// fora da allowlist não entra no banco, e caminho legítimo não é reescrito.
func TestUpsertRejectsExternalPoster(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, genres, people, lists, tags, import_jobs RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	repo := NewRepository(pool)
	userID, err := repo.EnsureUser(ctx, "poster")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	evil := Film{Path: "Filmes/Suspeito (2020).md", Title: "Suspeito", Poster: "//evil.tld/x.jpg", Hash: "h1", Type: "filmes"}
	if _, err := repo.UpsertFromFilm(ctx, userID, evil); err != nil {
		t.Fatalf("UpsertFromFilm: %v", err)
	}
	state, err := repo.GetByPath(ctx, evil.Path, userID)
	if err != nil || state == nil {
		t.Fatalf("GetByPath: %v / %v", state, err)
	}
	if state.Poster != "" {
		t.Fatalf("pôster externo foi gravado: %q", state.Poster)
	}

	ok := Film{Path: "Filmes/Ok (2021).md", Title: "Ok", Poster: "Projetos/assets/posters/ok.jpg", Hash: "h2", Type: "filmes"}
	if _, err := repo.UpsertFromFilm(ctx, userID, ok); err != nil {
		t.Fatalf("UpsertFromFilm: %v", err)
	}
	state, err = repo.GetByPath(ctx, ok.Path, userID)
	if err != nil || state == nil {
		t.Fatalf("GetByPath: %v / %v", state, err)
	}
	if state.Poster != "Projetos/assets/posters/ok.jpg" {
		t.Fatalf("caminho do vault foi reescrito: %q", state.Poster)
	}
}

func TestUpsertFromFilmImportsReviewWhenDBEmpty(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, sync_files RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	repo := NewRepository(pool)
	userID, err := repo.EnsureUser(ctx, "tester")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	film := Film{
		Path: "Filmes/Teste (2020).md", Title: "Teste", Year: 2020,
		Type: "filmes", Assisted: true, Hash: "h1",
		Rating: 9, Review: "resenha do md", Spoiler: true,
	}
	id, err := repo.UpsertFromFilm(ctx, userID, film)
	if err != nil {
		t.Fatalf("UpsertFromFilm: %v", err)
	}

	var rating int
	var review string
	var spoiler bool
	err = pool.QueryRow(ctx, `
SELECT COALESCE(rating, 0), COALESCE(review, ''), review_spoiler
FROM user_movies WHERE user_id = $1 AND movie_id = $2`, userID, id).Scan(&rating, &review, &spoiler)
	if err != nil {
		t.Fatalf("query estado: %v", err)
	}
	if rating != 9 || review != "resenha do md" || !spoiler {
		t.Fatalf("import = %d %q %v, want 9/resenha do md/true", rating, review, spoiler)
	}

	// Se o app já tem nota/resenha, o import da nota não sobrescreve.
	if _, err := pool.Exec(ctx, `
UPDATE user_movies SET rating = 8, review = 'resenha do app', review_spoiler = false
WHERE user_id = $1 AND movie_id = $2`, userID, id); err != nil {
		t.Fatalf("update app: %v", err)
	}
	film.Hash = "h2"
	film.Rating = 10
	film.Review = "resenha nova do md"
	film.Spoiler = true
	if _, err := repo.UpsertFromFilm(ctx, userID, film); err != nil {
		t.Fatalf("UpsertFromFilm 2: %v", err)
	}
	err = pool.QueryRow(ctx, `
SELECT COALESCE(rating, 0), COALESCE(review, ''), review_spoiler
FROM user_movies WHERE user_id = $1 AND movie_id = $2`, userID, id).Scan(&rating, &review, &spoiler)
	if err != nil {
		t.Fatalf("query estado 2: %v", err)
	}
	if rating != 8 || review != "resenha do app" || spoiler {
		t.Fatalf("app sobrescrito = %d %q %v", rating, review, spoiler)
	}

	// Export de nota com resenha e banco vazio: FillReview preenche a ficha
	// do app sem sobrescrever uma resenha que já exista.
	empty := Film{Path: "Filmes/Vazio (2021).md", Title: "Vazio", Year: 2021, Type: "filmes", Assisted: true, Hash: "h3"}
	emptyID, err := repo.UpsertFromFilm(ctx, userID, empty)
	if err != nil {
		t.Fatalf("UpsertFromFilm vazio: %v", err)
	}
	if err := repo.FillReview(ctx, userID, emptyID, Film{Review: "do md", Rating: 7, Spoiler: true}); err != nil {
		t.Fatalf("FillReview: %v", err)
	}
	err = pool.QueryRow(ctx, `
SELECT COALESCE(rating, 0), COALESCE(review, ''), review_spoiler
FROM user_movies WHERE user_id = $1 AND movie_id = $2`, userID, emptyID).Scan(&rating, &review, &spoiler)
	if err != nil {
		t.Fatalf("query fill: %v", err)
	}
	if rating != 7 || review != "do md" || !spoiler {
		t.Fatalf("fill = %d %q %v, want 7/do md/true", rating, review, spoiler)
	}

	if _, err := pool.Exec(ctx, `
UPDATE user_movies SET rating = 6, review = 'do app', review_spoiler = false
WHERE user_id = $1 AND movie_id = $2`, userID, emptyID); err != nil {
		t.Fatalf("update app 2: %v", err)
	}
	if err := repo.FillReview(ctx, userID, emptyID, Film{Review: "outra do md", Rating: 10, Spoiler: true}); err != nil {
		t.Fatalf("FillReview 2: %v", err)
	}
	err = pool.QueryRow(ctx, `
SELECT COALESCE(rating, 0), COALESCE(review, ''), review_spoiler
FROM user_movies WHERE user_id = $1 AND movie_id = $2`, userID, emptyID).Scan(&rating, &review, &spoiler)
	if err != nil {
		t.Fatalf("query fill 2: %v", err)
	}
	if rating != 6 || review != "do app" || spoiler {
		t.Fatalf("app sobrescrito no fill = %d %q %v", rating, review, spoiler)
	}
}
