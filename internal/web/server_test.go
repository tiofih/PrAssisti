package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/tiofih/PrAssisti/internal/auth"
	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/i18n"
	"github.com/tiofih/PrAssisti/internal/tmdb"
)

type fakeCatalog struct {
	movies         []catalog.Movie
	err            error
	created        catalog.MovieInput
	deleted        int64
	state          catalog.UserState
	current        []catalog.QueueItem
	backup         []catalog.QueueItem
	queued         int64
	queueKind      string
	inQueue        string
	lists          []catalog.List
	list           *catalog.List
	createdList    string
	createdSeries  catalog.SeriesInput
	episodeKey     string
	episode        *catalog.Episode
	continueItems  []catalog.ContinueItem
	seasonToggled  int
	seasonWatched  bool
	savedRating    int
	savedReview    string
	savedSpoiler   bool
	episodeWatched bool
	seasons        []catalog.Season
	removed        int64
	removedKind    string
	removedPos     int
	restored       int64
	restoredKind   string
	restoredPos    int
	order          []int64
	orderKind      string
	tagAdded       string
	tagRemoved     string
	tags           []string
	movedDir       int
	statData       catalog.Stats
	genres         []string
	lastFilter     catalog.Filter
	existing       *catalog.Movie
	applied        catalog.MovieInput
	appliedID      int64
}

func (f *fakeCatalog) List(_ context.Context, _ string, _ int64, filter catalog.Filter) ([]catalog.Movie, error) {
	f.lastFilter = filter
	if filter.Limit > 0 && len(f.movies) > filter.Limit {
		return f.movies[:filter.Limit], f.err
	}
	return f.movies, f.err
}

func (f *fakeCatalog) Random(_ context.Context, _ string, _ int64, filter catalog.Filter) (catalog.Movie, error) {
	f.lastFilter = filter
	if len(f.movies) == 0 {
		return catalog.Movie{}, catalog.ErrNotFound
	}
	return f.movies[0], f.err
}

func (f *fakeCatalog) Genres(context.Context) ([]string, error) {
	return f.genres, nil
}

func (f *fakeCatalog) CreateList(_ context.Context, _ int64, name string) (int64, error) {
	f.createdList = name
	return 1, f.err
}

func (f *fakeCatalog) Lists(context.Context, int64) ([]catalog.List, error) {
	return f.lists, f.err
}

func (f *fakeCatalog) GetList(context.Context, string, int64, int64) (catalog.List, error) {
	if f.list == nil {
		return catalog.List{}, catalog.ErrListNotFound
	}
	return *f.list, f.err
}

func (f *fakeCatalog) RenameList(context.Context, int64, int64, string) error { return f.err }
func (f *fakeCatalog) DeleteList(context.Context, int64, int64) error         { return f.err }
func (f *fakeCatalog) CreateSeries(_ context.Context, _ int64, in catalog.SeriesInput) (int64, error) {
	f.createdSeries = in
	return 42, f.err
}

func (f *fakeCatalog) Seasons(context.Context, int64, int64) ([]catalog.Season, error) {
	return f.seasons, f.err
}

func (f *fakeCatalog) ContinueWatching(context.Context, int64, int) ([]catalog.ContinueItem, error) {
	return f.continueItems, f.err
}

func (f *fakeCatalog) SetSeasonWatched(_ context.Context, _ int64, _ int64, season int, watched bool) error {
	f.seasonToggled = season
	f.seasonWatched = watched
	return f.err
}

func (f *fakeCatalog) Episode(context.Context, int64, int64, int, int) (catalog.Episode, error) {
	if f.episode == nil {
		return catalog.Episode{}, catalog.ErrNotFound
	}
	return *f.episode, f.err
}

func (f *fakeCatalog) SaveEpisodeState(_ context.Context, _ int64, _ int64, season, number, rating int, review string, spoiler bool) error {
	f.savedRating = rating
	f.savedReview = review
	f.savedSpoiler = spoiler
	return f.err
}

func (f *fakeCatalog) SetEpisodeWatched(_ context.Context, _ int64, _ int64, season, number int, watched bool) error {
	f.episodeKey = fmt.Sprintf("%d-%d", season, number)
	f.episodeWatched = watched
	return f.err
}

func (f *fakeCatalog) AddToList(context.Context, int64, int64, int64) error { return f.err }
func (f *fakeCatalog) RemoveFromList(context.Context, int64, int64, int64) error {
	return f.err
}

func (f *fakeCatalog) QueueKind(context.Context, int64, int64) (string, error) {
	return f.inQueue, f.err
}

func (f *fakeCatalog) ByTMDBID(context.Context, string, int64, int64) (catalog.Movie, error) {
	if f.existing != nil {
		return *f.existing, nil
	}
	return catalog.Movie{}, catalog.ErrNotFound
}

func (f *fakeCatalog) Get(context.Context, string, int64, int64) (catalog.Movie, error) {
	if f.err != nil {
		return catalog.Movie{}, f.err
	}
	if len(f.movies) == 0 {
		return catalog.Movie{}, catalog.ErrNotFound
	}
	return f.movies[0], nil
}

func (f *fakeCatalog) Create(_ context.Context, _ int64, in catalog.MovieInput) (int64, error) {
	f.created = in
	return 42, f.err
}

func (f *fakeCatalog) Update(context.Context, int64, catalog.MovieInput) error { return f.err }

func (f *fakeCatalog) ApplyTMDB(_ context.Context, id int64, in catalog.MovieInput) error {
	f.applied = in
	f.appliedID = id
	return f.err
}

func (f *fakeCatalog) Delete(_ context.Context, id int64) error {
	f.deleted = id
	return f.err
}

func (f *fakeCatalog) SetUserState(_ context.Context, _, _ int64, st catalog.UserState) error {
	f.state = st
	return f.err
}

func (f *fakeCatalog) ListQueue(context.Context, int64) ([]catalog.QueueItem, []catalog.QueueItem, error) {
	return f.current, f.backup, f.err
}

func (f *fakeCatalog) AddToQueue(_ context.Context, _, movieID int64, kind string) error {
	f.queued, f.queueKind = movieID, kind
	return f.err
}

func (f *fakeCatalog) RemoveFromQueue(_ context.Context, _, movieID int64) (string, int, error) {
	f.removed = movieID
	return f.removedKind, f.removedPos, f.err
}

func (f *fakeCatalog) AddToQueueAt(_ context.Context, _, movieID int64, kind string, pos int) error {
	f.restored = movieID
	f.restoredKind = kind
	f.restoredPos = pos
	return f.err
}

func (f *fakeCatalog) AddMovieTag(_ context.Context, _ int64, name string) error {
	f.tagAdded = name
	return f.err
}

func (f *fakeCatalog) RemoveMovieTag(_ context.Context, _ int64, name string) error {
	f.tagRemoved = name
	return f.err
}

func (f *fakeCatalog) AllTags(context.Context) ([]string, error) {
	return f.tags, f.err
}

func (f *fakeCatalog) SetQueueOrder(_ context.Context, _ int64, kind string, ids []int64) error {
	f.orderKind = kind
	f.order = ids
	return f.err
}

func (f *fakeCatalog) MoveQueueItem(_ context.Context, _, _ int64, dir int) error {
	f.movedDir = dir
	return f.err
}

func (f *fakeCatalog) Stats(context.Context, int64) (catalog.Stats, error) {
	return f.statData, f.err
}

type fakeSettings struct{ values map[string]string }

func (f fakeSettings) Get(_ context.Context, key string) (string, error) {
	if f.values == nil {
		return "", nil
	}
	return f.values[key], nil
}

func (f fakeSettings) Set(_ context.Context, key, value string) error {
	if f.values != nil {
		f.values[key] = value
	}
	return nil
}

type fakeSearch struct {
	results  []tmdb.Movie
	movie    tmdb.Movie
	shows    []tmdb.TVShow
	show     tmdb.TVShow
	episodes map[int][]tmdb.Episode
	err      error
}

func (f fakeSearch) Search(context.Context, string, int) ([]tmdb.Movie, error) {
	return f.results, f.err
}

func (f fakeSearch) Get(context.Context, int64) (tmdb.Movie, error) {
	return f.movie, f.err
}

func (f fakeSearch) SearchTV(context.Context, string) ([]tmdb.TVShow, error) {
	return f.shows, f.err
}

func (f fakeSearch) GetTV(context.Context, int64) (tmdb.TVShow, error) {
	return f.show, f.err
}

func (f fakeSearch) GetSeason(_ context.Context, _ int64, season int) ([]tmdb.Episode, error) {
	return f.episodes[season], f.err
}

func newServer(t *testing.T, cat Catalog) *Server {
	t.Helper()
	return newServerWithSettings(t, cat, nil, fakeSettings{})
}

func newServerWithSettings(t *testing.T, cat Catalog, search Searcher, settings SettingsStore) *Server {
	t.Helper()
	bundle, err := i18n.New("pt-BR")
	if err != nil {
		t.Fatalf("i18n.New() error = %v", err)
	}
	srv, err := New(cat, search, settings, bundle, "pt-BR", 1, "", nil, false)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return srv
}

func TestMoviesRandomRedirectsToMovie(t *testing.T) {
	cat := &fakeCatalog{movies: []catalog.Movie{{ID: 7, Title: "Bacurau"}}}
	srv := newServer(t, cat)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/random?genre=Drama", nil))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/movies/7" {
		t.Fatalf("Location = %q, want /movies/7", loc)
	}
	if cat.lastFilter.Genre != "Drama" {
		t.Fatalf("sorteio deveria levar o filtro ativo, veio %+v", cat.lastFilter)
	}
}

func TestMoviesRandomEmptyLibraryReturnsToList(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/random", nil))

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/movies" {
		t.Fatalf("status/Location = %d %q, want 303 /movies", rec.Code, rec.Header().Get("Location"))
	}
}

func TestMoviesHasRandomButtonWithActiveFilter(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?genre=Drama", nil))

	body := rec.Body.String()
	if !strings.Contains(body, `href="/movies/random?genre=Drama"`) {
		t.Fatalf("botão de aleatório deveria preservar o filtro:\n%s", body)
	}
	if !strings.Contains(body, "Me surpreenda") {
		t.Fatalf("botão de aleatório sem rótulo i18n:\n%s", body)
	}
}

