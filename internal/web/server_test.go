package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/i18n"
)

type fakeCatalog struct {
	movies []catalog.Movie
	err    error
}

func (f fakeCatalog) List(context.Context, string, int64, catalog.Filter) ([]catalog.Movie, error) {
	return f.movies, f.err
}

func (f fakeCatalog) Get(context.Context, string, int64, int64) (catalog.Movie, error) {
	if f.err != nil {
		return catalog.Movie{}, f.err
	}
	return f.movies[0], nil
}

func newServer(t *testing.T, cat Catalog) *Server {
	t.Helper()
	bundle, err := i18n.New("pt-BR")
	if err != nil {
		t.Fatalf("i18n.New() error = %v", err)
	}
	srv, err := New(cat, bundle, "pt-BR")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return srv
}

func TestMoviesRendersCatalog(t *testing.T) {
	srv := newServer(t, fakeCatalog{movies: []catalog.Movie{
		{ID: 1, Title: "Cidade de Deus", Year: 2002, Runtime: 130},
	}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies?genre=Drama", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Cidade de Deus") || !strings.Contains(body, "2002") {
		t.Fatalf("body inesperado:\n%s", body)
	}
}

func TestMovieLocaleEnglish(t *testing.T) {
	srv := newServer(t, fakeCatalog{movies: []catalog.Movie{{ID: 1, Title: "Bacurau", Year: 2019}}})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/1?lang=en", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Movie Backlog") {
		t.Fatalf("esperava tradução en:\n%s", rec.Body.String())
	}
}

func TestMovieNotFound(t *testing.T) {
	srv := newServer(t, fakeCatalog{err: catalog.ErrNotFound})
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/99", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
