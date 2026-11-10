package vault

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/tiofih/PrAssisti/internal/markdown"
)

// RenderFilm gera o Markdown da nota a partir do estado do banco.
func RenderFilm(m MovieState) ([]byte, error) {
	fm := map[string]any{
		"tags":      []any{"filme", "brasileiro"},
		"tipo":      m.Kind,
		"poster":    m.Poster,
		"assistido": m.Assisted,
	}
	if m.Year > 0 {
		fm["ano"] = strconv.Itoa(m.Year)
	}
	// Só o que existe: nota 0 e resenha vazia não entram no frontmatter, para
	// a nota não ficar com propriedades vazias no Obsidian.
	if m.Rating > 0 {
		fm["nota"] = m.Rating
	}
	if m.Spoiler {
		fm["spoiler"] = true
	}
	if m.Review != "" {
		fm["resenha"] = m.Review
	}

	title := m.Title
	if m.Year > 0 {
		title = fmt.Sprintf("%s (%d)", m.Title, m.Year)
	}
	note := markdown.Note{
		Frontmatter: fm,
		Title:       title,
		Poster:      m.Poster,
		Synopsis:    m.Synopsis,
		SourceLabel: m.SourceLabel,
		SourceURL:   m.SourceURL,
	}
	return note.Render()
}

var colonRe = regexp.MustCompile(`\s*:\s*`)

// NotePath devolve o caminho relativo da nota dentro do vault.
func NotePath(m MovieState) string {
	name := colonRe.ReplaceAllString(m.Title, " - ")
	if m.Year > 0 {
		name = fmt.Sprintf("%s (%d)", name, m.Year)
	}
	return filepath.Join("Filmes", name+".md")
}

// WriteNote escreve a nota de forma atômica e devolve o caminho relativo + hash.
func WriteNote(root string, m MovieState) (string, string, []byte, error) {
	rel := NotePath(m)
	abs := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", "", nil, err
	}
	data, err := RenderFilm(m)
	if err != nil {
		return "", "", nil, err
	}

	tmp, err := os.CreateTemp(filepath.Dir(abs), ".tmp-*.md")
	if err != nil {
		return "", "", nil, err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return "", "", nil, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return "", "", nil, err
	}
	if err := os.Rename(tmpName, abs); err != nil {
		os.Remove(tmpName)
		return "", "", nil, err
	}
	return rel, Hash(data), data, nil
}

// RenderHash devolve o hash do Markdown que o banco produziria agora.
func (m MovieState) RenderHash() (string, error) {
	data, err := RenderFilm(m)
	if err != nil {
		return "", err
	}
	return Hash(data), nil
}
