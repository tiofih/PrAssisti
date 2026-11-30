package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/tiofih/PrAssisti/internal/markdown"
)

type Film struct {
	Path        string // relativo à raiz do vault
	Title       string
	Year        int
	Poster      string
	Synopsis    string
	SourceLabel string
	SourceURL   string
	Assisted    bool
	MediaType   string
	Episodes    []EpisodeState
	Type        string
	Tags        []string
	// Nota/resenha/spoiler do frontmatter. São importados quando o banco
	// ainda não tem valor; se o app já tem, o valor do app vence.
	Rating  int
	Review  string
	Spoiler bool
	Hash    string
	Content string
}

var yearSuffixRe = regexp.MustCompile(`^(.*?)\s*\((\d{4})\)\s*$`)

func Hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Load percorre <root>/Filmes em busca de notas .md. A seção do Filmes.md,
// quando existir, define o tipo do filme (a nota manda o conteúdo; o índice
// manda a classificação).
func Load(root string) ([]Film, error) {
	notesDir := filepath.Join(root, "Filmes")
	var films []Film

	// Leitura escopada à raiz do vault: symlink que aponta para fora é
	// recusado pelo os.Root em vez de virar leitura arbitrária do host.
	rootFS, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer rootFS.Close()

	sectionByTitle := map[string]string{}
	if data, err := readInRoot(rootFS, "Filmes.md"); err == nil {
		for _, e := range ParseIndex(data) {
			if e.Section != "" {
				sectionByTitle[normKey(e.Title)] = e.Section
			}
		}
	}

	err = filepath.WalkDir(notesDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if filepath.Ext(name) != ".md" || strings.HasPrefix(name, ".") || strings.Contains(name, "sync-conflict") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := readInRoot(rootFS, rel)
		if err != nil {
			return err
		}
		film, err := ParseNote(rel, data)
		if err != nil {
			return fmt.Errorf("nota %s: %w", rel, err)
		}
		if section, ok := sectionByTitle[normKey(film.Title)]; ok {
			film.Type = KindForSection(section)
		}
		films = append(films, film)
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(films, func(i, j int) bool { return films[i].Path < films[j].Path })
	return films, nil
}

// PreserveReview mantém resenha/nota/spoiler da nota quando o banco ainda
// não tem esses campos. Evita que o sync (por exemplo, depois de um resync do
// TMDB que só mudou metadados) reexporte a nota e apague o que só existia no
// arquivo.
func PreserveReview(db *MovieState, f Film) {
	if db.Review == "" {
		if f.Review != "" {
			db.Review = f.Review
		}
		db.Spoiler = db.Spoiler || f.Spoiler
	}
	if db.Rating == 0 && f.Rating > 0 {
		db.Rating = f.Rating
	}
}

// readInRoot lê um arquivo relativo à raiz do vault. Symlink que sai da raiz
// (ou absoluto) volta erro — barra o sync em vez de ler o host.
func readInRoot(rootFS *os.Root, rel string) ([]byte, error) {
	f, err := rootFS.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func ParseNote(rel string, data []byte) (Film, error) {
	note, err := markdown.Parse(data)
	if err != nil {
		return Film{}, err
	}

	film := Film{
		Path:        rel,
		Title:       note.Title,
		Year:        0,
		Poster:      note.Poster,
		Synopsis:    note.Synopsis,
		SourceLabel: note.SourceLabel,
		SourceURL:   note.SourceURL,
		Assisted:    note.Assisted(),
		MediaType:   mediaTypeOf(note),
		Episodes:    episodeMarks(note),
		Type:        stringField(note.Frontmatter, "tipo"),
		Tags:        stringSliceField(note.Frontmatter, "tags"),
		Rating:      intField(note.Frontmatter, "nota"),
		Review:      stringField(note.Frontmatter, "resenha"),
		Spoiler:     boolField(note.Frontmatter, "spoiler"),
		Hash:        Hash(data),
		Content:     string(data),
	}

	base := strings.TrimSuffix(filepath.Base(rel), ".md")
	if film.Title == "" {
		film.Title = base
	}
	// Precedência: ano no heading > ano no filename > frontmatter.
	if m := yearSuffixRe.FindStringSubmatch(film.Title); m != nil {
		film.Title = strings.TrimSpace(m[1])
		film.Year, _ = strconv.Atoi(m[2])
	}
	if film.Year == 0 {
		if m := yearSuffixRe.FindStringSubmatch(base); m != nil {
			film.Year, _ = strconv.Atoi(m[2])
		}
	}
	if film.Year == 0 {
		film.Year = note.Year()
	}
	if film.Type == "" {
		film.Type = "filmes"
	}
	return film, nil
}

func intField(fm map[string]any, key string) int {
	switch v := fm[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}

func boolField(fm map[string]any, key string) bool {
	switch v := fm[key].(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "1"
	}
	return false
}

func stringField(fm map[string]any, key string) string {
	switch v := fm[key].(type) {
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

func stringSliceField(fm map[string]any, key string) []string {
	switch v := fm[key].(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return v
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	}
	return nil
}

// mediaTypeOf lê o media_type do frontmatter; ausente = filme.
func mediaTypeOf(n markdown.Note) string {
	if v, ok := n.Frontmatter["media_type"].(string); ok && v != "" {
		return v
	}
	return "movie"
}

// episodeMarks devolve os episódios marcados na nota (só de série).
func episodeMarks(n markdown.Note) []EpisodeState {
	if mediaTypeOf(n) != "series" {
		return nil
	}
	return ParseEpisodeLines(n.Body)
}
