package catalog

import (
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   Filter
		want Filter
	}{
		{name: "defaults", in: Filter{}, want: Filter{Limit: DefaultLimit, Sort: "added"}},
		{name: "clamp limit", in: Filter{Limit: 999}, want: Filter{Limit: MaxLimit, Sort: "added"}},
		{name: "negative offset", in: Filter{Offset: -5}, want: Filter{Limit: DefaultLimit, Sort: "added"}},
		{name: "invalid sort", in: Filter{Sort: "hack"}, want: Filter{Limit: DefaultLimit, Sort: "added"}},
		{name: "valid sort", in: Filter{Sort: "title", Limit: 10}, want: Filter{Sort: "title", Limit: 10}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.in.Normalize()
			if got.Limit != tt.want.Limit || got.Sort != tt.want.Sort || got.Offset != tt.want.Offset {
				t.Fatalf("Normalize() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestListQueryPlaceholders(t *testing.T) {
	f := Filter{
		Query:     "cidade",
		Genre:     "Drama",
		YearFrom:  1990,
		YearTo:    2010,
		Country:   "BR",
		Language:  "pt",
		MinRating: 7,
		Director:  "Kleber",
		Actor:     "Sônia",
		Sort:      "year",
		Limit:     10,
		Offset:    20,
	}
	query, args := f.ListQuery("pt-BR", 1)

	for _, want := range []string{"$1", "$2", "$3", "$4", "$5", "$6", "$7", "$8", "$9", "$10", "$11", "$12", "$13"} {
		if !strings.Contains(query, want) {
			t.Fatalf("query missing placeholder %s:\n%s", want, query)
		}
	}
	if got, want := len(args), 13; got != want {
		t.Fatalf("len(args) = %d, want %d", got, want)
	}
	if args[0] != "pt-BR" || args[1] != int64(1) {
		t.Fatalf("first args = %v, want locale and user id", args[:2])
	}
	if args[11] != 10 || args[12] != 20 {
		t.Fatalf("pagination args = %v, want 10 and 20", args[11:])
	}
	if !strings.Contains(query, "ORDER BY m.release_year DESC") {
		t.Fatalf("query missing year sort:\n%s", query)
	}
}

func TestFilterFromValues(t *testing.T) {
	f := FilterFromValues(map[string][]string{
		"q":          {"matrix"},
		"year_from":  {"1999"},
		"min_rating": {"8"},
		"sort":       {"rating"},
	})
	if f.Query != "matrix" || f.YearFrom != 1999 || f.MinRating != 8 || f.Sort != "rating" {
		t.Fatalf("unexpected filter: %+v", f)
	}
}

func TestStatusFilter(t *testing.T) {
	valid := Filter{Status: "watched", Limit: 10}.Normalize()
	if valid.Status != "watched" {
		t.Fatalf("status válido foi descartado: %q", valid.Status)
	}
	if junk := (Filter{Status: "whatever", Limit: 10}).Normalize(); junk.Status != "" {
		t.Fatalf("status inválido deveria ser ignorado, veio %q", junk.Status)
	}

	query, args := Filter{Status: "watched", Limit: 10}.ListQuery("pt-BR", 1)
	if !strings.Contains(query, "("+StatusExpr+") = $3") {
		t.Fatalf("query sem condição de status derivado:\n%s", query)
	}
	if args[2] != "watched" {
		t.Fatalf("arg do status = %v, want watched", args[2])
	}
}

// TestDefaultOrderPutsWatchedLast: sem sort escolhido, o que falta ver vem
// primeiro e os assistidos descem para o fim, preservando a ordem entre eles.
func TestDefaultOrderPutsWatchedLast(t *testing.T) {
	query, _ := Filter{}.ListQuery("pt-BR", 1)
	if !strings.Contains(query, "ORDER BY (("+StatusExpr+") = 'watched') ASC, m.created_at DESC") {
		t.Fatalf("ordem padrão deveria jogar assistidos no fim:\n%s", query)
	}

	// sort explícito manda: nada de reordenar por status.
	query, _ = Filter{Sort: "title"}.ListQuery("pt-BR", 1)
	if !strings.Contains(query, "ORDER BY lower(unaccent(COALESCE(mt.title, m.original_title))) ASC") {
		t.Fatalf("sort=title deveria ser respeitado (e ignorar acentos):\n%s", query)
	}
	if strings.Contains(query, "'watched') ASC") {
		t.Fatalf("sort explícito não pode aplicar a regra de assistidos:\n%s", query)
	}
}

func TestRandomQuerySortsByRandom(t *testing.T) {
	query, args := Filter{Sort: "random", Genre: "Drama", Limit: 1}.ListQuery("pt-BR", 1)
	if !strings.Contains(query, "ORDER BY random()") {
		t.Fatalf("sorteio deveria ordenar por random():\n%s", query)
	}
	if !strings.Contains(query, "unaccent(g.name) ILIKE unaccent($3)") {
		t.Fatalf("sorteio deveria respeitar o filtro ativo:\n%s", query)
	}
	if len(args) != 5 {
		t.Fatalf("len(args) = %d, want 5", len(args))
	}
}

// O sorteio sem status explícito não traz assistidos; com status, respeita.
func TestRandomExcludesWatchedUnlessStatusIsChosen(t *testing.T) {
	query, args := Filter{excludeWatched: true, Limit: 1}.ListQuery("pt-BR", 1)
	if !strings.Contains(query, "("+StatusExpr+") <> 'watched'") {
		t.Fatalf("sorteio deveria excluir assistidos:\n%s", query)
	}
	// locale, user, limit, offset: a exclusão é literal, sem placeholder.
	if len(args) != 4 {
		t.Fatalf("len(args) = %d, want 4", len(args))
	}
}

func TestGenreFilterIsCaseAndAccentInsensitive(t *testing.T) {
	query, args := Filter{Genre: "drama", Limit: 10}.ListQuery("pt-BR", 1)
	if !strings.Contains(query, "unaccent(g.name) ILIKE unaccent($3)") {
		t.Fatalf("gênero deveria comparar sem caixa/acento:\n%s", query)
	}
	if args[2] != "%drama%" {
		t.Fatalf("arg do gênero = %v, want %%drama%%", args[2])
	}
}

func TestFilterFromValuesReadsStatus(t *testing.T) {
	f := FilterFromValues(map[string][]string{"status": {"watched"}})
	if f.Status != "watched" {
		t.Fatalf("status = %q, want watched", f.Status)
	}
}

func TestActiveCount(t *testing.T) {
	if n := (Filter{}).ActiveCount(); n != 0 {
		t.Fatalf("filtro vazio = %d, want 0", n)
	}
	// ordenação e paginação não são filtros
	if n := (Filter{Sort: "rating", Limit: 24, Offset: 48}).ActiveCount(); n != 0 {
		t.Fatalf("sort/paginação contaram como filtro: %d", n)
	}
	f := Filter{
		Query: "x", Genre: "Drama", Status: "watched", Director: "Kleber", Actor: "Sônia",
		YearFrom: 1990, YearTo: 2020, MinRating: 7, Sort: "title",
	}
	if n := f.ActiveCount(); n != 8 {
		t.Fatalf("ActiveCount = %d, want 8", n)
	}
}

func TestTagFilter(t *testing.T) {
	f := FilterFromValues(map[string][]string{
		"tag": {"sertão", " ", "noir"},
	})
	if len(f.Tags) != 2 || f.Tags[0] != "sertão" || f.Tags[1] != "noir" {
		t.Fatalf("Tags = %v, want [sertão noir] (vazio descartado)", f.Tags)
	}
	if n := f.TextFilterCount(); n != 2 {
		t.Fatalf("TextFilterCount = %d, want 2 (uma por tag)", n)
	}

	query, args := Filter{Tags: []string{"sertão"}, Limit: 10}.ListQuery("pt-BR", 1)
	if !strings.Contains(query, "unaccent(lower(t.name)) = unaccent(lower($3))") {
		t.Fatalf("query sem condição de tag:\n%s", query)
	}
	if args[2] != "sertão" {
		t.Fatalf("arg = %v, want sertão", args[2])
	}

	// duas tags = duas condições (AND)
	query, args = Filter{Tags: []string{"a", "b"}, Limit: 10}.ListQuery("pt-BR", 1)
	// locale, user, 2 tags, limit, offset
	if strings.Count(query, "unaccent(lower(t.name)) = unaccent(lower($") != 2 || len(args) != 6 {
		t.Fatalf("esperava 2 condições de tag:\n%s\nargs=%v", query, args)
	}
}

func TestOffsetIsCapped(t *testing.T) {
	got := Filter{Offset: 999999999, Limit: 10}.Normalize()
	if got.Offset != MaxOffset {
		t.Fatalf("Offset = %d, want %d", got.Offset, MaxOffset)
	}
}
