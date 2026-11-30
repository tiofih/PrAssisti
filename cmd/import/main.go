// Comando import importa histórico/lista de streamings em CSV (Netflix, IMDb,
// Letterboxd) para o catálogo, casando cada título com o TMDB.
//
//	go run ./cmd/import --file ViewingActivity.csv            # dry-run
//	go run ./cmd/import --file ViewingActivity.csv --apply    # grava
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/tiofih/PrAssisti/internal/catalog"
	"github.com/tiofih/PrAssisti/internal/config"
	"github.com/tiofih/PrAssisti/internal/db"
	"github.com/tiofih/PrAssisti/internal/importer"
	"github.com/tiofih/PrAssisti/internal/settings"
	"github.com/tiofih/PrAssisti/internal/tmdb"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run() error {
	file := flag.String("file", "", "arquivo CSV exportado pelo serviço")
	user := flag.String("user", "", "usuário dono do catálogo (padrão: DEFAULT_USER)")
	apply := flag.Bool("apply", false, "grava no banco (padrão: só mostra o casamento)")
	workers := flag.Int("workers", 4, "buscas simultâneas no TMDB")
	locale := flag.String("locale", "pt-BR", "idioma do catálogo")
	flag.Parse()

	if *file == "" {
		return fmt.Errorf("--file é obrigatório")
	}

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

	owner := *user
	if owner == "" {
		owner = cfg.DefaultUser
	}
	store := catalog.NewStore(pool)
	userID, err := store.EnsureUser(ctx, owner)
	if err != nil {
		return err
	}

	settingsStore := settings.NewStore(pool)
	apiKey, err := settingsStore.Get(ctx, settings.TMDBKey)
	if err != nil {
		return err
	}
	if apiKey == "" {
		apiKey = cfg.TMDBAPIKey
	}
	searcher := tmdb.NewSource(apiKey)
	if !searcher.HasKey() {
		return fmt.Errorf("TMDB sem chave: configure em /settings ou TMDB_API_KEY")
	}

	f, err := os.Open(*file)
	if err != nil {
		return err
	}
	defer f.Close()

	source, entries, skipped, err := importer.Parse(f)
	if err != nil {
		return err
	}
	fmt.Printf("origem: %s | entradas: %d | ignoradas: %d\n", source, len(entries), len(skipped))
	for _, s := range skipped {
		fmt.Printf("  ignorada  %s  (%s)\n", s.Title, s.Reason)
	}

	report := importer.Runner{
		Cat:     store,
		Search:  searcher,
		Locale:  *locale,
		Workers: *workers,
		Write:   *apply,
	}.Run(ctx, userID, entries)

	for _, line := range report.Lines {
		match := ""
		if line.Matched != "" {
			match = " -> " + line.Matched
		}
		fmt.Printf("%-12s %s%s", line.Status, line.Title, match)
		if line.Detail != "" {
			fmt.Printf("  (%s)", line.Detail)
		}
		fmt.Println()
	}

	importedLabel := "importados"
	if !*apply {
		importedLabel = "seriam importados"
	}
	fmt.Printf("\nresumo: %d entradas | %s=%d já existiam=%d não achados=%d falhas=%d\n",
		report.Total, importedLabel, report.Imported, report.Skipped, report.NotFound, report.Failed)
	if !*apply {
		fmt.Println("dry-run: nada foi gravado (use --apply)")
	} else if report.Imported == 0 {
		fmt.Println("aviso: nada foi adicionado — todos os itens já estavam na biblioteca ou não foram encontrados")
	}
	if report.Failed > 0 {
		return fmt.Errorf("%d entradas falharam", report.Failed)
	}
	return nil
}
