package tmdb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSearchUsesPortuguese(t *testing.T) {
	var gotQuery, gotLanguage string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query().Get("query")
		gotLanguage = r.URL.Query().Get("language")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []Movie{{ID: 1, Title: "Cidade de Deus", ReleaseDate: "2002-08-30"}},
		})
	}))
	defer srv.Close()

	c := New("test-key")
	c.BaseURL = srv.URL
	movies, err := c.Search(context.Background(), "Cidade de Deus", 2002)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if gotQuery != "Cidade de Deus" || gotLanguage != "pt-BR" {
		t.Fatalf("query=%q language=%q", gotQuery, gotLanguage)
	}
	if len(movies) != 1 || movies[0].Title != "Cidade de Deus" {
		t.Fatalf("movies = %+v", movies)
	}
}

func TestGetErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	c := New("bad-key")
	c.BaseURL = srv.URL
	if _, err := c.Get(context.Background(), 1); err == nil {
		t.Fatal("esperava erro para status 401")
	}
}

func TestGetErrorRedactsAPIKey(t *testing.T) {
	c := &Client{
		APIKey:  "segredo-123",
		BaseURL: "http://127.0.0.1:1", // porta fechada: erro de dial com a URL
		HTTP:    &http.Client{Timeout: time.Second},
	}
	_, err := c.Get(context.Background(), 1)
	if err == nil {
		t.Fatal("esperava erro de rede")
	}
	if strings.Contains(err.Error(), "segredo-123") {
		t.Fatalf("api_key vazou na mensagem: %v", err)
	}
}

func TestGetParsesGenres(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"id": 446159,
			"title": "Bacurau",
			"genres": [
				{"id": 37, "name": "Faroeste"},
				{"id": 878, "name": "Ficção científica"}
			]
		}`))
	}))
	defer srv.Close()

	c := &Client{APIKey: "k", BaseURL: srv.URL, HTTP: srv.Client()}
	movie, err := c.Get(context.Background(), 446159)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(movie.Genres) != 2 || movie.Genres[0].Name != "Faroeste" {
		t.Fatalf("genres = %+v", movie.Genres)
	}
}

// Sem tradução pt-BR o TMDB devolve overview vazio; a ficha precisa cair no
// en-US em vez de mostrar sinopse nenhuma.
func TestGetFallsBackToEnglishOverview(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lang := r.URL.Query().Get("language")
		calls = append(calls, lang)
		overview := ""
		title := "Filme"
		if lang == "en-US" {
			overview = "An English synopsis."
			title = "Movie"
		}
		_ = json.NewEncoder(w).Encode(Movie{ID: 1, Title: title, Overview: overview})
	}))
	defer srv.Close()

	c := &Client{APIKey: "k", BaseURL: srv.URL, HTTP: srv.Client()}
	movie, err := c.Get(context.Background(), 1)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if movie.Overview != "An English synopsis." {
		t.Fatalf("overview = %q, want fallback em inglês", movie.Overview)
	}
	if len(calls) != 2 || calls[0] != "pt-BR" || calls[1] != "en-US" {
		t.Fatalf("chamadas = %v, want [pt-BR en-US]", calls)
	}
}

func TestGetKeepsPortugueseOverview(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Query().Get("language"))
		_ = json.NewEncoder(w).Encode(Movie{ID: 1, Title: "Filme", Overview: "Sinopse em português."})
	}))
	defer srv.Close()

	c := &Client{APIKey: "k", BaseURL: srv.URL, HTTP: srv.Client()}
	movie, err := c.Get(context.Background(), 1)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if movie.Overview != "Sinopse em português." || len(calls) != 1 {
		t.Fatalf("overview=%q calls=%v, want só pt-BR", movie.Overview, calls)
	}
}

func TestGetTVFallsBackToEnglishOverview(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		overview := ""
		if r.URL.Query().Get("language") == "en-US" {
			overview = "An English synopsis."
		}
		_ = json.NewEncoder(w).Encode(TVShow{ID: 1, Name: "Série", Overview: overview})
	}))
	defer srv.Close()

	c := &Client{APIKey: "k", BaseURL: srv.URL, HTTP: srv.Client()}
	show, err := c.GetTV(context.Background(), 1)
	if err != nil {
		t.Fatalf("GetTV: %v", err)
	}
	if show.Overview != "An English synopsis." {
		t.Fatalf("overview = %q, want fallback em inglês", show.Overview)
	}
}
