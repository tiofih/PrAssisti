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
	"time"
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
	Title     string
	Year      int
	Watched   bool
	WatchedOn time.Time // data do histórico da Netflix (zero nos outros)
}

// Skipped conta o que foi lido mas não dá para importar.
type Skipped struct {
	Title  string
	Reason string
}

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
		date := cell(row, idx(cols, "date"))
		if date == "" {
			date = cell(row, idx(cols, "start time utc"))
		}
		return Entry{Title: title, Watched: true, WatchedOn: parseDate(date)}, "", true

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

var dateLayouts = []string{
	"01/02/06", // Netflix: 11/29/26
	"01/02/2006",
	"2006-01-02",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05Z",
}

func parseDate(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t
		}
	}
	return time.Time{}
}

// ---------- execução ----------

type Searcher interface {
	Search(ctx context.Context, query string, year int) ([]tmdb.Movie, error)
	Get(ctx context.Context, id int64) (tmdb.Movie, error)
	SearchTV(ctx context.Context, query string) ([]tmdb.TVShow, error)
	GetTV(ctx context.Context, id int64) (tmdb.TVShow, error)
	GetSeason(ctx context.Context, id int64, season int) ([]tmdb.Episode, error)
}

type Catalog interface {
	ByTMDBID(ctx context.Context, locale string, userID, tmdbID int64) (catalog.Movie, error)
	List(ctx context.Context, locale string, userID int64, f catalog.Filter) ([]catalog.Movie, error)
	Create(ctx context.Context, userID int64, in catalog.MovieInput) (int64, error)
	SetUserState(ctx context.Context, userID, movieID int64, st catalog.UserState) error
	CreateSeries(ctx context.Context, userID int64, in catalog.SeriesInput) (int64, error)
	SetEpisodeWatched(ctx context.Context, userID, seriesID int64, season, number int, watched bool) error
}

// Status é o resultado de uma entrada.
type Status string

