package web

import (
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/markdown"
	"github.com/tiofih/PrAssisti/internal/tmdb"
)

// toggleEpisode marca ou desmarca um episódio e volta para a temporada dele.
func (s *Server) toggleEpisode(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	season, err1 := strconv.Atoi(r.FormValue("season"))
	number, err2 := strconv.Atoi(r.FormValue("number"))
	if err1 != nil || err2 != nil || season <= 0 || number <= 0 {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	watched := r.FormValue("watched") == "1"
	if err := s.cat.SetEpisodeWatched(r.Context(), s.userIDFor(r), id, season, number, watched); err != nil {
		slog.Error("toggle episode", "error", err)
		http.Error(w, s.bundle.T(locale, "err.generic"), http.StatusBadGateway)
		return
	}
	// Sem recarregar: o JS atualiza o episódio e o progresso na tela. O
	// redirect com âncora é o caminho de quem está sem JS.
	if r.Header.Get("X-Partial") == "1" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d#season-%d", id, season), http.StatusSeeOther)
}

// episodePage mostra um episódio para assistir/avaliar.
func (s *Server) episodePage(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	data, ok := s.episodeContext(w, r, locale)
	if !ok {
		return
	}
	data.Review = template.HTML(markdown.RenderHTML(data.Episode.Review)) //nolint:gosec // sanitizado pelo goldmark
	s.render(w, r, "episode", data)
}

// saveEpisode grava nota/resenha do episódio.
func (s *Server) saveEpisode(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	data, ok := s.episodeContext(w, r, locale)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	rating, _ := strconv.Atoi(r.FormValue("rating"))
	spoiler := r.FormValue("spoiler") == "on"
	if err := s.cat.SaveEpisodeState(r.Context(), s.userIDFor(r), data.Movie.ID,
		data.Episode.Season, data.Episode.Number, rating, r.FormValue("review"), spoiler); err != nil {
		msg := s.bundle.T(locale, "err.generic")
		if errors.Is(err, catalog.ErrInvalidRating) {
			msg = s.bundle.T(locale, "val.rating")
		}
		data.Error = msg
		data.Status = http.StatusUnprocessableEntity
		s.render(w, r, "episode", data)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d/episodes/%d/%d?flash=saved",
		data.Movie.ID, data.Episode.Season, data.Episode.Number), http.StatusSeeOther)
}

// episodeContext carrega série + episódio e monta o pageData comum.
func (s *Server) episodeContext(w http.ResponseWriter, r *http.Request, locale string) (pageData, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return pageData{}, false
	}
	season, err1 := strconv.Atoi(r.PathValue("season"))
	number, err2 := strconv.Atoi(r.PathValue("number"))
	if err1 != nil || err2 != nil {
		http.NotFound(w, r)
		return pageData{}, false
	}

	movie, err := s.cat.Get(r.Context(), locale, s.userIDFor(r), id)
	if errors.Is(err, catalog.ErrNotFound) {
		http.NotFound(w, r)
		return pageData{}, false
	}
	if err != nil {
		slog.Error("get series", "error", err)
		http.Error(w, s.bundle.T(locale, "err.generic"), http.StatusBadGateway)
		return pageData{}, false
	}
	if movie.MediaType != catalog.MediaSeries {
		http.NotFound(w, r)
		return pageData{}, false
	}

	ep, err := s.cat.Episode(r.Context(), s.userIDFor(r), id, season, number)
	if errors.Is(err, catalog.ErrNotFound) {
		http.NotFound(w, r)
		return pageData{}, false
	}
	if err != nil {
		slog.Error("get episode", "error", err)
		http.Error(w, s.bundle.T(locale, "err.generic"), http.StatusBadGateway)
		return pageData{}, false
	}

	flash, _, _, _ := s.flashFromQuery(locale, r)
	return pageData{
		T:        s.bundle.Func(locale),
		Locale:   locale,
		UserID:   s.userIDFor(r),
		Title:    fmt.Sprintf("%s — %d×%d", movie.Title, season, number),
		Nav:      "movies",
		Movie:    movie,
		Episode:  ep,
		Statuses: catalog.Statuses(),
		Flash:    flash,
	}, true
}

