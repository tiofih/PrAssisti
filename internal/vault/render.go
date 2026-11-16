package vault

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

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
	if m.MediaType == "series" {
		fm["media_type"] = "series"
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
	// Série carrega o progresso no corpo, como checkbox do Obsidian: é legível,
	// clicável e o import consegue reler.
	if m.MediaType == "series" && len(m.Seasons) > 0 {
		note.Sections = RenderSeasons(m.Seasons)
	}
	return note.Render()
}

var (
	colonRe = regexp.MustCompile(`\s*:\s*`)
	// unsafeNameRe cobre o que não vale em nome de arquivo. Barra e contrabarra
	// entram aqui: sem isso um título com "/" escapa da pasta Filmes (path
	// traversal) ou some dentro de subpasta no Obsidian.
	unsafeNameRe = regexp.MustCompile(`[/\\*?"<>|\x00-\x1f]`)
)

// maxNoteNameLen deixa espaço para " (2020).md" dentro do limite de 255 bytes
// do nome de arquivo.
const maxNoteNameLen = 180

// safeNoteName transforma o título em nome de arquivo. Mantém acento e o
// formato "Nome (Ano)", e normaliza o resto (espaços, caracteres proibidos,
// tamanho) para o nome continuar legível no Obsidian.
func safeNoteName(title string) string {
	name := colonRe.ReplaceAllString(title, " - ")
	name = unsafeNameRe.ReplaceAllString(name, " - ")
	name = strings.Join(strings.Fields(name), " ")
	// Sem pontos/traços sobrando nas pontas: nome oculto, "..", ou nome vazio.
	name = strings.Trim(name, " .-")
	name = truncateBytes(name, maxNoteNameLen)
	if name == "" {
		return "Sem título"
	}
	return name
}

// truncateBytes corta no limite sem quebrar rune no meio.
func truncateBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		size := utf8.RuneLen(r)
		if b.Len()+size > max {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimRight(b.String(), " ")
}

// NotePath devolve o caminho relativo da nota dentro do vault.
func NotePath(m MovieState) string {
	name := safeNoteName(m.Title)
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

// RenderSeasons monta o bloco de temporadas/episódios em Markdown.
func RenderSeasons(seasons []SeasonState) string {
	var b strings.Builder
	b.WriteString("## Temporadas\n")
	for _, season := range seasons {
		b.WriteString("\n### ")
		if season.Name != "" {
			b.WriteString(season.Name)
		} else {
			fmt.Fprintf(&b, "Temporada %d", season.Number)
		}
		b.WriteString("\n")
		for _, ep := range season.Episodes {
			mark := " "
			if ep.Watched {
				mark = "x"
			}
			fmt.Fprintf(&b, "- [%s] T%dE%d — %s\n", mark, season.Number, ep.Number, ep.Name)
		}
	}
	return b.String()
}

// episodeLineRe casa "- [x] T1E2 — nome" (o nome é opcional).
var episodeLineRe = regexp.MustCompile(`^-\s*\[(x|X| )\]\s*T(\d+)E(\d+)`)

// ParseEpisodeLines extrai temporada/número/estado dos episódios do corpo.
func ParseEpisodeLines(body string) []EpisodeState {
	var out []EpisodeState
	for _, line := range strings.Split(body, "\n") {
		m := episodeLineRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		season, _ := strconv.Atoi(m[2])
		number, _ := strconv.Atoi(m[3])
		out = append(out, EpisodeState{Season: season, Number: number, Watched: m[1] != " "})
	}
	return out
}
