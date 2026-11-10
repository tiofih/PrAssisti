package web

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/i18n"
	"github.com/tiofih/PrAssisti/internal/tmdb"
)

type Catalog interface {
	List(ctx context.Context, locale string, userID int64, f catalog.Filter) ([]catalog.Movie, error)
	Get(ctx context.Context, locale string, userID, id int64) (catalog.Movie, error)
	Create(ctx context.Context, userID int64, in catalog.MovieInput) (int64, error)
	Update(ctx context.Context, id int64, in catalog.MovieInput) error
	Delete(ctx context.Context, id int64) error
	SetUserState(ctx context.Context, userID, movieID int64, st catalog.UserState) error
	ListQueue(ctx context.Context, userID int64) ([]catalog.QueueItem, []catalog.QueueItem, error)
	AddToQueue(ctx context.Context, userID, movieID int64, kind string) error
	RemoveFromQueue(ctx context.Context, userID, movieID int64) error
	MoveQueueItem(ctx context.Context, userID, movieID int64, dir int) error
}

type Searcher interface {
	Search(ctx context.Context, query string, year int) ([]tmdb.Movie, error)
	Get(ctx context.Context, id int64) (tmdb.Movie, error)
}

//go:embed templates/*.html
var templateFS embed.FS

type Server struct {
	cat           Catalog
	search        Searcher
	bundle        *i18n.Bundle
	defaultLocale string
	userID        int64
	posterDir     string
	tpl           *template.Template
}

type pageData struct {
	T        func(string) string
	Locale   string
	UserID   int64
	Movies   []catalog.Movie
	Current  []catalog.QueueItem
	Backup   []catalog.QueueItem
	Movie    catalog.Movie
	Filter   catalog.Filter
	Form     catalog.MovieInput
	Results  []tmdb.Movie
	Query    string
	Error    string
	Statuses []string
}

func New(cat Catalog, search Searcher, bundle *i18n.Bundle, defaultLocale string, userID int64, posterDir string) (*Server, error) {
	tpl, err := template.ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Server{cat: cat, search: search, bundle: bundle, defaultLocale: defaultLocale, userID: userID, posterDir: posterDir, tpl: tpl}, nil
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.home)
	mux.HandleFunc("GET /movies", s.movies)
	mux.HandleFunc("GET /movies/new", s.newMovieForm)
	mux.HandleFunc("POST /movies", s.createMovie)
	mux.HandleFunc("GET /movies/{id}", s.movie)
	mux.HandleFunc("GET /movies/{id}/edit", s.editMovieForm)
	mux.HandleFunc("POST /movies/{id}", s.updateMovie)
	mux.HandleFunc("POST /movies/{id}/delete", s.deleteMovie)
	mux.HandleFunc("POST /movies/{id}/state", s.updateState)
	mux.HandleFunc("GET /queue", s.queue)
	mux.HandleFunc("POST /movies/{id}/queue", s.addToQueue)
	mux.HandleFunc("POST /queue/{id}/remove", s.removeFromQueue)
	mux.HandleFunc("POST /queue/{id}/move", s.moveQueue)
	if s.posterDir != "" {
		mux.Handle("GET /posters/", http.StripPrefix("/posters/", http.FileServer(http.Dir(s.posterDir))))
	}
	return mux
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/movies", http.StatusFound)
}

func (s *Server) movies(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	filter := catalog.FilterFromValues(r.URL.Query())
	movies, err := s.cat.List(r.Context(), locale, s.userID, filter)
	if err != nil {
		slog.Error("list movies", "error", err)
		http.Error(w, "erro ao listar filmes", http.StatusBadGateway)
		return
	}
	for i := range movies {
		movies[i].Poster = posterURL(movies[i].Poster)
	}
	s.render(w, "movies", pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userID,
		Movies: movies,
		Filter: filter.Normalize(),
	})
}

func (s *Server) newMovieForm(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	query := strings.TrimSpace(r.URL.Query().Get("q"))

	var results []tmdb.Movie
	if query != "" && s.search != nil {
		var err error
		results, err = s.search.Search(r.Context(), query, 0)
		if err != nil {
			slog.Error("tmdb search", "error", err)
		}
	}
	s.render(w, "new", pageData{
		T:       s.bundle.Func(locale),
		Locale:  locale,
		UserID:  s.userID,
		Results: results,
		Query:   query,
	})
}

