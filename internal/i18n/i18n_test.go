package i18n

import "testing"

func TestTranslate(t *testing.T) {
	b, err := New("pt-BR")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if got := b.T("pt-BR", "app.title"); got != "Backlog de Filmes" {
		t.Fatalf("pt-BR = %q", got)
	}
	if got := b.T("en", "app.title"); got != "Movie Backlog" {
		t.Fatalf("en = %q", got)
	}
	if got := b.T("en", "missing.key"); got != "missing.key" {
		t.Fatalf("missing key = %q", got)
	}
}
