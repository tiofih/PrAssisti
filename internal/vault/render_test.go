package vault

import (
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
