package vault

import (
	"bufio"
	"regexp"
	"strconv"
	"strings"
)

type IndexEntry struct {
	Title   string
	Year    int
	Section string
	Watched bool
}

var indexLineRe = regexp.MustCompile(`^(.*?)\s*(?:\((\d{4})\))?\s*(✅)?\s*$`)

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
