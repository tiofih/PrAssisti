package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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
	Type        string
	Tags        []string
	Hash        string
}

var yearSuffixRe = regexp.MustCompile(`^(.*?)\s*\((\d{4})\)\s*$`)

func Hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Load percorre <root>/Filmes em busca de notas .md.
func Load(root string) ([]Film, error) {
	notesDir := filepath.Join(root, "Filmes")
	var films []Film

	err := filepath.WalkDir(notesDir, func(path string, d fs.DirEntry, err error) error {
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
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		film, err := ParseNote(rel, data)
		if err != nil {
			return fmt.Errorf("nota %s: %w", rel, err)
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

func ParseNote(rel string, data []byte) (Film, error) {
	note, err := markdown.Parse(data)
	if err != nil {
		return Film{}, err
	}

	film := Film{
		Path:        rel,
		Title:       note.Title,
		Year:        note.Year(),
		Poster:      note.Poster,
		Synopsis:    note.Synopsis,
		SourceLabel: note.SourceLabel,
		SourceURL:   note.SourceURL,
		Assisted:    note.Assisted(),
		Type:        stringField(note.Frontmatter, "tipo"),
		Tags:        stringSliceField(note.Frontmatter, "tags"),
		Hash:        Hash(data),
	}

	base := strings.TrimSuffix(filepath.Base(rel), ".md")
	if film.Title == "" {
		film.Title = base
	}
	if m := yearSuffixRe.FindStringSubmatch(film.Title); m != nil {
		film.Title = strings.TrimSpace(m[1])
		if film.Year == 0 {
			film.Year, _ = strconv.Atoi(m[2])
		}
	}
	if film.Year == 0 {
		if m := yearSuffixRe.FindStringSubmatch(base); m != nil {
			film.Year, _ = strconv.Atoi(m[2])
		}
	}
	if film.Type == "" {
		film.Type = "filmes"
	}
	return film, nil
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
