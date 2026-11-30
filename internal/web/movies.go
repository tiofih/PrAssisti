package web

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/markdown"
	"github.com/tiofih/PrAssisti/internal/poster"
	"github.com/tiofih/PrAssisti/internal/tmdb"
	"golang.org/x/text/unicode/norm"
)

// sortOption é uma opção de ordenação. Ícone e URL são montados no servidor
// para o controle funcionar sem JS (são links, não um select).
type sortOption struct {
	Value  string
	Label  string
	Icon   template.HTML
	URL    string
	Active bool
}

// statusOption é um chip da barra: link que troca só o status.
type statusOption struct {
	Value  string
	Label  string
	URL    string
	Active bool
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/movies", http.StatusFound)
}

func (s *Server) movies(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	filter := catalog.FilterFromValues(r.URL.Query())
	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}
	// ?page= sem teto virava OFFSET absurdo por request anônimo.
	if page > catalog.MaxPage {
		page = catalog.MaxPage
	}
	// Pede uma linha a mais que a página: a linha extra é a sonda que revela
	// se existe próxima página, sem precisar de COUNT.
	perPage := catalog.DefaultLimit
	filter.Limit = perPage + 1
	filter.Offset = (page - 1) * perPage

	movies, err := s.cat.List(r.Context(), locale, s.userIDFor(r), filter)
	if err != nil {
		slog.Error("list movies", "error", err)
		http.Error(w, s.bundle.T(locale, "err.list_movies"), http.StatusBadGateway)
		return
	}
	hasNext := len(movies) > perPage
	if hasNext {
		movies = movies[:perPage]
	}
	for i := range movies {
		movies[i].Poster = posterURL(movies[i].Poster)
	}
	genres, err := s.cat.Genres(r.Context())
	if err != nil {
		// Autocomplete é conveniência: sem ele a tela ainda funciona.
		slog.Warn("list genres", "error", err)
	}
	tags, err := s.cat.AllTags(r.Context())
	if err != nil {
		slog.Warn("list tags", "error", err)
	}
	// Continuar assistindo só aparece na primeira página, sem filtro: é um
	// atalho, não resultado de busca.
	var continueItems []catalog.ContinueItem
	if page == 1 && !normIsFiltered(filter) {
		continueItems, err = s.cat.ContinueWatching(r.Context(), s.userIDFor(r), 6)
		if err != nil {
			slog.Warn("continue watching", "error", err)
		}
		for i := range continueItems {
			continueItems[i].Poster = posterURL(continueItems[i].Poster)
		}
	}
	norm := filter.Normalize()
	norm.Limit = perPage
	flash, flashUndo, flashKind, flashPos := s.flashFromQuery(locale, r)
	data := pageData{
		T:                 s.bundle.Func(locale),
		Locale:            locale,
		UserID:            s.userIDFor(r),
		Title:             s.bundle.T(locale, "nav.movies"),
		Nav:               "movies",
		Movies:            movies,
		Filter:            norm,
		Filtered:          norm.ActiveCount() > 0,
		ListOrigin:        listOrigin(r),
		RandomURL:         randomURL(r),
		ActiveFilterCount: norm.ActiveCount(),
		TextFilterCount:   norm.TextFilterCount(),
		StatusChips:       s.statusChips(locale, r, norm.Status),
		HasCrewFilter:     norm.Director != "" || norm.Actor != "",
		Genres:            genres,
		Tags:              tags,
		Continue:          continueItems,
		Sorts:             s.sortOptions(locale, r, norm.Sort),
		Statuses:          catalog.Statuses(),
		Page:              page,
		HasPrev:           page > 1,
		HasNext:           hasNext,
		Flash:             flash,
		FlashUndo:         flashUndo,
		FlashKind:         flashKind,
		FlashPos:          flashPos,
	}
	if data.HasPrev {
		data.PrevURL = pageURL(r, page-1)
	}
	if data.HasNext {
		data.NextURL = pageURL(r, page+1)
	}
	// Fragmento: só os cards, para a rolagem infinita anexar sem recarregar.
	if r.URL.Query().Get("fragment") == "1" {
		s.render(w, r, "movie-cards", data)
		return
	}
	s.render(w, r, "movies", data)
}

