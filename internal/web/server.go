package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tiofih/PrAssisti/internal/auth"
	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/i18n"
	"github.com/tiofih/PrAssisti/internal/markdown"
	"github.com/tiofih/PrAssisti/internal/poster"
	"github.com/tiofih/PrAssisti/internal/tmdb"
)

type Catalog interface {
	List(ctx context.Context, locale string, userID int64, f catalog.Filter) ([]catalog.Movie, error)
	Random(ctx context.Context, locale string, userID int64, f catalog.Filter) (catalog.Movie, error)
	Genres(ctx context.Context) ([]string, error)
	Get(ctx context.Context, locale string, userID, id int64) (catalog.Movie, error)
	ByTMDBID(ctx context.Context, locale string, userID, tmdbID int64) (catalog.Movie, error)
	Create(ctx context.Context, userID int64, in catalog.MovieInput) (int64, error)
	Update(ctx context.Context, id int64, in catalog.MovieInput) error
	Delete(ctx context.Context, id int64) error
	SetUserState(ctx context.Context, userID, movieID int64, st catalog.UserState) error
	ListQueue(ctx context.Context, userID int64) ([]catalog.QueueItem, []catalog.QueueItem, error)
	QueueKind(ctx context.Context, userID, movieID int64) (string, error)
	AddToQueue(ctx context.Context, userID, movieID int64, kind string) error
	RemoveFromQueue(ctx context.Context, userID, movieID int64) (string, int, error)
	AddToQueueAt(ctx context.Context, userID, movieID int64, kind string, position int) error
	SetQueueOrder(ctx context.Context, userID int64, kind string, ids []int64) error
	MoveQueueItem(ctx context.Context, userID, movieID int64, dir int) error
	AddMovieTag(ctx context.Context, movieID int64, name string) error
	RemoveMovieTag(ctx context.Context, movieID int64, name string) error
	AllTags(ctx context.Context) ([]string, error)
	CreateList(ctx context.Context, userID int64, name string) (int64, error)
	Lists(ctx context.Context, userID int64) ([]catalog.List, error)
	GetList(ctx context.Context, locale string, userID, listID int64) (catalog.List, error)
	RenameList(ctx context.Context, userID, listID int64, name string) error
	DeleteList(ctx context.Context, userID, listID int64) error
	CreateSeries(ctx context.Context, userID int64, in catalog.SeriesInput) (int64, error)
	Seasons(ctx context.Context, userID, seriesID int64) ([]catalog.Season, error)
	SetEpisodeWatched(ctx context.Context, userID, seriesID int64, season, number int, watched bool) error
	Episode(ctx context.Context, userID, seriesID int64, season, number int) (catalog.Episode, error)
	SaveEpisodeState(ctx context.Context, userID, seriesID int64, season, number, rating int, review string, spoiler bool) error
	ContinueWatching(ctx context.Context, userID int64, limit int) ([]catalog.ContinueItem, error)
	SetSeasonWatched(ctx context.Context, userID, seriesID int64, season int, watched bool) error
	AddToList(ctx context.Context, userID, listID, movieID int64) error
	RemoveFromList(ctx context.Context, userID, listID, movieID int64) error
	Stats(ctx context.Context, userID int64) (catalog.Stats, error)
}

type Authenticator interface {
	Authenticate(ctx context.Context, username, password string) (int64, error)
	CreateSession(ctx context.Context, userID int64) (string, error)
	UserForSession(ctx context.Context, token string) (int64, error)
	User(ctx context.Context, id int64) (auth.User, error)
	ChangePassword(ctx context.Context, userID int64, current, next string) error
	ListUsers(ctx context.Context) ([]auth.User, error)
	CreateUser(ctx context.Context, username, password string, admin bool) error
	SetPassword(ctx context.Context, userID int64, next string) error
	DeleteSession(ctx context.Context, token string) error
	DeleteUserSessions(ctx context.Context, userID int64) error
}

