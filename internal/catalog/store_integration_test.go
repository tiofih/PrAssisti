//go:build integration

package catalog

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tiofih/PrAssisti/internal/db"
	"github.com/tiofih/PrAssisti/internal/vault"
)

// resetSequences devolve cada BIGSERIAL ao topo real da tabela. Os testes
// inserem ids explícitos, o que deixa o sequence atrás: o próximo INSERT de
// quem usar este banco depois (o app, por exemplo) morre em "duplicate key
// value violates unique constraint".
func resetSequences(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	for _, table := range []string{"movies", "users", "genres", "people"} {
		query := fmt.Sprintf(
			`SELECT setval(pg_get_serial_sequence('%s', 'id'), COALESCE((SELECT MAX(id) FROM %s), 0) + 1, false)`,
			table, table)
		if _, err := pool.Exec(ctx, query); err != nil {
			// Errorf, não Fatalf: em defer, Fatalf cancelaria o pool.Close().
			t.Errorf("reset sequence de %s: %v", table, err)
		}
	}
}

func TestStoreAgainstPostgres(t *testing.T) {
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

func TestStoreQueue(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, queue_items RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	store := NewStore(pool)
	userID, _ := store.EnsureUser(ctx, "queue")
	a, err := store.Create(ctx, userID, MovieInput{Title: "Primeiro", Year: 2001})
	if err != nil {
		t.Fatal(err)
	}
	b, err := store.Create(ctx, userID, MovieInput{Title: "Segundo", Year: 2002})
	if err != nil {
		t.Fatal(err)
	}

	if err := store.AddToQueue(ctx, userID, a, QueueCurrent); err != nil {
		t.Fatalf("add current: %v", err)
	}
	if err := store.AddToQueue(ctx, userID, b, QueueCurrent); err != nil {
		t.Fatalf("add current 2: %v", err)
	}
	if err := store.AddToQueue(ctx, userID, a, QueueBackup); err != nil {
		t.Fatalf("mover para backup: %v", err)
	}

	current, backup, err := store.ListQueue(ctx, userID)
	if err != nil {
		t.Fatalf("ListQueue: %v", err)
	}
	if len(current) != 1 || current[0].Title != "Segundo" {
		t.Fatalf("current = %+v", current)
	}
	if len(backup) != 1 || backup[0].Title != "Primeiro" {
		t.Fatalf("backup = %+v", backup)
	}

	if err := store.MoveQueueItem(ctx, userID, b, -1); err != nil {
		t.Fatalf("move: %v", err)
	}
	if _, _, err := store.RemoveFromQueue(ctx, userID, b); err != nil {
		t.Fatalf("remove: %v", err)
	}
	current, backup, _ = store.ListQueue(ctx, userID)
	if len(current) != 0 || len(backup) != 1 {
		t.Fatalf("após remover: current=%+v backup=%+v", current, backup)
	}
}

func TestStoreStats(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, queue_items RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	store := NewStore(pool)
	userID, _ := store.EnsureUser(ctx, "stats")
	m1, _ := store.Create(ctx, userID, MovieInput{Title: "A", Year: 1999, Runtime: 100, Kind: "filmes"})
	m2, _ := store.Create(ctx, userID, MovieInput{Title: "B", Year: 2002, Runtime: 120, Kind: "filmes"})
	_, _ = store.Create(ctx, userID, MovieInput{Title: "C", Year: 2002, Runtime: 90, Kind: "animacoes"})

	_ = store.SetUserState(ctx, userID, m1, UserState{Status: "watched", Rating: 8})
	_ = store.SetUserState(ctx, userID, m2, UserState{Status: "watched", Rating: 10})
	_ = store.AddToQueue(ctx, userID, m1, QueueCurrent)

	st, err := store.Stats(ctx, userID)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if st.Total != 3 || st.Watched != 2 || st.Planned != 1 {
		t.Fatalf("contadores = %+v", st)
	}
	if st.WatchedMinutes != 220 || st.AvgRating != 9 || st.Rated != 2 {
		t.Fatalf("runtime/rating = %+v", st)
	}
	if st.QueueCurrent != 1 {
		t.Fatalf("fila = %+v", st)
	}
	if len(st.TopRated) != 2 || st.TopRated[0].Rating != 10 {
		t.Fatalf("top rated = %+v", st.TopRated)
	}
}

func TestGenresAndFiltersAgainstPostgres(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO movies (id, original_title, release_year) VALUES (1, 'Drama Um', 2002), (2, 'Drama Dois', 2010)`); err != nil {
		t.Fatalf("insert movies: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO genres (id, name) VALUES (1, 'Drama'), (2, 'Animação')`); err != nil {
		t.Fatalf("insert genres: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO movie_genres (movie_id, genre_id) VALUES (1, 1), (2, 1)`); err != nil {
		t.Fatalf("insert movie_genres: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_movies (user_id, movie_id, status) VALUES (1, 1, 'watched')`); err != nil {
		t.Fatalf("insert user_movie: %v", err)
	}

	store := NewStore(pool)

	genres, err := store.Genres(ctx)
	if err != nil {
		t.Fatalf("Genres: %v", err)
	}
	if len(genres) != 2 || genres[0] != "Animação" || genres[1] != "Drama" {
		t.Fatalf("Genres() = %v, want ordenado", genres)
	}

	// "drama" minúsculo encontra "Drama".
	byGenre, err := store.List(ctx, "pt-BR", 1, Filter{Genre: "drama", Limit: 10})
	if err != nil {
		t.Fatalf("List por gênero: %v", err)
	}
	if len(byGenre) != 2 {
		t.Fatalf("filtro de gênero devolveu %d filmes, want 2", len(byGenre))
	}

	watched, err := store.List(ctx, "pt-BR", 1, Filter{Status: "watched", Limit: 10})
	if err != nil {
		t.Fatalf("List por status: %v", err)
	}
	if len(watched) != 1 || watched[0].Title != "Drama Um" {
		t.Fatalf("filtro de status = %+v", watched)
	}
}

func TestQueueOrderingAgainstPostgres(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO movies (id, original_title) VALUES (1, 'Um'), (2, 'Dois'), (3, 'Três')`); err != nil {
		t.Fatalf("insert movies: %v", err)
	}

	store := NewStore(pool)
	for _, id := range []int64{1, 2, 3} {
		if err := store.AddToQueue(ctx, 1, id, QueueCurrent); err != nil {
			t.Fatalf("AddToQueue: %v", err)
		}
	}

	// Ordem arrastada: 3, 1, 2.
	if err := store.SetQueueOrder(ctx, 1, QueueCurrent, []int64{3, 1, 2}); err != nil {
		t.Fatalf("SetQueueOrder: %v", err)
	}
	current, _, err := store.ListQueue(ctx, 1)
	if err != nil {
		t.Fatalf("ListQueue: %v", err)
	}
	got := []int64{current[0].MovieID, current[1].MovieID, current[2].MovieID}
	if got[0] != 3 || got[1] != 1 || got[2] != 2 {
		t.Fatalf("ordem = %v, want [3 1 2]", got)
	}

	// Remove o do meio e devolve a posição.
	kind, pos, err := store.RemoveFromQueue(ctx, 1, 1)
	if err != nil {
		t.Fatalf("RemoveFromQueue: %v", err)
	}
	if kind != QueueCurrent || pos != 2 {
		t.Fatalf("removido = %s/%d, want current/2", kind, pos)
	}

	// Desfazer devolve o filme ao mesmo lugar.
	if err := store.AddToQueueAt(ctx, 1, 1, kind, pos); err != nil {
		t.Fatalf("AddToQueueAt: %v", err)
	}
	current, _, err = store.ListQueue(ctx, 1)
	if err != nil {
		t.Fatalf("ListQueue: %v", err)
	}
	got = []int64{current[0].MovieID, current[1].MovieID, current[2].MovieID}
	if got[0] != 3 || got[1] != 1 || got[2] != 2 {
		t.Fatalf("ordem após undo = %v, want [3 1 2]", got)
	}
}

func TestSpoilerRoundTripAgainstPostgres(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	store := NewStore(pool)
	id, err := store.Create(ctx, 1, MovieInput{Title: "Bacurau", Kind: "filmes"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// A resenha é escrita com spoiler marcado...
	if err := store.SetUserState(ctx, 1, id, UserState{Status: "watched", Review: "o final", Spoiler: true}); err != nil {
		t.Fatalf("SetUserState: %v", err)
	}
	movie, err := store.Get(ctx, "pt-BR", 1, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !movie.Spoiler || movie.Review != "o final" {
		t.Fatalf("spoiler não voltou do banco: %+v", movie)
	}

	// ...e ao desmarcar, volta a falso.
	if err := store.SetUserState(ctx, 1, id, UserState{Status: "watched", Review: "o final", Spoiler: false}); err != nil {
		t.Fatalf("SetUserState: %v", err)
	}
	movie, err = store.Get(ctx, "pt-BR", 1, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if movie.Spoiler {
		t.Fatalf("spoiler deveria ter voltado a falso")
	}
}

func TestCrewFiltersAgainstPostgres(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO movies (id, original_title) VALUES (1, 'Bacurau'), (2, 'Aquarius')`); err != nil {
		t.Fatalf("insert movies: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO people (id, name) VALUES (1, 'Kleber Mendonça Filho'), (2, 'Sônia Braga'), (3, 'Outra Pessoa')`); err != nil {
		t.Fatalf("insert people: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO credits (movie_id, person_id, role) VALUES
			(1, 1, 'director'), (2, 1, 'director'), (2, 2, 'actor')`); err != nil {
		t.Fatalf("insert credits: %v", err)
	}

	store := NewStore(pool)

	byDirector, err := store.List(ctx, "pt-BR", 1, Filter{Director: "kleber", Limit: 10})
	if err != nil {
		t.Fatalf("List por direção: %v", err)
	}
	if len(byDirector) != 2 {
		t.Fatalf("direção devolveu %d filmes, want 2", len(byDirector))
	}

	byActor, err := store.List(ctx, "pt-BR", 1, Filter{Actor: "SÔNIA", Limit: 10})
	if err != nil {
		t.Fatalf("List por elenco: %v", err)
	}
	if len(byActor) != 1 || byActor[0].Title != "Aquarius" {
		t.Fatalf("elenco = %+v, want Aquarius", byActor)
	}

	// ordenação por duração só existe agora na tela; o SQL já suportava
	shortest, err := store.List(ctx, "pt-BR", 1, Filter{Sort: "runtime", Limit: 10})
	if err != nil {
		t.Fatalf("List por duração: %v", err)
	}
	if len(shortest) != 2 {
		t.Fatalf("ordenação por duração devolveu %d filmes", len(shortest))
	}
}

func TestCreateIsIdempotentByTMDBID(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	store := NewStore(pool)
	in := MovieInput{Title: "Bacurau", Kind: "filmes", TMDBID: 446159, Year: 2019}

	first, err := store.Create(ctx, 1, in)
	if err != nil {
		t.Fatalf("primeiro Create: %v", err)
	}
	// Adicionar de novo pelo mesmo tmdb_id não pode estourar movies_tmdb_key
	// nem criar duplicata: é o que acontece ao clicar duas vezes na busca.
	second, err := store.Create(ctx, 1, in)
	if err != nil {
		t.Fatalf("segundo Create: %v", err)
	}
	if first != second {
		t.Fatalf("ids diferentes: %d e %d", first, second)
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM movies`).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("movies = %d, want 1", count)
	}
}

func TestMovieTagsAgainstPostgres(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	store := NewStore(pool)
	id, err := store.Create(ctx, 1, MovieInput{Title: "Bacurau", Kind: "filmes"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// tag nova, depois a mesma tag de novo (não pode duplicar)
	for i := 0; i < 2; i++ {
		if err := store.AddMovieTag(ctx, id, "sertão"); err != nil {
			t.Fatalf("AddMovieTag: %v", err)
		}
	}
	if err := store.AddMovieTag(ctx, id, "brasileiro"); err != nil {
		t.Fatalf("AddMovieTag: %v", err)
	}

	movie, err := store.Get(ctx, "pt-BR", 1, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(movie.Tags) != 2 || movie.Tags[0] != "brasileiro" || movie.Tags[1] != "sertão" {
		t.Fatalf("Tags = %v, want [brasileiro sertão] ordenado", movie.Tags)
	}

	all, err := store.AllTags(ctx)
	if err != nil {
		t.Fatalf("AllTags: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("AllTags = %v, want 2", all)
	}

	if err := store.RemoveMovieTag(ctx, id, "sertão"); err != nil {
		t.Fatalf("RemoveMovieTag: %v", err)
	}
	movie, err = store.Get(ctx, "pt-BR", 1, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(movie.Tags) != 1 || movie.Tags[0] != "brasileiro" {
		t.Fatalf("Tags após remover = %v", movie.Tags)
	}
	// a tag em si continua cadastrada para reuso
	if all, _ = store.AllTags(ctx); len(all) != 2 {
		t.Fatalf("RemoveMovieTag não deveria apagar a tag: %v", all)
	}
}

func TestCreateFromTMDBAutoTags(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	store := NewStore(pool)
	id, err := store.Create(ctx, 1, MovieInput{
		Title: "Bacurau", Kind: "filmes", TMDBID: 446159,
		Genres: []string{"Faroeste", "Ficção científica", " "},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// o gênero alimenta o filtro...
	byGenre, err := store.List(ctx, "pt-BR", 1, Filter{Genre: "ficção", Limit: 10})
	if err != nil {
		t.Fatalf("List por gênero: %v", err)
	}
	if len(byGenre) != 1 {
		t.Fatalf("filtro de gênero devolveu %d filmes, want 1 (antes nunca casava)", len(byGenre))
	}

	// ...e o mesmo dado vira tag
	movie, err := store.Get(ctx, "pt-BR", 1, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(movie.Tags) != 2 || movie.Tags[0] != "Faroeste" || movie.Tags[1] != "Ficção científica" {
		t.Fatalf("Tags = %v, want os 2 gêneros (espaço em branco descartado)", movie.Tags)
	}
}

func TestVaultTagsBecomeMovieTags(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	repo := vault.NewRepository(pool)
	userID, err := repo.EnsureUser(ctx, "tester")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	film := vault.Film{
		Path: "Filmes/Bacurau (2019).md", Title: "Bacurau", Year: 2019, Type: "filmes",
		Hash: "hash-1", Content: "---\n---\n",
		Tags: []string{"filme", "brasileiro"},
	}
	if _, err := repo.UpsertFromFilm(ctx, userID, film); err != nil {
		t.Fatalf("UpsertFromFilm: %v", err)
	}

	store := NewStore(pool)
	movies, err := store.List(ctx, "pt-BR", userID, Filter{Limit: 10})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(movies) != 1 {
		t.Fatalf("movies = %d", len(movies))
	}
	got := movies[0].Tags
	if len(got) != 2 || got[0] != "brasileiro" || got[1] != "filme" {
		t.Fatalf("tags do vault = %v, want [brasileiro filme]", got)
	}
}

func TestTagFilterAgainstPostgres(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	store := NewStore(pool)
	bacurau, err := store.Create(ctx, 1, MovieInput{Title: "Bacurau", Kind: "filmes"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	cdd, err := store.Create(ctx, 1, MovieInput{Title: "Cidade de Deus", Kind: "filmes"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	for _, tag := range []string{"brasileiro", "sertão"} {
		if err := store.AddMovieTag(ctx, bacurau, tag); err != nil {
			t.Fatalf("tag: %v", err)
		}
	}
	if err := store.AddMovieTag(ctx, cdd, "brasileiro"); err != nil {
		t.Fatalf("tag: %v", err)
	}

	// uma tag
	only, err := store.List(ctx, "pt-BR", 1, Filter{Tags: []string{"sertão"}, Limit: 10})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(only) != 1 || only[0].Title != "Bacurau" {
		t.Fatalf("filtro por 1 tag = %+v", only)
	}

	// duas tags = AND
	both, err := store.List(ctx, "pt-BR", 1, Filter{Tags: []string{"brasileiro", "sertão"}, Limit: 10})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(both) != 1 || both[0].Title != "Bacurau" {
		t.Fatalf("AND de duas tags = %+v", both)
	}

	// caixa e acento não importam
	if got, _ := store.List(ctx, "pt-BR", 1, Filter{Tags: []string{"SERTAO"}, Limit: 10}); len(got) != 1 {
		t.Fatalf("busca sem acento/caixa devolveu %d", len(got))
	}
}

func TestByTMDBIDAgainstPostgres(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	store := NewStore(pool)
	id, err := store.Create(ctx, 1, MovieInput{Title: "Bacurau", Kind: "filmes", TMDBID: 446159})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := store.ByTMDBID(ctx, "pt-BR", 1, 446159)
	if err != nil {
		t.Fatalf("ByTMDBID: %v", err)
	}
	if got.ID != id || got.Title != "Bacurau" {
		t.Fatalf("ByTMDBID = %+v", got)
	}

	if _, err := store.ByTMDBID(ctx, "pt-BR", 1, 999999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("esperava ErrNotFound, veio %v", err)
	}
}

func TestQueueKindAgainstPostgres(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	store := NewStore(pool)
	id, err := store.Create(ctx, 1, MovieInput{Title: "Bacurau", Kind: "filmes"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if kind, err := store.QueueKind(ctx, 1, id); err != nil || kind != "" {
		t.Fatalf("fora da fila = %q / %v, want vazio", kind, err)
	}
	if err := store.AddToQueue(ctx, 1, id, QueueBackup); err != nil {
		t.Fatalf("AddToQueue: %v", err)
	}
	if kind, _ := store.QueueKind(ctx, 1, id); kind != QueueBackup {
		t.Fatalf("kind = %q, want backup", kind)
	}
	if err := store.AddToQueue(ctx, 1, id, QueueCurrent); err != nil {
		t.Fatalf("AddToQueue: %v", err)
	}
	if kind, _ := store.QueueKind(ctx, 1, id); kind != QueueCurrent {
		t.Fatalf("kind = %q, want current após mover", kind)
	}
}

// Listagem padrão manda assistidos para o fim; sort explícito manda mais que
// isso. O sorteio do "me surpreenda" nunca sai do filtro ativo.
func TestDefaultOrderAndRandom(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'dono')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	store := NewStore(pool)
	cria := func(title, genre string) int64 {
		t.Helper()
		id, err := store.Create(ctx, 1, MovieInput{Title: title, Kind: "filmes", Genres: []string{genre}})
		if err != nil {
			t.Fatalf("Create(%s): %v", title, err)
		}
		return id
	}
	alpha := cria("Alpha", "Drama")
	cria("Beta", "Terror")
	cria("Gamma", "Drama")

	// Alpha é o mais antigo e já foi visto: vai para o fim mesmo assim.
	if err := store.SetUserState(ctx, 1, alpha, UserState{Status: "watched"}); err != nil {
		t.Fatalf("SetUserState: %v", err)
	}

	titles := func(f Filter) []string {
		t.Helper()
		movies, err := store.List(ctx, "pt-BR", 1, f)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		out := make([]string, 0, len(movies))
		for _, m := range movies {
			out = append(out, m.Title)
		}
		return out
	}

	if got := titles(Filter{}); len(got) != 3 || got[0] != "Gamma" || got[1] != "Beta" || got[2] != "Alpha" {
		t.Fatalf("ordem padrão = %v, want [Gamma Beta Alpha]", got)
	}
	if got := titles(Filter{Sort: "title"}); got[0] != "Alpha" || got[1] != "Beta" || got[2] != "Gamma" {
		t.Fatalf("sort=title = %v, want [Alpha Beta Gamma]", got)
	}

	// paginação mantém a mesma ordem entre páginas (sem repetir nem pular).
	if got := append(titles(Filter{Limit: 1}), titles(Filter{Limit: 1, Offset: 1})...); len(got) != 2 {
		t.Fatalf("paginação = %v", got)
	}

	// sorteio com filtro de gênero: só sai Drama e nunca o já assistido (Alpha).
	for i := 0; i < 10; i++ {
		m, err := store.Random(ctx, "pt-BR", 1, Filter{Genre: "Drama"})
		if err != nil {
			t.Fatalf("Random: %v", err)
		}
		if m.Title != "Gamma" {
			t.Fatalf("sorteio trouxe %q; Alpha (assistido) deveria ficar fora", m.Title)
		}
	}

	// sem filtro também: assistidos ficam fora do "me surpreenda".
	for i := 0; i < 20; i++ {
		m, err := store.Random(ctx, "pt-BR", 1, Filter{})
		if err != nil {
			t.Fatalf("Random: %v", err)
		}
		if m.Title == "Alpha" {
			t.Fatal("sorteio sem filtro trouxe um filme já assistido")
		}
	}

	// sorteio com filtro de status também respeita.
	m, err := store.Random(ctx, "pt-BR", 1, Filter{Status: "watched"})
	if err != nil {
		t.Fatalf("Random(status): %v", err)
	}
	if m.Title != "Alpha" {
		t.Fatalf("sorteio de assistidos = %q, want Alpha", m.Title)
	}

	// biblioteca vazia devolve ErrNotFound.
	if _, err := store.Random(ctx, "pt-BR", 1, Filter{Genre: "Musical"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Random vazio = %v, want ErrNotFound", err)
	}
}

// Gêneros e tags vêm do cache de autocomplete, mas criar/editar filme ou mexer
// em tag precisa invalidar na hora — senão o datalist fica velho por 60s.
func TestLookupCacheInvalidatedOnWrite(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'dono')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	store := NewStore(pool)
	has := func(list []string, want string) bool {
		for _, v := range list {
			if v == want {
				return true
			}
		}
		return false
	}

	id, err := store.Create(ctx, 1, MovieInput{Title: "Bacurau", Kind: "filmes", Genres: []string{"Drama"}})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	genres, err := store.Genres(ctx)
	if err != nil {
		t.Fatalf("Genres: %v", err)
	}
	tags, err := store.AllTags(ctx)
	if err != nil {
		t.Fatalf("AllTags: %v", err)
	}
	if !has(genres, "Drama") || !has(tags, "Drama") {
		t.Fatalf("gêneros/tags após Create = %v / %v", genres, tags)
	}

	// segundo filme com gênero novo: a lista em cache precisa abrir
	if _, err := store.Create(ctx, 1, MovieInput{Title: "Aquarius", Kind: "filmes", Genres: []string{"Suspense"}}); err != nil {
		t.Fatalf("Create 2: %v", err)
	}
	genres, _ = store.Genres(ctx)
	if !has(genres, "Suspense") {
		t.Fatalf("gênero novo não apareceu (cache velho): %v", genres)
	}

	// tag manual e remoção também invalidam
	if err := store.AddMovieTag(ctx, id, "noir"); err != nil {
		t.Fatalf("AddMovieTag: %v", err)
	}
	tags, _ = store.AllTags(ctx)
	if !has(tags, "noir") {
		t.Fatalf("tag nova não apareceu (cache velho): %v", tags)
	}

	// editar o filme adiciona gênero
	if err := store.Update(ctx, id, MovieInput{Title: "Bacurau", Kind: "filmes"}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	genres, _ = store.Genres(ctx)
	if len(genres) == 0 {
		t.Fatalf("gêneros sumiram após Update: %v", genres)
	}
}

// A ordenação alfabética ignora acento: "Árvore" fica junto de "Abacaxi",
// não depois de "Zebra" (o banco em collation C ordena por byte).
func TestTitleSortIgnoresAccents(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	for i, title := range []string{"Zebra", "Árvore", "Abacaxi"} {
		id := int64(i + 1)
		if _, err := pool.Exec(ctx, `INSERT INTO movies (id, original_title) VALUES ($1, $2)`, id, title); err != nil {
			t.Fatalf("insert movie %q: %v", title, err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO movie_titles (movie_id, locale, title) VALUES ($1, 'pt-BR', $2)`, id, title); err != nil {
			t.Fatalf("insert title %q: %v", title, err)
		}
	}

	store := NewStore(pool)
	movies, err := store.List(ctx, "pt-BR", 1, Filter{Sort: "title", Limit: 10})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	got := make([]string, len(movies))
	for i, m := range movies {
		got[i] = m.Title
	}
	want := []string{"Abacaxi", "Árvore", "Zebra"}
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Fatalf("ordem = %v, want %v", got, want)
		}
	}
}

// Ressync não apaga o que existe: campos vazios do TMDB preservam o valor
// antigo, e nota/resenha do usuário continuam na ficha.
func TestApplyTMDBPreservesExistingData(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'tester')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	store := NewStore(pool)
	id, err := store.Create(ctx, 1, MovieInput{
		Title: "Antigo", OriginalTitle: "Old", Year: 1999, Runtime: 100,
		Overview: "Sinopse antiga", Poster: "https://image.tmdb.org/t/p/w500/old.jpg", Kind: "filmes",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := store.SetUserState(ctx, 1, id, UserState{Status: "watched", Rating: 9, Review: "minha resenha"}); err != nil {
		t.Fatalf("SetUserState: %v", err)
	}
	if err := store.AddMovieTag(ctx, id, "minha-tag"); err != nil {
		t.Fatalf("AddMovieTag: %v", err)
	}

	if err := store.ApplyTMDB(ctx, id, MovieInput{
		Title: "Novo", OriginalTitle: "New", Year: 2001, Runtime: 120, TMDBID: 42,
		Genres: []string{"Drama", "Faroeste"},
	}); err != nil {
		t.Fatalf("ApplyTMDB: %v", err)
	}

	got, err := store.Get(ctx, "pt-BR", 1, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Title != "Novo" || got.Year != 2001 || got.Runtime != 120 || got.TMDBID != 42 {
		t.Fatalf("ficha = %+v", got)
	}
	if got.Overview != "Sinopse antiga" || got.Poster == "" {
		t.Fatalf("campos vazios do TMDB deveriam preservar o antigo: %+v", got)
	}
	if got.Rating != 9 || got.Review != "minha resenha" || got.Status != "watched" {
		t.Fatalf("estado do usuário foi perdido: %+v", got)
	}
	wantTags := map[string]bool{"minha-tag": true, "Drama": true, "Faroeste": true}
	for _, tag := range got.Tags {
		delete(wantTags, tag)
	}
	if len(wantTags) > 0 {
		t.Fatalf("tags após ressync = %v; faltaram %v (a tag do usuário não pode sumir)", got.Tags, wantTags)
	}
}
