package web

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/i18n"
)

type Catalog interface {
	List(ctx context.Context, locale string, userID int64, f catalog.Filter) ([]catalog.Movie, error)
	Get(ctx context.Context, locale string, userID, id int64) (catalog.Movie, error)
}

//go:embed templates/*.html
var templateFS embed.FS

type Server struct {
	cat           Catalog
	bundle        *i18n.Bundle
	defaultLocale string
	tpl           *template.Template
}

type pageData struct {
	T      func(string) string
	Locale string
	Movies []catalog.Movie
	Movie  catalog.Movie
	Filter catalog.Filter
}

func New(cat Catalog, bundle *i18n.Bundle, defaultLocale string) (*Server, error) {
	tpl, err := template.ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Server{cat: cat, bundle: bundle, defaultLocale: defaultLocale, tpl: tpl}, nil
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.home)
	mux.HandleFunc("GET /movies", s.movies)
	mux.HandleFunc("GET /movies/{id}", s.movie)
	return mux
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/movies", http.StatusFound)
}

func (s *Server) movies(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	filter := catalog.FilterFromValues(r.URL.Query())
	movies, err := s.cat.List(r.Context(), locale, 0, filter)
	if err != nil {
		slog.Error("list movies", "error", err)
		http.Error(w, "erro ao listar filmes", http.StatusBadGateway)
		return
	}
	s.render(w, "movies", pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		Movies: movies,
		Filter: filter.Normalize(),
	})
}

func (s *Server) movie(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	movie, err := s.cat.Get(r.Context(), locale, 0, id)
	if errors.Is(err, catalog.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("get movie", "error", err)
		http.Error(w, "erro ao carregar filme", http.StatusBadGateway)
		return
	}
	s.render(w, "movie", pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		Movie:  movie,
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
