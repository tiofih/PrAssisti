package vault

import (
	"strings"
	"testing"

	"github.com/tiofih/PrAssisti/internal/markdown"
)

func TestRenderRoundTrip(t *testing.T) {
	m := MovieState{
		Title:       "Cidade de Deus",
		Year:        2002,
		Poster:      "Projetos/assets/posters/Cidade-de-Deus-2002.jpg",
		Synopsis:    "Buscapé cresce em meio à violência.",
		SourceLabel: "Cidade de Deus",
		SourceURL:   "https://pt.wikipedia.org/wiki/Cidade_de_Deus_(filme)",
		Kind:        "filmes",
		Assisted:    true,
	}
	data, err := RenderFilm(m)
	if err != nil {
		t.Fatalf("RenderFilm() error = %v", err)
	}
	note, err := markdown.Parse(data)
	if err != nil {
		t.Fatalf("Parse() error = %v\n%s", err, data)
	}
	if note.Title != "Cidade de Deus (2002)" || note.Year() != 2002 || !note.Assisted() {
		t.Fatalf("note = %+v (year=%d)", note, note.Year())
	}
	if note.Poster != m.Poster || note.Synopsis != m.Synopsis || note.SourceURL != m.SourceURL {
		t.Fatalf("conteúdo divergiu: %+v", note)
	}
}

func TestNotePathSanitizesColon(t *testing.T) {
	rel := NotePath(MovieState{Title: "Bingo: O Rei das Manhãs", Year: 2017})
	if rel != "Filmes/Bingo - O Rei das Manhãs (2017).md" {
		t.Fatalf("NotePath() = %q", rel)
	}
}

func TestRenderFilmIncludesUserState(t *testing.T) {
	data, err := RenderFilm(MovieState{
		Title: "Bacurau", Year: 2019, Kind: "filmes", Assisted: true,
		Rating: 9, Spoiler: true, Review: "O final é **isto**.\n\n- som\n- imagem",
	})
	if err != nil {
		t.Fatalf("RenderFilm: %v", err)
	}
	out := string(data)

	for _, want := range []string{"nota: 9", "spoiler: true", "resenha:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("nota sem %q:\n%s", want, out)
		}
	}

	// A resenha precisa voltar idêntica ao passar pelo YAML (multi-linha).
	note, err := markdown.Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := stringField(note.Frontmatter, "resenha"); got != "O final é **isto**.\n\n- som\n- imagem" {
		t.Fatalf("resenha voltou como %q", got)
	}
}

func TestRenderFilmOmitsEmptyUserState(t *testing.T) {
	data, err := RenderFilm(MovieState{Title: "Bacurau", Kind: "filmes"})
	if err != nil {
		t.Fatalf("RenderFilm: %v", err)
	}
	for _, unwanted := range []string{"nota:", "resenha:", "spoiler:"} {
		if strings.Contains(string(data), unwanted) {
			t.Fatalf("frontmatter não deveria ter %q:\n%s", unwanted, data)
		}
	}
}

func TestParseNoteIgnoresUserStateFields(t *testing.T) {
	// O import hoje restaura apenas "assistido": resenha/nota/spoiler são
	// export-only. Parse não pode quebrar nem vazar para a sinopse.
	raw := `---
tags: [filme]
tipo: filmes
assistido: true
nota: 9
spoiler: true
resenha: |
  O final é **isto**.

  - som
---

# Bacurau (2019)

![poster](/posters/bacurau.jpg)

Um western brasileiro.
`
	film, err := ParseNote("Filmes/Bacurau (2019).md", []byte(raw))
	if err != nil {
		t.Fatalf("ParseNote: %v", err)
	}
	if !film.Assisted {
		t.Fatalf("assistido deveria ser lido")
	}
	if strings.Contains(film.Synopsis, "isto") {
		t.Fatalf("resenha vazou para a sinopse: %q", film.Synopsis)
	}
	if film.Synopsis != "Um western brasileiro." {
		t.Fatalf("sinopse = %q", film.Synopsis)
	}
}
