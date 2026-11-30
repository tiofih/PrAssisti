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

func TestParseNotePrefersHeadingYearOverFrontmatter(t *testing.T) {
	film, err := ParseNote("Filmes/The Batman (2022).md", []byte(`---
tipo: filmes
ano: "2014"
assistido: true
---

# The Batman (2022)

![poster](x.jpg)
`))
	if err != nil {
		t.Fatalf("ParseNote() error = %v", err)
	}
	if film.Title != "The Batman" || film.Year != 2022 {
		t.Fatalf("film = %+v (ano deve vir do heading)", film)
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

func TestLoadUsesIndexSection(t *testing.T) {
	root := t.TempDir()
	notes := filepath.Join(root, "Filmes")
	if err := os.MkdirAll(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	note := `---
tipo: filmes
poster: "x.jpg"
assistido: false
---

# O Grinch (2000)

![poster](x.jpg)
`
	if err := os.WriteFile(filepath.Join(notes, "O Grinch (2000).md"), []byte(note), 0o644); err != nil {
		t.Fatal(err)
	}
	index := "## Filmes\nBacurau (2019)\n\n## Filmes de Natal\nO Grinch (2000)\n"
	if err := os.WriteFile(filepath.Join(root, "Filmes.md"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}

	films, err := Load(root)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(films) != 1 || films[0].Type != "natal" {
		t.Fatalf("tipo deveria vir do índice (natal): %+v", films)
	}
}

// O vault é um diretório do operador: um symlink plantado apontando para fora
// não pode virar leitura do host.
func TestLoadRejectsSymlinkOutsideVault(t *testing.T) {
	root := t.TempDir()
	notes := filepath.Join(root, "Filmes")
	if err := os.MkdirAll(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "segredo.md")
	if err := os.WriteFile(outside, []byte(noteA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(notes, "segredo.md")); err != nil {
		t.Skipf("sem suporte a symlink: %v", err)
	}

	if _, err := Load(root); err == nil {
		t.Fatal("Load deveria recusar nota que aponta para fora do vault")
	}
}

// Symlink relativo dentro do vault continua funcionando.
func TestLoadAcceptsSymlinkInsideVault(t *testing.T) {
	root := t.TempDir()
	notes := filepath.Join(root, "Filmes")
	if err := os.MkdirAll(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(notes, "original.md"), []byte(noteB), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("original.md", filepath.Join(notes, "atalho.md")); err != nil {
		t.Skipf("sem suporte a symlink: %v", err)
	}

	films, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(films) != 2 {
		t.Fatalf("films = %d, want 2 (original + atalho)", len(films))
	}
}

func TestParseNoteReadsReviewFields(t *testing.T) {
	note := []byte(`---
assistido: true
nota: 9
resenha: "minha resenha"
spoiler: true
---

# Filme (2020)
`)
	f, err := ParseNote("Filmes/Filme (2020).md", note)
	if err != nil {
		t.Fatalf("ParseNote: %v", err)
	}
	if f.Rating != 9 || f.Review != "minha resenha" || !f.Spoiler {
		t.Fatalf("review fields = nota %d, resenha %q, spoiler %v", f.Rating, f.Review, f.Spoiler)
	}
}

func TestPreserveReviewOnlyWhenDBEmpty(t *testing.T) {
	db := MovieState{}
	PreserveReview(&db, Film{Review: "do md", Rating: 9, Spoiler: true})
	if db.Review != "do md" || db.Rating != 9 || !db.Spoiler {
		t.Fatalf("db vazio deveria receber a nota do arquivo: %+v", db)
	}

	app := MovieState{Review: "do app", Rating: 8}
	PreserveReview(&app, Film{Review: "do md", Rating: 10, Spoiler: true})
	if app.Review != "do app" || app.Rating != 8 || app.Spoiler {
		t.Fatalf("nota do app não pode ser sobrescrita: %+v", app)
	}
}
