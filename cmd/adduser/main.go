package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"

	"github.com/tiofih/PrAssisti/internal/auth"
	"github.com/tiofih/PrAssisti/internal/config"
	"github.com/tiofih/PrAssisti/internal/db"
)

func main() {
	user := flag.String("user", "", "nome do usuário")
	password := flag.String("password", "", "senha")
	admin := flag.Bool("admin", false, "conceder admin")
	flag.Parse()
	if *user == "" || *password == "" {
		fmt.Fprintln(os.Stderr, "uso: adduser -user NOME -password SENHA [-admin]")
		os.Exit(2)
	}

	ctx := context.Background()
	cfg := config.Load()
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.Error("db", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		slog.Error("migrate", "error", err)
		os.Exit(1)
	}
	id, err := auth.NewStore(pool).EnsureUser(ctx, *user, *password, *admin)
	if err != nil {
		slog.Error("ensure user", "error", err)
		os.Exit(1)
	}
	fmt.Printf("usuário garantido: %s (id=%d, admin=%v)\n", *user, id, *admin)
}
