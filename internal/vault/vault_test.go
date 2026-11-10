package vault

import (
	"os"
	"path/filepath"
	"testing"
)

const noteA = `---
tags: [filme, brasileiro]
tipo: filmes
ano: "2002"
poster: "Projetos/assets/posters/Cidade-de-Deus-2002.jpg"
assistido: true
---

# Cidade de Deus (2002)

![poster](Projetos/assets/posters/Cidade-de-Deus-2002.jpg)

Buscapé cresce em meio à violência.

Fonte: [Cidade de Deus](https://pt.wikipedia.org/wiki/Cidade_de_Deus_(filme))
`

const noteB = `---
tipo: animacoes
poster: "Projetos/assets/posters/Brasil-Animado-2011.jpg"
assistido: false
---

# Brasil Animado (2011)

![poster](Projetos/assets/posters/Brasil-Animado-2011.jpg)

Uma aventura pelo Brasil.
`

func TestLoadAndParseNote(t *testing.T) {
	root := t.TempDir()
	notes := filepath.Join(root, "Filmes")
	if err := os.MkdirAll(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(notes, "Cidade de Deus (2002).md"), []byte(noteA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(notes, "Brasil Animado (2011).md"), []byte(noteB), 0o644); err != nil {
		t.Fatal(err)
	}

	films, err := Load(root)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(films) != 2 {
		t.Fatalf("len = %d, want 2", len(films))
	}

	byTitle := map[string]Film{}
	for _, f := range films {
		byTitle[f.Title] = f
	}
	cdd, ok := byTitle["Cidade de Deus"]
	if !ok {
		t.Fatalf("Cidade de Deus não carregada: %+v", films)
	}
	if cdd.Year != 2002 || !cdd.Assisted || cdd.Type != "filmes" {
		t.Fatalf("filme A = %+v", cdd)
	}
	if cdd.Hash == "" || cdd.Path != "Filmes/Cidade de Deus (2002).md" {
		t.Fatalf("path/hash = %q %q", cdd.Path, cdd.Hash)
	}

	br, ok := byTitle["Brasil Animado"]
	if !ok {
		t.Fatalf("Brasil Animado não carregada")
	}
	if br.Year != 2011 || br.Assisted || br.Type != "animacoes" {
		t.Fatalf("filme B = %+v", br)
	}
}

func TestParseNoteYearFromFilename(t *testing.T) {
	film, err := ParseNote("Filmes/Macunaíma (1969).md", []byte(`---
poster: "x.jpg"
assistido: false
---

# Macunaíma (1969)

![poster](x.jpg)
`))
	if err != nil {
		t.Fatalf("ParseNote() error = %v", err)
	}
	if film.Title != "Macunaíma" || film.Year != 1969 {
		t.Fatalf("film = %+v", film)
	}
}