func TestRenderFailureIsClean500(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}}})
	// Template que escreve parte do HTML e explode no meio: o buffer precisa
	// segurar o parcial e o cliente ver um 500 limpo.
	srv.tpl = template.Must(template.New("bad").Parse(
		`{{define "movies"}}<h1>parcial</h1>{{.NaoExiste.Deep}}{{end}}`))

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if body := rec.Body.String(); strings.Contains(body, "parcial") {
		t.Fatalf("resposta vazou o HTML parcial:\n%s", body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("Content-Type = %q, want text/plain", ct)
	}
}

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}}})

	for _, path := range []string{"/movies", "/static/app.css", "/login"} {
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		h := rec.Header()
		if h.Get("Content-Security-Policy") == "" {
			t.Fatalf("%s sem Content-Security-Policy", path)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s sem nosniff", path)
		}
		if h.Get("Referrer-Policy") != "same-origin" {
			t.Fatalf("%s sem Referrer-Policy", path)
		}
		if h.Get("X-Frame-Options") != "DENY" {
			t.Fatalf("%s sem X-Frame-Options", path)
		}
	}
}

// A CSP não permite script inline: as páginas precisam referenciar arquivos.
func TestPagesUseOnlyExternalScripts(t *testing.T) {
	srv := newServer(t, &fakeCatalog{
		movies:  []catalog.Movie{{ID: 1, Title: "Bacurau", MediaType: catalog.MediaSeries}},
		seasons: []catalog.Season{{Number: 1, EpisodeCount: 1, Episodes: []catalog.Episode{{Season: 1, Number: 1, Name: "Um"}}}},
	})

	for _, path := range []string{"/movies", "/queue", "/lists", "/movies/1"} {
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		body := rec.Body.String()
		if strings.Contains(body, "<script>") {
			t.Fatalf("%s tem <script> inline (bloqueado pela CSP)", path)
		}
		if !strings.Contains(body, `<script src="/static/`) {
			t.Fatalf("%s não referencia os scripts externos", path)
		}
	}
}

func TestMoviesRendersCatalog(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{
		{ID: 1, Title: "Cidade de Deus", Year: 2002, Runtime: 130},
	}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?genre=Drama", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Cidade de Deus") || !strings.Contains(body, "2002") {
		t.Fatalf("body inesperado:\n%s", body)
	}
}

func TestMovieLocaleEnglish(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau", Year: 2019}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1?lang=en", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "PrAssisti") {
		t.Fatalf("esperava tradução en:\n%s", rec.Body.String())
	}
}

func TestMovieNotFound(t *testing.T) {
	srv := newServer(t, &fakeCatalog{err: catalog.ErrNotFound})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/99", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestNewMovieForm(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/new", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Novo filme") {
		t.Fatalf("status=%d body:\n%s", rec.Code, rec.Body.String())
	}
}

func TestCreateMovie(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	form := url.Values{"title": {"Bacurau"}, "year": {"2019"}, "runtime": {"132"}}
	req := httptest.NewRequest(http.MethodPost, "/movies", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, body:\n%s", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); loc != "/movies/42" {
		t.Fatalf("location = %q", loc)
	}
	if fake.created.Title != "Bacurau" || fake.created.Year != 2019 || fake.created.Runtime != 132 {
		t.Fatalf("input = %+v", fake.created)
	}
}

func TestDeleteMovie(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/movies/7/delete", nil))
	if rec.Code != http.StatusSeeOther || fake.deleted != 7 {
		t.Fatalf("status=%d deleted=%d", rec.Code, fake.deleted)
	}
}

func TestUpdateState(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	form := url.Values{"status": {"watched"}, "rating": {"9"}, "review": {"ótimo"}, "spoiler": {"on"}}
	req := httptest.NewRequest(http.MethodPost, "/movies/3/state", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/movies?flash=saved" {
		t.Fatalf("Location = %q, want /movies?flash=saved", loc)
	}
	if fake.state.Status != "watched" || fake.state.Rating != 9 || !fake.state.Spoiler {
		t.Fatalf("state = %+v", fake.state)
	}
}

func TestMoviesCardCarriesListOrigin(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?genre=Drama", nil))

	if !strings.Contains(rec.Body.String(), `href="/movies/1?from=%2Fmovies%3Fgenre%3DDrama"`) {
		t.Fatalf("card sem a origem da listagem:\n%s", rec.Body.String())
	}
}

func TestMovieBackLinkAndHiddenBack(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1?from=%2Fmovies%3Fgenre%3DDrama", nil))

	body := rec.Body.String()
	if !strings.Contains(body, `href="/movies?genre=Drama#restore"`) {
		t.Fatalf("ficha sem link de voltar (com marcador de rolagem):\n%s", body)
	}
	if !strings.Contains(body, `name="back" value="/movies?genre=Drama"`) {
		t.Fatalf("form de estado sem o destino de volta:\n%s", body)
	}
}

func TestUpdateStateReturnsToOrigin(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	form := url.Values{"status": {"watched"}, "back": {"/movies?genre=Drama&sort=title"}}
	req := httptest.NewRequest(http.MethodPost, "/movies/3/state", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if loc := rec.Header().Get("Location"); loc != "/movies?flash=saved&genre=Drama&sort=title" {
		t.Fatalf("Location = %q", loc)
	}
}

func TestUpdateStateIgnoresExternalBack(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	form := url.Values{"status": {"watched"}, "back": {"https://evil.example/x"}}
	req := httptest.NewRequest(http.MethodPost, "/movies/3/state", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if loc := rec.Header().Get("Location"); loc != "/movies?flash=saved" {
		t.Fatalf("Location = %q, want fallback local", loc)
	}
}

func TestUpdateStateRedirectsToNewStatus(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	form := url.Values{
		"status":      {"dropped"},
		"prev_status": {"watching"},
		"back":        {"/movies?genre=Drama"},
	}
	req := httptest.NewRequest(http.MethodPost, "/movies/3/state", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if loc := rec.Header().Get("Location"); loc != "/movies?flash=saved&status=dropped" {
		t.Fatalf("Location = %q, want lista do novo status", loc)
	}
}

func TestUpdateStateAcceptsMultipartForm(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for key, value := range map[string]string{
		"status": "dropped", "prev_status": "watching", "rating": "9", "review": "ótimo",
	} {
		if err := mw.WriteField(key, value); err != nil {
			t.Fatalf("WriteField: %v", err)
		}
	}
	mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/movies/3/state", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if fake.state.Status != "dropped" || fake.state.Rating != 9 || fake.state.Review != "ótimo" {
		t.Fatalf("estado multipart = %+v", fake.state)
	}
	if loc := rec.Header().Get("Location"); loc != "/movies?flash=saved&status=dropped" {
		t.Fatalf("Location = %q, want lista do novo status", loc)
	}
}

func TestUpdateStateKeepsOriginWhenStatusUnchanged(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	form := url.Values{
		"status":      {"watched"},
		"prev_status": {"watched"},
		"back":        {"/movies?genre=Drama&sort=title"},
	}
	req := httptest.NewRequest(http.MethodPost, "/movies/3/state", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if loc := rec.Header().Get("Location"); loc != "/movies?flash=saved&genre=Drama&sort=title" {
		t.Fatalf("Location = %q, want origem com filtros", loc)
	}
}

func TestMoviesShowsSavedFlash(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?flash=saved", nil))

	if !strings.Contains(rec.Body.String(), "Registro salvo.") {
		t.Fatalf("flash de salvo não apareceu na listagem:\n%s", rec.Body.String())
	}
}

func TestImportFormRequiresTMDB(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/import", nil))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Importar histórico") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Configure a chave do TMDB") {
		t.Fatalf("form deveria avisar que falta a chave do TMDB:\n%s", rec.Body.String())
	}
}

func TestImportUploadNetflixHistory(t *testing.T) {
	cat := &fakeCatalog{}
	search := fakeSearch{
		results: []tmdb.Movie{{ID: 5, Title: "Bacurau", ReleaseDate: "2019-08-01"}},
		movie:   tmdb.Movie{ID: 5, Title: "Bacurau", Overview: "Sinopse", ReleaseDate: "2019-08-01"},
	}
	settings := fakeSettings{values: map[string]string{"tmdb_api_key": "chave"}}
	srv := newServerWithSettings(t, cat, search, settings)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "ViewingActivity.csv")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write([]byte("Title,Date\nBacurau,2020-01-01\nSérie X: Season 1: Episode 1,2020-01-02\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if cat.created.Title != "Bacurau" || cat.created.TMDBID != 5 {
		t.Fatalf("filme criado = %+v", cat.created)
	}
	if cat.state.Status != "watched" {
		t.Fatalf("histórico deveria marcar como assistido: %+v", cat.state)
	}
	bodyText := rec.Body.String()
	if !strings.Contains(bodyText, "Bacurau") || !strings.Contains(bodyText, "importado") {
		t.Fatalf("resultado sem o filme importado:\n%s", bodyText)
	}
}

func TestImportUploadWarnsWhenNothingAdded(t *testing.T) {
	cat := &fakeCatalog{existing: &catalog.Movie{ID: 1, Title: "Bacurau"}}
	search := fakeSearch{
		results: []tmdb.Movie{{ID: 5, Title: "Bacurau", ReleaseDate: "2019-08-01"}},
		movie:   tmdb.Movie{ID: 5, Title: "Bacurau", Overview: "Sinopse", ReleaseDate: "2019-08-01"},
	}
	settings := fakeSettings{values: map[string]string{"tmdb_api_key": "chave"}}
	srv := newServerWithSettings(t, cat, search, settings)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "ViewingActivity.csv")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write([]byte("Title,Date\nBacurau,2020-01-01\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Nada foi adicionado") {
		t.Fatalf("faltou o aviso de que nada foi adicionado:\n%s", rec.Body.String())
	}
}

func TestQueuePage(t *testing.T) {
	fake := &fakeCatalog{
		current: []catalog.QueueItem{{MovieID: 1, Title: "Bacurau", Year: 2019}},
		backup:  []catalog.QueueItem{{MovieID: 2, Title: "Nimona", Year: 2023}},
	}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/queue", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Bacurau") || !strings.Contains(body, "Nimona") {
		t.Fatalf("fila não renderizada:\n%s", body)
	}
}

