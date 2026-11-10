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
