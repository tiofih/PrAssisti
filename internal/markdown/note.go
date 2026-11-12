package markdown

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	posterRe = regexp.MustCompile(`!\[[^\]]*\]\(([^)]+)\)`)
	sourceRe = regexp.MustCompile(`Fonte:\s*\[([^\]]+)\]\((.+)\)$`)
)

// Note representa uma nota de filme do vault.
type Note struct {
	Frontmatter map[string]any
	Title       string
	Poster      string
	Synopsis    string
	SourceLabel string
	SourceURL   string
	// Sections é conteúdo extra em Markdown anexado ao corpo (ex.: o bloco de
	// temporadas de uma série).
	Sections string
	// Body é o corpo cru lido no Parse (sem frontmatter), usado por quem
	// precisa reinterpretar o conteúdo.
	Body string
}

// Parse lê frontmatter YAML + corpo Markdown de uma nota.
func Parse(data []byte) (Note, error) {
	raw := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.HasPrefix(raw, "---\n") {
		return Note{}, fmt.Errorf("nota sem frontmatter")
	}
	rest := raw[len("---\n"):]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return Note{}, fmt.Errorf("frontmatter não fechado")
	}
	fmRaw := rest[:end]
	body := rest[end+len("\n---\n"):]

	fm := map[string]any{}
	if err := yaml.Unmarshal([]byte(fmRaw), &fm); err != nil {
		return Note{}, fmt.Errorf("yaml inválido: %w", err)
	}

	n := Note{Frontmatter: fm, Body: body}

	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "# "):
			n.Title = strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
		case posterRe.MatchString(trimmed) && n.Poster == "":
			n.Poster = posterRe.FindStringSubmatch(trimmed)[1]
		case sourceRe.MatchString(trimmed):
			m := sourceRe.FindStringSubmatch(trimmed)
			n.SourceLabel, n.SourceURL = m[1], m[2]
		}
	}

	var synopsis []string
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "# ") ||
			posterRe.MatchString(trimmed) || sourceRe.MatchString(trimmed) {
			continue
		}
		synopsis = append(synopsis, trimmed)
	}
	n.Synopsis = strings.Join(synopsis, " ")
	return n, nil
}

// Render reconstrói o Markdown da nota.
func (n Note) Render() ([]byte, error) {
	fm, err := yaml.Marshal(n.Frontmatter)
	if err != nil {
		return nil, fmt.Errorf("marshal frontmatter: %w", err)
	}

	var b bytes.Buffer
	b.WriteString("---\n")
	b.Write(fm)
	if !bytes.HasSuffix(fm, []byte("\n")) {
		b.WriteString("\n")
	}
	b.WriteString("---\n\n")
	fmt.Fprintf(&b, "# %s\n\n", n.Title)
	if n.Poster != "" {
		fmt.Fprintf(&b, "![poster](%s)\n\n", n.Poster)
	}
	if n.Synopsis != "" {
		fmt.Fprintf(&b, "%s\n\n", n.Synopsis)
	}
	if n.SourceLabel != "" && n.SourceURL != "" {
		fmt.Fprintf(&b, "Fonte: [%s](%s)\n", n.SourceLabel, n.SourceURL)
	}
	if n.Sections != "" {
		fmt.Fprintf(&b, "\n%s", n.Sections)
	}
	return b.Bytes(), nil
}

func (n Note) Year() int {
	switch v := n.Frontmatter["ano"].(type) {
	case int:
		return v
	case string:
		var y int
		fmt.Sscanf(v, "%d", &y)
		return y
	}
	return 0
}

func (n Note) Assisted() bool {
	v, _ := n.Frontmatter["assistido"].(bool)
	return v
}
