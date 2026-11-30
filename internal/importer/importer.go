// Package importer importa histórico e listas de "para assistir" a partir de
// CSV exportado por serviços que não têm API pública (Netflix, IMDb,
// Letterboxd). O casamento com o TMDB é o mesmo para todos os formatos.
package importer

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/tmdb"
	"golang.org/x/text/unicode/norm"
)

// Source é o serviço de origem detectado pelo cabeçalho do CSV.
type Source string

const (
	SourceNetflix    Source = "netflix"
	SourceIMDb       Source = "imdb"
	SourceLetterboxd Source = "letterboxd"
	SourceGeneric    Source = "generic"
)

// Entry é uma linha aproveitável do arquivo.
type Entry struct {
	Title   string
	Year    int
	Watched bool
}

// Skipped conta o que foi lido mas não dá para importar (série no histórico,
// linha sem título etc.).
type Skipped struct {
	Title  string
	Reason string
}

// seriesLineRe pega "Série: Temporada 1: Episódio 2" do histórico da Netflix.
// "Part 1" fica de fora de propósito: existem filmes com "Part 1" no título.
var seriesLineRe = regexp.MustCompile(`(?i):\s*(season|temporada|episode|episódio|episodio)\s*\d+`)

// Parse identifica o formato pelo cabeçalho e devolve as entradas deduplicadas.
func Parse(r io.Reader) (Source, []Entry, []Skipped, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true

	rows, err := cr.ReadAll()
	if err != nil {
		return "", nil, nil, fmt.Errorf("ler csv: %w", err)
	}
	if len(rows) < 2 {
		return "", nil, nil, fmt.Errorf("csv vazio ou sem linhas de dados")
	}

	cols := headerIndex(rows[0])
	source := detectSource(cols)
	entries := make([]Entry, 0, len(rows)-1)
	skipped := make([]Skipped, 0)
	seen := make(map[string]bool, len(rows)-1)

	for _, row := range rows[1:] {
		e, skipReason, ok := entryFor(source, cols, row)
		if !ok {
			if skipReason != "" {
				skipped = append(skipped, Skipped{Title: cell(row, idx(cols, "title")), Reason: skipReason})
			}
			continue
		}
		key := fold(e.Title) + "|" + strconv.Itoa(e.Year)
		if seen[key] {
			continue
		}
		seen[key] = true
		entries = append(entries, e)
	}
	return source, entries, skipped, nil
}

// headerIndex normaliza o cabeçalho (BOM, caixa, espaços).
func headerIndex(header []string) map[string]int {
	cols := make(map[string]int, len(header))
	for i, name := range header {
		name = strings.TrimSpace(strings.TrimPrefix(name, "\ufeff"))
		cols[strings.ToLower(name)] = i
	}
	return cols
}

func detectSource(cols map[string]int) Source {
	switch {
	case has(cols, "const"):
		return SourceIMDb
	case has(cols, "letterboxd uri"):
		return SourceLetterboxd
	case has(cols, "start time utc"), has(cols, "date") && has(cols, "title"):
		return SourceNetflix
	}
	return SourceGeneric
}

func has(cols map[string]int, key string) bool {
	_, ok := cols[key]
	return ok
}

// idx devolve -1 quando a coluna não existe. Sem isso, o zero value de um
// map lookup leria a primeira coluna como se fosse a coluna pedida.
func idx(cols map[string]int, key string) int {
	if i, ok := cols[key]; ok {
		return i
	}
	return -1
}