func TestAddToQueue(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	form := url.Values{"kind": {"backup"}}
	req := httptest.NewRequest(http.MethodPost, "/movies/9/queue", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || fake.queued != 9 || fake.queueKind != "backup" {
		t.Fatalf("status=%d queued=%d kind=%q", rec.Code, fake.queued, fake.queueKind)
	}
}

func TestMoveQueue(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	form := url.Values{"dir": {"up"}}
	req := httptest.NewRequest(http.MethodPost, "/queue/9/move", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || fake.movedDir != -1 {
		t.Fatalf("status=%d dir=%d", rec.Code, fake.movedDir)
	}
}

type fakeAuth struct{}

func (fakeAuth) Authenticate(_ context.Context, username, password string) (int64, error) {
	if username == "user" && password == "pass" {
		return 1, nil
	}
	return 0, auth.ErrInvalidCredentials
}

func (fakeAuth) CreateSession(context.Context, int64) (string, error) { return "tok", nil }

func (fakeAuth) UserForSession(_ context.Context, token string) (int64, error) {
	if token == "tok" {
		return 1, nil
	}
	return 0, auth.ErrInvalidSession
}

func (fakeAuth) DeleteSession(context.Context, string) error { return nil }

func (fakeAuth) DeleteUserSessions(context.Context, int64) error { return nil }

func (fakeAuth) ChangePassword(context.Context, int64, string, string) error { return nil }

func (fakeAuth) ListUsers(context.Context) ([]auth.User, error) {
	return []auth.User{{ID: 1, Username: "user", IsAdmin: true}}, nil
}

func (fakeAuth) CreateUser(context.Context, string, string, bool) error { return nil }

func (fakeAuth) SetPassword(context.Context, int64, string) error { return nil }

func (fakeAuth) User(_ context.Context, id int64) (auth.User, error) {
	return auth.User{ID: id, Username: "user", IsAdmin: true}, nil
}

func (f *fakeAuthWithPassword) ChangePassword(_ context.Context, _ int64, current, next string) error {
	f.current, f.next = current, next
	if current != "pass" {
		return auth.ErrInvalidCredentials
	}
	if len(next) < auth.MinPasswordLength {
		return auth.ErrWeakPassword
	}
	return nil
}

type fakeAuthWithPassword struct {
	fakeAuth
	current, next string
}

func newServerWithAuth(t *testing.T, cat Catalog) *Server {
	t.Helper()
	bundle, err := i18n.New("pt-BR")
	if err != nil {
		t.Fatalf("i18n.New() error = %v", err)
	}
	srv, err := New(cat, nil, fakeSettings{}, bundle, "pt-BR", 1, "", fakeAuth{}, false)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return srv
}

func TestAuthRedirectsToLogin(t *testing.T) {
	srv := newServerWithAuth(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestLoginSetsCookie(t *testing.T) {
	srv := newServerWithAuth(t, &fakeCatalog{})
	form := url.Values{"username": {"user"}, "password": {"pass"}}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/movies" {
		t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), "prassisti_session=tok") {
		t.Fatalf("cookie: %q", rec.Header().Get("Set-Cookie"))
	}
}

func TestAuthAllowsSession(t *testing.T) {
	srv := newServerWithAuth(t, &fakeCatalog{})
	req := httptest.NewRequest(http.MethodGet, "/movies", nil)
	req.AddCookie(&http.Cookie{Name: "prassisti_session", Value: "tok"})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
}

func TestStatsPage(t *testing.T) {
	fake := &fakeCatalog{statData: catalog.Stats{Total: 312, Watched: 59, WatchedMinutes: 7080, AvgRating: 8.1, Rated: 10}}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "312") || !strings.Contains(body, "8.1") {
		t.Fatalf("estatísticas não renderizadas:\n%s", body)
	}
}

func TestCSRFBlocksCrossOrigin(t *testing.T) {
	srv := newServerWithAuth(t, &fakeCatalog{})
	form := url.Values{"username": {"user"}, "password": {"pass"}}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	srv := newServerWithAuth(t, &fakeCatalog{})
	post := func() int {
		form := url.Values{"username": {"user"}, "password": {"errada"}}
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 0; i < 5; i++ {
		if code := post(); code != http.StatusUnauthorized {
			t.Fatalf("tentativa %d = %d, want 401", i+1, code)
		}
	}
	if code := post(); code != http.StatusTooManyRequests {
		t.Fatalf("após 5 falhas = %d, want 429", code)
	}
}

func TestPWAAssets(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	for _, path := range []string{"/manifest.webmanifest", "/sw.js", "/icon.svg"} {
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Fatalf("%s status=%d len=%d", path, rec.Code, rec.Body.Len())
		}
	}
}

func TestLocaleNegotiation(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	cases := []struct {
		header string
		want   string
	}{
		{"pt-BR,pt;q=0.9,en;q=0.8", "Entrar — PrAssisti"},
		{"en-US,en;q=0.9,pt-BR;q=0.8", "Sign in — PrAssisti"},
		{"en-US;q=0.9,en;q=0.8,pt-BR;q=0.95", "Entrar — PrAssisti"},
		{"fr-FR,fr;q=0.9", "Entrar — PrAssisti"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/login", nil)
		req.Header.Set("Accept-Language", tc.header)
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, req)
		if !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("%q: esperava %q:\n%s", tc.header, tc.want, rec.Body.String())
		}
	}
}

func TestValidationErrorLocalized(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	if got := srv.errText("en", catalog.ErrTitleRequired); got != "Title is required" {
		t.Fatalf("errText(en) = %q", got)
	}
	if got := srv.errText("pt-BR", catalog.ErrInvalidRating); got != "Nota deve ficar entre 1 e 10" {
		t.Fatalf("errText(pt) = %q", got)
	}
}

func TestSetLangPersistsCookie(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lang/en", nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), "lang=en") {
		t.Fatalf("cookie: %q", rec.Header().Get("Set-Cookie"))
	}

	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.AddCookie(&http.Cookie{Name: "lang", Value: "en"})
	rec = httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "Sign in — PrAssisti") {
		t.Fatalf("esperava en com cookie")
	}
}

func TestMoviesPagination(t *testing.T) {
	movies := make([]catalog.Movie, catalog.DefaultLimit+1)
	for i := range movies {
		movies[i] = catalog.Movie{ID: int64(i + 1), Title: "Filme " + strconv.Itoa(i+1)}
	}
	fake := &fakeCatalog{movies: movies}
	srv := newServer(t, fake)

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?genre=Drama", nil))
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if strings.Contains(body, "Filme 25") {
		t.Fatalf("a linha extra de sondagem vazou para o grid")
	}
	if !strings.Contains(body, "Filme 24") {
		t.Fatalf("esperava a última linha da página")
	}
	if !strings.Contains(body, "page=2") || !strings.Contains(body, "genre=Drama") {
		t.Fatalf("link da próxima página deveria preservar filtros:\n%s", body)
	}

	rec = httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?page=3", nil))
	body = rec.Body.String()
	if !strings.Contains(body, "page=2") {
		t.Fatalf("esperava link de página anterior:\n%s", body)
	}
	if fake.lastFilter.Offset != 2*catalog.DefaultLimit {
		t.Fatalf("offset = %d, want %d", fake.lastFilter.Offset, 2*catalog.DefaultLimit)
	}
}

func TestMoviesEmptyStateOutsideGrid(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))
	body := rec.Body.String()
	if !strings.Contains(body, "empty-state") || !strings.Contains(body, "Adicionar filme") {
		t.Fatalf("esperava empty state com CTA:\n%s", body)
	}
	if strings.Contains(body, `class="grid"`) {
		t.Fatalf("empty state não pode viver dentro do grid")
	}
}

func TestEditRendersDangerZone(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1/edit", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "Zona de risco") {
		t.Fatalf("status=%d body:\n%s", rec.Code, body)
	}
	if !strings.Contains(body, `id="m-title"`) || !strings.Contains(body, "<label") {
		t.Fatalf("campos precisam de label associado")
	}
}

func TestQueueFlashOffersUndo(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/queue?flash=removed&undo=7&kind=backup", nil))
	body := rec.Body.String()
	if !strings.Contains(body, "Desfazer") || !strings.Contains(body, `/queue/7/restore`) {
		t.Fatalf("esperava toast com undo:\n%s", body)
	}
	if !strings.Contains(body, `value="backup"`) {
		t.Fatalf("undo precisa restaurar o tipo de fila")
	}
}

func TestMoviesFiltersAndStatusBadge(t *testing.T) {
	fake := &fakeCatalog{
		movies: []catalog.Movie{
			{ID: 1, Title: "Cidade de Deus", Year: 2002, Status: "watched", Rating: 9},
			{ID: 2, Title: "Bacurau", Year: 2019},
		},
		genres: []string{"Animação", "Drama"},
	}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?status=watched&sort=rating&genre=drama", nil))
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if fake.lastFilter.Status != "watched" || fake.lastFilter.Sort != "rating" {
		t.Fatalf("filtro repassado = %+v", fake.lastFilter)
	}
	if !strings.Contains(body, `<datalist id="genre-list">`) || !strings.Contains(body, `value="Drama"`) {
		t.Fatalf("autocomplete de gênero ausente:\n%s", body)
	}
	if !strings.Contains(body, `aria-current="true">Assistido</a>`) {
		t.Fatalf("chip de status sem item ativo")
	}
	if !strings.Contains(body, `sort=rating`) {
		t.Fatalf("link de ordenação por nota ausente")
	}
	if !strings.Contains(body, "card__status--watched") {
		t.Fatalf("card sem badge de status")
	}
}
func TestMoviesFilterPanelStartsClosedOnMobile(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `<details class="more-panel">`) {
		t.Fatalf("campos de texto deveriam ficar atrás do Mais filtros")
	}
	if !strings.Contains(body, "Mais filtros") {
		t.Fatalf("toggle sem rótulo")
	}
}

func TestMovieReviewRendersMarkdown(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{
		ID: 1, Title: "Bacurau", Review: "Foi **ótimo** e tem uma lista:\n\n- som\n- imagem",
	}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `<div class="review">`) {
		t.Fatalf("resenha não renderizada:\n%s", body)
	}
	if !strings.Contains(body, "<strong>ótimo</strong>") || !strings.Contains(body, "<li>som</li>") {
		t.Fatalf("markdown da resenha não convertido:\n%s", body)
	}
}
func TestMovieWithoutReviewOmitsBlock(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
	if strings.Contains(rec.Body.String(), `<div class="review">`) {
		t.Fatalf("bloco de resenha não deveria aparecer sem resenha")
	}
}

