package tmdb

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// TVShow é o que interessa de uma série no TMDB.
type TVShow struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	OriginalName string   `json:"original_name"`
	Overview     string   `json:"overview"`
	FirstAirDate string   `json:"first_air_date"`
	PosterPath   string   `json:"poster_path"`
	Genres       []Genre  `json:"genres"`
	Seasons      []Season `json:"seasons"`
}

// Season é a temporada como o TMDB lista no detalhe da série.
type Season struct {
	Number       int    `json:"season_number"`
	Name         string `json:"name"`
	AirDate      string `json:"air_date"`
	EpisodeCount int    `json:"episode_count"`
}

// Episode é um episódio dentro de uma temporada.
type Episode struct {
	Number    int    `json:"episode_number"`
	Name      string `json:"name"`
	AirDate   string `json:"air_date"`
	Runtime   int    `json:"runtime"`
	Overview  string `json:"overview"`
	SeasonNum int    `json:"season_number"`
}

// SearchTV busca séries por título.
func (c *Client) SearchTV(ctx context.Context, query string) ([]TVShow, error) {
	values := url.Values{}
	values.Set("query", query)
	values.Set("language", "pt-BR")
	values.Set("include_adult", "false")
	var out struct {
		Results []TVShow `json:"results"`
	}
	if err := c.get(ctx, "/search/tv", values, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

// GetTV carrega a série com a lista de temporadas.
func (c *Client) GetTV(ctx context.Context, id int64) (TVShow, error) {
	values := url.Values{}
	values.Set("language", "pt-BR")
	var out TVShow
	if err := c.get(ctx, fmt.Sprintf("/tv/%d", id), values, &out); err != nil {
		return TVShow{}, err
	}
	if strings.TrimSpace(out.Overview) == "" {
		values.Set("language", "en-US")
		var en TVShow
		if err := c.get(ctx, fmt.Sprintf("/tv/%d", id), values, &en); err == nil {
			out.Overview = en.Overview
			if out.Name == "" {
				out.Name = en.Name
			}
		}
	}
	return out, nil
}

// GetSeason carrega os episódios de uma temporada.
func (c *Client) GetSeason(ctx context.Context, id int64, season int) ([]Episode, error) {
	values := url.Values{}
	values.Set("language", "pt-BR")
	var out struct {
		Episodes []Episode `json:"episodes"`
	}
	path := fmt.Sprintf("/tv/%d/season/%s", id, strconv.Itoa(season))
	if err := c.get(ctx, path, values, &out); err != nil {
		return nil, err
	}
	return out.Episodes, nil
}