func entryFor(source Source, cols map[string]int, row []string) (Entry, string, bool) {
	switch source {
	case SourceNetflix:
		title := strings.TrimSpace(cell(row, idx(cols, "title")))
		if title == "" {
			return Entry{}, "", false
		}
		if seriesLineRe.MatchString(title) {
			return Entry{}, "series", false
		}
		return Entry{Title: title, Watched: true}, "", true

	case SourceIMDb:
		title := strings.TrimSpace(cell(row, idx(cols, "title")))
		if title == "" {
			return Entry{}, "", false
		}
		kind := strings.ToLower(strings.TrimSpace(cell(row, idx(cols, "title type"))))
		if strings.Contains(kind, "series") || strings.Contains(kind, "episode") {
			return Entry{}, "series", false
		}
		return Entry{Title: title, Year: parseYear(cell(row, idx(cols, "year")))}, "", true

	case SourceLetterboxd:
		title := strings.TrimSpace(cell(row, idx(cols, "name")))
		if title == "" {
			return Entry{}, "", false
		}
		return Entry{Title: title, Year: parseYear(cell(row, idx(cols, "year")))}, "", true
	}

	// Genérico: title/name + year, com watched/status assistido opcional.
	title := strings.TrimSpace(cell(row, idx(cols, "title")))
	if title == "" {
		title = strings.TrimSpace(cell(row, idx(cols, "name")))
	}
	if title == "" {
		return Entry{}, "", false
	}
	watched := false
	for _, key := range []string{"watched", "assistido", "status"} {
		value := strings.ToLower(strings.TrimSpace(cell(row, idx(cols, key))))
		if value == "1" || value == "true" || value == "yes" || value == "watched" || value == "assistido" {
			watched = true
		}
	}
	return Entry{Title: title, Year: parseYear(cell(row, idx(cols, "year"))), Watched: watched}, "", true
}

// cell devolve a coluna pelo índice; índice ausente vira "".
func cell(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return row[idx]
}

// parseYear aceita "2021" e "2021-05-01"; qualquer outra coisa vira 0.
func parseYear(raw string) int {
	raw = strings.TrimSpace(raw)
	if len(raw) < 4 {
		return 0
	}
	year, _ := strconv.Atoi(raw[:4])
	if year < 1888 || year > 2200 {
		return 0
	}
	return year
}

// ---------- execução ----------

type Searcher interface {
	Search(ctx context.Context, query string, year int) ([]tmdb.Movie, error)
	Get(ctx context.Context, id int64) (tmdb.Movie, error)
}

type Catalog interface {
	ByTMDBID(ctx context.Context, locale string, userID, tmdbID int64) (catalog.Movie, error)
	Create(ctx context.Context, userID int64, in catalog.MovieInput) (int64, error)
	SetUserState(ctx context.Context, userID, movieID int64, st catalog.UserState) error
}

// Status é o resultado de uma entrada.
type Status string

const (
	StatusImported    Status = "imported"
	StatusWouldImport Status = "would_import"
	StatusSkipped     Status = "skipped"
	StatusNotFound    Status = "not_found"
	StatusFailed      Status = "failed"
)

// Line é o resultado de uma entrada, na ordem do arquivo.
type Line struct {
	Entry
	Matched string // título que veio do TMDB
	TMDBID  int64
	Status  Status
	Detail  string // mensagem curta (motivo de skip/erro)
}

// Report resume a execução.
type Report struct {
	Total    int
	Imported int
	Skipped  int
	NotFound int
	Failed   int
	Lines    []Line
}

// Runner casa as entradas com o TMDB e grava no catálogo.
type Runner struct {
	Cat     Catalog
	Search  Searcher
	Locale  string
	Workers int  // 0 usa 4
	Write   bool // false faz só o preview (sem gravar)
}

// Run processa as entradas em paralelo, mantendo a ordem do arquivo.
func (rn Runner) Run(ctx context.Context, userID int64, entries []Entry) Report {
	workers := rn.Workers
	if workers <= 0 {
		workers = 4
	}
	if workers > len(entries) {
		workers = len(entries)
	}
	if workers < 1 {
		workers = 1
	}

	lines := make([]Line, len(entries))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				lines[idx] = rn.importOne(ctx, userID, entries[idx])
			}
		}()
	}
	for i := range entries {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	report := Report{Total: len(entries), Lines: lines}
	for _, line := range lines {
		switch line.Status {
		case StatusImported, StatusWouldImport:
			report.Imported++
		case StatusSkipped:
			report.Skipped++
		case StatusNotFound:
			report.NotFound++
		case StatusFailed:
			report.Failed++
		}
	}
	return report
}

