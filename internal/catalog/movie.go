package catalog

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/tiofih/PrAssisti/internal/db"
)

var (
	ErrNotFound       = errors.New("movie not found")
	ErrTitleRequired  = errors.New("título é obrigatório")
	ErrInvalidYear    = errors.New("ano inválido")
	ErrInvalidRuntime = errors.New("duração inválida")
	ErrInvalidKind    = errors.New("tipo inválido")
	ErrInvalidStatus  = errors.New("status inválido")
	ErrInvalidRating  = errors.New("nota deve ficar entre 1 e 10")
)

type Movie struct {
	ID        int64
	TMDBID    int64
	Title     string
	Year      int
	Runtime   int
	Rating    int
	Status    string
	Review    string
	Spoiler   bool
	Tags      []string
	MediaType string
	Poster    string
	Overview  string
}

type MovieInput struct {
	Title         string
	OriginalTitle string
	Year          int
	Runtime       int
	Overview      string
	Poster        string
	Kind          string
	TMDBID        int64
	IMDbID        string
	Language      string
	Countries     []string
	Genres        []string
}

func (in MovieInput) Normalize() MovieInput {
	in.Title = strings.TrimSpace(in.Title)
	in.OriginalTitle = strings.TrimSpace(in.OriginalTitle)
	in.Overview = strings.TrimSpace(in.Overview)
	in.Poster = strings.TrimSpace(in.Poster)
	in.Kind = strings.TrimSpace(in.Kind)
	if in.Kind == "" {
		in.Kind = "filmes"
	}
	if in.OriginalTitle == "" {
		in.OriginalTitle = in.Title
	}
	if in.Language == "" {
		in.Language = "pt"
	}
	return in
}

func (in MovieInput) Validate() error {
	if strings.TrimSpace(in.Title) == "" {
		return ErrTitleRequired
	}
	if in.Year < 0 || in.Year > 2200 {
		return ErrInvalidYear
	}
	if in.Runtime < 0 {
		return ErrInvalidRuntime
	}
	switch in.Normalize().Kind {
	case "filmes", "animacoes":
	default:
		return ErrInvalidKind
	}
	return nil
}

// Statuses define a ordem exibida na barra de filtros e no select do filme.
// "Assistido" vem antes de "Assistindo" porque é o recorte mais consultado.
func Statuses() []string { return []string{"planned", "watched", "watching", "dropped"} }

func validStatus(status string) bool {
	for _, s := range Statuses() {
		if s == status {
			return true
		}
	}
	return false
}

type UserState struct {
	Status  string
	Rating  int
	Review  string
	Spoiler bool
}

func (st UserState) Validate() error {
	if st.Status != "" && !validStatus(st.Status) {
		return ErrInvalidStatus
	}
	if st.Rating < 0 || st.Rating > 10 {
		return ErrInvalidRating
	}
	return nil
}

type Filter struct {
	Query     string
	Genre     string
	Country   string
	Language  string
	YearFrom  int
	YearTo    int
	MinRating int
	Director  string
	Actor     string
	Status    string
	Tags      []string
	Sort      string
	Limit     int
	Offset    int

	// excludeWatched esconde já-assistidos. Interno: o "me surpreenda" liga
	// isso quando ninguém escolheu um status, para não sortear algo já visto.
	excludeWatched bool
}

const (
	DefaultLimit = 24
	MaxLimit     = 100
	// MaxPage é o teto de ?page= e MaxOffset o do filtro montado à mão. Sem
	// isso, ?page=999999999 vira OFFSET absurdo a cada request anônimo.
	MaxPage   = 1000
	MaxOffset = (MaxPage - 1) * MaxLimit
)

// StatusExpr é o status efetivo da obra na visão do usuário (ver db.StatusExpr).
const StatusExpr = db.StatusExpr

var sortSQL = map[string]string{
	// assistidos por último: a lista padrão é "o que falta ver primeiro".
	"added": "((" + StatusExpr + ") = 'watched') ASC, m.created_at DESC, m.id DESC",
	// unaccent + lower: "Á" ordena junto de "A" em vez de ir para o fim.
	"title":   "lower(unaccent(COALESCE(mt.title, m.original_title))) ASC, COALESCE(mt.title, m.original_title) ASC",
	"year":    "m.release_year DESC NULLS LAST",
	"runtime": "m.runtime ASC NULLS LAST",
	"rating":  "um.rating DESC NULLS LAST",
	// random alimenta o "me surpreenda": sorteio dentro do filtro ativo.
	"random": "random()",
}

// ActiveCount devolve quantos filtros (fora paginação e ordenação) estão em
// uso. Alimenta o contador do botão "Filtros".
func (f Filter) ActiveCount() int {
	n := 0
	for _, v := range []string{f.Query, f.Genre, f.Status, f.Director, f.Actor, f.Country, f.Language} {
		if v != "" {
			n++
		}
	}
	if f.YearFrom > 0 {
		n++
	}
	if f.YearTo > 0 {
		n++
	}
	if f.MinRating > 0 {
		n++
	}
	n += len(f.Tags)
	return n
}

// TextFilterCount conta só os filtros que ficam atrás do "Mais filtros".
// Status e ordenação têm barra própria, então não entram na conta do badge.
func (f Filter) TextFilterCount() int {
	n := 0
	for _, v := range []string{f.Query, f.Genre, f.Director, f.Actor, f.Country, f.Language} {
		if v != "" {
			n++
		}
	}
	if f.YearFrom > 0 {
		n++
	}
	if f.YearTo > 0 {
		n++
	}
	if f.MinRating > 0 {
		n++
	}
	n += len(f.Tags)
	return n
}