const (
	StatusImported    Status = "imported"
	StatusWouldImport Status = "would_import"
	StatusSkipped     Status = "skipped"
	StatusNotFound    Status = "not_found"
	StatusFailed      Status = "failed"

	// statusTrySeries é interno: o filme não casou, tenta série depois.
	statusTrySeries Status = "try_series"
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

// Run processa os filmes em paralelo e as séries agrupadas (para não criar a
// mesma série várias vezes), mantendo a ordem do arquivo no relatório.
func (rn Runner) Run(ctx context.Context, userID int64, entries []Entry) Report {
	lines := make([]Line, len(entries))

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
	jobs := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				lines[idx] = rn.importMovie(ctx, userID, entries[idx])
			}
		}()
	}
	for i := range entries {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	// O que não casou como filme e parece série ("Série: Episódio") vai para
	// um segundo passo agrupado por título de série.
	groups := make(map[string][]int)
	order := make([]string, 0)
	for i, line := range lines {
		if line.Status != statusTrySeries {
			continue
		}
		prefix := seriesPrefix(entries[i].Title)
		if prefix == "" {
			lines[i] = Line{Entry: entries[i], Status: StatusNotFound}
			continue
		}
		if _, ok := groups[prefix]; !ok {
			order = append(order, prefix)
		}
		groups[prefix] = append(groups[prefix], i)
	}
	for _, prefix := range order {
		rn.importSeriesGroup(ctx, userID, prefix, groups[prefix], entries, lines)
	}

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

func (rn Runner) importMovie(ctx context.Context, userID int64, e Entry) Line {
	line := Line{Entry: e}

	match, ok, err := rn.matchMovie(ctx, e)
	if err != nil {
		line.Status = StatusFailed
		line.Detail = err.Error()
		return line
	}
	if !ok {
		if seriesPrefix(e.Title) != "" {
			line.Status = statusTrySeries
		} else {
			line.Status = StatusNotFound
		}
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

	// Filme adicionado manualmente/via vault pode não ter tmdb_id; sem esta
	// checagem por título+ano o import criava uma duplicata.
	if existing, found, err := rn.findExistingMovie(ctx, userID, match); err != nil {
		line.Status = StatusFailed
		line.Detail = err.Error()
		return line
	} else if found {
		line.Status = StatusSkipped
		line.Matched = existing.Title
		line.TMDBID = existing.TMDBID
		line.Detail = fmt.Sprintf("já existe (id %d, sem tmdb_id); use o ressync para vincular", existing.ID)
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

// matchMovie tenta o título como veio e depois sem acento/caixa (o TMDB é
// sensível a acento em algumas buscas) e só aceita um resultado confiável.
func (rn Runner) matchMovie(ctx context.Context, e Entry) (tmdb.Movie, bool, error) {
	if rn.Search == nil {
		return tmdb.Movie{}, false, fmt.Errorf("TMDB não configurado")
	}
	queries := []string{e.Title}
	if folded := fold(e.Title); folded != e.Title {
		queries = append(queries, folded)
	}
	for _, query := range queries {
		results, err := rn.Search.Search(ctx, query, e.Year)
		if err != nil {
			return tmdb.Movie{}, false, err
		}
		if len(results) == 0 && e.Year > 0 {
			results, err = rn.Search.Search(ctx, query, 0)
			if err != nil {
				return tmdb.Movie{}, false, err
			}
		}
		if len(results) == 0 {
			continue
		}
		match, score, ok := pick(results, e.Title, e.Year)
		if ok && (score >= 10 || len(results) == 1) {
			// O detalhe traz gêneros/tags, duração e a sinopse completa.
			if full, err := rn.Search.Get(ctx, match.ID); err == nil && full.ID > 0 {
				return full, true, nil
			}
			return match, true, nil
		}
	}
	return tmdb.Movie{}, false, nil
}

// pick escolhe a melhor correspondência e devolve o score (10 = título igual,
// 5 = mesmo ano). Empate fica com o primeiro.
func pick(results []tmdb.Movie, title string, year int) (tmdb.Movie, int, bool) {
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
		return tmdb.Movie{}, 0, false
	}
	return results[best], bestScore, true
}

// ---------- séries ----------

type seriesMatch struct {
	show    tmdb.TVShow
	seasons []catalog.Season
	matched map[int]catalog.Episode
	score   int
}

func (rn Runner) importSeriesGroup(ctx context.Context, userID int64, prefix string, idxs []int, entries []Entry, lines []Line) {
	shows, err := rn.Search.SearchTV(ctx, prefix)
	if err != nil {
		markSeriesFailed(lines, entries, idxs, err)
		return
	}
	if len(shows) == 0 {
		if folded := fold(prefix); folded != prefix {
			shows, err = rn.Search.SearchTV(ctx, folded)
			if err != nil {
				markSeriesFailed(lines, entries, idxs, err)
				return
			}
		}
	}
	if len(shows) == 0 {
		for _, idx := range idxs {
			lines[idx] = Line{Entry: entries[idx], Status: StatusNotFound}
		}
		return
	}

	var best seriesMatch
	for i, show := range shows {
		if i >= 4 {
			break
		}
		details, err := rn.Search.GetTV(ctx, show.ID)
		if err != nil {
			continue
		}
		seasons, err := rn.fetchSeasons(ctx, details, idxs, entries)
		if err != nil {
			continue
		}
		matched := make(map[int]catalog.Episode, len(idxs))
		for _, idx := range idxs {
			if ep, ok := matchEpisode(entries[idx], seasons); ok {
				matched[idx] = ep
			}
		}
		score := len(matched)
		if fold(details.Name) == fold(prefix) {
			score++
		}
		if score > best.score {
			best = seriesMatch{show: details, seasons: seasons, matched: matched, score: score}
		}
		if len(matched) == len(idxs) {
			break
		}
	}

	// Sem episódio identificado, só aceita se o título da série bater com o
	// prefixo — senão "Raw" poderia virar qualquer coisa.
	if best.show.ID == 0 || (len(best.matched) == 0 && fold(best.show.Name) != fold(prefix)) {
		for _, idx := range idxs {
			lines[idx] = Line{Entry: entries[idx], Status: StatusNotFound}
		}
		return
	}

	if !rn.Write {
		for _, idx := range idxs {
			line := Line{Entry: entries[idx], Matched: best.show.Name, Status: StatusWouldImport}
			if ep, ok := best.matched[idx]; ok {
				line.Matched = episodeLabel(best.show.Name, ep)
			}
			lines[idx] = line
		}
		return
	}

	seriesID, _, err := rn.findExistingSeries(ctx, userID, best.show)
	created := false
	if err != nil {
		markSeriesFailed(lines, entries, idxs, err)
		return
	}
	if seriesID == 0 {
		seriesID, created, err = rn.ensureSeries(ctx, userID, best)
		if err != nil {
			markSeriesFailed(lines, entries, idxs, err)
			return
		}
	}
	status := StatusSkipped
	baseDetail := "série já existia"
	if created {
		status = StatusImported
		baseDetail = ""
	}
	for _, idx := range idxs {
		ep, ok := best.matched[idx]
		if !ok {
			detail := "episódio não identificado"
			if baseDetail != "" {
				detail = baseDetail + "; " + detail
			}
			lines[idx] = Line{Entry: entries[idx], Matched: best.show.Name, Status: status, Detail: detail}
			continue
		}
		if err := rn.Cat.SetEpisodeWatched(ctx, userID, seriesID, ep.Season, ep.Number, true); err != nil {
			lines[idx] = Line{Entry: entries[idx], Matched: best.show.Name, Status: StatusFailed, Detail: err.Error()}
			continue
		}
		detail := baseDetail
		if detail != "" {
			detail += "; episódio marcado"
		}
		lines[idx] = Line{Entry: entries[idx], Matched: episodeLabel(best.show.Name, ep), Status: status, Detail: detail}
	}
}

// findExistingMovie procura por título+ano uma obra já cadastrada sem
// tmdb_id (manual/vault) para não duplicar no import.
func (rn Runner) findExistingMovie(ctx context.Context, userID int64, m tmdb.Movie) (catalog.Movie, bool, error) {
	titles := uniqueTitles(m.Title, m.OriginalTitle)
	if len(titles) == 0 {
		return catalog.Movie{}, false, nil
	}
	year := yearOf(m.ReleaseDate)
	for _, query := range titles {
		rows, err := rn.Cat.List(ctx, rn.Locale, userID, catalog.Filter{Query: query, Limit: 20, Sort: "title"})
		if err != nil {
			return catalog.Movie{}, false, err
		}
		for _, row := range rows {
			if row.MediaType != "" && row.MediaType != catalog.MediaMovie {
				continue
			}
			if !matchesAnyTitle(row.Title, titles) {
				continue
			}
			if year > 0 && row.Year > 0 && row.Year != year {
				continue
			}
			return row, true, nil
		}
	}
	return catalog.Movie{}, false, nil
}

// findExistingSeries faz o mesmo para séries, antes de criar uma nova.
func (rn Runner) findExistingSeries(ctx context.Context, userID int64, show tmdb.TVShow) (int64, bool, error) {
	titles := uniqueTitles(show.Name, show.OriginalName)
	if len(titles) == 0 {
		return 0, false, nil
	}
	year := yearOf(show.FirstAirDate)
	for _, query := range titles {
		rows, err := rn.Cat.List(ctx, rn.Locale, userID, catalog.Filter{Query: query, Limit: 20, Sort: "title"})
		if err != nil {
			return 0, false, err
		}
		for _, row := range rows {
			if row.MediaType != catalog.MediaSeries {
				continue
			}
			if !matchesAnyTitle(row.Title, titles) {
				continue
			}
			if year > 0 && row.Year > 0 && row.Year != year {
				continue
			}
			return row.ID, true, nil
		}
	}
	return 0, false, nil
}

func uniqueTitles(titles ...string) []string {
	seen := make(map[string]bool, len(titles))
	out := make([]string, 0, len(titles))
	for _, title := range titles {
		title = strings.TrimSpace(title)
		key := fold(title)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, title)
	}
	return out
}

func matchesAnyTitle(candidate string, titles []string) bool {
	want := fold(candidate)
	for _, title := range titles {
		if fold(title) == want {
			return true
		}
	}
	return false
}

func (rn Runner) ensureSeries(ctx context.Context, userID int64, m seriesMatch) (int64, bool, error) {
	existing, err := rn.Cat.ByTMDBID(ctx, rn.Locale, userID, m.show.ID)
	if err == nil {
		if existing.MediaType != catalog.MediaSeries {
			return 0, false, fmt.Errorf("TMDB devolveu série, mas o id %d já é filme no catálogo", m.show.ID)
		}
		return existing.ID, false, nil
	}
	if !isNotFound(err) {
		return 0, false, err
	}
	id, err := rn.Cat.CreateSeries(ctx, userID, seriesInput(m.show, m.seasons))
	return id, err == nil, err
}

func markSeriesFailed(lines []Line, entries []Entry, idxs []int, err error) {
	for _, idx := range idxs {
		lines[idx] = Line{Entry: entries[idx], Status: StatusFailed, Detail: err.Error()}
	}
}

func episodeLabel(show string, ep catalog.Episode) string {
	return fmt.Sprintf("%s S%02dE%02d", show, ep.Season, ep.Number)
}

// fetchSeasons busca as temporadas necessárias. Série com até 8 temporadas
// vem inteira (a ficha fica completa); acima disso, só as temporadas citadas
// e as próximas da data assistida (Raw tem 34 temporadas).
func (rn Runner) fetchSeasons(ctx context.Context, show tmdb.TVShow, idxs []int, entries []Entry) ([]catalog.Season, error) {
	wanted := make(map[int]bool)
	years := make(map[int]bool)
	for _, idx := range idxs {
		if season, ok := parseSeason(entries[idx].Title); ok {
			wanted[season] = true
		}
		if !entries[idx].WatchedOn.IsZero() {
			years[entries[idx].WatchedOn.Year()] = true
		}
	}

	all := make([]tmdb.Season, 0, len(show.Seasons))
	for _, s := range show.Seasons {
		if s.Number > 0 && s.EpisodeCount > 0 {
			all = append(all, s)
		}
	}
	selected := all
	if len(all) > 8 {
		selected = make([]tmdb.Season, 0, len(all))
		for _, s := range all {
			y := yearOf(s.AirDate)
			near := false
			for watchYear := range years {
				if y >= watchYear-1 && y <= watchYear+1 {
					near = true
					break
				}
			}
			if wanted[s.Number] || near {
				selected = append(selected, s)
			}
		}
		if len(selected) == 0 {
			selected = all[len(all)-1:]
		}
		if len(selected) > 6 {
			selected = selected[len(selected)-6:]
		}
	}

	seasons := make([]catalog.Season, 0, len(selected))
	for _, s := range selected {
		episodes, err := rn.Search.GetSeason(ctx, show.ID, s.Number)
		if err != nil {
			continue
		}
		season := catalog.Season{
			Number:       s.Number,
			Name:         s.Name,
			AirDate:      s.AirDate,
			EpisodeCount: len(episodes),
		}
		for _, ep := range episodes {
			season.Episodes = append(season.Episodes, catalog.Episode{
				Season:   s.Number,
				Number:   ep.Number,
				Name:     ep.Name,
				AirDate:  ep.AirDate,
				Runtime:  ep.Runtime,
				Overview: ep.Overview,
			})
		}
		seasons = append(seasons, season)
	}
	return seasons, nil
}

func seriesInput(show tmdb.TVShow, seasons []catalog.Season) catalog.SeriesInput {
	title := show.Name
	if title == "" {
		title = show.OriginalName
	}
	poster := ""
	if show.PosterPath != "" {
		poster = "https://image.tmdb.org/t/p/w500" + show.PosterPath
	}
	genres := make([]string, 0, len(show.Genres))
	for _, g := range show.Genres {
		if name := strings.TrimSpace(g.Name); name != "" {
			genres = append(genres, name)
		}
	}
	return catalog.SeriesInput{
		TMDBID:       show.ID,
		Title:        title,
		Overview:     show.Overview,
		FirstAirDate: show.FirstAirDate,
		Poster:       poster,
		Genres:       genres,
		Seasons:      seasons,
	}
}

// seriesPrefix devolve o que vem antes do primeiro ":". Sem ":" não há como
// separar série de episódio.
func seriesPrefix(title string) string {
	i := strings.Index(title, ":")
	if i <= 0 {
		return ""
	}
	return strings.TrimSpace(title[:i])
}

func episodeDescriptor(title string) string {
	i := strings.Index(title, ":")
	if i < 0 {
		return title
	}
	return strings.TrimSpace(title[i+1:])
}

var (
	seasonRe  = regexp.MustCompile(`(?i)(?:temporada|season)\s*(\d+)`)
	episodeRe = regexp.MustCompile(`(?i)(?:epis[oó]dio|episode)\s*(\d+)`)
	dateRe    = regexp.MustCompile(`(?i)(\d{1,2})\s+de\s+([a-zçãéêíóôú]+)\s+de\s+(\d{4})`)
)

func parseSeason(title string) (int, bool) {
	m := seasonRe.FindStringSubmatch(title)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil && n > 0
}

func parseEpisodeNumber(desc string) (int, bool) {
	m := episodeRe.FindStringSubmatch(desc)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil && n > 0
}

var months = map[string]time.Month{
	"janeiro": time.January, "fevereiro": time.February, "marco": time.March,
	"abril": time.April, "maio": time.May, "junho": time.June, "julho": time.July,
	"agosto": time.August, "setembro": time.September, "outubro": time.October,
	"novembro": time.November, "dezembro": time.December,
}

func parsePtDate(desc string) time.Time {
	m := dateRe.FindStringSubmatch(desc)
	if m == nil {
		return time.Time{}
	}
	day, _ := strconv.Atoi(m[1])
	month, ok := months[fold(m[2])]
	if !ok {
		return time.Time{}
	}
	year, _ := strconv.Atoi(m[3])
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// episodeNameCandidates tenta o descritor inteiro, o último segmento e o
// descritor sem o marcador "Temporada N:".
func episodeNameCandidates(desc string) []string {
	out := []string{strings.TrimSpace(desc)}
	if i := strings.LastIndex(desc, ":"); i >= 0 {
		out = append(out, strings.TrimSpace(desc[i+1:]))
	}
	if m := seasonRe.FindStringIndex(desc); m != nil {
		rest := strings.TrimSpace(strings.TrimLeft(desc[m[1]:], ":"))
		if rest != "" {
			out = append(out, rest)
		}
	}
	return out
}

// matchEpisode acha o episódio pelo número, nome (exato ou parecido) ou data
// de exibição. Só devolve quando há um candidato razoável.
func matchEpisode(e Entry, seasons []catalog.Season) (catalog.Episode, bool) {
	desc := episodeDescriptor(e.Title)
	season, hasSeason := parseSeason(e.Title)
	number, hasNumber := parseEpisodeNumber(desc)
	names := episodeNameCandidates(desc)
	aired := parsePtDate(desc)

	var best catalog.Episode
	bestScore := 0
	for _, s := range seasons {
		if hasSeason && s.Number != season {
			continue
		}
		for _, ep := range s.Episodes {
			score := 0
			if hasNumber && ep.Number == number {
				score = 100
			}
			for _, name := range names {
				if fold(name) == fold(ep.Name) {
					if score < 90 {
						score = 90
					}
				}
			}
			if !aired.IsZero() && ep.AirDate == aired.Format("2006-01-02") && score < 95 {
				score = 95
			}
			if score == 0 {
				score = fuzzyScore(names, ep.Name)
			}
			if score > bestScore {
				best, bestScore = ep, score
			}
		}
	}
	if bestScore >= 60 {
		return best, true
	}
	return catalog.Episode{}, false
}

// fuzzyScore compara palavras (Jaccard). Ajuda em títulos que o TMDB traduziu
// um pouco diferente ("Ninho de cobras" x "Covil de Cobras").
func fuzzyScore(names []string, episodeName string) int {
	want := tokens(episodeName)
	if len(want) == 0 {
		return 0
	}
	best := 0
	for _, name := range names {
		got := tokens(name)
		if len(got) == 0 {
			continue
		}
		inter := 0
		for token := range got {
			if want[token] {
				inter++
			}
		}
		union := len(got) + len(want) - inter
		if union == 0 {
			continue
		}
		ratio := float64(inter) / float64(union)
		if ratio >= 0.5 {
			if score := int(ratio * 80); score > best {
				best = score
			}
		}
	}
	return best
}

func tokens(s string) map[string]bool {
	out := make(map[string]bool)
	for _, word := range strings.FieldsFunc(fold(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len([]rune(word)) >= 2 {
			out[word] = true
		}
	}
	return out
}

// ---------- helpers ----------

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