// randomMovie sorteia uma obra da biblioteca respeitando o filtro ativo e
// leva direto para a ficha. Sorteio puro: sem peso por nota ou gênero.
func (s *Server) randomMovie(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	filter := catalog.FilterFromValues(r.URL.Query())
	movie, err := s.cat.Random(r.Context(), locale, s.userIDFor(r), filter)
	if errors.Is(err, catalog.ErrNotFound) {
		http.Redirect(w, r, "/movies", http.StatusSeeOther)
		return
	}
	if err != nil {
		slog.Error("random movie", "error", err)
		http.Error(w, s.bundle.T(locale, "err.list_movies"), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d", movie.ID), http.StatusSeeOther)
}

// randomURL leva o filtro ativo para o sorteio, sem paginação.
func randomURL(r *http.Request) string {
	q := r.URL.Query()
	q.Del("page")
	q.Del("fragment")
	if len(q) == 0 {
		return "/movies/random"
	}
	return "/movies/random?" + q.Encode()
}

// listOrigin devolve a URL da listagem que originou a navegação, sem
// paginação/estado transitório. É o "voltar" da ficha do filme: leva os
// mesmos filtros e a ordenação para a biblioteca.
func listOrigin(r *http.Request) string {
	q := r.URL.Query()
	for _, key := range []string{"page", "fragment", "flash", "from", "undo", "kind", "pos"} {
		q.Del(key)
	}
	if len(q) == 0 {
		return "/movies"
	}
	return "/movies?" + q.Encode()
}

// safeBack aceita só caminho local de listagem. Sem isso, ?from=https://...
// (ou //host) viraria redirect aberto depois de salvar.
func safeBack(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(u.Path, "/movies") {
		return ""
	}
	return u.RequestURI()
}

// withRestore marca o link "voltar" para a listagem restaurar a rolagem.
// O hash não vai ao servidor, então não contamina os links gerados por ela.
func withRestore(back string) string {
	if back == "" {
		return ""
	}
	return back + "#restore"
}

// withFlash põe ?flash= na URL de volta preservando os filtros.
func withFlash(back, flash string) string {
	u, err := url.Parse(back)
	if err != nil {
		return back
	}
	q := u.Query()
	q.Set("flash", flash)
	u.RawQuery = q.Encode()
	return u.RequestURI()
}

// statusChips monta a barra de status como links: um clique filtra, sem
// precisar de submit nem JS, e os demais filtros são preservados.
func (s *Server) statusChips(locale string, r *http.Request, current string) []statusOption {
	chips := []statusOption{{Value: "", Label: s.bundle.T(locale, "filter.status_all")}}
	for _, st := range catalog.Statuses() {
		chips = append(chips, statusOption{Value: st, Label: s.bundle.T(locale, "status."+st)})
	}
	for i := range chips {
		chips[i].URL = withOptionalQuery(r, "status", chips[i].Value)
		chips[i].Active = chips[i].Value == current
	}
	return chips
}

// sortOptions monta o controle de ordenação: links que preservam os filtros.
func (s *Server) sortOptions(locale string, r *http.Request, current string) []sortOption {
	options := []sortOption{
		{Value: "added", Label: s.bundle.T(locale, "sort.added"), Icon: icon("clock")},
		{Value: "rating", Label: s.bundle.T(locale, "sort.rating"), Icon: icon("star")},
		{Value: "year", Label: s.bundle.T(locale, "sort.year"), Icon: icon("calendar")},
		{Value: "runtime", Label: s.bundle.T(locale, "sort.runtime"), Icon: icon("timer")},
		{Value: "title", Label: s.bundle.T(locale, "sort.title"), Icon: icon("text")},
	}
	for i := range options {
		options[i].URL = withQuery(r, "sort", options[i].Value)
		options[i].Active = options[i].Value == current
	}
	return options
}

// withOptionalQuery como withQuery, mas remove o parâmetro quando o valor é
// vazio (ex.: voltar para "Todos" os status).
func withOptionalQuery(r *http.Request, key, value string) string {
	if value == "" {
		q := r.URL.Query()
		q.Del(key)
		q.Del("page")
		if len(q) == 0 {
			return "/movies"
		}
		return "/movies?" + q.Encode()
	}
	return withQuery(r, key, value)
}

// withQuery troca um parâmetro mantendo o resto da URL (e volta para a
// primeira página, já que a ordem mudou).
func withQuery(r *http.Request, key, value string) string {
	q := r.URL.Query()
	q.Set(key, value)
	q.Del("page")
	return "/movies?" + q.Encode()
}

// pageURL preserva os filtros da URL ao trocar de página.
func pageURL(r *http.Request, page int) string {
	q := r.URL.Query()
	if page <= 1 {
		q.Del("page")
	} else {
		q.Set("page", strconv.Itoa(page))
	}
	if len(q) == 0 {
		return "/movies"
	}
	return "/movies?" + q.Encode()
}

func (s *Server) newMovieForm(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	query := strings.TrimSpace(r.URL.Query().Get("q"))

	searchType := r.URL.Query().Get("type")
	if searchType != "series" {
		searchType = "movie"
	}
	var results []tmdb.Movie
	var tvResults []tmdb.TVShow
	if query != "" && s.search != nil {
		var err error
		if searchType == "series" {
			tvResults, err = s.search.SearchTV(r.Context(), query)
		} else {
			results, err = s.search.Search(r.Context(), query, 0)
		}
		if err != nil {
			slog.Error("tmdb search", "error", err)
		}
	}
	flash, _, _, _ := s.flashFromQuery(locale, r)
	s.render(w, r, "new", pageData{
		T:          s.bundle.Func(locale),
		Locale:     locale,
		UserID:     s.userIDFor(r),
		Title:      s.bundle.T(locale, "nav.new"),
		Nav:        "new",
		Results:    results,
		TVResults:  tvResults,
		SearchType: searchType,
		Query:      query,
		Flash:      flash,
	})
}

func (s *Server) createMovie(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		s.renderFormError(w, r, "new", locale, catalog.MovieInput{}, s.errText(locale, err))
		return
	}

	in := s.inputFromForm(r)
	if tmdbID, _ := strconv.ParseInt(r.FormValue("tmdb_id"), 10, 64); tmdbID > 0 && s.search != nil {
		if r.FormValue("media_type") == catalog.MediaSeries {
			s.createFromTV(w, r, locale, tmdbID)
			return
		}
		movie, err := s.search.Get(r.Context(), tmdbID)
		if err != nil {
			s.renderFormError(w, r, "new", locale, in, s.errText(locale, err))
			return
		}
		in = inputFromTMDB(movie)
	}

	id, err := s.cat.Create(r.Context(), s.userIDFor(r), in)
	if err != nil {
		s.renderFormError(w, r, "new", locale, in, s.errText(locale, err))
		return
	}

	// Dois caminhos a partir do resultado da busca: "adicionar" fica na busca
	// para quem está cadastrando vários, "ver" abre o filme.
	if r.FormValue("next") == "stay" {
		q := strings.TrimSpace(r.FormValue("q"))
		target := "/movies/new?flash=added"
		if q != "" {
			target += "&q=" + url.QueryEscape(q)
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d", id), http.StatusSeeOther)
}

func (s *Server) editMovieForm(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	movie, err := s.cat.Get(r.Context(), locale, s.userIDFor(r), id)
	if errors.Is(err, catalog.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("get movie for edit", "error", err)
		http.Error(w, s.bundle.T(locale, "err.load_movie"), http.StatusBadGateway)
		return
	}
	flash, _, _, _ := s.flashFromQuery(locale, r)
	s.render(w, r, "edit", pageData{
		T:              s.bundle.Func(locale),
		Locale:         locale,
		UserID:         s.userIDFor(r),
		Title:          s.bundle.T(locale, "form.edit"),
		Nav:            "movies",
		Movie:          movie,
		TMDBConfigured: s.tmdbConfigured(r.Context()),
		Flash:          flash,
		Form: catalog.MovieInput{
			Title:    movie.Title,
			Year:     movie.Year,
			Runtime:  movie.Runtime,
			Overview: movie.Overview,
			Poster:   movie.Poster,
			Kind:     "filmes",
		},
		Statuses: catalog.Statuses(),
	})
}

func (s *Server) updateMovie(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	if err := s.cat.Update(r.Context(), id, s.inputFromForm(r)); err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, s.errText(s.locale(r), err), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d", id), http.StatusSeeOther)
}

// resyncMovie reescreve título/sinopse/ano/duração/pôster a partir do TMDB,
// sem apagar e recadastrar o filme (e sem perder nota, resenha ou tags).
func (s *Server) resyncMovie(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	movie, err := s.cat.Get(r.Context(), locale, s.userIDFor(r), id)
	if errors.Is(err, catalog.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("get movie for resync", "error", err)
		http.Error(w, s.bundle.T(locale, "err.load_movie"), http.StatusBadGateway)
		return
	}

	editURL := fmt.Sprintf("/movies/%d/edit", id)
	if s.search == nil {
		http.Redirect(w, r, editURL+"?flash=resync_failed", http.StatusSeeOther)
		return
	}

	// Com tmdb_id, o ressync é direto. Sem, busca pelo título/ano e usa a
	// melhor correspondência (filmes antigos/manuais ganham id no caminho).
	tm := tmdb.Movie{ID: movie.TMDBID}
	if tm.ID > 0 {
		tm, err = s.search.Get(r.Context(), tm.ID)
	} else {
		var results []tmdb.Movie
		results, err = s.search.Search(r.Context(), movie.Title, movie.Year)
		if err == nil && len(results) == 0 && movie.Year > 0 {
			results, err = s.search.Search(r.Context(), movie.Title, 0)
		}
		if err == nil {
			if match, ok := pickTMDB(results, movie.Title, movie.Year); ok {
				tm = match
			} else {
				err = catalog.ErrNotFound
			}
		}
	}
	if err == nil {
		// O detalhe traz gêneros, duração e a sinopse completa — o resultado
		// da busca não tem tudo.
		var full tmdb.Movie
		if full, err = s.search.Get(r.Context(), tm.ID); err == nil {
			tm = full
		} else {
			err = nil // fica com o resultado da busca
		}
	}
	if err != nil || tm.ID <= 0 {
		slog.Warn("resync tmdb", "movie", id, "error", err)
		http.Redirect(w, r, editURL+"?flash=resync_failed", http.StatusSeeOther)
		return
	}

	if err := s.cat.ApplyTMDB(r.Context(), id, inputFromTMDB(tm)); err != nil {
		slog.Error("apply tmdb", "movie", id, "error", err)
		http.Redirect(w, r, editURL+"?flash=resync_failed", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, editURL+"?flash=resynced", http.StatusSeeOther)
}

// tmdbConfigured diz se existe chave para a busca/ressync.
func (s *Server) tmdbConfigured(ctx context.Context) bool {
	if s.search == nil || s.cfg == nil {
		return false
	}
	key, err := s.cfg.Get(ctx, tmdbKeyName)
	return err == nil && key != ""
}

// pickTMDB escolhe o resultado mais próximo do título/ano. Empate fica com o
// primeiro (o TMDB já ordena por relevância).
func pickTMDB(results []tmdb.Movie, title string, year int) (tmdb.Movie, bool) {
	want := foldTitle(title)
	best, bestScore := -1, -1
	for i, m := range results {
		score := 0
		if foldTitle(m.Title) == want || foldTitle(m.OriginalTitle) == want {
			score += 10
		}
		if year > 0 && yearOfRelease(m.ReleaseDate) == year {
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

// foldTitle baixa caixa e remove acentos para comparar títulos.
func foldTitle(s string) string {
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

func yearOfRelease(date string) int {
	if len(date) < 4 {
		return 0
	}
	year, _ := strconv.Atoi(date[:4])
	return year
}

func (s *Server) deleteMovie(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.cat.Delete(r.Context(), id); err != nil && !errors.Is(err, catalog.ErrNotFound) {
		slog.Error("delete movie", "error", err)
		http.Error(w, s.bundle.T(s.locale(r), "err.delete"), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, "/movies", http.StatusSeeOther)
}

// parseRequestForm lê urlencoded (form nativo) e multipart (fetch com
// FormData, que o app.js usava antes). Sem o multipart, os campos chegavam
// vazios e o estado virava planned silenciosamente.
func parseRequestForm(r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return nil
	}
	if err := r.ParseMultipartForm(0); err != nil {
		return err
	}
	if r.MultipartForm != nil {
		for key, values := range r.MultipartForm.Value {
			r.Form[key] = append(r.Form[key], values...)
		}
	}
	return nil
}

func (s *Server) updateState(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := parseRequestForm(r); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	rating, _ := strconv.Atoi(r.FormValue("rating"))
	state := catalog.UserState{
		Status:  r.FormValue("status"),
		Rating:  rating,
		Review:  r.FormValue("review"),
		Spoiler: r.FormValue("spoiler") == "on",
	}
	if err := s.cat.SetUserState(r.Context(), s.userIDFor(r), id, state); err != nil {
		http.Error(w, s.errText(s.locale(r), err), http.StatusBadRequest)
		return
	}
	// Mudou de status? A obra passou a morar em outra lista: vai para ela
	// (ex.: abandonado), em vez de voltar para a lista de origem.
	if r.Form.Has("prev_status") && state.Status != "" &&
		state.Status != strings.TrimSpace(r.FormValue("prev_status")) {
		http.Redirect(w, r, withFlash("/movies?status="+url.QueryEscape(state.Status), "saved"), http.StatusSeeOther)
		return
	}
	// Sem mudança de status, volta para a listagem de origem (filtros e
	// rolagem); no Android o "voltar" do navegador caía na mesma página.
	back := safeBack(r.FormValue("back"))
	if back == "" {
		back = "/movies"
	}
	http.Redirect(w, r, withFlash(back, "saved"), http.StatusSeeOther)
}

func (s *Server) movie(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	movie, err := s.cat.Get(r.Context(), locale, s.userIDFor(r), id)
	if errors.Is(err, catalog.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("get movie", "error", err)
		http.Error(w, s.bundle.T(locale, "err.load_movie"), http.StatusBadGateway)
		return
	}
	movie.Poster = posterURL(movie.Poster)
	queueKind, err := s.cat.QueueKind(r.Context(), s.userIDFor(r), id)
	if err != nil {
		slog.Warn("queue kind", "error", err)
	}
	allTags, err := s.cat.AllTags(r.Context())
	if err != nil {
		slog.Warn("list tags", "error", err)
	}
	lists, err := s.cat.Lists(r.Context(), s.userIDFor(r))
	if err != nil {
		slog.Warn("list lists", "error", err)
	}
	var (
		seasons []catalog.Season
		watched int
		total   int
		nextEp  *catalog.Episode
	)
	if movie.MediaType == catalog.MediaSeries {
		seasons, err = s.cat.Seasons(r.Context(), s.userIDFor(r), id)
		if err != nil {
			slog.Error("seasons", "error", err)
		}
		for si := range seasons {
			seenHere := 0
			for ei := range seasons[si].Episodes {
				ep := &seasons[si].Episodes[ei]
				total++
				if ep.Watched {
					watched++
					seenHere++
				} else if nextEp == nil {
					nextEp = ep
				}
			}
			seasons[si].WatchedCount = seenHere
		}
	}
	flash, undo, kind, position := s.flashFromQuery(locale, r)
	back := safeBack(r.URL.Query().Get("from"))
	s.render(w, r, "movie", pageData{
		T:            s.bundle.Func(locale),
		Locale:       locale,
		UserID:       s.userIDFor(r),
		Title:        movie.Title,
		Nav:          "movies",
		Movie:        movie,
		Back:         back,
		BackHref:     withRestore(back),
		Seasons:      seasons,
		WatchedCount: watched,
		EpisodeCount: total,
		NextEpisode:  nextEp,
		ProgressPct:  percent(watched, total),
		QueueKind:    queueKind,
		AllTags:      allTags,
		Lists:        lists,
		Review:       template.HTML(markdown.RenderHTML(movie.Review)), //nolint:gosec // HTML já sanitizado pelo goldmark
		Statuses:     catalog.Statuses(),
		Flash:        flash,
		FlashUndo:    undo,
		FlashKind:    kind,
		FlashPos:     position,
	})
}

// previewData é o filme do TMDB exibido sem gravar nada no catálogo.
type previewData struct {
	TMDBID   int64
	Title    string
	Year     string
	Runtime  int
	Overview string
	Poster   string
	Genres   []string
}

// previewMovie mostra o filme do TMDB sem adicionar ao catálogo. É o destino
// do "Ver o filme" na busca: olhar não deve cadastrar.
func (s *Server) previewMovie(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	tmdbID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || tmdbID <= 0 {
		http.NotFound(w, r)
		return
	}
	if s.search == nil {
		http.NotFound(w, r)
		return
	}

	// Se já está no catálogo, a página do filme é melhor do que a prévia.
	if existing, err := s.cat.ByTMDBID(r.Context(), locale, s.userIDFor(r), tmdbID); err == nil {
		http.Redirect(w, r, fmt.Sprintf("/movies/%d", existing.ID), http.StatusSeeOther)
		return
	}

	movie, err := s.search.Get(r.Context(), tmdbID)
	if err != nil {
		slog.Error("tmdb preview", "error", err)
		s.render(w, r, "preview", pageData{
			T:      s.bundle.Func(locale),
			Locale: locale,
			UserID: s.userIDFor(r),
			Title:  s.bundle.T(locale, "nav.new"),
			Nav:    "new",
			Error:  s.bundle.T(locale, "err.tmdb"),
		})
		return
	}

	preview := previewData{
		TMDBID:   movie.ID,
		Title:    movie.Title,
		Runtime:  movie.Runtime,
		Overview: movie.Overview,
	}
	if preview.Title == "" {
		preview.Title = movie.OriginalTitle
	}
	if movie.PosterPath != "" {
		preview.Poster = "https://image.tmdb.org/t/p/w500" + movie.PosterPath
	}
	if len(movie.ReleaseDate) >= 4 {
		preview.Year = movie.ReleaseDate[:4]
	}
	for _, g := range movie.Genres {
		if name := strings.TrimSpace(g.Name); name != "" {
			preview.Genres = append(preview.Genres, name)
		}
	}

	s.render(w, r, "preview", pageData{
		T:       s.bundle.Func(locale),
		Locale:  locale,
		UserID:  s.userIDFor(r),
		Title:   preview.Title,
		Nav:     "new",
		Preview: &preview,
	})
}

// addTag associa uma tag ao filme e volta para a página dele.
func (s *Server) addTag(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.FormValue("tag"))
	if name == "" {
		http.Redirect(w, r, fmt.Sprintf("/movies/%d", id), http.StatusSeeOther)
		return
	}
	if err := s.cat.AddMovieTag(r.Context(), id, name); err != nil {
		http.Error(w, s.errText(s.locale(r), err), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d?flash=tagged", id), http.StatusSeeOther)
}

// removeTag desassocia uma tag do filme.
func (s *Server) removeTag(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	if err := s.cat.RemoveMovieTag(r.Context(), id, r.FormValue("tag")); err != nil {
		http.Error(w, s.errText(s.locale(r), err), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d", id), http.StatusSeeOther)
}

// posterURL converte o caminho do vault para a rota /posters. Valor fora da
// allowlist (//host, javascript:, outro domínio) vira vazio: <img src> não
// pode virar request para fora da app.
func posterURL(p string) string {
	return poster.Normalize(p)
}

func (s *Server) inputFromForm(r *http.Request) catalog.MovieInput {
	year, _ := strconv.Atoi(r.FormValue("year"))
	runtime, _ := strconv.Atoi(r.FormValue("runtime"))
	return catalog.MovieInput{
		Title:    r.FormValue("title"),
		Year:     year,
		Runtime:  runtime,
		Overview: r.FormValue("overview"),
		// Poster digitado à mão passa pela allowlist: fora de /posters/ ou do
		// TMDB vira vazio em vez de virar <img src> para outro host.
		Poster: posterInput(r.FormValue("poster")),
		Kind:   r.FormValue("kind"),
	}
}

func posterInput(raw string) string {
	if !poster.Valid(raw) {
		return ""
	}
	return strings.TrimSpace(raw)
}

func inputFromTMDB(m tmdb.Movie) catalog.MovieInput {
	title := m.Title
	if title == "" {
		title = m.OriginalTitle
	}
	year := 0
	if len(m.ReleaseDate) >= 4 {
		year, _ = strconv.Atoi(m.ReleaseDate[:4])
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
		Year:          year,
		Runtime:       m.Runtime,
		Overview:      m.Overview,
		Poster:        poster,
		Kind:          "filmes",
		TMDBID:        m.ID,
		Language:      m.OriginalLanguage,
		Genres:        genres,
	}
}

func (s *Server) renderFormError(w http.ResponseWriter, r *http.Request, name, locale string, form catalog.MovieInput, msg string) {
	title := "nav.new"
	if name == "edit" {
		title = "form.edit"
	}
	s.render(w, r, name, pageData{
		Status: http.StatusUnprocessableEntity,
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userIDFor(r),
		Title:  s.bundle.T(locale, title),
		Nav:    "new",
		Form:   form,
		Error:  msg,
	})
}
