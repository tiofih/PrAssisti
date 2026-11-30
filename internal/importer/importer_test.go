package importer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/tmdb"
)

func TestParseNetflixSkipsSeriesAndDedupes(t *testing.T) {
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
	if len(entries) != 2 || entries[0].Title != "Bacurau" || entries[1].Title != "Harry Potter and the Deathly Hallows: Part 1" {
		t.Fatalf("entries = %+v", entries)
	}
	if !entries[0].Watched {
		t.Fatal("histórico da Netflix deveria importar como assistido")
	}
	if len(skipped) != 1 || skipped[0].Reason != "series" {
		t.Fatalf("skipped = %+v", skipped)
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
	if got, ok := pick(results, "arvore", 2000); !ok || got.ID != 2 {
		t.Fatalf("pick = %+v, want ID 2", got)
	}
}

// ---------- runner ----------

type fakeSearch struct {
	results []tmdb.Movie
	movie   tmdb.Movie
	err     error
}

func (f fakeSearch) Search(context.Context, string, int) ([]tmdb.Movie, error) {
	return f.results, f.err
}

func (f fakeSearch) Get(context.Context, int64) (tmdb.Movie, error) {
	return f.movie, f.err
}

type fakeCat struct {
	existing map[int64]bool
	created  []catalog.MovieInput
	states   []catalog.UserState
	fail     error
}

func (f *fakeCat) ByTMDBID(_ context.Context, _ string, _ int64, tmdbID int64) (catalog.Movie, error) {
	if f.existing[tmdbID] {
		return catalog.Movie{ID: 1}, nil
	}
	return catalog.Movie{}, catalog.ErrNotFound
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

func TestRunImportsWatchedAndSkipsExisting(t *testing.T) {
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
