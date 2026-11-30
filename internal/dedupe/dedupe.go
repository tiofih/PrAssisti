// Package dedupe encontra e funde filmes duplicados (mesmo título + ano) no
// catálogo. É conservador: mantém a linha do vault quando existe, copia o
// tmdb_id da duplicata e mescla estado/fila/listas; grupos com duas notas no
// vault ou dois tmdb_id diferentes são pulados.
package dedupe

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"
)

type Store struct {
	pool   *pgxpool.Pool
	locale string
}

func New(pool *pgxpool.Pool, locale string) *Store {
	if locale == "" {
		locale = "pt-BR"
	}
	return &Store{pool: pool, locale: locale}
}

// Group é um conjunto de linhas com o mesmo título+ano.
type Group struct {
	Title  string
	Year   int
	KeepID int64
	DupIDs []int64
	Skip   string // motivo para não fundir
}

// Report resume o dry-run ou a execução.
type Report struct {
	Groups     []Group
	WouldMerge int
	Merged     int
	Skipped    int
}

type movie struct {
	ID               int64
	Title            string
	Year             int
	TMDBID           int64
	FilePath         string
	IMDbID           string
	OriginalTitle    string
	OriginalLanguage string
	Runtime          int
	OverviewPT       string
	OverviewEN       string
	Poster           string
}

func (s *Store) Run(ctx context.Context, apply bool) (Report, error) {
	rows, err := s.load(ctx)
	if err != nil {
		return Report{}, err
	}
	report := Report{}
	for _, group := range groupRows(rows) {
		keep, dups, skip := choose(group)
		g := Group{Title: group[0].Title, Year: group[0].Year, KeepID: keep.ID, Skip: skip}
		for _, d := range dups {
			g.DupIDs = append(g.DupIDs, d.ID)
		}
		report.Groups = append(report.Groups, g)

		if skip != "" {
			report.Skipped++
			continue
		}
		if !apply {
			report.WouldMerge++
			continue
		}
		if err := s.mergeGroup(ctx, keep, dups); err != nil {
			return report, fmt.Errorf("grupo %q (%d): %w", g.Title, g.Year, err)
		}
		report.Merged++
	}
	return report, nil
}