func TestRemoveQueueItemRedirectsWithPosition(t *testing.T) {
	fake := &fakeCatalog{removedKind: "backup", removedPos: 3}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/queue/7/remove", strings.NewReader("kind=backup"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	for _, want := range []string{"undo=7", "kind=backup", "pos=3"} {
		if !strings.Contains(loc, want) {
			t.Fatalf("Location %q sem %q", loc, want)
		}
	}
}
func TestRestoreQueueItemUsesPosition(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/queue/7/restore", strings.NewReader("kind=backup&pos=3"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	if fake.restored != 7 || fake.restoredKind != "backup" || fake.restoredPos != 3 {
		t.Fatalf("restore = %d/%s/%d, want 7/backup/3", fake.restored, fake.restoredKind, fake.restoredPos)
	}
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "flash=restored") {
		t.Fatalf("Location = %q", loc)
	}
}
func TestReorderQueue(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/queue/reorder", strings.NewReader("kind=current&ids=3,1,2"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rec.Code)
	}
	if fake.orderKind != "current" || len(fake.order) != 3 || fake.order[0] != 3 || fake.order[2] != 2 {
		t.Fatalf("ordem = %v (%s), want [3 1 2] current", fake.order, fake.orderKind)
	}
}
func TestReorderQueueRejectsJunk(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	for _, body := range []string{"kind=current&ids=3,abc", "kind=current&ids=", "kind=nope&ids=1"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/queue/reorder", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		srv.Routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q: status = %d, want 400", body, rec.Code)
		}
	}
}
func TestQueuePageHasDragHandles(t *testing.T) {
	fake := &fakeCatalog{
		current: []catalog.QueueItem{{MovieID: 1, Title: "Cidade de Deus", Year: 2002}},
	}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/queue", nil))
	body := rec.Body.String()

	if !strings.Contains(body, `data-queue-list`) || !strings.Contains(body, `class="queue__grip" draggable="true"`) {
		t.Fatalf("fila sem alça de arraste")
	}
	if !strings.Contains(body, `src="/static/queue.js?v=`) {
		t.Fatalf("fila sem script de reordenação")
	}
	if js := getStatic(t, srv, "/static/queue.js"); !strings.Contains(js, "/queue/reorder") {
		t.Fatalf("script da fila sem endpoint de reordenação")
	}
}

// getStatic lê um asset embutido pela própria rota, como o browser faria.
func getStatic(t *testing.T, srv *Server, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s = %d", path, rec.Code)
	}
	return rec.Body.String()
}

func TestNewPageRendersTMDBResults(t *testing.T) {
	// Regressão: dentro de {{range .Results}} o "." é o filme, não a página —
	// {{call .T ...}} derrubava a renderização justamente quando havia resultado.
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	srv.search = fakeSearch{results: []tmdb.Movie{{ID: 446159, Title: "Bacurau", ReleaseDate: "2019-08-29"}}}

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/new?q=bacurau", nil))
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(body, `name="tmdb_id" value="446159"`) || !strings.Contains(body, "Bacurau") {
		t.Fatalf("resultado do TMDB não renderizado:\n%s", body)
	}
	if !strings.Contains(body, "Adicionar à biblioteca") || !strings.Contains(body, "Ver o filme") {
		t.Fatalf("resultado sem os dois botões esperados")
	}
	// "Ver o filme" é link para a prévia: não pode cadastrar nada
	if !strings.Contains(body, `href="/tmdb/446159"`) {
		t.Fatalf("Ver o filme deveria apontar para a prévia do TMDB")
	}
	if strings.Contains(body, "can't evaluate field") {
		t.Fatalf("erro de template vazou para a página")
	}
}

func TestHandlerErrorDoesNotLeakInternals(t *testing.T) {
	fake := &fakeCatalog{err: errors.New("pq: password authentication failed for user \"backlog\"")}
	srv := newServer(t, fake)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/movies/1/state",
		strings.NewReader("status=watched&rating=9"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)

	body := rec.Body.String()
	if strings.Contains(body, "password authentication") || strings.Contains(body, "pq:") {
		t.Fatalf("erro interno vazou para o cliente:\n%s", body)
	}
	if !strings.Contains(body, "Não deu para concluir") {
		t.Fatalf("esperava mensagem genérica:\n%s", body)
	}
}

func TestSpoilerReviewIsHiddenByDefault(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{
		ID: 1, Title: "Bacurau", Review: "O final é **isto**.", Spoiler: true,
	}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
	body := rec.Body.String()

	if !strings.Contains(body, `class="review review--spoiler"`) {
		t.Fatalf("resenha com spoiler deveria vir dentro de um disclosure:\n%s", body)
	}
	if !strings.Contains(body, "mostrar mesmo assim") {
		t.Fatalf("faltou o rótulo de revelar spoiler")
	}
	if !strings.Contains(body, `name="spoiler" checked`) {
		t.Fatalf("checkbox deveria refletir o spoiler gravado")
	}
}

func TestPlainReviewStaysVisible(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{
		ID: 1, Title: "Bacurau", Review: "Sem spoiler.", Spoiler: false,
	}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
	body := rec.Body.String()

	if strings.Contains(body, "review--spoiler") {
		t.Fatalf("resenha sem spoiler não deveria estar escondida")
	}
	if !strings.Contains(body, `class="review"`) {
		t.Fatalf("resenha deveria estar visível")
	}
	if strings.Contains(body, `name="spoiler" checked`) {
		t.Fatalf("checkbox não pode vir marcado")
	}
}

func TestMoviesMoreFilters(t *testing.T) {
	fake := &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}}}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/movies?director=Kleber&actor=S%C3%B4nia&sort=runtime", nil))
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if fake.lastFilter.Director != "Kleber" || fake.lastFilter.Actor != "Sônia" || fake.lastFilter.Sort != "runtime" {
		t.Fatalf("filtro repassado = %+v", fake.lastFilter)
	}
	if !strings.Contains(body, `id="f-director"`) || !strings.Contains(body, `value="Kleber"`) {
		t.Fatalf("campo de direção ausente ou sem valor")
	}
	if !strings.Contains(body, `id="f-actor"`) || !strings.Contains(body, `value="Sônia"`) {
		t.Fatalf("campo de elenco ausente ou sem valor")
	}
	// com filtro de equipe ativo o bloco abre sozinho
	if !strings.Contains(body, `<details class="more-panel" open>`) {
		t.Fatalf("Mais filtros deveria vir aberto quando há diretor/ator")
	}
	if !strings.Contains(body, `sort=runtime`) || !strings.Contains(body, `aria-current="true"`) {
		t.Fatalf("ordenação por duração sem link ativo")
	}
	if !strings.Contains(body, "Limpar") {
		t.Fatalf("filtro de equipe precisa contar como filtro ativo (botão Limpar)")
	}
}

func TestMoviesMoreFiltersClosedByDefault(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `<details class="more-panel">`) {
		t.Fatalf("Mais filtros deveria vir fechado sem filtro de texto")
	}
}

func TestSortLinksPreserveFilters(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/movies?genre=Drama&status=watched&page=2", nil))
	body := rec.Body.String()

	if !strings.Contains(body, "genre=Drama") || !strings.Contains(body, "status=watched") {
		t.Fatalf("link de ordenação perdeu os filtros:\n%s", body)
	}
	if strings.Contains(body, "page=2") {
		t.Fatalf("trocar a ordem deveria voltar para a primeira página")
	}
}

func TestFilterToggleShowsActiveCount(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/movies?genre=Drama&status=watched&year_from=1990", nil))
	body := rec.Body.String()

	// gênero + ano de = 2 filtros de texto (status tem barra própria)
	if !strings.Contains(body, `class="filter-count">2<`) {
		t.Fatalf("contador de filtros de texto ausente ou errado:\n%s", body)
	}
}

func TestStatusChipsAreLinksAndPreserveState(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/movies?sort=runtime&genre=Drama", nil))
	body := rec.Body.String()

	// chip de status é link (um clique filtra, sem submit)
	if !strings.Contains(body, `class="chip" href="/movies?`) {
		t.Fatalf("chips deveriam ser links:\n%s", body)
	}
	// e o link preserva ordenação e os demais filtros
	if !strings.Contains(body, "sort=runtime") || !strings.Contains(body, "genre=Drama") {
		t.Fatalf("link do chip perdeu estado da tela")
	}
	// "Todos" (valor vazio) não pode carregar status= vazio na URL
	if strings.Contains(body, "status=&") || strings.Contains(body, "?status=&amp;") {
		t.Fatalf("chip Todos não deveria emitir status vazio")
	}
}

func TestMorePanelFormPreservesStatusAndSort(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/movies?status=watched&sort=rating", nil))
	body := rec.Body.String()

	if !strings.Contains(body, `<input type="hidden" name="status" value="watched">`) {
		t.Fatalf("form do Mais filtros precisa carregar o status atual")
	}
	if !strings.Contains(body, `<input type="hidden" name="sort" value="rating">`) {
		t.Fatalf("form do Mais filtros precisa carregar a ordenação atual")
	}
}

func TestStatusChipsOrder(t *testing.T) {
	// A ordem da barra é a mesma de catalog.Statuses(): "Assistido" antes de
	// "Assistindo", porque é o recorte mais consultado.
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))
	body := rec.Body.String()

	watched := strings.Index(body, ">Assistido<")
	watching := strings.Index(body, ">Assistindo<")
	if watched < 0 || watching < 0 {
		t.Fatalf("chips de status ausentes")
	}
	if watched > watching {
		t.Fatalf("Assistido (%d) deveria vir antes de Assistindo (%d)", watched, watching)
	}
}

func TestCreateFromTMDBKeepsSearchOrOpensMovie(t *testing.T) {
	cases := []struct {
		name     string
		form     string
		wantPath string
	}{
		{"adicionar fica na busca", "tmdb_id=446159&next=stay&q=bacurau", "/movies/new?flash=added&q=bacurau"},
		// o fake devolve id 42 em Create
		{"ver abre o filme", "tmdb_id=446159", "/movies/42"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeCatalog{}
			srv := newServer(t, fake)
			srv.search = fakeSearch{movie: tmdb.Movie{ID: 446159, Title: "Bacurau", ReleaseDate: "2019-08-29"}}

			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/movies", strings.NewReader(tc.form))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			srv.Routes().ServeHTTP(rec, req)

			if rec.Code != http.StatusSeeOther {
				t.Fatalf("status = %d", rec.Code)
			}
			if got := rec.Header().Get("Location"); got != tc.wantPath {
				t.Fatalf("Location = %q, want %q", got, tc.wantPath)
			}
			if fake.created.Title != "Bacurau" {
				t.Fatalf("filme não foi criado a partir do TMDB: %+v", fake.created)
			}
		})
	}
}

func TestNewPageShowsAddedFlash(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/new?flash=added", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `class="flash"`) || !strings.Contains(body, "Adicionado à biblioteca") {
		t.Fatalf("confirmação de adição ausente:\n%s", body)
	}
}

