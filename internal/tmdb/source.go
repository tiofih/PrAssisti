package tmdb

import (
	"context"
	"errors"
	"strings"
	"sync"
)

// ErrNoKey é devolvido quando ninguém configurou a chave do TMDB.
var ErrNoKey = errors.New("chave do TMDB não configurada")

// Source é um Searcher cuja chave pode mudar em runtime (tela de
// configurações), sem reiniciar o servidor.
type Source struct {
	mu     sync.RWMutex
	key    string
	client *Client
}

func NewSource(apiKey string) *Source {
	s := &Source{}
	s.SetKey(apiKey)
	return s
}

// SetKey troca a chave e descarta o cliente antigo.
func (s *Source) SetKey(apiKey string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == s.key {
		return
	}
	s.key = apiKey
	s.client = nil
	if apiKey != "" {
		s.client = New(apiKey)
	}
}

// HasKey diz se existe chave configurada (para a tela de configurações).
func (s *Source) HasKey() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.key != ""
}

func (s *Source) current() (*Client, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.client == nil {
		return nil, ErrNoKey
	}
	return s.client, nil
}

func (s *Source) Search(ctx context.Context, query string, year int) ([]Movie, error) {
	c, err := s.current()
	if err != nil {
		return nil, err
	}
	return c.Search(ctx, query, year)
}

func (s *Source) SearchTV(ctx context.Context, query string) ([]TVShow, error) {
	c, err := s.current()
	if err != nil {
		return nil, err
	}
	return c.SearchTV(ctx, query)
}

func (s *Source) GetTV(ctx context.Context, id int64) (TVShow, error) {
	c, err := s.current()
	if err != nil {
		return TVShow{}, err
	}
	return c.GetTV(ctx, id)
}

func (s *Source) GetSeason(ctx context.Context, id int64, season int) ([]Episode, error) {
	c, err := s.current()
	if err != nil {
		return nil, err
	}
	return c.GetSeason(ctx, id, season)
}

func (s *Source) Get(ctx context.Context, id int64) (Movie, error) {
	c, err := s.current()
	if err != nil {
		return Movie{}, err
	}
	return c.Get(ctx, id)
}