func (s *Store) load(ctx context.Context) ([]movie, error) {
	rows, err := s.pool.Query(ctx, `
SELECT m.id,
       COALESCE(mt.title, m.original_title),
       COALESCE(m.release_year, 0),
       COALESCE(m.tmdb_id, 0),
       COALESCE(m.file_path, ''),
       COALESCE(m.imdb_id, ''),
       COALESCE(m.original_title, ''),
       COALESCE(m.original_language, ''),
       COALESCE(m.runtime, 0),
       COALESCE(m.overview_pt, ''),
       COALESCE(m.overview_en, ''),
       COALESCE(m.poster_path, '')
FROM movies m
LEFT JOIN movie_titles mt ON mt.movie_id = m.id AND mt.locale = $1
WHERE m.media_type = 'movie'
ORDER BY m.id`, s.locale)
	if err != nil {
		return nil, fmt.Errorf("listar filmes: %w", err)
	}
	defer rows.Close()

	var out []movie
	for rows.Next() {
		var m movie
		if err := rows.Scan(&m.ID, &m.Title, &m.Year, &m.TMDBID, &m.FilePath, &m.IMDbID,
			&m.OriginalTitle, &m.OriginalLanguage, &m.Runtime, &m.OverviewPT, &m.OverviewEN, &m.Poster); err != nil {
			return nil, fmt.Errorf("scan filme: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func groupRows(rows []movie) [][]movie {
	// Une linhas que compartilham título localizado OU original + ano. Assim
	// "Cidade de Deus" e "City of God" (original "Cidade de Deus") caem juntos.
	parent := make(map[int64]int64, len(rows))
	for _, m := range rows {
		parent[m.ID] = m.ID
	}
	var find func(int64) int64
	find = func(id int64) int64 {
		if parent[id] != id {
			parent[id] = find(parent[id])
		}
		return parent[id]
	}
	union := func(a, b int64) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[rb] = ra
		}
	}
	seen := make(map[string]int64, len(rows)*2)
	for _, m := range rows {
		for _, title := range []string{m.Title, m.OriginalTitle} {
			key := fold(title) + "|" + strconv.Itoa(m.Year)
			if other, ok := seen[key]; ok {
				union(other, m.ID)
			} else {
				seen[key] = m.ID
			}
		}
	}
	byRoot := make(map[int64][]movie)
	for _, m := range rows {
		root := find(m.ID)
		byRoot[root] = append(byRoot[root], m)
	}
	var groups [][]movie
	for _, group := range byRoot {
		if len(group) > 1 {
			groups = append(groups, group)
		}
	}
	return groups
}

// choose ordena a linha canônica: nota do vault primeiro, depois tmdb_id,
// depois a mais antiga.
func choose(rows []movie) (movie, []movie, string) {
	sort.SliceStable(rows, func(i, j int) bool {
		if (rows[i].FilePath != "") != (rows[j].FilePath != "") {
			return rows[i].FilePath != ""
		}
		if (rows[i].TMDBID != 0) != (rows[j].TMDBID != 0) {
			return rows[i].TMDBID != 0
		}
		return rows[i].ID < rows[j].ID
	})
	filePaths := map[string]bool{}
	tmdbIDs := map[int64]bool{}
	for _, m := range rows {
		if m.FilePath != "" {
			filePaths[m.FilePath] = true
		}
		if m.TMDBID != 0 {
			tmdbIDs[m.TMDBID] = true
		}
	}
	if len(filePaths) > 1 {
		return rows[0], rows[1:], "mais de uma nota no vault"
	}
	if len(tmdbIDs) > 1 {
		return rows[0], rows[1:], "tmdb_id conflitante"
	}
	return rows[0], rows[1:], ""
}

func (s *Store) mergeGroup(ctx context.Context, keep movie, dups []movie) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, dup := range dups {
		if err := s.mergeMovie(ctx, tx, keep, dup); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func (s *Store) mergeMovie(ctx context.Context, tx pgx.Tx, keep, dup movie) error {
	// Metadados: só preenche o que falta na linha canônica. tmdb_id é UNIQUE,
	// então é copiado depois de apagar a duplicata.
	if _, err := tx.Exec(ctx, `
UPDATE movies SET
    imdb_id           = COALESCE(NULLIF(imdb_id, ''), NULLIF($2, '')),
    original_title    = COALESCE(NULLIF(original_title, ''), NULLIF($3, '')),
    original_language = COALESCE(NULLIF(original_language, ''), NULLIF($4, '')),
    release_year      = COALESCE(release_year, NULLIF($5, 0)),
    runtime           = COALESCE(runtime, NULLIF($6, 0)),
    overview_pt       = COALESCE(NULLIF(overview_pt, ''), NULLIF($7, '')),
    overview_en       = COALESCE(NULLIF(overview_en, ''), NULLIF($8, '')),
    poster_path       = COALESCE(NULLIF(poster_path, ''), NULLIF($9, '')),
    updated_at        = now()
WHERE id = $1`,
		keep.ID, dup.IMDbID, dup.OriginalTitle, dup.OriginalLanguage,
		dup.Year, dup.Runtime, dup.OverviewPT, dup.OverviewEN, dup.Poster); err != nil {
		return fmt.Errorf("merge metadados: %w", err)
	}
	return s.mergeRelations(ctx, tx, keep, dup)
}

func (s *Store) mergeRelations(ctx context.Context, tx pgx.Tx, keep, dup movie) error {
	if _, err := tx.Exec(ctx, `
INSERT INTO movie_titles (movie_id, locale, title)
SELECT $1, locale, title FROM movie_titles WHERE movie_id = $2
ON CONFLICT (movie_id, locale) DO NOTHING`, keep.ID, dup.ID); err != nil {
		return fmt.Errorf("merge títulos: %w", err)
	}
	for _, table := range []string{"movie_genres", "movie_tags"} {
		col := "genre_id"
		if table == "movie_tags" {
			col = "tag_id"
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`
INSERT INTO %s (movie_id, %s)
SELECT $1, %s FROM %s WHERE movie_id = $2
ON CONFLICT DO NOTHING`, table, col, col, table), keep.ID, dup.ID); err != nil {
			return fmt.Errorf("merge %s: %w", table, err)
		}
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO credits (movie_id, person_id, role, character)
SELECT $1, c.person_id, c.role, c.character
FROM credits c
WHERE c.movie_id = $2
  AND NOT EXISTS (
    SELECT 1 FROM credits x
    WHERE x.movie_id = $1 AND x.person_id = c.person_id AND x.role = c.role
  )`, keep.ID, dup.ID); err != nil {
		return fmt.Errorf("merge créditos: %w", err)
	}

	// user_movies: move quem só tem a duplicata; mescla quem tem as duas.
	if _, err := tx.Exec(ctx, `
UPDATE user_movies d SET movie_id = $1
WHERE d.movie_id = $2
  AND NOT EXISTS (
    SELECT 1 FROM user_movies c WHERE c.user_id = d.user_id AND c.movie_id = $1
  )`, keep.ID, dup.ID); err != nil {
		return fmt.Errorf("mover estado: %w", err)
	}
	if _, err := tx.Exec(ctx, `
UPDATE user_movies c SET
    status = CASE
        WHEN c.status = 'watched' OR d.status = 'watched' THEN 'watched'
        WHEN c.status = 'watching' OR d.status = 'watching' THEN 'watching'
        WHEN c.status = 'dropped' OR d.status = 'dropped' THEN 'dropped'
        ELSE c.status
    END,
    rating = COALESCE(NULLIF(c.rating, 0), d.rating),
    review = COALESCE(NULLIF(c.review, ''), d.review),
    review_spoiler = CASE
        WHEN NULLIF(c.review, '') IS NULL THEN c.review_spoiler OR d.review_spoiler
        ELSE c.review_spoiler
    END,
    updated_at = GREATEST(c.updated_at, d.updated_at)
FROM user_movies d
WHERE c.user_id = d.user_id AND c.movie_id = $1 AND d.movie_id = $2`,
		keep.ID, dup.ID); err != nil {
		return fmt.Errorf("mesclar estado: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM user_movies WHERE movie_id = $1`, dup.ID); err != nil {
		return fmt.Errorf("limpar estado: %w", err)
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO list_items (list_id, movie_id, position)
SELECT list_id, $1, position FROM list_items WHERE movie_id = $2
ON CONFLICT (list_id, movie_id) DO NOTHING`, keep.ID, dup.ID); err != nil {
		return fmt.Errorf("merge listas: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM list_items WHERE movie_id = $1`, dup.ID); err != nil {
		return fmt.Errorf("limpar listas: %w", err)
	}

	if _, err := tx.Exec(ctx, `
UPDATE queue_items q SET movie_id = $1
WHERE q.movie_id = $2
  AND NOT EXISTS (
    SELECT 1 FROM queue_items c WHERE c.user_id = q.user_id AND c.movie_id = $1
  )`, keep.ID, dup.ID); err != nil {
		return fmt.Errorf("mover fila: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM queue_items WHERE movie_id = $1`, dup.ID); err != nil {
		return fmt.Errorf("limpar fila: %w", err)
	}

	if _, err := tx.Exec(ctx, `UPDATE plays SET movie_id = $1 WHERE movie_id = $2`, keep.ID, dup.ID); err != nil {
		return fmt.Errorf("mover plays: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE import_items SET matched_movie_id = $1 WHERE matched_movie_id = $2`, keep.ID, dup.ID); err != nil {
		return fmt.Errorf("mover import_items: %w", err)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM movies WHERE id = $1`, dup.ID); err != nil {
		return fmt.Errorf("apagar duplicata: %w", err)
	}
	if _, err := tx.Exec(ctx, `
UPDATE movies SET tmdb_id = COALESCE(tmdb_id, NULLIF($2, 0)), updated_at = now()
WHERE id = $1`, keep.ID, dup.TMDBID); err != nil {
		return fmt.Errorf("copiar tmdb_id: %w", err)
	}
	return nil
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