func TestMovieTagsRenderAndPost(t *testing.T) {
	fake := &fakeCatalog{
		movies: []catalog.Movie{{ID: 1, Title: "Bacurau", Tags: []string{"brasileiro", "sertão"}}},
		tags:   []string{"brasileiro", "noir", "sertão"},
	}
	srv := newServer(t, fake)

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(body, `class="tag"`) || !strings.Contains(body, ">sertão<") {
		t.Fatalf("tags do filme não renderizadas")
	}
	if !strings.Contains(body, `datalist id="all-tags"`) || !strings.Contains(body, `value="noir"`) {
		t.Fatalf("autocomplete de tags ausente")
	}

	// adicionar
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/movies/1/tags", strings.NewReader("tag=brasileiro"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || fake.tagAdded != "brasileiro" {
		t.Fatalf("add tag: status=%d tag=%q", rec.Code, fake.tagAdded)
	}

	// remover
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/movies/1/tags/remove", strings.NewReader("tag=sert%C3%A3o"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || fake.tagRemoved != "sertão" {
		t.Fatalf("remove tag: status=%d tag=%q", rec.Code, fake.tagRemoved)
	}
}

func TestInputFromTMDBKeepsGenres(t *testing.T) {
	in := inputFromTMDB(tmdb.Movie{
		ID: 446159, Title: "Bacurau", ReleaseDate: "2019-08-29",
		Genres: []tmdb.Genre{{ID: 37, Name: "Faroeste"}, {ID: 878, Name: " Ficção científica "}},
	})
	if len(in.Genres) != 2 || in.Genres[1] != "Ficção científica" {
		t.Fatalf("Genres = %q", in.Genres)
	}
}

func TestTagFilterRenders(t *testing.T) {
	fake := &fakeCatalog{
		movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}},
		tags:   []string{"brasileiro", "noir"},
	}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?tag=brasileiro", nil))
	body := rec.Body.String()

	if fake.lastFilter.Tags[0] != "brasileiro" {
		t.Fatalf("filtro repassado = %+v", fake.lastFilter.Tags)
	}
	if !strings.Contains(body, `id="f-tag"`) || !strings.Contains(body, `value="brasileiro"`) {
		t.Fatalf("campo de tag ausente ou sem valor")
	}
	if !strings.Contains(body, `datalist id="all-tags"`) || !strings.Contains(body, `value="noir"`) {
		t.Fatalf("autocomplete de tags ausente")
	}
	// conta como filtro de texto (badge do Mais filtros)
	if !strings.Contains(body, `class="filter-count">1<`) {
		t.Fatalf("tag deveria contar no badge")
	}
}

func newServerWithPasswordAuth(t *testing.T, cat Catalog) (*Server, *fakeAuthWithPassword) {
	t.Helper()
	bundle, err := i18n.New("pt-BR")
	if err != nil {
		t.Fatalf("i18n.New() error = %v", err)
	}
	fa := &fakeAuthWithPassword{}
	srv, err := New(cat, nil, fakeSettings{}, bundle, "pt-BR", 1, "", fa, false)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return srv, fa
}

func TestSettingsPageShowsAccount(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/settings", nil))
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(body, `id="p-current"`) || !strings.Contains(body, "/settings/password") {
		t.Fatalf("formulário de senha ausente")
	}
	if !strings.Contains(body, "Configurações") {
		t.Fatalf("título ausente")
	}
}

func TestChangePasswordFlow(t *testing.T) {
	srv, fa := newServerWithPasswordAuth(t, &fakeCatalog{})
	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.AddCookie(&http.Cookie{Name: "prassisti_session", Value: "tok"})

	// senha atual errada
	rec := httptest.NewRecorder()
	post := httptest.NewRequest(http.MethodPost, "/settings/password",
		strings.NewReader("current=errada&new=novasenha&confirm=novasenha"))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.AddCookie(&http.Cookie{Name: "prassisti_session", Value: "tok"})
	srv.Routes().ServeHTTP(rec, post)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Senha atual incorreta") {
		t.Fatalf("senha errada: status=%d", rec.Code)
	}

	// confirmação diferente
	rec = httptest.NewRecorder()
	post = httptest.NewRequest(http.MethodPost, "/settings/password",
		strings.NewReader("current=pass&new=novasenha&confirm=outra"))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.AddCookie(&http.Cookie{Name: "prassisti_session", Value: "tok"})
	srv.Routes().ServeHTTP(rec, post)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "não conferem") {
		t.Fatalf("confirmação: status=%d", rec.Code)
	}

	// sucesso
	rec = httptest.NewRecorder()
	post = httptest.NewRequest(http.MethodPost, "/settings/password",
		strings.NewReader("current=pass&new=novasenha&confirm=novasenha"))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.AddCookie(&http.Cookie{Name: "prassisti_session", Value: "tok"})
	srv.Routes().ServeHTTP(rec, post)
	if rec.Code != http.StatusSeeOther || fa.next != "novasenha" {
		t.Fatalf("sucesso: status=%d next=%q", rec.Code, fa.next)
	}
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "flash=password") {
		t.Fatalf("Location = %q", loc)
	}
	// a troca revogou todas as sessões; o handler devolve uma nova
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != sessionCookie || cookies[0].Value == "" {
		t.Fatalf("troca de senha não reemitiu a sessão: %v", cookies)
	}
}

type fakeAuthRevoker struct {
	fakeAuth
	revoked int64
}

func (f *fakeAuthRevoker) DeleteUserSessions(_ context.Context, userID int64) error {
	f.revoked = userID
	return nil
}

func TestLogoutAllRevokesSessions(t *testing.T) {
	fa := &fakeAuthRevoker{}
	bundle, err := i18n.New("pt-BR")
	if err != nil {
		t.Fatalf("i18n.New: %v", err)
	}
	srv, err := New(&fakeCatalog{}, nil, fakeSettings{}, bundle, "pt-BR", 1, "", fa, false)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/settings/sessions", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "tok"})
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	if fa.revoked != 1 {
		t.Fatalf("sessões revogadas para user %d, want 1", fa.revoked)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].MaxAge >= 0 {
		t.Fatalf("cookie de sessão não foi expirado: %v", cookies)
	}
}

type fakeAuthNonAdmin struct{ fakeAuth }

func (fakeAuthNonAdmin) User(_ context.Context, id int64) (auth.User, error) {
	return auth.User{ID: id, Username: "comum", IsAdmin: false}, nil
}

func TestSettingsHidesAdminSectionsFromRegularUser(t *testing.T) {
	bundle, err := i18n.New("pt-BR")
	if err != nil {
		t.Fatalf("i18n.New: %v", err)
	}
	srv, err := New(&fakeCatalog{}, nil, fakeSettings{}, bundle, "pt-BR", 1, "", fakeAuthNonAdmin{}, false)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.AddCookie(&http.Cookie{Name: "prassisti_session", Value: "tok"})
	srv.Routes().ServeHTTP(rec, req)
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if strings.Contains(body, `id="users-title"`) {
		t.Fatalf("usuário comum não pode ver a tabela de contas")
	}
	if !strings.Contains(body, `id="p-current"`) {
		t.Fatalf("usuário comum ainda precisa trocar a própria senha")
	}

	// e não pode criar conta
	rec = httptest.NewRecorder()
	post := httptest.NewRequest(http.MethodPost, "/settings/users", strings.NewReader("username=x&password=senhaboa1"))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.AddCookie(&http.Cookie{Name: "prassisti_session", Value: "tok"})
	srv.Routes().ServeHTTP(rec, post)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST de conta por usuário comum: status = %d, want 403", rec.Code)
	}
}

func TestSettingsShowsUsersForAdmin(t *testing.T) {
	srv := newServerWithAuth(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.AddCookie(&http.Cookie{Name: "prassisti_session", Value: "tok"})
	srv.Routes().ServeHTTP(rec, req)
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(body, `id="users-title"`) || !strings.Contains(body, "/settings/users/1/password") {
		t.Fatalf("tabela de contas ausente para admin:\n%s", body)
	}
	if !strings.Contains(body, `id="u-name"`) || !strings.Contains(body, "/settings/users") {
		t.Fatalf("form de nova conta ausente")
	}
}

func TestCreateUserPosts(t *testing.T) {
	srv := newServerWithAuth(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/settings/users", strings.NewReader("username=novo&password=senhaboa1&admin=on"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "prassisti_session", Value: "tok"})
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "flash=user_created") {
		t.Fatalf("Location = %q", loc)
	}
}

type fakeKeyedSearch struct {
	fakeSearch
	key  string
	sets int
}

func (f *fakeKeyedSearch) SetKey(k string) { f.key = k; f.sets++ }
func (f *fakeKeyedSearch) HasKey() bool    { return f.key != "" }

func newServerWithKeyedSearch(t *testing.T, cat Catalog, search *fakeKeyedSearch, cfg fakeSettings) *Server {
	t.Helper()
	bundle, err := i18n.New("pt-BR")
	if err != nil {
		t.Fatalf("i18n.New: %v", err)
	}
	srv, err := New(cat, search, cfg, bundle, "pt-BR", 1, "", fakeAuth{}, false)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return srv
}

func TestTMDBKeyIsMaskedAndSettable(t *testing.T) {
	cfg := fakeSettings{values: map[string]string{"tmdb_api_key": "chave-super-secreta-1234"}}
	search := &fakeKeyedSearch{}
	srv := newServerWithKeyedSearch(t, &fakeCatalog{}, search, cfg)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.AddCookie(&http.Cookie{Name: "prassisti_session", Value: "tok"})
	srv.Routes().ServeHTTP(rec, req)
	body := rec.Body.String()

	if strings.Contains(body, "chave-super-secreta-1234") {
		t.Fatalf("chave apareceu na página")
	}
	if !strings.Contains(body, "••••1234") {
		t.Fatalf("esperava a chave mascarada com os 4 últimos dígitos")
	}

	// salvar chave vazia limpa
	rec = httptest.NewRecorder()
	post := httptest.NewRequest(http.MethodPost, "/settings/tmdb", strings.NewReader("key="))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.AddCookie(&http.Cookie{Name: "prassisti_session", Value: "tok"})
	srv.Routes().ServeHTTP(rec, post)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	if cfg.values["tmdb_api_key"] != "" || search.key != "" {
		t.Fatalf("chave deveria ter sido removida: cfg=%q search=%q", cfg.values["tmdb_api_key"], search.key)
	}
}

func TestTMDBKeyRejectedIsNotSaved(t *testing.T) {
	cfg := fakeSettings{values: map[string]string{}}
	search := &fakeKeyedSearch{fakeSearch: fakeSearch{err: errors.New("401")}}
	srv := newServerWithKeyedSearch(t, &fakeCatalog{}, search, cfg)

	rec := httptest.NewRecorder()
	post := httptest.NewRequest(http.MethodPost, "/settings/tmdb", strings.NewReader("key=chave-ruim"))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.AddCookie(&http.Cookie{Name: "prassisti_session", Value: "tok"})
	srv.Routes().ServeHTTP(rec, post)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if cfg.values["tmdb_api_key"] != "" || search.sets != 0 {
		t.Fatalf("chave inválida não pode ser gravada")
	}
	if !strings.Contains(rec.Body.String(), "recusou") {
		t.Fatalf("mensagem de erro ausente")
	}
}

func TestPreviewDoesNotTouchCatalog(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	srv.search = fakeSearch{movie: tmdb.Movie{
		ID: 446159, Title: "Bacurau", ReleaseDate: "2019-08-29", Runtime: 132,
		Overview: "Um western brasileiro.", PosterPath: "/bacurau.jpg",
		Genres: []tmdb.Genre{{ID: 37, Name: "Faroeste"}},
	}}

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tmdb/446159", nil))
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(body, "Bacurau") || !strings.Contains(body, "Faroeste") || !strings.Contains(body, "132 min") {
		t.Fatalf("prévia sem os dados do TMDB:\n%s", body)
	}
	if !strings.Contains(body, `name="tmdb_id" value="446159"`) || !strings.Contains(body, "Adicionar à biblioteca") {
		t.Fatalf("prévia precisa oferecer o botão de adicionar")
	}
	// nada foi criado
	if fake.created.Title != "" {
		t.Fatalf("prévia não pode criar filme: %+v", fake.created)
	}
}

func TestPreviewRedirectsToExistingMovie(t *testing.T) {
	fake := &fakeCatalog{existing: &catalog.Movie{ID: 7, Title: "Bacurau"}}
	srv := newServer(t, fake)
	srv.search = fakeSearch{movie: tmdb.Movie{ID: 446159, Title: "Bacurau"}}

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tmdb/446159", nil))

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/movies/7" {
		t.Fatalf("status=%d location=%q, want redirect para o filme local", rec.Code, rec.Header().Get("Location"))
	}
}

