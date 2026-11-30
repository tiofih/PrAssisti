package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/tiofih/PrAssisti/internal/auth"
	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/i18n"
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
	ApplyTMDB(ctx context.Context, id int64, in catalog.MovieInput) error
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

// staticVersions dá um hash curto do conteúdo de cada CSS/JS. A URL vira
// /static/app.css?v=<hash>, então um deploy muda a URL e fura o cache do
// navegador e do service worker.
func staticVersions() map[string]string {
	versions := make(map[string]string, 5)
	for _, name := range []string{"app.css", "app.js", "movies.js", "queue.js", "series.js"} {
		data, err := staticFS.ReadFile("static/" + name)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(data)
		versions["/static/"+name] = hex.EncodeToString(sum[:8])
	}
	return versions
}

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

type pageData struct {
	T      func(string) string
	Locale string
	UserID int64

	Title string // prefixo de <title>; vazio usa só o nome do app
	Nav   string // página atual para aria-current na nav

	Movies            []catalog.Movie
	Filter            catalog.Filter
	Filtered          bool
	ListOrigin        string // URL da listagem (filtros), usada no "voltar"
	Back              string // para onde voltar depois de salvar na ficha
	BackHref          string // link "voltar" com o marcador de restauração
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

	Import *importView
}

func New(cat Catalog, search Searcher, settingsStore SettingsStore, bundle *i18n.Bundle, defaultLocale string, userID int64, posterDir string, authStore Authenticator, cookieSecure bool) (*Server, error) {
	assets := staticVersions()
	tpl, err := template.New("").Funcs(template.FuncMap{
		// asset põe o hash do conteúdo na URL (?v=...). Sem isso, o CSS/JS
		// antigo fica no cache do navegador (1h) e no service worker, e um
		// deploy não chega em quem já abriu o app.
		"asset": func(path string) string {
			if v := assets[path]; v != "" {
				return path + "?v=" + v
			}
			return path
		},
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
		// qurl escapa um valor inline para query string sem o html/template
		// codificar o "%" de novo (from=/movies?...&status=...).
		"qurl": func(s string) template.URL { return template.URL(url.QueryEscape(s)) },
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
	app.HandleFunc("POST /movies/{id}/resync", s.resyncMovie)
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
	app.HandleFunc("GET /import", s.importForm)
	app.HandleFunc("POST /import", s.importUpload)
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
