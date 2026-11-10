package vault

import "testing"

func TestParseIndex(t *testing.T) {
	data := []byte(`# Catálogo

## Filmes
A Caixa (2009)
Bacurau
Cidade de Deus (2002) ✅
|Meninas Malvadas (2004)

## Animações
A Viagem de Chihiro
`)

	got := ParseIndex(data)
	want := []IndexEntry{
		{Title: "A Caixa", Year: 2009, Section: "Filmes"},
		{Title: "Bacurau", Section: "Filmes"},
		{Title: "Cidade de Deus", Year: 2002, Section: "Filmes", Watched: true},
		{Title: "Meninas Malvadas", Year: 2004, Section: "Filmes"},
		{Title: "A Viagem de Chihiro", Section: "Animações"},
	}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d (%+v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entry %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
