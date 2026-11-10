package vault

import (
	"strings"
	"testing"
)

const existingIndex = `## Filmes
Zona de Interesse (2023)
Cidade de Deus (2002) ✅

## Barbie
Barbie em Rock'n Royals (2015) ✅

## Animações
Tinker Bell (2008) ✅
`

func TestRenderIndexReplacesManagedSections(t *testing.T) {
	entries := []IndexEntry{
		{Title: "Cidade de Deus", Year: 2002, Section: "Filmes", Watched: true},
		{Title: "Bacurau", Year: 2019, Section: "Filmes"},
		{Title: "À Meia-Noite Levarei Sua Alma", Year: 1964, Section: "Filmes", Watched: true},
		{Title: "Nimona", Year: 2023, Section: "Animações", Watched: true},
	}
	out, changed := RenderIndex([]byte(existingIndex), entries)
	if !changed {
		t.Fatal("esperava mudança")
	}
	got := string(out)

	// Filmes reconstruída e ordenada (acento-insensível) com ✅ preservado.
	wantFilmes := "## Filmes\nÀ Meia-Noite Levarei Sua Alma (1964) ✅\nBacurau (2019)\nCidade de Deus (2002) ✅\nZona de Interesse (2023)"
	if !strings.Contains(got, wantFilmes) {
		t.Fatalf("seção Filmes inesperada:\n%s", got)
	}
	// Ordem alfabética: À antes de Bacurau.
	if strings.Index(got, "À Meia-Noite") > strings.Index(got, "Bacurau") {
		t.Fatalf("ordem incorreta:\n%s", got)
	}
	// Barbie preservada intacta.
	if !strings.Contains(got, "## Barbie\nBarbie em Rock'n Royals (2015) ✅") {
		t.Fatalf("seção Barbie não preservada:\n%s", got)
	}
	// Animações reconstruída com a órfã preservada.
	if !strings.Contains(got, "## Animações\nNimona (2023) ✅\nTinker Bell (2008) ✅") {
		t.Fatalf("seção Animações inesperada:\n%s", got)
	}
	// Órfã da seção Filmes é preservada.
	if !strings.Contains(got, "Zona de Interesse (2023)") {
		t.Fatalf("órfã deveria ser preservada:\n%s", got)
	}
	// Órfã de outra seção (Tinker Bell) preservada em Animações.
	if !strings.Contains(got, "Tinker Bell (2008) ✅") {
		t.Fatalf("órfã de Animações deveria ser preservada:\n%s", got)
	}
}

func TestRenderIndexIdempotent(t *testing.T) {
	entries := []IndexEntry{
		{Title: "Bacurau", Year: 2019, Section: "Filmes"},
		{Title: "Nimona", Year: 2023, Section: "Animações", Watched: true},
	}
	first, changed := RenderIndex([]byte(existingIndex), entries)
	if !changed {
		t.Fatal("primeira passada deveria mudar")
	}
	second, changed := RenderIndex(first, entries)
	if changed {
		t.Fatalf("segunda passada não deveria mudar:\n%s", second)
	}
}

func TestRenderIndexAddsMissingSection(t *testing.T) {
	entries := []IndexEntry{{Title: "Nimona", Year: 2023, Section: "Animações", Watched: true}}
	out, _ := RenderIndex([]byte("## Filmes\nBacurau (2019)\n"), entries)
	if !strings.Contains(string(out), "## Animações\nNimona (2023) ✅") {
		t.Fatalf("seção ausente não foi criada:\n%s", out)
	}
}

func TestRenderIndexKeepsRemakes(t *testing.T) {
	entries := []IndexEntry{
		{Title: "O Convite", Year: 2015, Section: "Filmes"},
		{Title: "O Convite", Year: 2026, Section: "Filmes"},
	}
	out, _ := RenderIndex([]byte("## Filmes\n"), entries)
	got := string(out)
	if !strings.Contains(got, "O Convite (2015)") || !strings.Contains(got, "O Convite (2026)") {
		t.Fatalf("remakes deveriam permanecer separados:\n%s", got)
	}
}
