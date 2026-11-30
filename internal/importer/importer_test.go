package importer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/tmdb"
)

func TestParseNetflixKeepsSeriesAndDedupes(t *testing.T) {
	csv := `Title,Date
Bacurau,2020-01-01
Bacurau,2020-02-02
Série X: Season 1: Episode 1,2020-01-03
Harry Potter and the Deathly Hallows: Part 1,2019-05-05
`
	source, entries, skipped, err := Parse(strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if source != SourceNetflix {
		t.Fatalf("source = %q", source)
	}
	if len(entries) != 3 || entries[0].Title != "Bacurau" || entries[1].Title != "Série X: Season 1: Episode 1" {
		t.Fatalf("entries = %+v", entries)
	}
	if !entries[0].Watched {
		t.Fatal("histórico da Netflix deveria importar como assistido")
	}
	if got := entries[0].WatchedOn.Format("2006-01-02"); got != "2020-01-01" {
		t.Fatalf("data = %s, want 2020-01-01", got)
	}
	if len(skipped) != 0 {
		t.Fatalf("séries não são mais descartadas no parse: %+v", skipped)
	}
}

func TestParseIMDbWatchlistSkipsTV(t *testing.T) {
	csv := `Const,Title,Year,Title Type
tt1,Bacurau,2019,Movie
tt2,Série,2020,TV Series
tt3,Curta,2021,Short
`
	source, entries, skipped, err := Parse(strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if source != SourceIMDb {
		t.Fatalf("source = %q", source)
	}
	if len(entries) != 2 || entries[0].Year != 2019 || entries[1].Title != "Curta" {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0].Watched {
		t.Fatal("watchlist não deveria importar como assistido")
	}
	if len(skipped) != 1 {
		t.Fatalf("skipped = %+v", skipped)
	}
}

func TestParseLetterboxd(t *testing.T) {
	csv := `Date,Name,Year,Letterboxd URI
2020-01-01,Bacurau,2019,https://letterboxd.com/film/bacurau/
`
	source, entries, _, err := Parse(strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if source != SourceLetterboxd || len(entries) != 1 {
		t.Fatalf("source=%q entries=%+v", source, entries)
	}
	if entries[0].Title != "Bacurau" || entries[0].Year != 2019 || entries[0].Watched {
		t.Fatalf("entry = %+v", entries[0])
	}
}

func TestParseGenericCSV(t *testing.T) {
	csv := `title,year,watched
Bacurau,2019,true
Aquarius,2016,0
`
	source, entries, _, err := Parse(strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if source != SourceGeneric || len(entries) != 2 {
		t.Fatalf("source=%q entries=%+v", source, entries)
	}
	if !entries[0].Watched || entries[1].Watched {
		t.Fatalf("watched: %+v", entries)
	}
}

func TestPickPrefersAccentAndYear(t *testing.T) {
	results := []tmdb.Movie{
		{ID: 1, Title: "Arvore", ReleaseDate: "1999-01-01"},
		{ID: 2, Title: "Árvore", ReleaseDate: "2000-01-01"},
	}
	if got, score, ok := pick(results, "arvore", 2000); !ok || got.ID != 2 || score < 10 {
		t.Fatalf("pick = %+v score=%d, want ID 2 com score alto", got, score)
	}
}

// ---------- runner ----------

type fakeSearch struct {
	results       []tmdb.Movie
	byQuery       map[string][]tmdb.Movie
	movie         tmdb.Movie
	tvResults     []tmdb.TVShow
	tvShow        tmdb.TVShow
	tvShows       map[int64]tmdb.TVShow
	seasons       map[int][]tmdb.Episode
	seasonsByShow map[int64]map[int][]tmdb.Episode
	err           error
}

func (f fakeSearch) Search(_ context.Context, query string, _ int) ([]tmdb.Movie, error) {
	if f.byQuery != nil {
		return f.byQuery[query], f.err
	}
	return f.results, f.err
}

func (f fakeSearch) Get(context.Context, int64) (tmdb.Movie, error) {
	return f.movie, f.err
}

func (f fakeSearch) SearchTV(context.Context, string) ([]tmdb.TVShow, error) {
	return f.tvResults, f.err
}

func (f fakeSearch) GetTV(_ context.Context, id int64) (tmdb.TVShow, error) {
	if f.tvShows != nil {
		return f.tvShows[id], f.err
	}
	return f.tvShow, f.err
}

func (f fakeSearch) GetSeason(_ context.Context, id int64, season int) ([]tmdb.Episode, error) {
	if f.seasonsByShow != nil {
		return f.seasonsByShow[id][season], f.err
	}
	return f.seasons[season], f.err
}

type fakeCat struct {
	existing        map[int64]bool
	existingSeries  map[int64]int64
	movies          []catalog.Movie
	created         []catalog.MovieInput
	states          []catalog.UserState
	seriesCreated   []catalog.SeriesInput
	watchedEpisodes []string
	fail            error
}

func (f *fakeCat) ByTMDBID(_ context.Context, _ string, _ int64, tmdbID int64) (catalog.Movie, error) {
	if id, ok := f.existingSeries[tmdbID]; ok {
		return catalog.Movie{ID: id, MediaType: catalog.MediaSeries}, nil
	}
	if f.existing[tmdbID] {
		return catalog.Movie{ID: 1}, nil
	}
	return catalog.Movie{}, catalog.ErrNotFound
}

func (f *fakeCat) List(context.Context, string, int64, catalog.Filter) ([]catalog.Movie, error) {
	return f.movies, f.fail
}

func (f *fakeCat) Create(_ context.Context, _ int64, in catalog.MovieInput) (int64, error) {
	if f.fail != nil {
		return 0, f.fail
	}
	f.created = append(f.created, in)
	return int64(10 + len(f.created)), nil
}

func (f *fakeCat) SetUserState(_ context.Context, _ int64, _ int64, st catalog.UserState) error {
	f.states = append(f.states, st)
	return f.fail
}

func (f *fakeCat) CreateSeries(_ context.Context, _ int64, in catalog.SeriesInput) (int64, error) {
	if f.fail != nil {
		return 0, f.fail
	}
	f.seriesCreated = append(f.seriesCreated, in)
	return 100, nil
}

func (f *fakeCat) SetEpisodeWatched(_ context.Context, _ int64, seriesID int64, season, number int, _ bool) error {
	if f.fail != nil {
		return f.fail
	}
	f.watchedEpisodes = append(f.watchedEpisodes, fmt.Sprintf("%d-%d-%d", seriesID, season, number))
	return nil
}

func TestRunImportsWatchedMovie(t *testing.T) {
	search := fakeSearch{
		results: []tmdb.Movie{{ID: 5, Title: "Bacurau", ReleaseDate: "2019-08-01"}},
		movie:   tmdb.Movie{ID: 5, Title: "Bacurau", Overview: "Sinopse", ReleaseDate: "2019-08-01"},
	}
	cat := &fakeCat{existing: map[int64]bool{7: true}}
	runner := Runner{Cat: cat, Search: search, Locale: "pt-BR", Write: true, Workers: 1}

	report := runner.Run(context.Background(), 1, []Entry{
		{Title: "Bacurau", Year: 2019, Watched: true},
	})

	if report.Imported != 1 || len(cat.created) != 1 || len(cat.states) != 1 || cat.states[0].Status != "watched" {
		t.Fatalf("report=%+v created=%+v states=%+v", report, cat.created, cat.states)
	}
	if cat.created[0].Overview != "Sinopse" || cat.created[0].TMDBID != 5 {
		t.Fatalf("movie input = %+v", cat.created[0])
	}
}

func TestMovieMatchFallsBackToUnaccentedQuery(t *testing.T) {
	e := Entry{Title: "A Família Mitchell e a Revolta das Máquinas", Watched: true}
	search := fakeSearch{byQuery: map[string][]tmdb.Movie{
		fold(e.Title): {{ID: 501929, Title: "A Família Mitchell e a Revolta das Máquinas", ReleaseDate: "2021-04-22"}},
	}}
	runner := Runner{Search: search}
	movie, ok, err := runner.matchMovie(context.Background(), e)
	if err != nil || !ok {
		t.Fatalf("matchMovie = %v, %v, %v", movie, ok, err)
	}
	if movie.ID != 501929 {
		t.Fatalf("id = %d, want 501929", movie.ID)
	}
}

func TestMatchEpisodeBySeasonAndName(t *testing.T) {
	seasons := []catalog.Season{{Number: 3, Episodes: []catalog.Episode{{Season: 3, Number: 3, Name: "Vagalumes"}}}}
	if ep, ok := matchEpisode(Entry{Title: "Teen Wolf: Temporada 3: Vagalumes"}, seasons); !ok || ep.Number != 3 {
		t.Fatalf("matchEpisode = %+v, %v", ep, ok)
	}
}

func TestMatchEpisodeByLastSegment(t *testing.T) {
	seasons := []catalog.Season{{Number: 6, Episodes: []catalog.Episode{
		{Season: 6, Number: 11, Name: "Frightening Monsters, Parte 3"},
	}}}
	entry := Entry{Title: "STEEL BALL RUN JoJo’s Bizarre Adventure: 2.ª–3.ª ETAPA: Frightening Monsters, Parte 3"}
	if ep, ok := matchEpisode(entry, seasons); !ok || ep.Number != 11 {
		t.Fatalf("matchEpisode = %+v, %v", ep, ok)
	}
}

func TestMatchEpisodeByAirDate(t *testing.T) {
	seasons := []catalog.Season{{Number: 34, Episodes: []catalog.Episode{
		{Season: 34, Number: 44, Name: "Episódio 44", AirDate: "2026-11-02"},
	}}}
	entry := Entry{Title: "Raw: 2026: 2 de novembro de 2026", WatchedOn: time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)}
	if ep, ok := matchEpisode(entry, seasons); !ok || ep.Number != 44 {
		t.Fatalf("matchEpisode = %+v, %v", ep, ok)
	}
}

func TestRunImportsSeriesAndMarksEpisode(t *testing.T) {
	show := tmdb.TVShow{ID: 77, Name: "Lobo Adolescente", Seasons: []tmdb.Season{{Number: 1, EpisodeCount: 1}}}
	search := fakeSearch{
		tvResults: []tmdb.TVShow{{ID: 77, Name: "Lobo Adolescente"}},
		tvShow:    show,
		seasons:   map[int][]tmdb.Episode{1: {{Number: 1, Name: "Lua dos lobos"}}},
	}
	cat := &fakeCat{existing: map[int64]bool{}}
	runner := Runner{Cat: cat, Search: search, Locale: "pt-BR", Write: true, Workers: 1}

	report := runner.Run(context.Background(), 1, []Entry{
		{Title: "Teen Wolf: Temporada 1: Lua dos lobos", Watched: true},
	})

	if report.Imported != 1 {
		t.Fatalf("report = %+v", report)
	}
	if len(cat.seriesCreated) != 1 || cat.seriesCreated[0].TMDBID != 77 {
		t.Fatalf("série criada = %+v", cat.seriesCreated)
	}
	if len(cat.watchedEpisodes) != 1 || cat.watchedEpisodes[0] != "100-1-1" {
		t.Fatalf("episódios marcados = %v", cat.watchedEpisodes)
	}
}

func TestRunExistingSeriesIsSkippedButMarksEpisode(t *testing.T) {
	show := tmdb.TVShow{ID: 77, Name: "Lobo Adolescente", Seasons: []tmdb.Season{{Number: 1, EpisodeCount: 1}}}
	search := fakeSearch{
		tvResults: []tmdb.TVShow{{ID: 77, Name: "Lobo Adolescente"}},
		tvShow:    show,
		seasons:   map[int][]tmdb.Episode{1: {{Number: 1, Name: "Lua dos lobos"}}},
	}
	cat := &fakeCat{existing: map[int64]bool{}, existingSeries: map[int64]int64{77: 55}}
	runner := Runner{Cat: cat, Search: search, Locale: "pt-BR", Write: true, Workers: 1}

	report := runner.Run(context.Background(), 1, []Entry{
		{Title: "Teen Wolf: Temporada 1: Lua dos lobos", Watched: true},
	})

	if report.Imported != 0 || report.Skipped != 1 {
		t.Fatalf("série existente deveria contar como skipped: %+v", report)
	}
	if len(cat.seriesCreated) != 0 {
		t.Fatalf("não deveria recriar a série: %+v", cat.seriesCreated)
	}
	if len(cat.watchedEpisodes) != 1 || cat.watchedEpisodes[0] != "55-1-1" {
		t.Fatalf("episódio não foi marcado na série existente: %v", cat.watchedEpisodes)
	}
}

func TestRunSeriesPrefersCandidateWithMatchingEpisode(t *testing.T) {
	old := tmdb.TVShow{ID: 1, Name: "Rebelde", Seasons: []tmdb.Season{{Number: 1, EpisodeCount: 1}}}
	right := tmdb.TVShow{ID: 2, Name: "Rebelde", Seasons: []tmdb.Season{{Number: 1, EpisodeCount: 1}}}
	search := fakeSearch{
		tvResults: []tmdb.TVShow{{ID: 1, Name: "Rebelde"}, {ID: 2, Name: "Rebelde"}},
		tvShows:   map[int64]tmdb.TVShow{1: old, 2: right},
		seasonsByShow: map[int64]map[int][]tmdb.Episode{
			1: {1: {{Number: 1, Name: "Sejam todes bem-vindes"}}},
			2: {1: {{Number: 1, Name: "Capítulo 1"}}},
		},
	}
	cat := &fakeCat{existing: map[int64]bool{}}
	runner := Runner{Cat: cat, Search: search, Locale: "pt-BR", Write: true, Workers: 1}

	report := runner.Run(context.Background(), 1, []Entry{{Title: "Rebelde: Capítulo 1", Watched: true}})
	if report.Imported != 1 || len(cat.seriesCreated) != 1 || cat.seriesCreated[0].TMDBID != 2 {
		t.Fatalf("report=%+v séries=%+v", report, cat.seriesCreated)
	}
}

func TestRunSkipsExistingMovieWithoutTMDBID(t *testing.T) {
	search := fakeSearch{
		results: []tmdb.Movie{{ID: 5, Title: "Bacurau", ReleaseDate: "2019-08-01"}},
		movie:   tmdb.Movie{ID: 5, Title: "Bacurau", ReleaseDate: "2019-08-01"},
	}
	cat := &fakeCat{
		existing: map[int64]bool{},
		movies:   []catalog.Movie{{ID: 1, Title: "Bacurau", Year: 2019, MediaType: catalog.MediaMovie}},
	}
	runner := Runner{Cat: cat, Search: search, Locale: "pt-BR", Write: true, Workers: 1}

	report := runner.Run(context.Background(), 1, []Entry{{Title: "Bacurau", Year: 2019, Watched: true}})
	if report.Skipped != 1 || len(cat.created) != 0 {
		t.Fatalf("deveria pular pelo título/ano: report=%+v created=%+v", report, cat.created)
	}
	if !strings.Contains(report.Lines[0].Detail, "sem tmdb_id") {
		t.Fatalf("detail = %q", report.Lines[0].Detail)
	}
}

func TestRunCreatesWhenYearDiffers(t *testing.T) {
	search := fakeSearch{
		results: []tmdb.Movie{{ID: 5, Title: "Bacurau", ReleaseDate: "2019-08-01"}},
		movie:   tmdb.Movie{ID: 5, Title: "Bacurau", ReleaseDate: "2019-08-01"},
	}
	cat := &fakeCat{
		existing: map[int64]bool{},
		movies:   []catalog.Movie{{ID: 1, Title: "Bacurau", Year: 2018, MediaType: catalog.MediaMovie}},
	}
	runner := Runner{Cat: cat, Search: search, Locale: "pt-BR", Write: true, Workers: 1}

	report := runner.Run(context.Background(), 1, []Entry{{Title: "Bacurau", Year: 2019, Watched: true}})
	if report.Imported != 1 || len(cat.created) != 1 {
		t.Fatalf("ano diferente deveria criar: report=%+v created=%+v", report, cat.created)
	}
}

func TestRunReusesSeriesWithoutTMDBID(t *testing.T) {
	show := tmdb.TVShow{ID: 77, Name: "Lobo Adolescente", FirstAirDate: "2011-06-05", Seasons: []tmdb.Season{{Number: 1, EpisodeCount: 1}}}
	search := fakeSearch{
		tvResults: []tmdb.TVShow{{ID: 77, Name: "Lobo Adolescente"}},
		tvShow:    show,
		seasons:   map[int][]tmdb.Episode{1: {{Number: 1, Name: "Lua dos lobos"}}},
	}
	cat := &fakeCat{
		existing: map[int64]bool{},
		movies:   []catalog.Movie{{ID: 99, Title: "Lobo Adolescente", Year: 2011, MediaType: catalog.MediaSeries}},
	}
	runner := Runner{Cat: cat, Search: search, Locale: "pt-BR", Write: true, Workers: 1}

	report := runner.Run(context.Background(), 1, []Entry{{Title: "Teen Wolf: Temporada 1: Lua dos lobos", Watched: true}})
	if report.Skipped != 1 || len(cat.seriesCreated) != 0 {
		t.Fatalf("deveria reutilizar a série existente: report=%+v created=%+v", report, cat.seriesCreated)
	}
	if len(cat.watchedEpisodes) != 1 || cat.watchedEpisodes[0] != "99-1-1" {
		t.Fatalf("episódio deveria ser marcado na série 99: %v", cat.watchedEpisodes)
	}
}

func TestRunDryRunDoesNotWrite(t *testing.T) {
	search := fakeSearch{results: []tmdb.Movie{{ID: 5, Title: "Bacurau"}}, movie: tmdb.Movie{ID: 5, Title: "Bacurau"}}
	cat := &fakeCat{existing: map[int64]bool{}}
	runner := Runner{Cat: cat, Search: search, Locale: "pt-BR", Write: false, Workers: 1}

	report := runner.Run(context.Background(), 1, []Entry{{Title: "Bacurau", Watched: true}})
	if report.Imported != 1 || len(cat.created) != 0 {
		t.Fatalf("dry-run gravou: report=%+v created=%+v", report, cat.created)
	}
	if report.Lines[0].Status != StatusWouldImport {
		t.Fatalf("status = %q", report.Lines[0].Status)
	}
}

func TestRunSkipExisting(t *testing.T) {
	search := fakeSearch{
		results: []tmdb.Movie{{ID: 7, Title: "Bacurau"}},
		movie:   tmdb.Movie{ID: 7, Title: "Bacurau"},
	}
	cat := &fakeCat{existing: map[int64]bool{7: true}}
	runner := Runner{Cat: cat, Search: search, Locale: "pt-BR", Write: true, Workers: 1}

	report := runner.Run(context.Background(), 1, []Entry{{Title: "Bacurau", Watched: true}})
	if report.Skipped != 1 || len(cat.created) != 0 || len(cat.states) != 0 {
		t.Fatalf("report=%+v created=%+v states=%+v", report, cat.created, cat.states)
	}
}

func TestRunNotFound(t *testing.T) {
	cat := &fakeCat{existing: map[int64]bool{}}
	runner := Runner{Cat: cat, Search: fakeSearch{}, Locale: "pt-BR", Write: true, Workers: 1}
	report := runner.Run(context.Background(), 1, []Entry{{Title: "Inexistente"}})
	if report.NotFound != 1 || report.Lines[0].Status != StatusNotFound {
		t.Fatalf("report = %+v", report)
	}
}

func TestRunFailureKeepsGoing(t *testing.T) {
	search := fakeSearch{results: []tmdb.Movie{{ID: 5, Title: "A"}}, movie: tmdb.Movie{ID: 5, Title: "A"}}
	cat := &fakeCat{existing: map[int64]bool{}, fail: errors.New("db fora")}
	runner := Runner{Cat: cat, Search: search, Locale: "pt-BR", Write: true, Workers: 1}
	report := runner.Run(context.Background(), 1, []Entry{{Title: "A"}, {Title: "B"}})
	if report.Failed != 2 {
		t.Fatalf("report = %+v", report)
	}
}
