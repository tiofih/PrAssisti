package vault

import (
	"path/filepath"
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

// Título é dado livre (TMDB ou digitado à mão): o caminho da nota nunca pode
// sair de Filmes/ nem virar subpasta escondida.
func TestNotePathStaysInsideFilmes(t *testing.T) {
	cases := []struct {
		name  string
		title string
		year  int
		want  string
	}{
		{"simples", "Cidade de Deus", 2002, "Filmes/Cidade de Deus (2002).md"},
		{"barra", "Face/Off", 1997, "Filmes/Face - Off (1997).md"},
		{"traversal", "../../etc/passwd", 0, "Filmes/etc - passwd.md"},
		{"so pontos", "..", 0, "Filmes/Sem título.md"},
		{"ponto", ".", 0, "Filmes/Sem título.md"},
		{"vazio", "", 0, "Filmes/Sem título.md"},
		{"espaços", "   ", 2020, "Filmes/Sem título (2020).md"},
		{"sobrou barra", `/tmp/x`, 0, "Filmes/tmp - x.md"},
		{"contrabarra", `a\b`, 0, "Filmes/a - b.md"},
		{"proibidos", `A*B?C"D<E>F|G`, 0, "Filmes/A - B - C - D - E - F - G.md"},
		{"acento", "Ação & Aventura", 0, "Filmes/Ação & Aventura.md"},
		{"espaços internos", "  Um   Filme  ", 0, "Filmes/Um Filme.md"},
		{"controle", "a\x00b", 0, "Filmes/a - b.md"},
		{"oculto", ".hidden", 0, "Filmes/hidden.md"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := NotePath(MovieState{Title: c.title, Year: c.year})
			if got != c.want {
				t.Fatalf("NotePath(%q) = %q, want %q", c.title, got, c.want)
			}
			rel, err := filepath.Rel("Filmes", got)
			if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
				t.Fatalf("caminho saiu de Filmes/: %q (rel=%q, err=%v)", got, rel, err)
			}
		})
	}
}

func TestNotePathCutsLongTitle(t *testing.T) {
	long := strings.Repeat("á", 300)
	rel := NotePath(MovieState{Title: long, Year: 2020})
	if len(rel) > 255 {
		t.Fatalf("nome com %d bytes, acima do limite do filesystem", len(rel))
	}
	if strings.Count(rel, "á") != maxNoteNameLen/2 {
		t.Fatalf("corte não respeitou rune: %q", rel)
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

func TestRenderSeriesNoteWithSeasons(t *testing.T) {
	data, err := RenderFilm(MovieState{
		Title: "A Casa do Dragão", Year: 2022, Kind: "filmes", MediaType: "series",
		Assisted: false,
		Seasons: []SeasonState{
			{Number: 1, Name: "Temporada 1", Episodes: []EpisodeState{
				{Season: 1, Number: 1, Name: "Os Herdeiros do Dragão", Watched: true},
				{Season: 1, Number: 2, Name: "O Príncipe Canalha"},
			}},
		},
	})
	if err != nil {
		t.Fatalf("RenderFilm: %v", err)
	}
	out := string(data)

	if !strings.Contains(out, "media_type: series") {
		t.Fatalf("frontmatter sem media_type:\n%s", out)
	}
	if !strings.Contains(out, "### Temporada 1") {
		t.Fatalf("cabeçalho de temporada ausente:\n%s", out)
	}
	if !strings.Contains(out, "- [x] T1E1 — Os Herdeiros do Dragão") {
		t.Fatalf("episódio visto não marcado:\n%s", out)
	}
	if !strings.Contains(out, "- [ ] T1E2 — O Príncipe Canalha") {
		t.Fatalf("episódio pendente não marcado:\n%s", out)
	}

	// o import relê o mesmo estado
	note, err := markdown.Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if mediaTypeOf(note) != "series" {
		t.Fatalf("media_type não voltou")
	}
	marks := episodeMarks(note)
	if len(marks) != 2 || !marks[0].Watched || marks[1].Watched {
		t.Fatalf("marcas = %+v", marks)
	}
	if marks[0].Season != 1 || marks[1].Number != 2 {
		t.Fatalf("temporada/número errados: %+v", marks)
	}
}

func TestParseEpisodeLinesTolerance(t *testing.T) {
	body := `## Temporadas

### Temporada 1
- [x] T1E1 — Um
- [X] T1E2 — Dois
- [ ] T1E3 — Três
- [x] sem formato T1E4
texto solto
`
	marks := ParseEpisodeLines(body)
	if len(marks) != 3 {
		t.Fatalf("esperava 3 linhas válidas, veio %+v", marks)
	}
	if !marks[0].Watched || !marks[1].Watched || marks[2].Watched {
		t.Fatalf("estado = %+v", marks)
	}
}

func TestFilmNoteWithoutSeasonsIsNotSeries(t *testing.T) {
	data, _ := RenderFilm(MovieState{Title: "Bacurau", Year: 2019, Kind: "filmes"})
	note, err := markdown.Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if mediaTypeOf(note) != "movie" {
		t.Fatalf("filme virou série")
	}
	if marks := episodeMarks(note); marks != nil {
		t.Fatalf("filme não deveria ter marcas")
	}
}