func TestMovieQueueToolbarReflectsState(t *testing.T) {
	t.Run("fora da fila: só adicionar", func(t *testing.T) {
		srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}}})
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
		body := rec.Body.String()

		if !strings.Contains(body, `value="current"`) || !strings.Contains(body, `value="backup"`) {
			t.Fatalf("faltam os botões de adicionar à fila")
		}
		if strings.Contains(body, "Remover da fila") {
			t.Fatalf("não pode oferecer remover quando não está na fila")
		}
		if strings.Contains(body, "/queue/1/remove") {
			t.Fatalf("form de remover não deveria existir fora da fila")
		}
	})

	t.Run("na fila atual: estado, mover e remover", func(t *testing.T) {
		srv := newServer(t, &fakeCatalog{
			movies:  []catalog.Movie{{ID: 1, Title: "Bacurau"}},
			inQueue: "current",
		})
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
		body := rec.Body.String()

		if !strings.Contains(body, "Na fila atual") {
			t.Fatalf("estado da fila não exibido")
		}
		if !strings.Contains(body, "Mover para backup") || !strings.Contains(body, `value="backup"`) {
			t.Fatalf("faltou a opção de mover para o backup")
		}
		if !strings.Contains(body, "/queue/1/remove") || !strings.Contains(body, `name="kind" value="current"`) {
			t.Fatalf("remover precisa mandar o tipo certo")
		}
		if strings.Contains(body, "+ Fila atual") {
			t.Fatalf("não deveria oferecer adicionar de novo")
		}
	})

	t.Run("no backup: remove do backup", func(t *testing.T) {
		srv := newServer(t, &fakeCatalog{
			movies:  []catalog.Movie{{ID: 1, Title: "Bacurau"}},
			inQueue: "backup",
		})
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
		body := rec.Body.String()
		if !strings.Contains(body, "No backup") || !strings.Contains(body, "Mover para a fila atual") {
			t.Fatalf("estado do backup não refletido:\n%s", body)
		}
	})
}

func TestNewMovieHasSingleEntryPoint(t *testing.T) {
	// Um "Novo filme" só: botão no cabeçalho da Biblioteca, sem repetir na nav.
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))
	body := rec.Body.String()

	if n := strings.Count(body, "Novo filme"); n != 1 {
		t.Fatalf("esperava 1 ocorrência de \"Novo filme\", achei %d", n)
	}
	if !strings.Contains(body, `class="btn btn--primary" href="/movies/new"`) {
		t.Fatalf("botão primário ausente no cabeçalho")
	}
	if strings.Contains(body, `class="site-nav"`) && strings.Contains(body, `href="/movies/new" {{if eq .Nav "new"}}`) {
		t.Fatalf("nav não deveria ter o link de novo filme")
	}
}

func TestOtherPagesStillReachLibrary(t *testing.T) {
	// Sem o link na nav, o caminho para adicionar é pela Biblioteca — que
	// continua na nav de todas as páginas.
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/queue", nil))
	body := rec.Body.String()

	if !strings.Contains(body, `href="/movies" `) && !strings.Contains(body, `href="/movies"`) {
		t.Fatalf("nav sem link para a Biblioteca")
	}
}

func TestListsIndexAndCreate(t *testing.T) {
	fake := &fakeCatalog{lists: []catalog.List{
		{ID: 1, Name: "Sessão da tarde", Count: 3},
		{ID: 2, Name: "Natal", Count: 0},
	}}
	srv := newServer(t, fake)

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lists", nil))
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(body, "Sessão da tarde") || !strings.Contains(body, "3 filmes") {
		t.Fatalf("listas não renderizadas:\n%s", body)
	}
	if !strings.Contains(body, `id="list-name"`) || !strings.Contains(body, "/lists") {
		t.Fatalf("form de criar lista ausente")
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/lists", strings.NewReader("name=Natal"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || fake.createdList != "Natal" {
		t.Fatalf("create: status=%d nome=%q", rec.Code, fake.createdList)
	}
}

func TestListDetailShowsItemsAndRemoves(t *testing.T) {
	fake := &fakeCatalog{list: &catalog.List{
		ID: 1, Name: "Sessão da tarde", Count: 1,
		Items: []catalog.Movie{{ID: 7, Title: "Bacurau", Year: 2019}},
	}}
	srv := newServer(t, fake)

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lists/1", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(body, "Bacurau") || !strings.Contains(body, "/movies/7") {
		t.Fatalf("itens da lista não renderizados")
	}
	if !strings.Contains(body, "/lists/1/movies/7/remove") {
		t.Fatalf("faltou a ação de tirar da lista")
	}
	if strings.Contains(body, "Remover da biblioteca") {
		t.Fatalf("tirar da lista não pode parecer excluir da biblioteca")
	}

	rec = httptest.NewRecorder()
	post := httptest.NewRequest(http.MethodPost, "/lists/1/movies/7/remove", nil)
	srv.Routes().ServeHTTP(rec, post)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("remove: status = %d", rec.Code)
	}
}

func TestMoviePageCanAddToList(t *testing.T) {
	fake := &fakeCatalog{
		movies: []catalog.Movie{{ID: 7, Title: "Bacurau"}},
		lists:  []catalog.List{{ID: 1, Name: "Natal"}},
	}
	srv := newServer(t, fake)

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/7", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `action="/movies/7/lists"`) || !strings.Contains(body, `value="1"`) {
		t.Fatalf("form de adicionar a lista ausente:\n%s", body)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/movies/7/lists", strings.NewReader("list_id=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "/movies/7") {
		t.Fatalf("addToList: status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestListNotFound(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lists/99", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestMoviesFragmentReturnsOnlyCards(t *testing.T) {
	movies := make([]catalog.Movie, catalog.DefaultLimit+1)
	for i := range movies {
		movies[i] = catalog.Movie{ID: int64(i + 1), Title: "Filme " + strconv.Itoa(i+1)}
	}
	srv := newServer(t, &fakeCatalog{movies: movies})

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?fragment=1", nil))
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if strings.Contains(body, "<!doctype html>") || strings.Contains(body, `class="site-header"`) {
		t.Fatalf("fragmento não pode trazer a página inteira")
	}
	if !strings.Contains(body, `class="card"`) || !strings.Contains(body, "Filme 1") {
		t.Fatalf("fragmento sem os cards:\n%s", body)
	}
	if strings.Contains(body, "Filme 25") {
		t.Fatalf("fragmento vazou a linha de sondagem")
	}
	// o fragmento carrega o próximo sentinela para a rolagem encadear
	if !strings.Contains(body, `id="scroll-sentinel"`) || !strings.Contains(body, "page=2") {
		t.Fatalf("fragmento sem o sentinela da próxima página")
	}
}

func TestMoviesPageHasScrollSentinel(t *testing.T) {
	movies := make([]catalog.Movie, catalog.DefaultLimit+1)
	for i := range movies {
		movies[i] = catalog.Movie{ID: int64(i + 1), Title: "Filme " + strconv.Itoa(i+1)}
	}
	srv := newServer(t, &fakeCatalog{movies: movies})

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))
	body := rec.Body.String()

	if !strings.Contains(body, `data-next="/movies?page=2"`) {
		t.Fatalf("sentinela ausente ou sem a próxima página:\n%s", body)
	}
	if !strings.Contains(body, `src="/static/movies.js?v=`) {
		t.Fatalf("página sem script de rolagem")
	}
	if js := getStatic(t, srv, "/static/movies.js"); !strings.Contains(js, "IntersectionObserver") {
		t.Fatalf("script de rolagem ausente")
	}
	// o pager continua na página como fallback sem JS
	if !strings.Contains(body, `rel="next"`) {
		t.Fatalf("pager deveria continuar como fallback")
	}
}

func TestLastPageHasNoSentinel(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Único"}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))
	body := rec.Body.String()

	if strings.Contains(body, `id="scroll-sentinel"`) {
		t.Fatalf("última página não deveria ter sentinela")
	}
}

