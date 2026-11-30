// Comando dedupe funde filmes duplicados (mesmo título + ano) no catálogo.
//
//	go run ./cmd/dedupe            # dry-run: mostra o que faria
//	go run ./cmd/dedupe --apply    # funde de verdade
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/tiofih/PrAssisti/internal/config"
	"github.com/tiofih/PrAssisti/internal/db"
	"github.com/tiofih/PrAssisti/internal/dedupe"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run() error {
	apply := flag.Bool("apply", false, "funde os duplicados (padrão: só mostra)")
	locale := flag.String("locale", "pt-BR", "idioma dos títulos")
	flag.Parse()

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

	report, err := dedupe.New(pool, *locale).Run(ctx, *apply)
	if err != nil {
		return err
	}

	if len(report.Groups) == 0 {
		fmt.Println("nenhum duplicado encontrado")
		return nil
	}
	for _, g := range report.Groups {
		fmt.Printf("%q (%d): manter %d", g.Title, g.Year, g.KeepID)
		if len(g.DupIDs) > 0 {
			fmt.Printf(", fundir %v", g.DupIDs)
		}
		if g.Skip != "" {
			fmt.Printf("  [pular: %s]", g.Skip)
		}
		fmt.Println()
	}
	if !*apply {
		fmt.Printf("\n%d grupos seriam fundidos, %d pulados (dry-run; use --apply)\n", report.WouldMerge, report.Skipped)
	} else {
		fmt.Printf("\n%d grupos fundidos, %d pulados\n", report.Merged, report.Skipped)
	}
	return nil
}