type Searcher interface {
	Search(ctx context.Context, query string, year int) ([]tmdb.Movie, error)
	Get(ctx context.Context, id int64) (tmdb.Movie, error)
	SearchTV(ctx context.Context, query string) ([]tmdb.TVShow, error)
	GetTV(ctx context.Context, id int64) (tmdb.TVShow, error)
	GetSeason(ctx context.Context, id int64, season int) ([]tmdb.Episode, error)
}

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static/*
var staticFS embed.FS

// KeySetter é implementado por quem consegue trocar a chave do TMDB em
// runtime (tmdb.Source).
type KeySetter interface {
	SetKey(string)
	HasKey() bool
}

// SettingsStore é a configuração editável pelo admin.
type SettingsStore interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
}

const tmdbKeyName = "tmdb_api_key"

type Server struct {
	cat           Catalog
	cfg           SettingsStore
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

const (
	userIDKey ctxKey = 1
	userKey   ctxKey = 2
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

type pageData struct {
	T      func(string) string
	Locale string
	UserID int64

	Title string // prefixo de <title>; vazio usa só o nome do app
	Nav   string // página atual para aria-current na nav

	Movies            []catalog.Movie
	Filter            catalog.Filter
	Filtered          bool
	RandomURL         string
	ActiveFilterCount int
	TextFilterCount   int
	StatusChips       []statusOption
	HasCrewFilter     bool // diretor/ator: abre o "Mais filtros" sozinho
	Genres            []string
	Tags              []string
	Sorts             []sortOption
	Page              int
	HasPrev, HasNext  bool
	PrevURL, NextURL  string

	Current []catalog.QueueItem
	Backup  []catalog.QueueItem

	Stats     catalog.Stats
	MaxDecade int
	MaxKind   int
	MaxRating int

	Movie        catalog.Movie
	Seasons      []catalog.Season
	WatchedCount int
	EpisodeCount int
	NextEpisode  *catalog.Episode
	Episode      catalog.Episode
	ProgressPct  int
	TVResults    []tmdb.TVShow
	SearchType   string
	QueueKind    string
	Preview      *previewData
	AllTags      []string
	Review       template.HTML // resenha em Markdown já convertida
	Form         catalog.MovieInput
	Results      []tmdb.Movie
	Query        string
	Error        string
	Status       int // status HTTP da página (0 = 200); usado em erro de formulário
	Statuses     []string

	Continue       []catalog.ContinueItem
	Lists          []catalog.List
	List           catalog.List
	CurrentUser    auth.User
	Users          []auth.User
	TMDBConfigured bool
	TMDBHint       string
	Flash          string
	FlashUndo      int64
	FlashKind      string
	FlashPos       int
}

func New(cat Catalog, search Searcher, settingsStore SettingsStore, bundle *i18n.Bundle, defaultLocale string, userID int64, posterDir string, authStore Authenticator, cookieSecure bool) (*Server, error) {
	tpl, err := template.New("").Funcs(template.FuncMap{
		// pct devolve a largura relativa de uma barra de estatística.
		"pct": func(n, max int) int {
			if max <= 0 || n <= 0 {
				return 0
			}
			if n > max {
				n = max
			}
			return (n*100 + max - 1) / max
		},
		"add":  func(a, b int) int { return a + b },
		"icon": icon,
		// year só pega os 4 primeiros dígitos de uma data do TMDB.
		"year": func(d string) string {
			if len(d) < 4 {
				return d
			}
			return d[:4]
		},
	}).ParseFS(templateFS, "templates/*.html")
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
		cfg:           settingsStore,
		tpl:           tpl,
	}, nil
}

func (s *Server) Routes() http.Handler {
	app := http.NewServeMux()
	app.HandleFunc("GET /", s.home)
	app.HandleFunc("GET /movies", s.movies)
	app.HandleFunc("GET /movies/random", s.randomMovie)
	app.HandleFunc("GET /movies/new", s.newMovieForm)
	app.HandleFunc("GET /tmdb/{id}", s.previewMovie)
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
	app.HandleFunc("POST /queue/{id}/restore", s.restoreQueueItem)
	app.HandleFunc("POST /queue/reorder", s.reorderQueue)
	app.HandleFunc("POST /movies/{id}/episodes", s.toggleEpisode)
	app.HandleFunc("POST /movies/{id}/seasons/{season}", s.toggleSeason)
	app.HandleFunc("GET /movies/{id}/episodes/{season}/{number}", s.episodePage)
	app.HandleFunc("POST /movies/{id}/episodes/{season}/{number}", s.saveEpisode)
	app.HandleFunc("GET /posters/{name...}", s.poster)
	app.HandleFunc("POST /movies/{id}/tags", s.addTag)
	app.HandleFunc("POST /movies/{id}/tags/remove", s.removeTag)
	app.HandleFunc("GET /stats", s.stats)
	app.HandleFunc("GET /lists", s.lists)
	app.HandleFunc("POST /lists", s.createList)
	app.HandleFunc("GET /lists/{id}", s.list)
	app.HandleFunc("POST /lists/{id}/rename", s.renameList)
	app.HandleFunc("POST /lists/{id}/delete", s.deleteList)
	app.HandleFunc("POST /movies/{id}/lists", s.addToList)
	app.HandleFunc("POST /lists/{id}/movies/{movie}/remove", s.removeFromList)
	app.HandleFunc("GET /settings", s.settings)
	app.HandleFunc("POST /settings/password", s.changePassword)
	app.HandleFunc("POST /settings/sessions", s.logoutAll)
	app.HandleFunc("POST /settings/users", s.createUser)
	app.HandleFunc("POST /settings/users/{id}/password", s.resetUserPassword)
	app.HandleFunc("POST /settings/tmdb", s.saveTMDBKey)

	root := http.NewServeMux()
	root.HandleFunc("GET /lang/{code}", s.setLang)
	root.HandleFunc("GET /login", s.loginForm)
	root.HandleFunc("POST /login", s.login)
	root.HandleFunc("POST /logout", s.logout)
	root.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		s.serveStatic(w, r, "manifest.webmanifest", "application/manifest+json", "public, max-age=3600")
	})
	root.HandleFunc("GET /sw.js", func(w http.ResponseWriter, r *http.Request) {
		// sw.js não pode ficar em cache: é o canal de atualização do PWA.
		s.serveStatic(w, r, "sw.js", "text/javascript; charset=utf-8", "no-cache")
	})
	root.HandleFunc("GET /icon.svg", func(w http.ResponseWriter, r *http.Request) {
		s.serveStatic(w, r, "icon.svg", "image/svg+xml", "public, max-age=86400")
	})
	root.HandleFunc("GET /static/{path...}", s.staticAsset)
	root.Handle("/", s.requireAuth(app))
	return s.securityHeaders(s.sameOrigin(root))
}

// cspHeader é a política de conteúdo. Script só de /static (nada inline):
// todo JS inline virou arquivo, inclusive confirmações de delete.
const cspHeader = "default-src 'self'; " +
	"img-src 'self' data: https://image.tmdb.org; " +
	// style inline: as barras de progresso usam style="width: N%" com valor
	// calculado no servidor (nenhuma entrada livre). Trocar por <progress>
	// não muda a segurança, então 'unsafe-inline' fica só no CSS.
	"style-src 'self' 'unsafe-inline'; " +
	"script-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// securityHeaders aplica os headers de segurança em toda resposta, inclusive
// assets e páginas de erro.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", cspHeader)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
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

// poster serve um pôster do diretório do vault. Fica atrás do auth: sem
// sessão não há listagem nem arquivo. A leitura usa os.Root, então nome com
// "../" não sai do diretório de pôsteres.
func (s *Server) poster(w http.ResponseWriter, r *http.Request) {
	if s.posterDir == "" {
		http.NotFound(w, r)
		return
	}
	dir, err := os.OpenRoot(s.posterDir)
	if err != nil {
		slog.Error("abrir diretório de pôsteres", "error", err)
		http.NotFound(w, r)
		return
	}
	defer dir.Close()

	f, err := dir.Open(filepath.FromSlash(r.PathValue("name")))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		// Diretório nunca lista: só arquivo existente sai daqui.
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request, name, contentType, cacheControl string) {
	data, err := staticFS.ReadFile("static/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.writeAsset(w, r, contentType, cacheControl, data)
}

// staticAsset serve /static/* do embed (css, js, ícones) com ETag e gzip.
func (s *Server) staticAsset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("path")
	if !fs.ValidPath(name) {
		http.NotFound(w, r)
		return
	}
	contentType := mime.TypeByExtension(filepath.Ext(name))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	s.serveStatic(w, r, name, contentType, "public, max-age=3600")
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	if s.auth == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookie); err == nil {
			if uid, err := s.auth.UserForSession(r.Context(), c.Value); err == nil {
				ctx := context.WithValue(r.Context(), userIDKey, uid)
				if user, err := s.auth.User(ctx, uid); err == nil {
					ctx = context.WithValue(ctx, userKey, user)
				}
				next.ServeHTTP(w, r.WithContext(ctx))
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
	s.render(w, r, "login", pageData{T: s.bundle.Func(locale), Locale: locale, Title: s.bundle.T(locale, "login.title")})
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
		s.render(w, r, "login", pageData{Status: http.StatusTooManyRequests, T: s.bundle.Func(locale), Locale: locale, Error: s.bundle.T(locale, "err.too_many")})
		return
	}
	uid, err := s.auth.Authenticate(r.Context(), username, r.FormValue("password"))
	if err != nil {
		s.loginLimiter.Fail(key)
		s.render(w, r, "login", pageData{Status: http.StatusUnauthorized, T: s.bundle.Func(locale), Locale: locale, Error: s.bundle.T(locale, "err.invalid_credentials")})
		return
	}
	s.loginLimiter.Reset(key)
	token, err := s.auth.CreateSession(r.Context(), uid)
	if err != nil {
		http.Error(w, s.bundle.T(locale, "err.session"), http.StatusInternalServerError)
		return
	}
	s.setSessionCookie(w, token)
	http.Redirect(w, r, "/movies", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if s.auth != nil {
		if c, err := r.Cookie(sessionCookie); err == nil {
			_ = s.auth.DeleteSession(r.Context(), c.Value)
		}
	}
	s.clearSessionCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// currentUser devolve quem está logado. Sem autenticação configurada (modo
// single-user), devolve um admin — não há ninguém a restringir.
func (s *Server) currentUser(r *http.Request) auth.User {
	if u, ok := r.Context().Value(userKey).(auth.User); ok {
		return u
	}
	if s.auth == nil {
		return auth.User{ID: s.userID, Username: "", IsAdmin: true}
	}
	return auth.User{ID: s.userIDFor(r)}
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
	data := pageData{
		T:                 s.bundle.Func(locale),
		Locale:            locale,
		UserID:            s.userIDFor(r),
		Title:             s.bundle.T(locale, "nav.movies"),
		Nav:               "movies",
		Movies:            movies,
		Filter:            norm,
		Filtered:          norm.ActiveCount() > 0,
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
	s.render(w, r, "edit", pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userIDFor(r),
		Title:  s.bundle.T(locale, "form.edit"),
		Nav:    "movies",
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
	http.Redirect(w, r, fmt.Sprintf("/movies/%d?flash=saved", id), http.StatusSeeOther)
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
	s.render(w, r, "stats", pageData{
		T:         s.bundle.Func(locale),
		Locale:    locale,
		UserID:    s.userIDFor(r),
		Title:     s.bundle.T(locale, "stats.title"),
		Nav:       "stats",
		Stats:     st,
		MaxDecade: maxCount(st.ByDecade),
		MaxKind:   maxCount(st.ByKind),
		MaxRating: maxCount(st.Ratings),
	})
}

// maxCount devolve o maior Count da série, usado para escalar as barras.
func maxCount(rows []catalog.StatCount) int {
	max := 0
	for _, row := range rows {
		if row.Count > max {
			max = row.Count
		}
	}
	return max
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
	flash, undo, kind, position := s.flashFromQuery(locale, r)
	s.render(w, r, "queue", pageData{
		T:         s.bundle.Func(locale),
		Locale:    locale,
		UserID:    s.userIDFor(r),
		Title:     s.bundle.T(locale, "nav.queue"),
		Nav:       "queue",
		Current:   current,
		Backup:    backup,
		Flash:     flash,
		FlashUndo: undo,
		FlashKind: kind,
		FlashPos:  position,
	})
}

// flashFromQuery monta o toast a partir de ?flash=, e o undo quando existe.
func (s *Server) flashFromQuery(locale string, r *http.Request) (string, int64, string, int) {
	q := r.URL.Query()
	switch q.Get("flash") {
	case "queued":
		return s.bundle.T(locale, "flash.queued"), 0, "", 0
	case "saved":
		return s.bundle.T(locale, "flash.saved"), 0, "", 0
	case "added":
		return s.bundle.T(locale, "flash.added"), 0, "", 0
	case "list_added":
		return s.bundle.T(locale, "flash.list_added"), 0, "", 0
	case "list_renamed":
		return s.bundle.T(locale, "flash.list_renamed"), 0, "", 0
	case "list_deleted":
		return s.bundle.T(locale, "flash.list_deleted"), 0, "", 0
	case "list_name":
		return s.bundle.T(locale, "lists.name_required"), 0, "", 0
	case "tagged":
		return s.bundle.T(locale, "flash.tagged"), 0, "", 0
	case "password":
		return s.bundle.T(locale, "flash.password_changed"), 0, "", 0
	case "user_created":
		return s.bundle.T(locale, "flash.user_created"), 0, "", 0
	case "tmdb":
		return s.bundle.T(locale, "flash.tmdb_saved"), 0, "", 0
	case "restored":
		return s.bundle.T(locale, "flash.restored"), 0, "", 0
	case "removed":
		kind := q.Get("kind")
		if !catalog.ValidQueueKind(kind) {
			kind = catalog.QueueCurrent
		}
		id, _ := strconv.ParseInt(q.Get("undo"), 10, 64)
		pos, _ := strconv.Atoi(q.Get("pos"))
		return s.bundle.T(locale, "flash.removed"), id, kind, pos
	}
	return "", 0, "", 0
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
	http.Redirect(w, r, fmt.Sprintf("/movies/%d?flash=queued", id), http.StatusSeeOther)
}

func (s *Server) removeFromQueue(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	kind := r.FormValue("kind")
	if !catalog.ValidQueueKind(kind) {
		kind = catalog.QueueCurrent
	}
	removedKind, position, err := s.cat.RemoveFromQueue(r.Context(), s.userIDFor(r), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if catalog.ValidQueueKind(removedKind) {
		kind = removedKind
	}
	http.Redirect(w, r,
		fmt.Sprintf("/queue?flash=removed&undo=%d&kind=%s&pos=%d", id, kind, position),
		http.StatusSeeOther)
}

// restoreQueueItem desfaz a remoção devolvendo o filme à posição original.
func (s *Server) restoreQueueItem(w http.ResponseWriter, r *http.Request) {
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
		kind = catalog.QueueCurrent
	}
	position, _ := strconv.Atoi(r.FormValue("pos"))
	if err := s.cat.AddToQueueAt(r.Context(), s.userIDFor(r), id, kind, position); err != nil {
		http.Error(w, s.errText(s.locale(r), err), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/queue?flash=restored", http.StatusSeeOther)
}

// reorderQueue grava a ordem arrastada na tela. Recebe os ids na ordem final.
func (s *Server) reorderQueue(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	kind := r.FormValue("kind")
	if !catalog.ValidQueueKind(kind) {
		http.Error(w, s.bundle.T(s.locale(r), "err.queue_kind"), http.StatusBadRequest)
		return
	}
	ids, err := parseIDs(r.FormValue("ids"))
	if err != nil || len(ids) == 0 {
		http.Error(w, s.bundle.T(s.locale(r), "err.queue_order"), http.StatusBadRequest)
		return
	}
	if err := s.cat.SetQueueOrder(r.Context(), s.userIDFor(r), kind, ids); err != nil {
		http.Error(w, s.errText(s.locale(r), err), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// parseIDs lê "3,1,7" na ordem em que veio.
func parseIDs(raw string) ([]int64, error) {
	parts := strings.Split(raw, ",")
	ids := make([]int64, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		id, err := strconv.ParseInt(p, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("id inválido: %q", p)
		}
		ids = append(ids, id)
	}
	return ids, nil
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
	s.render(w, r, "movie", pageData{
		T:            s.bundle.Func(locale),
		Locale:       locale,
		UserID:       s.userIDFor(r),
		Title:        movie.Title,
		Nav:          "movies",
		Movie:        movie,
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

// lists mostra as listas curadas do usuário.
func (s *Server) lists(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	lists, err := s.cat.Lists(r.Context(), s.userIDFor(r))
	if err != nil {
		slog.Error("list lists", "error", err)
		http.Error(w, s.bundle.T(locale, "err.generic"), http.StatusBadGateway)
		return
	}
	flash, _, _, _ := s.flashFromQuery(locale, r)
	s.render(w, r, "lists", pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userIDFor(r),
		Title:  s.bundle.T(locale, "lists.title"),
		Nav:    "lists",
		Lists:  lists,
		Flash:  flash,
	})
}

// createList cria uma lista e abre ela.
func (s *Server) createList(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	id, err := s.cat.CreateList(r.Context(), s.userIDFor(r), r.FormValue("name"))
	if errors.Is(err, catalog.ErrEmptyListName) {
		http.Redirect(w, r, "/lists?flash=list_name", http.StatusSeeOther)
		return
	}
	if err != nil {
		slog.Error("create list", "error", err)
		http.Error(w, s.bundle.T(locale, "err.generic"), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/lists/%d", id), http.StatusSeeOther)
}

// list mostra uma lista com os filmes dela.
func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	list, err := s.cat.GetList(r.Context(), locale, s.userIDFor(r), id)
	if errors.Is(err, catalog.ErrListNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("get list", "error", err)
		http.Error(w, s.bundle.T(locale, "err.generic"), http.StatusBadGateway)
		return
	}
	for i := range list.Items {
		list.Items[i].Poster = posterURL(list.Items[i].Poster)
	}
	s.render(w, r, "list", pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userIDFor(r),
		Title:  list.Name,
		Nav:    "lists",
		List:   list,
	})
}

func (s *Server) renameList(w http.ResponseWriter, r *http.Request) {
	id, ok := s.listIDFromPath(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	if err := s.cat.RenameList(r.Context(), s.userIDFor(r), id, r.FormValue("name")); err != nil {
		if errors.Is(err, catalog.ErrEmptyListName) || errors.Is(err, catalog.ErrListNotFound) {
			http.Redirect(w, r, "/lists", http.StatusSeeOther)
			return
		}
		slog.Error("rename list", "error", err)
		http.Error(w, s.bundle.T(s.locale(r), "err.generic"), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/lists/%d?flash=list_renamed", id), http.StatusSeeOther)
}

func (s *Server) deleteList(w http.ResponseWriter, r *http.Request) {
	id, ok := s.listIDFromPath(w, r)
	if !ok {
		return
	}
	if err := s.cat.DeleteList(r.Context(), s.userIDFor(r), id); err != nil && !errors.Is(err, catalog.ErrListNotFound) {
		slog.Error("delete list", "error", err)
		http.Error(w, s.bundle.T(s.locale(r), "err.generic"), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, "/lists?flash=list_deleted", http.StatusSeeOther)
}

// addToList põe o filme numa lista escolhida no formulário da página dele.
func (s *Server) addToList(w http.ResponseWriter, r *http.Request) {
	movieID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	id, err := strconv.ParseInt(r.FormValue("list_id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	if err := s.cat.AddToList(r.Context(), s.userIDFor(r), id, movieID); err != nil {
		if errors.Is(err, catalog.ErrListNotFound) {
			http.NotFound(w, r)
			return
		}
		slog.Error("add to list", "error", err)
		http.Error(w, s.bundle.T(locale, "err.generic"), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d?flash=list_added", movieID), http.StatusSeeOther)
}

func (s *Server) removeFromList(w http.ResponseWriter, r *http.Request) {
	id, ok := s.listIDFromPath(w, r)
	if !ok {
		return
	}
	movieID, err := strconv.ParseInt(r.PathValue("movie"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.cat.RemoveFromList(r.Context(), s.userIDFor(r), id, movieID); err != nil {
		slog.Error("remove from list", "error", err)
		http.Error(w, s.bundle.T(s.locale(r), "err.generic"), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/lists/%d", id), http.StatusSeeOther)
}

func (s *Server) listIDFromPath(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}

// settings mostra a conta atual. Blocos de administração entram depois.
func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	flash, _, _, _ := s.flashFromQuery(locale, r)
	data := pageData{
		T:           s.bundle.Func(locale),
		Locale:      locale,
		UserID:      s.userIDFor(r),
		Title:       s.bundle.T(locale, "settings.title"),
		Nav:         "settings",
		CurrentUser: s.currentUser(r),
		Flash:       flash,
	}
	if s.currentUser(r).IsAdmin && s.auth != nil {
		users, err := s.auth.ListUsers(r.Context())
		if err != nil {
			slog.Error("list users", "error", err)
		}
		data.Users = users
		if s.cfg != nil {
			if key, err := s.cfg.Get(r.Context(), tmdbKeyName); err == nil && key != "" {
				data.TMDBConfigured = true
				data.TMDBHint = maskKey(key)
			}
		}
	}
	s.render(w, r, "settings", data)
}

// changePassword troca a senha do próprio usuário.
// setSessionCookie grava o cookie de sessão. É o único cookie com o token.
func (s *Server) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cookieSecure,
		MaxAge:   int(auth.SessionDuration.Seconds()),
	})
}

// clearSessionCookie expira o cookie no browser.
func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cookieSecure,
	})
}

// logoutAll derruba todas as sessões do usuário, inclusive a atual.
func (s *Server) logoutAll(w http.ResponseWriter, r *http.Request) {
	if s.auth != nil {
		if err := s.auth.DeleteUserSessions(r.Context(), s.userIDFor(r)); err != nil {
			slog.Error("logout all", "error", err)
			http.Error(w, s.bundle.T(s.locale(r), "err.generic"), http.StatusBadGateway)
			return
		}
	}
	s.clearSessionCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	current := r.FormValue("current")
	next := r.FormValue("new")
	if next != r.FormValue("confirm") {
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.password_mismatch"))
		return
	}
	if len(next) < auth.MinPasswordLength {
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.password_short"))
		return
	}
	if err := s.auth.ChangePassword(r.Context(), s.userIDFor(r), current, next); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.password_wrong"))
			return
		}
		if errors.Is(err, auth.ErrWeakPassword) {
			s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.password_short"))
			return
		}
		slog.Error("change password", "error", err)
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "err.generic"))
		return
	}
	// A troca derrubou todas as sessões (inclusive esta): devolve uma nova para
	// quem acabou de trocar não cair no login.
	token, err := s.auth.CreateSession(r.Context(), s.userIDFor(r))
	if err != nil {
		slog.Error("recreate session after password change", "error", err)
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "err.generic"))
		return
	}
	s.setSessionCookie(w, token)
	http.Redirect(w, r, "/settings?flash=password", http.StatusSeeOther)
}

// createUser cria uma conta (só admin).
func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || !s.requireAdmin(w, r) {
		return
	}
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	err := s.auth.CreateUser(r.Context(),
		r.FormValue("username"), r.FormValue("password"), r.FormValue("admin") == "on")
	switch {
	case err == nil:
		http.Redirect(w, r, "/settings?flash=user_created", http.StatusSeeOther)
	case errors.Is(err, auth.ErrUserExists):
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.user_exists"))
	case errors.Is(err, auth.ErrWeakPassword):
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.password_short"))
	case errors.Is(err, auth.ErrInvalidUsername):
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.user_invalid"))
	default:
		slog.Error("create user", "error", err)
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "err.generic"))
	}
}

// resetUserPassword redefine a senha de outra conta (só admin).
func (s *Server) resetUserPassword(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || !s.requireAdmin(w, r) {
		return
	}
	locale := s.locale(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	switch err := s.auth.SetPassword(r.Context(), id, r.FormValue("password")); {
	case err == nil:
		http.Redirect(w, r, "/settings?flash=password", http.StatusSeeOther)
	case errors.Is(err, auth.ErrWeakPassword):
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.password_short"))
	default:
		slog.Error("reset password", "error", err)
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "err.generic"))
	}
}

// saveTMDBKey valida a chave contra o TMDB antes de gravar. A chave nunca é
// exibida nem registrada em log.
func (s *Server) saveTMDBKey(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || !s.requireAdmin(w, r) {
		return
	}
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	key := strings.TrimSpace(r.FormValue("key"))

	if key != "" {
		// Valida antes de gravar: chave errada tem que doer agora, não na
		// primeira busca.
		probe := tmdb.New(key)
		if _, err := probe.Search(r.Context(), "matrix", 0); err != nil {
			slog.Warn("chave do TMDB rejeitada", "error", err)
			s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.tmdb_invalid"))
			return
		}
	}
	if s.cfg != nil {
		if err := s.cfg.Set(r.Context(), tmdbKeyName, key); err != nil {
			slog.Error("save tmdb key", "error", err)
			s.renderSettingsError(w, r, locale, s.bundle.T(locale, "err.generic"))
			return
		}
	}
	if setter, ok := s.search.(KeySetter); ok {
		setter.SetKey(key)
	}
	http.Redirect(w, r, "/settings?flash=tmdb", http.StatusSeeOther)
}

// maskKey mostra só os 4 últimos dígitos.
func maskKey(key string) string {
	if len(key) <= 4 {
		return "••••"
	}
	return "••••" + key[len(key)-4:]
}

// requireAdmin bloqueia quem não é admin. Responde 403 e devolve false.
func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if s.auth == nil {
		// Modo single-user sem autenticação: não há contas para gerenciar.
		http.NotFound(w, r)
		return false
	}
	if s.currentUser(r).IsAdmin {
		return true
	}
	http.Error(w, s.bundle.T(s.locale(r), "err.forbidden"), http.StatusForbidden)
	return false
}

func (s *Server) renderSettingsError(w http.ResponseWriter, r *http.Request, locale, msg string) {
	s.render(w, r, "settings", pageData{
		Status:      http.StatusUnprocessableEntity,
		T:           s.bundle.Func(locale),
		Locale:      locale,
		UserID:      s.userIDFor(r),
		Title:       s.bundle.T(locale, "settings.title"),
		Nav:         "settings",
		CurrentUser: s.currentUser(r),
		Error:       msg,
	})
}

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

// render executa o template num buffer e só então escreve. Sem o buffer, um
// erro no meio da execução já teria mandado 200 + HTML parcial, e o http.Error
// de depois não conseguiria mais mudar o status.
func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, data pageData) {
	var buf bytes.Buffer
	if err := s.tpl.ExecuteTemplate(&buf, name, data); err != nil {
		slog.Error("render template", "template", name, "error", err)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		http.Error(w, s.bundle.T(s.defaultLocale, "err.template"), http.StatusInternalServerError)
		return
	}
	status := data.Status
	if status == 0 {
		status = http.StatusOK
	}
	if status != http.StatusOK {
		// Página de erro é pequena: status explícito e sem compressão.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write(buf.Bytes())
		return
	}
	s.writeAsset(w, r, "text/html; charset=utf-8", "no-cache", buf.Bytes())
}

// acceptsGzip checa o Accept-Encoding do cliente. q=0 ("gzip;q=0") é raro o
// bastante para não justificar um parser completo.
func acceptsGzip(r *http.Request) bool {
	return r != nil && strings.Contains(strings.ToLower(r.Header.Get("Accept-Encoding")), "gzip")
}

// compressible diz se vale comprimir o tipo. Imagem/fonte já vem comprimida.
func compressible(contentType string) bool {
	ct := strings.ToLower(contentType)
	return strings.HasPrefix(ct, "text/") ||
		strings.HasPrefix(ct, "application/json") ||
		strings.HasPrefix(ct, "application/manifest+json") ||
		strings.HasPrefix(ct, "image/svg+xml")
}

// writeAsset escreve um asset com ETag e cache: a segunda visita vira 304 (ou
// nem sai do disco do browser, dentro do max-age).
func (s *Server) writeAsset(w http.ResponseWriter, r *http.Request, contentType, cacheControl string, data []byte) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Cache-Control", cacheControl)
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(data))
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if !compressible(contentType) {
		_, _ = w.Write(data)
		return
	}
	h.Set("Vary", "Accept-Encoding")
	if !acceptsGzip(r) {
		_, _ = w.Write(data)
		return
	}
	h.Set("Content-Encoding", "gzip")
	gz := gzip.NewWriter(w)
	_, _ = gz.Write(data)
	_ = gz.Close()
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

// errText traduz erros de validação conhecidos. O resto vira uma mensagem
// genérica: o texto cru pode vazar caminho, SQL ou api_key para a página.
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
		slog.Error("handler error", "error", err, "locale", locale)
		return s.bundle.T(locale, "err.generic")
	}
	return s.bundle.T(locale, key)
}
