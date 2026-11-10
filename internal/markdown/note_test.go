package markdown

import "testing"

const sample = `---
tags: [filme, brasileiro]
tipo: filmes
ano: "2007"
poster: "Projetos/assets/posters/Estômago-2007.jpg"
assistido: false
---

# Estômago (2007)

![poster](Projetos/assets/posters/Estômago-2007.jpg)

Raimundo nonato, um cozinheiro talentoso, sobe na vida usando o crime.

Fonte: [Estômago](https://pt.wikipedia.org/wiki/Est%C3%B4mago)
`

func TestParse(t *testing.T) {
	n, err := Parse([]byte(sample))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if n.Title != "Estômago (2007)" {
		t.Fatalf("Title = %q", n.Title)
	}
	if n.Year() != 2007 {
		t.Fatalf("Year() = %d", n.Year())
	}
	if n.Poster != "Projetos/assets/posters/Estômago-2007.jpg" {
		t.Fatalf("Poster = %q", n.Poster)
	}
	if n.SourceLabel != "Estômago" {
		t.Fatalf("SourceLabel = %q", n.SourceLabel)
	}
	if n.Synopsis == "" || n.Assisted() {
		t.Fatalf("Synopsis/Assisted inesperados: %q %v", n.Synopsis, n.Assisted())
	}
}

func TestRoundTrip(t *testing.T) {
	first, err := Parse([]byte(sample))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	out, err := first.Render()
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	second, err := Parse(out)
	if err != nil {
		t.Fatalf("Parse(rendered) error = %v", err)
	}
	if first.Title != second.Title || first.Poster != second.Poster ||
		first.Synopsis != second.Synopsis || first.SourceURL != second.SourceURL ||
		first.Year() != second.Year() {
		t.Fatalf("round-trip divergiu:\n%+v\n%+v", first, second)
	}
}

func TestParseMissingFrontmatter(t *testing.T) {
	if _, err := Parse([]byte("# Filme\n")); err == nil {
		t.Fatal("esperava erro para nota sem frontmatter")
	}
}
