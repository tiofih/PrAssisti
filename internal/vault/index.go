package vault

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type IndexEntry struct {
	Title   string
	Year    int
	Section string
	Watched bool
}

var indexLineRe = regexp.MustCompile(`^(.*?)\s*(?:\((\d{4})\))?\s*(✅)?\s*$`)

// managedSections são as seções do Filmes.md atualizadas a partir do banco.
var managedSections = []string{"Filmes", "Animações", "Filmes de Natal", "Barbie", "Séries", "Animes"}

func isManaged(section string) bool {
	for _, s := range managedSections {
		if s == section {
			return true
		}
	}
	return false
}

// KindForSection mapeia a seção do índice para o tipo do banco.
func KindForSection(section string) string {
	switch section {
	case "Animações":
		return "animacoes"
	case "Barbie":
		return "barbie"
	case "Séries":
		return "series"
	case "Animes":
		return "animes"
	case "Filmes de Natal":
		return "natal"
	default:
		return "filmes"
	}
}

// SectionForKind mapeia o tipo do banco para a seção do índice.
func SectionForKind(kind string) string {
	switch kind {
	case "animacoes":
		return "Animações"
	case "barbie":
		return "Barbie"
	case "series":
		return "Séries"
	case "animes":
		return "Animes"
	case "natal", "filmes-de-natal":
		return "Filmes de Natal"
	default:
		return "Filmes"
	}
}

// ParseIndex lê o Filmes.md e devolve as entradas por seção.
func ParseIndex(data []byte) []IndexEntry {
	var out []IndexEntry
	section := ""
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "## "):
			section = strings.TrimSpace(line[3:])
			continue
		case line == "", strings.HasPrefix(line, "#"):
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "|"))
		m := indexLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		title := strings.TrimSpace(m[1])
		if title == "" {
			continue
		}
		entry := IndexEntry{Title: title, Section: section, Watched: m[3] == "✅"}
		if m[2] != "" {
			entry.Year, _ = strconv.Atoi(m[2])
		}
		out = append(out, entry)
	}
	return out
}

// RenderIndex reconstrói o Filmes.md: as seções gerenciadas vêm das entradas
// do banco; as demais são preservadas como estão. Devolve o conteúdo novo e se
// houve mudança.
func RenderIndex(existing []byte, entries []IndexEntry) ([]byte, bool) {
	groups := map[string][]IndexEntry{}
	for _, e := range entries {
		section := e.Section
		if section == "" {
			section = SectionForKind("filmes")
		}
		groups[section] = append(groups[section], e)
	}

	// Preserva entradas do arquivo que não existem no banco (órfãs) para não
	// apagar curadoria manual nem seções sem notas.
	dbKeys := map[string]map[string]bool{}
	for section, group := range groups {
		dbKeys[section] = map[string]bool{}
		for _, e := range group {
			dbKeys[section][normKey(e.Title)] = true
		}
	}
	for _, e := range ParseIndex(existing) {
		section := e.Section
		if !isManaged(section) || dbKeys[section][normKey(e.Title)] {
			continue
		}
		groups[section] = append(groups[section], e)
	}

	for section := range groups {
		group := groups[section]
		seen := map[string]bool{}
		deduped := group[:0]
		for _, e := range group {
			k := normKey(e.Title) + "|" + strconv.Itoa(e.Year)
			if seen[k] {
				continue
			}
			seen[k] = true
			deduped = append(deduped, e)
		}
		sort.SliceStable(deduped, func(i, j int) bool {
			ki, kj := normKey(deduped[i].Title), normKey(deduped[j].Title)
			if ki != kj {
				return ki < kj
			}
			return deduped[i].Year < deduped[j].Year
		})
		groups[section] = deduped
	}

	text := strings.TrimRight(string(existing), "\n")
	var lines []string
	if text != "" {
		lines = strings.Split(text, "\n")
	}

	seen := map[string]bool{}
	var out []string
	for i := 0; i < len(lines); {
		line := lines[i]
		if strings.HasPrefix(line, "## ") {
			name := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			if isManaged(name) {
				out = append(out, line)
				out = append(out, renderGroup(groups[name])...)
				seen[name] = true
				i++
				for i < len(lines) && !strings.HasPrefix(lines[i], "## ") {
					i++
				}
				continue
			}
		}
		out = append(out, line)
		i++
	}

	for _, name := range managedSections {
		if seen[name] || len(groups[name]) == 0 {
			continue
		}
		out = append(out, "## "+name)
		out = append(out, renderGroup(groups[name])...)
	}

	result := strings.Join(out, "\n") + "\n"
	return []byte(result), result != string(existing)
}

func renderGroup(entries []IndexEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, formatEntry(e))
	}
	return out
}

func formatEntry(e IndexEntry) string {
	line := e.Title
	if e.Year > 0 {
		line = fmt.Sprintf("%s (%d)", e.Title, e.Year)
	}
	if e.Watched {
		line += " ✅"
	}
	return line
}

func normKey(s string) string {
	s = norm.NFD.String(strings.ToLower(s))
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, s)
	var b strings.Builder
	lastSpace := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			b.WriteRune(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// WriteIndexFile grava o índice de forma atômica.
func WriteIndexFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-index-*.md")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}
