package web

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tiofih/PrAssisti/internal/auth"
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
	Stats(ctx context.Context, userID int64) (catalog.Stats, error)
}

type Authenticator interface {
	Authenticate(ctx context.Context, username, password string) (int64, error)
	CreateSession(ctx context.Context, userID int64) (string, error)
	UserForSession(ctx context.Context, token string) (int64, error)
	DeleteSession(ctx context.Context, token string) error
}

type Searcher interface {
	Search(ctx context.Context, query string, year int) ([]tmdb.Movie, error)
	Get(ctx context.Context, id int64) (tmdb.Movie, error)
}

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static/*
var staticFS embed.FS

type Server struct {
	cat           Catalog
	search        Searcher
	bundle        *i18n.Bundle
	defaultLocale string
	userID        int64
	posterDir     string
	auth          Authenticator
	cookieSecure  bool
	loginLimiter  *auth.LoginLimiter
	tpl           *template.Template
}

const sessionCookie = "prassisti_session"

type ctxKey int

const userIDKey ctxKey = 1

type pageData struct {
	T        func(string) string
	Locale   string
	UserID   int64
	Movies   []catalog.Movie
	Current  []catalog.QueueItem
	Backup   []catalog.QueueItem
	Stats    catalog.Stats
	Movie    catalog.Movie
	Filter   catalog.Filter
	Form     catalog.MovieInput
	Results  []tmdb.Movie
	Query    string
	Error    string
	Statuses []string
}

func New(cat Catalog, search Searcher, bundle *i18n.Bundle, defaultLocale string, userID int64, posterDir string, authStore Authenticator, cookieSecure bool) (*Server, error) {
	tpl, err := template.ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Server{
		cat:           cat,
		search:        search,
		bundle:        bundle,
		defaultLocale: defaultLocale,
		userID:        userID,
		posterDir:     posterDir,
		auth:          authStore,
		cookieSecure:  cookieSecure,
		loginLimiter:  auth.NewLoginLimiter(5, 15*time.Minute),
		tpl:           tpl,
	}, nil
}

func (s *Server) Routes() http.Handler {
	app := http.NewServeMux()
	app.HandleFunc("GET /", s.home)
	app.HandleFunc("GET /movies", s.movies)
	app.HandleFunc("GET /movies/new", s.newMovieForm)
	app.HandleFunc("POST /movies", s.createMovie)
	app.HandleFunc("GET /movies/{id}", s.movie)
	app.HandleFunc("GET /movies/{id}/edit", s.editMovieForm)
	app.HandleFunc("POST /movies/{id}", s.updateMovie)
	app.HandleFunc("POST /movies/{id}/delete", s.deleteMovie)
	app.HandleFunc("POST /movies/{id}/state", s.updateState)
	app.HandleFunc("GET /queue", s.queue)
	app.HandleFunc("POST /movies/{id}/queue", s.addToQueue)
	app.HandleFunc("POST /queue/{id}/remove", s.removeFromQueue)
	app.HandleFunc("POST /queue/{id}/move", s.moveQueue)
	app.HandleFunc("GET /stats", s.stats)

	root := http.NewServeMux()
	root.HandleFunc("GET /lang/{code}", s.setLang)
	root.HandleFunc("GET /login", s.loginForm)
	root.HandleFunc("POST /login", s.login)
	root.HandleFunc("POST /logout", s.logout)
	root.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		s.serveStatic(w, "manifest.webmanifest", "application/manifest+json")
	})
	root.HandleFunc("GET /sw.js", func(w http.ResponseWriter, r *http.Request) {
		s.serveStatic(w, "sw.js", "text/javascript; charset=utf-8")
	})
	root.HandleFunc("GET /icon.svg", func(w http.ResponseWriter, r *http.Request) {
		s.serveStatic(w, "icon.svg", "image/svg+xml")
	})
	if s.posterDir != "" {
		root.Handle("GET /posters/", http.StripPrefix("/posters/", http.FileServer(http.Dir(s.posterDir))))
	}
	root.Handle("/", s.requireAuth(app))
	return s.sameOrigin(root)
}

// sameOrigin bloqueia POSTs cross-site (CSRF) quando Origin/Referer não batem.
func (s *Server) sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if origin := r.Header.Get("Origin"); origin != "" {
				if !sameHost(origin, r.Host) {
					http.Error(w, s.bundle.T(s.defaultLocale, "err.origin"), http.StatusForbidden)
					return
				}
			} else if ref := r.Header.Get("Referer"); ref != "" {
				if !sameHost(ref, r.Host) {
					http.Error(w, s.bundle.T(s.defaultLocale, "err.origin"), http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func sameHost(raw, host string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Host == host {
		return true
	}
	return u.Hostname() == hostOnly(host)
}

func hostOnly(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

func (s *Server) serveStatic(w http.ResponseWriter, name, contentType string) {
	data, err := staticFS.ReadFile("static/" + name)
	if err != nil {
		http.NotFound(w, nil)
		return
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(data)
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	if s.auth == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookie); err == nil {
			if uid, err := s.auth.UserForSession(r.Context(), c.Value); err == nil {
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userIDKey, uid)))
				return
			}
		}
		if r.Method == http.MethodGet {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		http.Error(w, s.bundle.T(s.defaultLocale, "err.unauthorized"), http.StatusUnauthorized)
	})
}

func (s *Server) setLang(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if code != "pt-BR" && code != "en" {
		http.NotFound(w, r)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "lang",
		Value:    code,
		Path:     "/",
		MaxAge:   365 * 24 * 3600,
		SameSite: http.SameSiteLaxMode,
	})
	target := "/movies"
	if ref := r.Header.Get("Referer"); ref != "" {
		if u, err := url.Parse(ref); err == nil && sameHost(ref, r.Host) {
			target = u.RequestURI()
		}
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) loginForm(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	s.render(w, "login", pageData{T: s.bundle.Func(locale), Locale: locale})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	if s.auth == nil {
		http.Redirect(w, r, "/movies", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	username := r.FormValue("username")
	key := hostOnly(r.RemoteAddr) + "|" + strings.ToLower(username)
	if !s.loginLimiter.Allowed(key) {
		w.WriteHeader(http.StatusTooManyRequests)
		s.render(w, "login", pageData{T: s.bundle.Func(locale), Locale: locale, Error: s.bundle.T(locale, "err.too_many")})
		return
	}
	uid, err := s.auth.Authenticate(r.Context(), username, r.FormValue("password"))
	if err != nil {
		s.loginLimiter.Fail(key)
		w.WriteHeader(http.StatusUnauthorized)
		s.render(w, "login", pageData{T: s.bundle.Func(locale), Locale: locale, Error: s.bundle.T(locale, "err.invalid_credentials")})
		return
	}
	s.loginLimiter.Reset(key)
	token, err := s.auth.CreateSession(r.Context(), uid)
	if err != nil {
		http.Error(w, s.bundle.T(locale, "err.session"), http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cookieSecure,
		MaxAge:   int(auth.SessionDuration.Seconds()),
	})
	http.Redirect(w, r, "/movies", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if s.auth != nil {
		if c, err := r.Cookie(sessionCookie); err == nil {
			_ = s.auth.DeleteSession(r.Context(), c.Value)
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) userIDFor(r *http.Request) int64 {
	if uid, ok := r.Context().Value(userIDKey).(int64); ok {
		return uid
	}
	return s.userID
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/movies", http.StatusFound)
}

func (s *Server) movies(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	filter := catalog.FilterFromValues(r.URL.Query())
	movies, err := s.cat.List(r.Context(), locale, s.userIDFor(r), filter)
	if err != nil {
		slog.Error("list movies", "error", err)
		http.Error(w, s.bundle.T(locale, "err.list_movies"), http.StatusBadGateway)
		return
	}
	for i := range movies {
		movies[i].Poster = posterURL(movies[i].Poster)
	}
	s.render(w, "movies", pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userIDFor(r),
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
		UserID:  s.userIDFor(r),
		Results: results,
		Query:   query,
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
	s.render(w, "edit", pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userIDFor(r),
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

func (s *Server) updateState(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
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
	http.Redirect(w, r, fmt.Sprintf("/movies/%d", id), http.StatusSeeOther)
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	st, err := s.cat.Stats(r.Context(), s.userIDFor(r))
	if err != nil {
		slog.Error("stats", "error", err)
		http.Error(w, s.bundle.T(locale, "err.load_stats"), http.StatusBadGateway)
		return
	}
	for i := range st.TopRated {
		st.TopRated[i].Poster = posterURL(st.TopRated[i].Poster)
	}
	s.render(w, "stats", pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userIDFor(r),
		Stats:  st,
	})
}

func (s *Server) queue(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	current, backup, err := s.cat.ListQueue(r.Context(), s.userIDFor(r))
	if err != nil {
		slog.Error("list queue", "error", err)
		http.Error(w, s.bundle.T(locale, "err.load_queue"), http.StatusBadGateway)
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
		UserID:  s.userIDFor(r),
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
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	kind := r.FormValue("kind")
	if !catalog.ValidQueueKind(kind) {
		http.Error(w, s.bundle.T(s.locale(r), "err.queue_kind"), http.StatusBadRequest)
		return
	}
	if err := s.cat.AddToQueue(r.Context(), s.userIDFor(r), id, kind); err != nil {
		http.Error(w, s.errText(s.locale(r), err), http.StatusBadRequest)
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
	if err := s.cat.RemoveFromQueue(r.Context(), s.userIDFor(r), id); err != nil {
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
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	dir := 1
	if r.FormValue("dir") == "up" {
		dir = -1
	}
	if err := s.cat.MoveQueueItem(r.Context(), s.userIDFor(r), id, dir); err != nil {
		http.Error(w, s.errText(s.locale(r), err), http.StatusBadRequest)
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
	s.render(w, "movie", pageData{
		T:        s.bundle.Func(locale),
		Locale:   locale,
		UserID:   s.userIDFor(r),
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

func (s *Server) renderFormError(w http.ResponseWriter, r *http.Request, name, locale string, form catalog.MovieInput, msg string) {
	w.WriteHeader(http.StatusUnprocessableEntity)
	s.render(w, name, pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userIDFor(r),
		Form:   form,
		Error:  msg,
	})
}

func (s *Server) render(w http.ResponseWriter, name string, data pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tpl.ExecuteTemplate(w, name, data); err != nil {
		slog.Error("render template", "template", name, "error", err)
		http.Error(w, s.bundle.T(s.defaultLocale, "err.template"), http.StatusInternalServerError)
	}
}

// locale resolve ?lang= → cookie → Accept-Language (por q-value) → padrão.
func (s *Server) locale(r *http.Request) string {
	valid := func(v string) bool { return v == "pt-BR" || v == "en" }

	if lang := r.URL.Query().Get("lang"); valid(lang) {
		return lang
	}
	if c, err := r.Cookie("lang"); err == nil && valid(c.Value) {
		return c.Value
	}
	if lang := negotiateLanguage(r.Header.Get("Accept-Language")); lang != "" {
		return lang
	}
	return s.defaultLocale
}

// negotiateLanguage escolhe pt-BR/en respeitando a ordem e o q-value do header.
func negotiateLanguage(header string) string {
	type entry struct {
		tag string
		q   float64
	}
	var entries []entry
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(part, ";")
		tag := strings.ToLower(strings.TrimSpace(fields[0]))
		if tag == "" {
			continue
		}
		q := 1.0
		for _, f := range fields[1:] {
			f = strings.TrimSpace(f)
			if strings.HasPrefix(f, "q=") {
				if v, err := strconv.ParseFloat(strings.TrimPrefix(f, "q="), 64); err == nil {
					q = v
				}
			}
		}
		entries = append(entries, entry{tag: tag, q: q})
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].q > entries[j].q })
	for _, e := range entries {
		if e.q <= 0 {
			continue
		}
		switch {
		case strings.HasPrefix(e.tag, "pt"):
			return "pt-BR"
		case strings.HasPrefix(e.tag, "en"):
			return "en"
		}
	}
	return ""
}

// errText traduz erros de validação conhecidos; mantém o resto como veio.
func (s *Server) errText(locale string, err error) string {
	var key string
	switch {
	case errors.Is(err, catalog.ErrTitleRequired):
		key = "val.title"
	case errors.Is(err, catalog.ErrInvalidYear):
		key = "val.year"
	case errors.Is(err, catalog.ErrInvalidRuntime):
		key = "val.runtime"
	case errors.Is(err, catalog.ErrInvalidKind):
		key = "val.kind"
	case errors.Is(err, catalog.ErrInvalidStatus):
		key = "val.status"
	case errors.Is(err, catalog.ErrInvalidRating):
		key = "val.rating"
	default:
		return err.Error()
	}
	return s.bundle.T(locale, key)
}
