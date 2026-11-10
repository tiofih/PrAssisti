package config

import "os"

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
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