func (rn Runner) importOne(ctx context.Context, userID int64, e Entry) Line {
	line := Line{Entry: e}

	match, err := rn.match(ctx, e)
	if err != nil {
		line.Status = StatusFailed
		line.Detail = err.Error()
		return line
	}
	if match.ID == 0 {
		line.Status = StatusNotFound
		return line
	}
	line.Matched = match.Title
	line.TMDBID = match.ID

	if _, err := rn.Cat.ByTMDBID(ctx, rn.Locale, userID, match.ID); err == nil {
		line.Status = StatusSkipped
		line.Detail = "já está na biblioteca"
		return line
	} else if !isNotFound(err) {
		line.Status = StatusFailed
		line.Detail = err.Error()
		return line
	}

	if !rn.Write {
		line.Status = StatusWouldImport
		return line
	}

	id, err := rn.Cat.Create(ctx, userID, movieInput(match))
	if err != nil {
		line.Status = StatusFailed
		line.Detail = err.Error()
		return line
	}
	if e.Watched {
		// Só chamamos SetUserState em filme recém-criado (planned), então não
		// há nota/resenha para sobrescrever.
		if err := rn.Cat.SetUserState(ctx, userID, id, catalog.UserState{Status: "watched"}); err != nil {
			line.Status = StatusFailed
			line.Detail = err.Error()
			return line
		}
	}
	line.Status = StatusImported
	return line
}

// match busca no TMDB e prefere o resultado com título/ano mais próximos.
func (rn Runner) match(ctx context.Context, e Entry) (tmdb.Movie, error) {
	if rn.Search == nil {
		return tmdb.Movie{}, fmt.Errorf("TMDB não configurado")
	}
	results, err := rn.Search.Search(ctx, e.Title, e.Year)
	if err != nil {
		return tmdb.Movie{}, err
	}
	if len(results) == 0 && e.Year > 0 {
		results, err = rn.Search.Search(ctx, e.Title, 0)
		if err != nil {
			return tmdb.Movie{}, err
		}
	}
	match, ok := pick(results, e.Title, e.Year)
	if !ok {
		return tmdb.Movie{}, nil
	}
	// O detalhe traz gêneros/tags, duração e a sinopse completa.
	if full, err := rn.Search.Get(ctx, match.ID); err == nil {
		return full, nil
	}
	return match, nil
}

// pick escolhe a melhor correspondência; empate fica com o primeiro.
func pick(results []tmdb.Movie, title string, year int) (tmdb.Movie, bool) {
	want := fold(title)
	best, bestScore := -1, -1
	for i, m := range results {
		score := 0
		if fold(m.Title) == want || fold(m.OriginalTitle) == want {
			score += 10
		}
		if year > 0 && yearOf(m.ReleaseDate) == year {
			score += 5
		}
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		return tmdb.Movie{}, false
	}
	return results[best], true
}

func movieInput(m tmdb.Movie) catalog.MovieInput {
	title := m.Title
	if title == "" {
		title = m.OriginalTitle
	}
	poster := ""
	if m.PosterPath != "" {
		poster = "https://image.tmdb.org/t/p/w500" + m.PosterPath
	}
	genres := make([]string, 0, len(m.Genres))
	for _, g := range m.Genres {
		if name := strings.TrimSpace(g.Name); name != "" {
			genres = append(genres, name)
		}
	}
	return catalog.MovieInput{
		Title:         title,
		OriginalTitle: m.OriginalTitle,
		Year:          yearOf(m.ReleaseDate),
		Runtime:       m.Runtime,
		Overview:      m.Overview,
		Poster:        poster,
		Kind:          "filmes",
		TMDBID:        m.ID,
		Language:      m.OriginalLanguage,
		Genres:        genres,
	}
}

func fold(s string) string {
	s = norm.NFD.String(strings.ToLower(strings.TrimSpace(s)))
	var b strings.Builder
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isNotFound(err error) bool {
	return errors.Is(err, catalog.ErrNotFound)
}

func yearOf(date string) int {
	if len(date) < 4 {
		return 0
	}
	year, _ := strconv.Atoi(date[:4])
	return year
}