func (s *Server) createMovie(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		s.renderFormError(w, "new", locale, catalog.MovieInput{}, err.Error())
		return
	}

	in := s.inputFromForm(r)
	if tmdbID, _ := strconv.ParseInt(r.FormValue("tmdb_id"), 10, 64); tmdbID > 0 && s.search != nil {
		movie, err := s.search.Get(r.Context(), tmdbID)
		if err != nil {
			s.renderFormError(w, "new", locale, in, err.Error())
			return
		}
		in = inputFromTMDB(movie)
	}

	id, err := s.cat.Create(r.Context(), s.userID, in)
	if err != nil {
		s.renderFormError(w, "new", locale, in, err.Error())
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
	movie, err := s.cat.Get(r.Context(), locale, s.userID, id)
	if errors.Is(err, catalog.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("get movie for edit", "error", err)
		http.Error(w, "erro ao carregar filme", http.StatusBadGateway)
		return
	}
	s.render(w, "edit", pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userID,
		Movie:  movie,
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
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	if err := s.cat.Update(r.Context(), id, s.inputFromForm(r)); err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d", id), http.StatusSeeOther)
}

func (s *Server) deleteMovie(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.cat.Delete(r.Context(), id); err != nil && !errors.Is(err, catalog.ErrNotFound) {
		slog.Error("delete movie", "error", err)
		http.Error(w, "erro ao excluir", http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, "/movies", http.StatusSeeOther)
}

func (s *Server) updateState(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	rating, _ := strconv.Atoi(r.FormValue("rating"))
	state := catalog.UserState{
		Status:  r.FormValue("status"),
		Rating:  rating,
		Review:  r.FormValue("review"),
		Spoiler: r.FormValue("spoiler") == "on",
	}
	if err := s.cat.SetUserState(r.Context(), s.userID, id, state); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d", id), http.StatusSeeOther)
}

func (s *Server) queue(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	current, backup, err := s.cat.ListQueue(r.Context(), s.userID)
	if err != nil {
		slog.Error("list queue", "error", err)
		http.Error(w, "erro ao carregar a fila", http.StatusBadGateway)
		return
	}
	for i := range current {
		current[i].Poster = posterURL(current[i].Poster)
	}
	for i := range backup {
		backup[i].Poster = posterURL(backup[i].Poster)
	}
	s.render(w, "queue", pageData{
		T:       s.bundle.Func(locale),
		Locale:  locale,
		UserID:  s.userID,
		Current: current,
		Backup:  backup,
	})
}

func (s *Server) addToQueue(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	kind := r.FormValue("kind")
	if !catalog.ValidQueueKind(kind) {
		http.Error(w, "tipo de fila inválido", http.StatusBadRequest)
		return
	}
	if err := s.cat.AddToQueue(r.Context(), s.userID, id, kind); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d", id), http.StatusSeeOther)
}

func (s *Server) removeFromQueue(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.cat.RemoveFromQueue(r.Context(), s.userID, id); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, "/queue", http.StatusSeeOther)
}

func (s *Server) moveQueue(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	dir := 1
	if r.FormValue("dir") == "up" {
		dir = -1
	}
	if err := s.cat.MoveQueueItem(r.Context(), s.userID, id, dir); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/queue", http.StatusSeeOther)
}

func (s *Server) movie(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	movie, err := s.cat.Get(r.Context(), locale, s.userID, id)
	if errors.Is(err, catalog.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("get movie", "error", err)
		http.Error(w, "erro ao carregar filme", http.StatusBadGateway)
		return
	}
	movie.Poster = posterURL(movie.Poster)
	s.render(w, "movie", pageData{
		T:        s.bundle.Func(locale),
		Locale:   locale,
		UserID:   s.userID,
		Movie:    movie,
		Statuses: catalog.Statuses(),
	})
}

// posterURL converte o caminho do vault para a rota /posters quando necessário.
func posterURL(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") || strings.HasPrefix(p, "/") {
		return p
	}
	const prefix = "Projetos/assets/posters/"
	if strings.HasPrefix(p, prefix) {
		return "/posters/" + strings.TrimPrefix(p, prefix)
	}
	return p
}

func (s *Server) inputFromForm(r *http.Request) catalog.MovieInput {
	year, _ := strconv.Atoi(r.FormValue("year"))
	runtime, _ := strconv.Atoi(r.FormValue("runtime"))
	return catalog.MovieInput{
		Title:    r.FormValue("title"),
		Year:     year,
		Runtime:  runtime,
		Overview: r.FormValue("overview"),
		Poster:   r.FormValue("poster"),
		Kind:     r.FormValue("kind"),
	}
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
	}
}

func (s *Server) renderFormError(w http.ResponseWriter, name, locale string, form catalog.MovieInput, msg string) {
	w.WriteHeader(http.StatusUnprocessableEntity)
	s.render(w, name, pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userID,
		Form:   form,
		Error:  msg,
	})
}

func (s *Server) render(w http.ResponseWriter, name string, data pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tpl.ExecuteTemplate(w, name, data); err != nil {
		slog.Error("render template", "template", name, "error", err)
		http.Error(w, "erro de template", http.StatusInternalServerError)
	}
}

// locale resolve ?lang= → cookie → Accept-Language → padrão.
func (s *Server) locale(r *http.Request) string {
	valid := func(v string) bool { return v == "pt-BR" || v == "en" }

	if lang := r.URL.Query().Get("lang"); valid(lang) {
		return lang
	}
	if c, err := r.Cookie("lang"); err == nil && valid(c.Value) {
		return c.Value
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Accept-Language")), "en") {
		return "en"
	}
	return s.defaultLocale
}
