package config

import (
	"os"
	"strings"
)

type Config struct {
	DatabaseURL   string
	Port          string
	TMDBAPIKey    string
	DefaultLocale string
	DefaultUser   string
	PosterDir     string
	AdminUser     string
	AdminPassword string
	CookieSecure  bool
	// VaultEnabled liga o vínculo com o vault Obsidian (pôsteres servidos de
	// POSTER_DIR e o serviço vaultsync no compose). VAULT_ENABLED=0 roda só
	// com o Postgres.
	VaultEnabled bool
}

func Load() Config {
	return Config{
		DatabaseURL:   getenv("DATABASE_URL", "postgres://backlog:backlog@localhost:5432/backlog?sslmode=disable"),
		Port:          getenv("PORT", "8080"),
		TMDBAPIKey:    os.Getenv("TMDB_API_KEY"),
		DefaultLocale: getenv("DEFAULT_LOCALE", "pt-BR"),
		DefaultUser:   getenv("DEFAULT_USER", "tiofih"),
		PosterDir:     os.Getenv("POSTER_DIR"),
		AdminUser:     getenv("ADMIN_USER", getenv("DEFAULT_USER", "tiofih")),
		AdminPassword: os.Getenv("ADMIN_PASSWORD"),
		CookieSecure:  os.Getenv("COOKIE_SECURE") == "1" || os.Getenv("COOKIE_SECURE") == "true",
		VaultEnabled:  getbool("VAULT_ENABLED", true),
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// getbool aceita 0/false/off/no como desligado; vazio usa o padrão. Qualquer
// outro valor liga (o compose passa "1").
func getbool(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "":
		return fallback
	case "0", "false", "no", "off":
		return false
	default:
		return true
	}
}
