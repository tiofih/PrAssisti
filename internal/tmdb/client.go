package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const defaultBaseURL = "https://api.themoviedb.org/3"

type Client struct {
	APIKey  string
	BaseURL string
	HTTP    *http.Client
}

type Movie struct {
	ID               int64   `json:"id"`
	Title            string  `json:"title"`
	OriginalTitle    string  `json:"original_title"`
	Overview         string  `json:"overview"`
	ReleaseDate      string  `json:"release_date"`
	PosterPath       string  `json:"poster_path"`
	OriginalLanguage string  `json:"original_language"`
	Runtime          int     `json:"runtime"`
	VoteAverage      float64 `json:"vote_average"`
}

func New(apiKey string) *Client {
	return &Client{
		APIKey:  apiKey,
		BaseURL: defaultBaseURL,
		HTTP:    &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *Client) Search(ctx context.Context, query string, year int) ([]Movie, error) {
	values := url.Values{}
	values.Set("query", query)
	values.Set("language", "pt-BR")
	values.Set("include_adult", "false")
	if year > 0 {
		values.Set("year", strconv.Itoa(year))
	}
	var out struct {
		Results []Movie `json:"results"`
	}
	if err := c.get(ctx, "/search/movie", values, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

func (c *Client) Get(ctx context.Context, id int64) (Movie, error) {
	values := url.Values{}
	values.Set("language", "pt-BR")
	var out Movie
	if err := c.get(ctx, fmt.Sprintf("/movie/%d", id), values, &out); err != nil {
		return Movie{}, err
	}
	return out, nil
}

func (c *Client) get(ctx context.Context, path string, values url.Values, out any) error {
	values.Set("api_key", c.APIKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path+"?"+values.Encode(), nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("tmdb status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}