func (f Filter) Normalize() Filter {
	if f.Limit <= 0 {
		f.Limit = DefaultLimit
	}
	if f.Limit > MaxLimit {
		f.Limit = MaxLimit
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	if f.Offset > MaxOffset {
		f.Offset = MaxOffset
	}
	if _, ok := sortSQL[f.Sort]; !ok {
		f.Sort = "added"
	}
	if !validStatus(f.Status) {
		f.Status = ""
	}
	return f
}

const movieColumns = `
       m.id,
       COALESCE(mt.title, m.original_title) AS title,
       COALESCE(m.release_year, 0) AS release_year,
       COALESCE(m.runtime, 0) AS runtime,
       COALESCE(m.poster_path, '') AS poster_path,
       COALESCE(m.overview_pt, m.overview_en, '') AS overview,
       (` + StatusExpr + `) AS status,
       COALESCE(um.rating, 0) AS rating,
       COALESCE(um.review, '') AS review,
       COALESCE(um.review_spoiler, false) AS review_spoiler,
       COALESCE(m.media_type, 'movie') AS media_type,
       COALESCE((SELECT array_agg(t.name ORDER BY t.name)
                   FROM movie_tags mt JOIN tags t ON t.id = mt.tag_id
                  WHERE mt.movie_id = m.id), '{}') AS tags,
       COALESCE(m.tmdb_id, 0) AS tmdb_id`

// ListQuery devolve o SELECT com filtros aplicados. Locale e userID são os
// dois primeiros argumentos; filtros e paginação vêm depois.
func (f Filter) ListQuery(locale string, userID int64) (string, []any) {
	f = f.Normalize()
	args := []any{locale, userID}
	conds := make([]string, 0, 8)

	add := func(value any, expr string) {
		args = append(args, value)
		conds = append(conds, fmt.Sprintf(expr, len(args)))
	}

	if q := strings.TrimSpace(f.Query); q != "" {
		add("%"+q+"%", "unaccent(COALESCE(mt.title, m.original_title)) ILIKE unaccent($%d)")
	}
	if f.Genre != "" {
		// case e acento insensíveis: "drama" encontra "Drama".
		add("%"+f.Genre+"%", "EXISTS (SELECT 1 FROM movie_genres mg JOIN genres g ON g.id = mg.genre_id WHERE mg.movie_id = m.id AND unaccent(g.name) ILIKE unaccent($%d))")
	}
	if f.Status != "" {
		add(f.Status, "("+StatusExpr+") = $%d")
	}
	if f.YearFrom > 0 {
		add(f.YearFrom, "m.release_year >= $%d")
	}
	if f.YearTo > 0 {
		add(f.YearTo, "m.release_year <= $%d")
	}
	if f.Country != "" {
		add(f.Country, "$%d = ANY(m.production_countries)")
	}
	if f.Language != "" {
		add(f.Language, "m.original_language = $%d")
	}
	if f.MinRating > 0 {
		add(f.MinRating, "um.rating >= $%d")
	}
	if f.Director != "" {
		add("%"+f.Director+"%", "EXISTS (SELECT 1 FROM credits c JOIN people p ON p.id = c.person_id WHERE c.movie_id = m.id AND c.role = 'director' AND unaccent(p.name) ILIKE unaccent($%d))")
	}
	if f.Actor != "" {
		add("%"+f.Actor+"%", "EXISTS (SELECT 1 FROM credits c JOIN people p ON p.id = c.person_id WHERE c.movie_id = m.id AND c.role = 'actor' AND unaccent(p.name) ILIKE unaccent($%d))")
	}
	// Uma condição por tag: várias tags significam "tem todas" (AND).
	for _, tag := range f.Tags {
		add(tag, "EXISTS (SELECT 1 FROM movie_tags mt JOIN tags t ON t.id = mt.tag_id WHERE mt.movie_id = m.id AND unaccent(lower(t.name)) = unaccent(lower($%d)))")
	}
	if f.excludeWatched {
		conds = append(conds, "("+StatusExpr+") <> 'watched'")
	}

	where := ""
	if len(conds) > 0 {
		where = "\nWHERE " + strings.Join(conds, "\n  AND ")
	}

	query := fmt.Sprintf(`
SELECT%s
FROM movies m
LEFT JOIN movie_titles mt ON mt.movie_id = m.id AND mt.locale = $1
LEFT JOIN user_movies um ON um.movie_id = m.id AND um.user_id = NULLIF($2, 0)%s
ORDER BY %s
LIMIT $%d OFFSET $%d`, movieColumns, where, sortSQL[f.Sort], len(args)+1, len(args)+2)

	args = append(args, f.Limit, f.Offset)
	return query, args
}

func FilterFromValues(v map[string][]string) Filter {
	get := func(key string) string {
		if vs := v[key]; len(vs) > 0 {
			return strings.TrimSpace(vs[0])
		}
		return ""
	}
	all := func(key string) []string {
		out := make([]string, 0, len(v[key]))
		for _, raw := range v[key] {
			if s := strings.TrimSpace(raw); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	atoi := func(key string) int {
		n, _ := strconv.Atoi(get(key))
		return n
	}
	return Filter{
		Query:     get("q"),
		Genre:     get("genre"),
		Country:   get("country"),
		Language:  get("language"),
		YearFrom:  atoi("year_from"),
		YearTo:    atoi("year_to"),
		MinRating: atoi("min_rating"),
		Status:    get("status"),
		Tags:      all("tag"),
		Director:  get("director"),
		Actor:     get("actor"),
		Sort:      get("sort"),
		Limit:     atoi("limit"),
		Offset:    atoi("offset"),
	}
}