func TestTVSearchRendersAndAdds(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	srv.search = fakeSearch{
		shows: []tmdb.TVShow{{ID: 1399, Name: "A Casa do Dragão", FirstAirDate: "2022-08-21"}},
		show: tmdb.TVShow{
			ID: 1399, Name: "A Casa do Dragão", FirstAirDate: "2022-08-21", Overview: "Targaryen.",
			PosterPath: "/hotd.jpg",
			Genres:     []tmdb.Genre{{ID: 10765, Name: "Sci-Fi & Fantasy"}},
			Seasons: []tmdb.Season{
				{Number: 0, Name: "Especiais", EpisodeCount: 2}, // ignorada
				{Number: 1, Name: "Temporada 1", AirDate: "2022-08-21", EpisodeCount: 2},
			},
		},
		episodes: map[int][]tmdb.Episode{
			1: {
				{Number: 1, Name: "Os Herdeiros do Dragão", AirDate: "2022-08-21", Runtime: 66},
				{Number: 2, Name: "A Princesa e a Rainha", AirDate: "2022-08-28", Runtime: 59},
			},
		},
	}

	// busca de séries
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/new?type=series&q=casa", nil))
	body := rec.Body.String()
	if !strings.Contains(body, "A Casa do Dragão") || !strings.Contains(body, `value="series"`) {
		t.Fatalf("resultado de série não renderizado:\n%s", body)
	}

	// adicionar
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/movies", strings.NewReader("tmdb_id=1399&media_type=series&next=stay&q=casa"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	got := fake.createdSeries
	if got.Title != "A Casa do Dragão" || got.TMDBID != 1399 {
		t.Fatalf("série criada = %+v", got)
	}
	if len(got.Seasons) != 1 || got.Seasons[0].Number != 1 {
		t.Fatalf("temporada 0 deveria ser ignorada: %+v", got.Seasons)
	}
	if len(got.Seasons[0].Episodes) != 2 || got.Seasons[0].Episodes[0].Runtime != 66 {
		t.Fatalf("episódios não vieram: %+v", got.Seasons[0].Episodes)
	}
	if len(got.Genres) != 1 {
		t.Fatalf("gêneros ausentes: %v", got.Genres)
	}
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "type=series") || !strings.Contains(loc, "flash=added") {
		t.Fatalf("Location = %q", loc)
	}
}

func TestSeriesDetailShowsSeasons(t *testing.T) {
	fake := &fakeCatalog{
		movies: []catalog.Movie{{ID: 1, Title: "A Casa do Dragão", MediaType: catalog.MediaSeries}},
		seasons: []catalog.Season{
			{Number: 1, Name: "Temporada 1", EpisodeCount: 2, Episodes: []catalog.Episode{
				{Season: 1, Number: 1, Name: "Os Herdeiros", Runtime: 66, Watched: true},
				{Season: 1, Number: 2, Name: "A Princesa", Runtime: 59},
			}},
		},
	}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
	body := rec.Body.String()

	if !strings.Contains(body, `id="seasons-title"`) || !strings.Contains(body, "Temporada 1") {
		t.Fatalf("painel de temporadas ausente:\n%s", body)
	}
	if !strings.Contains(body, "Os Herdeiros") || !strings.Contains(body, "A Princesa") {
		t.Fatalf("episódios não listados")
	}
	if !strings.Contains(body, `episode is-watched`) {
		t.Fatalf("episódio visto não marcado")
	}
}

func TestMovieDetailHasNoSeasonsPanel(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau", MediaType: catalog.MediaMovie}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
	if strings.Contains(rec.Body.String(), `id="seasons-title"`) {
		t.Fatalf("filme não pode ter painel de temporadas")
	}
}

func TestSeriesProgressAndToggle(t *testing.T) {
	fake := &fakeCatalog{
		movies: []catalog.Movie{{ID: 1, Title: "A Casa do Dragão", MediaType: catalog.MediaSeries}},
		seasons: []catalog.Season{{Number: 1, Name: "Temporada 1", EpisodeCount: 3, Episodes: []catalog.Episode{
			{Season: 1, Number: 1, Name: "Herdeiros", Watched: true},
			{Season: 1, Number: 2, Name: "A Princesa"},
			{Season: 1, Number: 3, Name: "Segundo de Seu Nome"},
		}}},
	}
	srv := newServer(t, fake)

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
	body := rec.Body.String()

	if !strings.Contains(body, "1/3") {
		t.Fatalf("progresso não exibido:\n%s", body)
	}
	// próximo episódio = primeiro não visto
	if !strings.Contains(body, "T1E2") || !strings.Contains(body, "A Princesa") {
		t.Fatalf("próximo episódio errado")
	}
	// ceil(1/3) = 34%: com 1 de 3 a barra não pode parecer vazia
	if !strings.Contains(body, `width: 34%`) {
		t.Fatalf("barra de progresso proporcional ausente")
	}
	if !strings.Contains(body, `id="season-1"`) {
		t.Fatalf("temporada precisa de âncora para o redirect")
	}

	// marcar o episódio 2 como visto
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/movies/1/episodes",
		strings.NewReader("season=1&number=2&watched=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	if fake.episodeKey != "1-2" || !fake.episodeWatched {
		t.Fatalf("toggle = %q/%v", fake.episodeKey, fake.episodeWatched)
	}
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "#season-1") {
		t.Fatalf("redirect deveria voltar para a temporada: %q", loc)
	}

	// desmarcar
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/movies/1/episodes",
		strings.NewReader("season=1&number=1&watched=0"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)
	if fake.episodeWatched {
		t.Fatalf("desmarcar deveria gravar watched=false")
	}
}

func TestEpisodeToggleRejectsBadParams(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, MediaType: catalog.MediaSeries}}})
	for _, body := range []string{"season=1&number=0&watched=1", "season=x&number=1&watched=1"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/movies/1/episodes", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		srv.Routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q: status = %d, want 400", body, rec.Code)
		}
	}
}

func TestEpisodeTogglePartialAvoidsReload(t *testing.T) {
	fake := &fakeCatalog{movies: []catalog.Movie{{ID: 1, MediaType: catalog.MediaSeries}}}
	srv := newServer(t, fake)

	// com X-Partial: 204, sem redirect — o JS atualiza na tela
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/movies/1/episodes", strings.NewReader("season=2&number=5&watched=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Partial", "1")
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if fake.episodeKey != "2-5" || !fake.episodeWatched {
		t.Fatalf("não gravou: %q/%v", fake.episodeKey, fake.episodeWatched)
	}

	// sem o header: redirect com âncora (fallback sem JS)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/movies/1/episodes", strings.NewReader("season=2&number=5&watched=0"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "#season-2") {
		t.Fatalf("fallback: status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestEpisodePageShowsAndSavesNotes(t *testing.T) {
	fake := &fakeCatalog{
		movies:  []catalog.Movie{{ID: 1, Title: "A Casa do Dragão", MediaType: catalog.MediaSeries}},
		episode: &catalog.Episode{Season: 1, Number: 2, Name: "O Príncipe Canalha", Runtime: 54, Watched: true, Rating: 9, Review: "Grande **episódio**."},
	}
	srv := newServer(t, fake)

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1/episodes/1/2", nil))
	body := rec.Body.String()

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(body, "O Príncipe Canalha") || !strings.Contains(body, "T1E2") {
		t.Fatalf("episódio não identificado")
	}
	if !strings.Contains(body, `<strong>episódio</strong>`) {
		t.Fatalf("resenha em markdown não renderizada")
	}
	if !strings.Contains(body, `id="e-rating"`) || !strings.Contains(body, `value="9"`) {
		t.Fatalf("nota não preenchida")
	}

	// salvar
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/movies/1/episodes/1/2",
		strings.NewReader("rating=8&review=Melhor%20até%20agora&spoiler=on"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	if fake.savedRating != 8 || fake.savedReview != "Melhor até agora" || !fake.savedSpoiler {
		t.Fatalf("salvou = %d/%q/%v", fake.savedRating, fake.savedReview, fake.savedSpoiler)
	}
}

func TestEpisodePageRejectsMovieAndMissing(t *testing.T) {
	// filme não tem episódio
	movie := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, MediaType: catalog.MediaMovie}}})
	rec := httptest.NewRecorder()
	movie.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1/episodes/1/1", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("filme: status = %d, want 404", rec.Code)
	}

	// episódio inexistente
	series := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, MediaType: catalog.MediaSeries}}})
	rec = httptest.NewRecorder()
	series.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1/episodes/9/9", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("inexistente: status = %d, want 404", rec.Code)
	}
}

func TestContinueWatchingStrip(t *testing.T) {
	fake := &fakeCatalog{
		movies: []catalog.Movie{{ID: 35, Title: "A Casa do Dragão"}},
		continueItems: []catalog.ContinueItem{{
			MovieID: 35, Title: "A Casa do Dragão", Season: 2, Number: 3,
			EpisodeName: "O Moinho Quebrado", Watched: 12, Total: 26,
		}},
	}
	srv := newServer(t, fake)

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))
	body := rec.Body.String()

	if !strings.Contains(body, `id="continue-title"`) {
		t.Fatalf("faixa de continuar assistindo ausente:\n%s", body)
	}
	if !strings.Contains(body, "/movies/35/episodes/2/3") {
		t.Fatalf("link deveria ir direto ao próximo episódio")
	}
	if !strings.Contains(body, "T2E3") || !strings.Contains(body, "12/26") {
		t.Fatalf("episódio ou progresso ausentes")
	}
	if !strings.Contains(body, `width: 47%`) && !strings.Contains(body, `width: 46%`) {
		t.Fatalf("barra proporcional ausente")
	}
}

func TestContinueWatchingHiddenWithFilters(t *testing.T) {
	fake := &fakeCatalog{
		movies:        []catalog.Movie{{ID: 1, Title: "Bacurau"}},
		continueItems: []catalog.ContinueItem{{MovieID: 35, Title: "Série", Season: 1, Number: 2, Watched: 1, Total: 10}},
	}
	srv := newServer(t, fake)

	// sem filtro: aparece
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))
	if !strings.Contains(rec.Body.String(), `id="continue-title"`) {
		t.Fatalf("deveria aparecer sem filtro")
	}

	// com filtro: some
	rec = httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?q=bacurau", nil))
	if strings.Contains(rec.Body.String(), `id="continue-title"`) {
		t.Fatalf("não deveria aparecer em resultado filtrado")
	}

	// página 2: some
	rec = httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?page=2", nil))
	if strings.Contains(rec.Body.String(), `id="continue-title"`) {
		t.Fatalf("não deveria aparecer na página 2")
	}
}

func TestSeasonToggle(t *testing.T) {
	fake := &fakeCatalog{
		movies: []catalog.Movie{{ID: 1, Title: "Série", MediaType: catalog.MediaSeries}},
		seasons: []catalog.Season{{Number: 2, Name: "Temporada 2", EpisodeCount: 2, Episodes: []catalog.Episode{
			{Season: 2, Number: 1, Name: "Um"},
			{Season: 2, Number: 2, Name: "Dois"},
		}}},
	}
	srv := newServer(t, fake)

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
	body := rec.Body.String()

	if !strings.Contains(body, "/movies/1/seasons/2") || !strings.Contains(body, "Marcar temporada como assistida") {
		t.Fatalf("controle de temporada ausente:\n%s", body)
	}
	if !strings.Contains(body, "0/2") {
		t.Fatalf("progresso da temporada ausente")
	}

	// marcar a temporada inteira
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/movies/1/seasons/2", strings.NewReader("watched=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || fake.seasonToggled != 2 || !fake.seasonWatched {
		t.Fatalf("toggle: status=%d season=%d watched=%v", rec.Code, fake.seasonToggled, fake.seasonWatched)
	}
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "#season-2") {
		t.Fatalf("redirect deveria voltar para a temporada: %q", loc)
	}

	// via X-Partial responde 204
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/movies/1/seasons/2", strings.NewReader("watched=0"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Partial", "1")
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || fake.seasonWatched {
		t.Fatalf("partial: status=%d watched=%v", rec.Code, fake.seasonWatched)
	}
}

