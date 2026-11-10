package auth

import (
	"sync"
	"time"
)

type loginAttempt struct {
	count int
	first time.Time
}

// LoginLimiter limita tentativas de login por chave (IP|usuário) em memória.
type LoginLimiter struct {
	mu      sync.Mutex
	max     int
	window  time.Duration
	entries map[string]*loginAttempt
}

func NewLoginLimiter(max int, window time.Duration) *LoginLimiter {
	if max <= 0 {
		max = 5
	}
	if window <= 0 {
		window = 15 * time.Minute
	}
	return &LoginLimiter{max: max, window: window, entries: map[string]*loginAttempt{}}
}

func (l *LoginLimiter) Allowed(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.cleanup(now)
	e, ok := l.entries[key]
	if !ok {
		return true
	}
	return e.count < l.max
}

func (l *LoginLimiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	e, ok := l.entries[key]
	if !ok || now.Sub(e.first) > l.window {
		l.entries[key] = &loginAttempt{count: 1, first: now}
		return
	}
	e.count++
}

func (l *LoginLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

func (l *LoginLimiter) cleanup(now time.Time) {
	for k, e := range l.entries {
		if now.Sub(e.first) > l.window {
			delete(l.entries, k)
		}
	}
}
