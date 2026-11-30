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

func TestSeriesAgainstPostgres(t *testing.T) {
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
	in := SeriesInput{
		TMDBID: 1399, Title: "A Casa do Dragão", FirstAirDate: "2022-08-21",
		Overview: "Targaryen.", Genres: []string{"Drama"},
		Seasons: []Season{
			{Number: 1, Name: "Temporada 1", AirDate: "2022-08-21", EpisodeCount: 2, Episodes: []Episode{
				{Season: 1, Number: 1, Name: "Herdeiros", AirDate: "2022-08-21", Runtime: 66},
				{Season: 1, Number: 2, Name: "A Princesa", AirDate: "2022-08-28", Runtime: 59},
			}},
			{Number: 2, Name: "Temporada 2", AirDate: "2024-06-16", EpisodeCount: 1, Episodes: []Episode{
				{Season: 2, Number: 1, Name: "Um Filho pelo Outro", AirDate: "2024-06-16", Runtime: 63},
			}},
		},
	}

	id, err := store.CreateSeries(ctx, 1, in)
	if err != nil {
		t.Fatalf("CreateSeries: %v", err)
	}

	// aparece na biblioteca como série
	movie, err := store.Get(ctx, "pt-BR", 1, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if movie.MediaType != MediaSeries || movie.Title != "A Casa do Dragão" {
		t.Fatalf("Get = %+v", movie)
	}
	if len(movie.Tags) != 1 || movie.Tags[0] != "Drama" {
		t.Fatalf("gênero deveria virar tag: %v", movie.Tags)
	}

	// temporadas e episódios, em ordem
	seasons, err := store.Seasons(ctx, 1, id)
	if err != nil {
		t.Fatalf("Seasons: %v", err)
	}
	if len(seasons) != 2 || seasons[0].Number != 1 || len(seasons[0].Episodes) != 2 {
		t.Fatalf("seasons = %+v", seasons)
	}
	if seasons[1].Episodes[0].Name != "Um Filho pelo Outro" {
		t.Fatalf("temporada 2 = %+v", seasons[1])
	}

	// marcar um episódio como visto não afeta os outros
	if _, err := pool.Exec(ctx, `
INSERT INTO user_episodes (user_id, series_id, season, number, watched_at)
VALUES (1, $1, 1, 1, now())`, id); err != nil {
		t.Fatalf("marcar episódio: %v", err)
	}
	seasons, err = store.Seasons(ctx, 1, id)
	if err != nil {
		t.Fatalf("Seasons: %v", err)
	}
	if !seasons[0].Episodes[0].Watched {
		t.Fatalf("episódio 1 deveria estar visto")
	}
	if seasons[0].Episodes[1].Watched {
		t.Fatalf("episódio 2 não deveria estar visto")
	}

	// readicionar a mesma série atualiza episódios em vez de duplicar
	in.Seasons = in.Seasons[:1]
	in.Seasons[0].Episodes = in.Seasons[0].Episodes[:1]
	again, err := store.CreateSeries(ctx, 1, in)
	if err != nil {
		t.Fatalf("CreateSeries de novo: %v", err)
	}
	if again != id {
		t.Fatalf("deveria reaproveitar a obra: %d != %d", again, id)
	}
	seasons, _ = store.Seasons(ctx, 1, id)
	if len(seasons) != 1 || len(seasons[0].Episodes) != 1 {
		t.Fatalf("episódios deveriam ter sido regravados: %+v", seasons)
	}
}

func TestSetEpisodeWatchedAgainstPostgres(t *testing.T) {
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
	id, err := store.CreateSeries(ctx, 1, SeriesInput{
		TMDBID: 1, Title: "Série", Seasons: []Season{
			{Number: 1, EpisodeCount: 2, Episodes: []Episode{
				{Season: 1, Number: 1, Name: "Um"}, {Season: 1, Number: 2, Name: "Dois"},
			}},
		},
	})
	if err != nil {
		t.Fatalf("CreateSeries: %v", err)
	}

	// marcar, remarcar (idempotente) e desmarcar
	for i := 0; i < 2; i++ {
		if err := store.SetEpisodeWatched(ctx, 1, id, 1, 1, true); err != nil {
			t.Fatalf("marcar: %v", err)
		}
	}
	seasons, err := store.Seasons(ctx, 1, id)
	if err != nil {
		t.Fatalf("Seasons: %v", err)
	}
	if !seasons[0].Episodes[0].Watched || seasons[0].Episodes[1].Watched {
		t.Fatalf("estado dos episódios = %+v", seasons[0].Episodes)
	}

	// outro usuário não herda a marcação
	if err := store.SetEpisodeWatched(ctx, 1, id, 1, 2, true); err != nil {
		t.Fatalf("marcar 2: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (2, 'outro')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	other, _ := store.Seasons(ctx, 2, id)
	for _, se := range other {
		for _, ep := range se.Episodes {
			if ep.Watched {
				t.Fatalf("marcação vazou para outro usuário")
			}
		}
	}

	if err := store.SetEpisodeWatched(ctx, 1, id, 1, 1, false); err != nil {
		t.Fatalf("desmarcar: %v", err)
	}
	seasons, _ = store.Seasons(ctx, 1, id)
	if seasons[0].Episodes[0].Watched {
		t.Fatalf("episódio 1 deveria estar desmarcado")
	}
	if !seasons[0].Episodes[1].Watched {
		t.Fatalf("episódio 2 deveria continuar marcado")
	}
}

func TestEpisodeNotesAgainstPostgres(t *testing.T) {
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
	id, err := store.CreateSeries(ctx, 1, SeriesInput{
		TMDBID: 1, Title: "Série", Seasons: []Season{
			{Number: 1, EpisodeCount: 1, Episodes: []Episode{{Season: 1, Number: 1, Name: "Piloto"}}},
		},
	})
	if err != nil {
		t.Fatalf("CreateSeries: %v", err)
	}

	// nota e resenha sem ter assistido
	if err := store.SaveEpisodeState(ctx, 1, id, 1, 1, 8, "Bom piloto", true); err != nil {
		t.Fatalf("SaveEpisodeState: %v", err)
	}
	ep, err := store.Episode(ctx, 1, id, 1, 1)
	if err != nil {
		t.Fatalf("Episode: %v", err)
	}
	if ep.Rating != 8 || ep.Review != "Bom piloto" || !ep.Spoiler {
		t.Fatalf("estado = %+v", ep)
	}
	if ep.Watched {
		t.Fatalf("salvar nota não pode marcar como visto")
	}

	// marcar como visto preserva a nota
	if err := store.SetEpisodeWatched(ctx, 1, id, 1, 1, true); err != nil {
		t.Fatalf("SetEpisodeWatched: %v", err)
	}
	ep, _ = store.Episode(ctx, 1, id, 1, 1)
	if !ep.Watched || ep.Rating != 8 || ep.Review != "Bom piloto" {
		t.Fatalf("marcar visto apagou a nota: %+v", ep)
	}

	// desmarcar também preserva
	if err := store.SetEpisodeWatched(ctx, 1, id, 1, 1, false); err != nil {
		t.Fatalf("SetEpisodeWatched: %v", err)
	}
	ep, _ = store.Episode(ctx, 1, id, 1, 1)
	if ep.Watched || ep.Rating != 8 {
		t.Fatalf("desmarcar apagou a nota: %+v", ep)
	}

	// nota fora do intervalo é recusada
	if err := store.SaveEpisodeState(ctx, 1, id, 1, 1, 11, "", false); !errors.Is(err, ErrInvalidRating) {
		t.Fatalf("esperava ErrInvalidRating, veio %v", err)
	}

	// e a série lista a nota do episódio
	seasons, _ := store.Seasons(ctx, 1, id)
	if seasons[0].Episodes[0].Rating != 8 {
		t.Fatalf("nota não aparece na listagem de temporadas")
	}
}

func TestContinueWatchingAgainstPostgres(t *testing.T) {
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
	mk := func(tmdb int64, title string, eps ...Episode) int64 {
		id, err := store.CreateSeries(ctx, 1, SeriesInput{TMDBID: tmdb, Title: title, Seasons: []Season{
			{Number: 1, EpisodeCount: len(eps), Episodes: eps},
		}})
		if err != nil {
			t.Fatalf("CreateSeries: %v", err)
		}
		return id
	}

	// A: 3 episódios, nenhum visto → não aparece
	naoComecada := mk(1, "Não comecei",
		Episode{Season: 1, Number: 1, Name: "a"}, Episode{Season: 1, Number: 2, Name: "b"}, Episode{Season: 1, Number: 3, Name: "c"})

	// B: 3 episódios, 1 visto → aparece no episódio 2
	emAndamento := mk(2, "Em andamento",
		Episode{Season: 1, Number: 1, Name: "a"}, Episode{Season: 1, Number: 2, Name: "b"}, Episode{Season: 1, Number: 3, Name: "c"})

	// C: 2 episódios, todos vistos → não aparece
	terminada := mk(3, "Terminada",
		Episode{Season: 1, Number: 1, Name: "a"}, Episode{Season: 1, Number: 2, Name: "b"})

	if err := store.SetEpisodeWatched(ctx, 1, emAndamento, 1, 1, true); err != nil {
		t.Fatalf("marcar: %v", err)
	}
	for _, n := range []int{1, 2} {
		if err := store.SetEpisodeWatched(ctx, 1, terminada, 1, n, true); err != nil {
			t.Fatalf("marcar: %v", err)
		}
	}

	items, err := store.ContinueWatching(ctx, 1, 6)
	if err != nil {
		t.Fatalf("ContinueWatching: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("esperava só a série em andamento, veio %+v (não iniciada=%d, terminada=%d)", items, naoComecada, terminada)
	}
	it := items[0]
	if it.MovieID != emAndamento || it.Season != 1 || it.Number != 2 || it.EpisodeName != "b" {
		t.Fatalf("próximo episódio errado: %+v", it)
	}
	if it.Watched != 1 || it.Total != 3 {
		t.Fatalf("progresso = %d/%d", it.Watched, it.Total)
	}

	// Abandonar tira da lista "continuar assistindo" e da lista "assistindo";
	// a obra passa a aparecer no filtro "abandonado".
	if err := store.SetUserState(ctx, 1, emAndamento, UserState{Status: "dropped"}); err != nil {
		t.Fatalf("SetUserState dropped: %v", err)
	}
	items, err = store.ContinueWatching(ctx, 1, 6)
	if err != nil {
		t.Fatalf("ContinueWatching: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("série abandonada não deveria continuar assistindo: %+v", items)
	}
	dropped, err := store.List(ctx, "pt-BR", 1, Filter{Status: "dropped", Limit: 10})
	if err != nil {
		t.Fatalf("List dropped: %v", err)
	}
	if len(dropped) != 1 || dropped[0].ID != emAndamento || dropped[0].Status != "dropped" {
		t.Fatalf("filtro abandonado = %+v", dropped)
	}
	watching, err := store.List(ctx, "pt-BR", 1, Filter{Status: "watching", Limit: 10})
	if err != nil {
		t.Fatalf("List watching: %v", err)
	}
	if len(watching) != 0 {
		t.Fatalf("série abandonada não deveria aparecer em assistindo: %+v", watching)
	}

	// Voltar para "assistindo" devolve à fila de continuar.
	if err := store.SetUserState(ctx, 1, emAndamento, UserState{Status: "watching"}); err != nil {
		t.Fatalf("SetUserState watching: %v", err)
	}
	items, err = store.ContinueWatching(ctx, 1, 6)
	if err != nil {
		t.Fatalf("ContinueWatching: %v", err)
	}
	if len(items) != 1 || items[0].MovieID != emAndamento {
		t.Fatalf("série assistindo deveria voltar: %+v", items)
	}
}

func TestSetSeasonWatchedAgainstPostgres(t *testing.T) {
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
	id, err := store.CreateSeries(ctx, 1, SeriesInput{
		TMDBID: 1, Title: "Série", Seasons: []Season{
			{Number: 1, EpisodeCount: 2, Episodes: []Episode{
				{Season: 1, Number: 1, Name: "Um"}, {Season: 1, Number: 2, Name: "Dois"},
			}},
			{Number: 2, EpisodeCount: 1, Episodes: []Episode{{Season: 2, Number: 1, Name: "Três"}}},
		},
	})
	if err != nil {
		t.Fatalf("CreateSeries: %v", err)
	}

	// escreve nota no episódio 1 para provar que a temporada não apaga
	if err := store.SaveEpisodeState(ctx, 1, id, 1, 1, 9, "ótimo", false); err != nil {
		t.Fatalf("SaveEpisodeState: %v", err)
	}

	// marca a temporada 1 inteira, sem tocar na 2
	if err := store.SetSeasonWatched(ctx, 1, id, 1, true); err != nil {
		t.Fatalf("SetSeasonWatched: %v", err)
	}
	seasons, _ := store.Seasons(ctx, 1, id)
	for _, ep := range seasons[0].Episodes {
		if !ep.Watched {
			t.Fatalf("episódio %d deveria estar visto", ep.Number)
		}
	}
	if seasons[1].Episodes[0].Watched {
		t.Fatalf("temporada 2 não deveria ter sido tocada")
	}

	// desmarca a temporada 1, preservando a nota do episódio 1
	if err := store.SetSeasonWatched(ctx, 1, id, 1, false); err != nil {
		t.Fatalf("SetSeasonWatched: %v", err)
	}
	seasons, _ = store.Seasons(ctx, 1, id)
	for _, ep := range seasons[0].Episodes {
		if ep.Watched {
			t.Fatalf("episódio %d deveria estar desmarcado", ep.Number)
		}
	}
	ep, err := store.Episode(ctx, 1, id, 1, 1)
	if err != nil {
		t.Fatalf("Episode: %v", err)
	}
	if ep.Rating != 9 || ep.Review != "ótimo" {
		t.Fatalf("desmarcar temporada apagou a nota: %+v", ep)
	}
}

// Série com episódio assistido entra em assistindo/assistidos sozinha, e
// dropped explícito nunca é sobrescrito pelo estado derivado.
func TestSeriesStatusDerivedFromEpisodes(t *testing.T) {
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
	id, err := store.CreateSeries(ctx, 1, SeriesInput{
		TMDBID: 99, Title: "Série Derivada",
		Seasons: []Season{{Number: 1, EpisodeCount: 2, Episodes: []Episode{
			{Season: 1, Number: 1, Name: "Um"},
			{Season: 1, Number: 2, Name: "Dois"},
		}}},
	})
	if err != nil {
		t.Fatalf("CreateSeries: %v", err)
	}

	status := func() string {
		t.Helper()
		m, err := store.Get(ctx, "pt-BR", 1, id)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		return m.Status
	}
	listed := func(status string) bool {
		t.Helper()
		movies, err := store.List(ctx, "pt-BR", 1, Filter{Status: status})
		if err != nil {
			t.Fatalf("List(%s): %v", status, err)
		}
		for _, m := range movies {
			if m.ID == id {
				return true
			}
		}
		return false
	}

	if got := status(); got != "planned" {
		t.Fatalf("série nova = %q, want planned", got)
	}

	// primeiro episódio assistido: assistindo, sem mexer no status da obra.
	if err := store.SetEpisodeWatched(ctx, 1, id, 1, 1, true); err != nil {
		t.Fatalf("marcar: %v", err)
	}
	if got := status(); got != "watching" {
		t.Fatalf("com 1 de 2 episódios = %q, want watching", got)
	}
	if !listed("watching") {
		t.Fatalf("série deveria aparecer no filtro assistindo")
	}
	if listed("watched") {
		t.Fatalf("série incompleta não pode aparecer em assistidos")
	}

	// todos assistidos: assistida.
	if err := store.SetEpisodeWatched(ctx, 1, id, 1, 2, true); err != nil {
		t.Fatalf("marcar 2: %v", err)
	}
	if got := status(); got != "watched" {
		t.Fatalf("com todos os episódios = %q, want watched", got)
	}
	if !listed("watched") {
		t.Fatalf("série completa deveria aparecer em assistidos")
	}

	// desmarcar tudo devolve para planejado.
	if err := store.SetEpisodeWatched(ctx, 1, id, 1, 1, false); err != nil {
		t.Fatalf("desmarcar: %v", err)
	}
	if err := store.SetEpisodeWatched(ctx, 1, id, 1, 2, false); err != nil {
		t.Fatalf("desmarcar 2: %v", err)
	}
	if got := status(); got != "planned" {
		t.Fatalf("sem episódios assistidos = %q, want planned", got)
	}

	// dropped explícito vence o derivado, mesmo com episódio assistido.
	if err := store.SetUserState(ctx, 1, id, UserState{Status: "dropped"}); err != nil {
		t.Fatalf("dropped: %v", err)
	}
	if err := store.SetEpisodeWatched(ctx, 1, id, 1, 1, true); err != nil {
		t.Fatalf("marcar: %v", err)
	}
	if got := status(); got != "dropped" {
		t.Fatalf("abandonada com episódio assistido = %q, want dropped", got)
	}
	if !listed("dropped") {
		t.Fatalf("série abandonada deveria aparecer no filtro abandonadas")
	}

	// e desmarcar de novo não a transforma em assistida sozinha.
	if err := store.SetEpisodeWatched(ctx, 1, id, 1, 1, false); err != nil {
		t.Fatalf("desmarcar: %v", err)
	}
	if got := status(); got != "dropped" {
		t.Fatalf("abandonada sem episódios = %q, want dropped", got)
	}
}
