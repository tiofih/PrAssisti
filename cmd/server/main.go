package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tiofih/PrAssisti/internal/auth"
	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/config"
	"github.com/tiofih/PrAssisti/internal/db"
	"github.com/tiofih/PrAssisti/internal/i18n"
	"github.com/tiofih/PrAssisti/internal/settings"
	"github.com/tiofih/PrAssisti/internal/tmdb"
	"github.com/tiofih/PrAssisti/internal/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg := config.Load()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}

	bundle, err := i18n.New(cfg.DefaultLocale)
	if err != nil {
		return err
	}

	store := catalog.NewStore(pool)
	userID, err := store.EnsureUser(ctx, cfg.AdminUser)
	if err != nil {
		return err
	}

	authStore := auth.NewStore(pool)
	hasPassword, err := authStore.HasPassword(ctx, cfg.AdminUser)
	if err != nil {
		return err
	}
	// Promove o usuário de bootstrap: quem já existia antes de is_admin existir
	// nunca seria admin, e sem admin ninguém entra nas configurações.
	if err := authStore.EnsureAdmin(ctx, cfg.AdminUser); err != nil {
		return err
	}
	if !hasPassword {
		password := cfg.AdminPassword
		if password == "" {
			password = randomPassword()
			slog.Warn("senha inicial gerada", "usuario", cfg.AdminUser, "senha", password)
		}
		if _, err := authStore.EnsureUser(ctx, cfg.AdminUser, password, true); err != nil {
			return err
		}
	}

	// A chave do TMDB vive no banco; o env serve de bootstrap para quem já
	// tinha TMDB_API_KEY configurada.
	settingsStore := settings.NewStore(pool)
	apiKey, err := settingsStore.Get(ctx, settings.TMDBKey)
	if err != nil {
		return err
	}
	if apiKey == "" && cfg.TMDBAPIKey != "" {
		if err := settingsStore.Set(ctx, settings.TMDBKey, cfg.TMDBAPIKey); err != nil {
			return err
		}
		apiKey = cfg.TMDBAPIKey
		slog.Info("chave do TMDB importada do ambiente para o banco")
	}
	searcher := tmdb.NewSource(apiKey)

	srv, err := web.New(store, searcher, settingsStore, bundle, cfg.DefaultLocale, userID, cfg.PosterDir, authStore, cfg.CookieSecure)
	if err != nil {
		return err
	}

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", httpServer.Addr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return httpServer.Shutdown(shutdownCtx)
}

func randomPassword() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "troque-esta-senha"
	}
	return hex.EncodeToString(buf)
}