// normIsFiltered diz se algum filtro foi aplicado (para não misturar
// "continuar assistindo" com resultado filtrado).
func normIsFiltered(f catalog.Filter) bool {
	return f.Normalize().ActiveCount() > 0
}

// toggleSeason marca/desmarca a temporada inteira.
func (s *Server) toggleSeason(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	season, err := strconv.Atoi(r.PathValue("season"))
	if err != nil || season <= 0 {
		http.NotFound(w, r)
		return
	}
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	watched := r.FormValue("watched") == "1"
	if err := s.cat.SetSeasonWatched(r.Context(), s.userIDFor(r), id, season, watched); err != nil {
		slog.Error("toggle season", "error", err)
		http.Error(w, s.bundle.T(locale, "err.generic"), http.StatusBadGateway)
		return
	}
	if r.Header.Get("X-Partial") == "1" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d#season-%d", id, season), http.StatusSeeOther)
}

// percent arredonda para cima para a barra não parecer vazia com 1 de 10.
func percent(part, total int) int {
	if total <= 0 || part <= 0 {
		return 0
	}
	return (part*100 + total - 1) / total
}

// createFromTV busca a série no TMDB, traz temporadas/episódios e grava.
func (s *Server) createFromTV(w http.ResponseWriter, r *http.Request, locale string, tmdbID int64) {
	show, err := s.search.GetTV(r.Context(), tmdbID)
	if err != nil {
		slog.Error("tmdb tv", "error", err)
		s.renderFormError(w, r, "new", locale, catalog.MovieInput{}, s.bundle.T(locale, "err.tmdb"))
		return
	}

	in := catalog.SeriesInput{
		TMDBID:       show.ID,
		Title:        show.Name,
		Overview:     show.Overview,
		FirstAirDate: show.FirstAirDate,
		Genres:       genreNames(show.Genres),
	}
	if in.Title == "" {
		in.Title = show.OriginalName
	}
	if show.PosterPath != "" {
		in.Poster = "https://image.tmdb.org/t/p/w500" + show.PosterPath
	}
	for _, season := range show.Seasons {
		// Temporada 0 é "especiais": fora do progresso normal.
		if season.Number <= 0 || season.EpisodeCount == 0 {
			continue
		}
		episodes, err := s.search.GetSeason(r.Context(), show.ID, season.Number)
		if err != nil {
			slog.Error("tmdb season", "error", err, "season", season.Number)
			continue
		}
		cs := catalog.Season{
			Number:       season.Number,
			Name:         season.Name,
			AirDate:      season.AirDate,
			EpisodeCount: season.EpisodeCount,
		}
		for _, ep := range episodes {
			cs.Episodes = append(cs.Episodes, catalog.Episode{
				Season:   season.Number,
				Number:   ep.Number,
				Name:     ep.Name,
				AirDate:  ep.AirDate,
				Runtime:  ep.Runtime,
				Overview: ep.Overview,
			})
		}
		in.Seasons = append(in.Seasons, cs)
	}

	id, err := s.cat.CreateSeries(r.Context(), s.userIDFor(r), in)
	if err != nil {
		s.renderFormError(w, r, "new", locale, catalog.MovieInput{Title: in.Title}, s.errText(locale, err))
		return
	}

	if r.FormValue("next") == "stay" {
		target := "/movies/new?type=series&flash=added"
		if q := strings.TrimSpace(r.FormValue("q")); q != "" {
			target += "&q=" + url.QueryEscape(q)
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d", id), http.StatusSeeOther)
}

// genreNames achata os gêneros do TMDB.
func genreNames(genres []tmdb.Genre) []string {
	out := make([]string, 0, len(genres))
	for _, g := range genres {
		if name := strings.TrimSpace(g.Name); name != "" {
			out = append(out, name)
		}
	}
	return out
}