func TestSeasonFullyWatchedOffersUnmark(t *testing.T) {
	fake := &fakeCatalog{
		movies: []catalog.Movie{{ID: 1, MediaType: catalog.MediaSeries}},
		seasons: []catalog.Season{{Number: 1, EpisodeCount: 1, Episodes: []catalog.Episode{
			{Season: 1, Number: 1, Name: "Um", Watched: true},
		}}},
	}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1", nil))
	body := rec.Body.String()

	if !strings.Contains(body, "Desmarcar temporada") {
		t.Fatalf("temporada completa deveria oferecer desmarcar:\n%s", body)
	}
	if !strings.Contains(body, `name="watched" value="0"`) {
		t.Fatalf("o form deveria pedir desmarcar")
	}
}

func TestPostersRequireAuth(t *testing.T) {
	srv := newServerWithAuth(t, &fakeCatalog{})
	srv.posterDir = t.TempDir()

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/posters/qualquer.jpg", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("status=%d location=%q, want 303 /login", rec.Code, rec.Header().Get("Location"))
	}
}

func TestPosterServedWithoutListing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ok.jpg"), []byte("jpg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := newServerWithAuth(t, &fakeCatalog{})
	srv.posterDir = dir

	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "tok"})
		srv.Routes().ServeHTTP(rec, req)
		return rec
	}

	rec := get("/posters/ok.jpg")
	if rec.Code != http.StatusOK || rec.Body.String() != "jpg" {
		t.Fatalf("pôster = %d %q", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("Cache-Control = %q, want immutable", cc)
	}

	for _, path := range []string{"/posters/", "/posters/sub/", "/posters/sub", "/posters/nada.jpg"} {
		if code := get(path).Code; code != http.StatusNotFound {
			t.Fatalf("%s = %d, want 404 (sem listagem)", path, code)
		}
	}
}

// Pôster fora da allowlist nunca chega no <img src>: //host faria o browser
// pedir a imagem no servidor do atacante.
func TestPosterURLAllowlist(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{
		{ID: 1, Title: "Protocolo relativo", Poster: "//evil.tld/x.jpg"},
		{ID: 2, Title: "Local", Poster: "/posters/ok.jpg"},
		{ID: 3, Title: "TMDB", Poster: "https://image.tmdb.org/t/p/w500/a.jpg"},
		{ID: 4, Title: "Legado", Poster: "Projetos/assets/posters/velho.jpg"},
	}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))
	body := rec.Body.String()

	if strings.Contains(body, "evil.tld") {
		t.Fatalf("pôster protocol-relative vazou para o HTML:\n%s", body)
	}
	for _, want := range []string{`src="/posters/ok.jpg"`, `src="https://image.tmdb.org/t/p/w500/a.jpg"`, `src="/posters/velho.jpg"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("faltou %s no HTML", want)
		}
	}
}

func TestCreateRejectsExternalPoster(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	form := url.Values{
		"title":  {"Bacurau"},
		"poster": {"//evil.tld/x.jpg"},
		"kind":   {"filmes"},
	}
	req := httptest.NewRequest(http.MethodPost, "/movies", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if fake.created.Poster != "" {
		t.Fatalf("pôster externo foi gravado: %q", fake.created.Poster)
	}
}

func TestPosterDetailPageIsSanitized(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{
		{ID: 9, Title: "Suspeito", Poster: "//evil.tld/x.jpg"},
	}})
	// Get devolve o primeiro da lista no fake.
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/9", nil))
	if strings.Contains(rec.Body.String(), "evil.tld") {
		t.Fatalf("ficha vazou pôster externo")
	}
}

func TestHTMLIsGzippedWhenAccepted(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}}})

	req := httptest.NewRequest(http.MethodGet, "/movies", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", rec.Header().Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("corpo não é gzip: %v", err)
	}
	body, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("ler gzip: %v", err)
	}
	if !strings.Contains(string(body), "<html") || !strings.Contains(string(body), "Bacurau") {
		t.Fatalf("corpo descomprimido inesperado:\n%s", body)
	}

	// Sem Accept-Encoding: corpo em claro.
	plain := httptest.NewRecorder()
	srv.Routes().ServeHTTP(plain, httptest.NewRequest(http.MethodGet, "/movies", nil))
	if enc := plain.Header().Get("Content-Encoding"); enc != "" {
		t.Fatalf("comprimiu sem o cliente pedir: %q", enc)
	}
	if !strings.Contains(plain.Body.String(), "<html") {
		t.Fatal("corpo deveria ser HTML em claro")
	}
}

func TestStaticAssetCacheAndETag(t *testing.T) {
	srv := newServer(t, &fakeCatalog{})

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/app.css", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("asset sem ETag")
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "max-age") {
		t.Fatalf("Cache-Control = %q", cc)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Fatalf("Content-Type = %q", ct)
	}

	// Revalidação: mesmo ETag volta 304 sem corpo.
	req := httptest.NewRequest(http.MethodGet, "/static/app.css", nil)
	req.Header.Set("If-None-Match", etag)
	again := httptest.NewRecorder()
	srv.Routes().ServeHTTP(again, req)
	if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Fatalf("revalidação = %d com %d bytes", again.Code, again.Body.Len())
	}

	// Imagem não é comprimida.
	img := httptest.NewRecorder()
	ireq := httptest.NewRequest(http.MethodGet, "/static/icon-192.png", nil)
	ireq.Header.Set("Accept-Encoding", "gzip")
	srv.Routes().ServeHTTP(img, ireq)
	if img.Code != http.StatusOK {
		t.Fatalf("ícone = %d", img.Code)
	}
	if enc := img.Header().Get("Content-Encoding"); enc != "" {
		t.Fatalf("png foi comprimido: %q", enc)
	}
}

// ?page= sem teto não pode virar OFFSET absurdo no banco.
func TestMoviesPageIsCapped(t *testing.T) {
	fake := &fakeCatalog{}
	srv := newServer(t, fake)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?page=999999999", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if fake.lastFilter.Offset > catalog.MaxPage*catalog.DefaultLimit {
		t.Fatalf("Offset = %d, acima do teto", fake.lastFilter.Offset)
	}
}

// Deploy de CSS/JS tem que furar o cache do navegador: a página referencia
// /static/arquivo?v=<hash>, e a URL com query continua servindo o arquivo.
func TestStaticAssetsAreVersioned(t *testing.T) {
	srv := newServer(t, &fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau"}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies", nil))
	body := rec.Body.String()

	for _, asset := range []string{"/static/app.css", "/static/movies.js"} {
		start := strings.Index(body, asset+"?v=")
		if start < 0 {
			t.Fatalf("asset sem versão: %s\n%s", asset, body)
		}
		end := strings.Index(body[start:], `"`)
		if end < 0 {
			t.Fatalf("URL do asset sem fechamento")
		}
		url := body[start : start+end]
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Fatalf("GET %s = %d, want 200 com conteúdo", url, rec.Code)
		}
	}
}

func newServerWithSearch(t *testing.T, cat Catalog, search Searcher) *Server {
	t.Helper()
	bundle, err := i18n.New("pt-BR")
	if err != nil {
		t.Fatalf("i18n.New() error = %v", err)
	}
	srv, err := New(cat, search, fakeSettings{}, bundle, "pt-BR", 1, "", nil, false)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return srv
}

func TestResyncMovieUsesTMDBID(t *testing.T) {
	cat := &fakeCatalog{movies: []catalog.Movie{{ID: 3, TMDBID: 99, Title: "Antigo", Year: 2000}}}
	search := fakeSearch{movie: tmdb.Movie{
		ID: 99, Title: "Novo título", OriginalTitle: "New Title", Overview: "Sinopse nova",
		ReleaseDate: "2001-05-01", Runtime: 120, OriginalLanguage: "en",
		Genres: []tmdb.Genre{{Name: "Drama"}, {Name: "Faroeste"}},
	}}
	srv := newServerWithSearch(t, cat, search)

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/movies/3/resync", nil))

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/movies/3/edit?flash=resynced" {
		t.Fatalf("status/Location = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if cat.appliedID != 3 {
		t.Fatalf("ApplyTMDB id = %d, want 3", cat.appliedID)
	}
	if cat.applied.Title != "Novo título" || cat.applied.Overview != "Sinopse nova" || cat.applied.TMDBID != 99 {
		t.Fatalf("dados aplicados = %+v", cat.applied)
	}
	if len(cat.applied.Genres) != 2 || cat.applied.Genres[0] != "Drama" {
		t.Fatalf("gêneros/tags do TMDB não foram aplicados: %+v", cat.applied.Genres)
	}
}

func TestResyncMovieSearchesWhenTMDBIDMissing(t *testing.T) {
	cat := &fakeCatalog{movies: []catalog.Movie{{ID: 4, Title: "Árvore", Year: 2000}}}
	search := fakeSearch{
		results: []tmdb.Movie{{ID: 7, Title: "Arvore", ReleaseDate: "1999-01-01"}, {ID: 8, Title: "Árvore", ReleaseDate: "2000-03-01"}},
		movie:   tmdb.Movie{ID: 8, Title: "Árvore", OriginalTitle: "Tree", Overview: "Sinopse", ReleaseDate: "2000-03-01"},
	}
	srv := newServerWithSearch(t, cat, search)

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/movies/4/resync", nil))

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/movies/4/edit?flash=resynced" {
		t.Fatalf("status/Location = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if cat.applied.TMDBID != 8 {
		t.Fatalf("tmdb id = %d, want 8 (melhor correspondência)", cat.applied.TMDBID)
	}
}

func TestResyncMovieFailureGoesBackToEdit(t *testing.T) {
	cat := &fakeCatalog{movies: []catalog.Movie{{ID: 5, Title: "Filme", Year: 2000}}}
	srv := newServerWithSearch(t, cat, fakeSearch{err: errors.New("tmdb fora")})

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/movies/5/resync", nil))

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/movies/5/edit?flash=resync_failed" {
		t.Fatalf("status/Location = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if cat.appliedID != 0 {
		t.Fatalf("não deveria aplicar dados em falha, id = %d", cat.appliedID)
	}
}
