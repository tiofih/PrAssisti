package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"

	"github.com/tiofih/PrAssisti/internal/config"
	"github.com/tiofih/PrAssisti/internal/db"
	"github.com/tiofih/PrAssisti/internal/vault"
)

func main() {
	if err := run(); err != nil {
		slog.Error("vaultsync", "error", err)
		os.Exit(1)
	}
}

func run() error {
	root := flag.String("vault", envOr("VAULT_ROOT", "/opt/data/sync/Filmes"), "raiz do vault Obsidian")
	user := flag.String("user", "tiofih", "usuário dono do catálogo")
	apply := flag.Bool("apply", false, "aplica as mudanças (padrão: dry-run)")
	exportIndex := flag.Bool("index", false, "exporta o Filmes.md a partir do banco")
	flag.Parse()

	ctx := context.Background()
	cfg := config.Load()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}

	repo := vault.NewRepository(pool)
	userID, err := repo.EnsureUser(ctx, *user)
	if err != nil {
		return err
	}

	films, err := vault.Load(*root)
	if err != nil {
		return err
	}

	byPath := make(map[string]vault.Film, len(films))
	paths := make(map[string]bool, len(films))
	for _, f := range films {
		byPath[f.Path] = f
		paths[f.Path] = true
	}
	synced, err := repo.ListSyncedPaths(ctx)
	if err != nil {
		return err
	}
	for _, p := range synced {
		paths[p] = true
	}

	keys := make([]string, 0, len(paths))
	for p := range paths {
		keys = append(keys, p)
	}
	sort.Strings(keys)

	counts := map[vault.Action]int{}
	var conflicts []string

	for _, path := range keys {
		film, hasFile := byPath[path]

		dbState, err := repo.GetByPath(ctx, path, userID)
		if err != nil {
			return err
		}
		base, err := repo.GetBase(ctx, path)
		if err != nil {
			return err
		}

		fs := vault.FileState{Exists: hasFile, Hash: film.Hash}
		if hasFile {
			if info, err := os.Stat(filepath.Join(*root, path)); err == nil {
				fs.ModTime = info.ModTime()
			}
		}
		ds := vault.DBState{}
		if dbState != nil {
			rendered, err := dbState.RenderHash()
			if err != nil {
				return err
			}
			ds = vault.DBState{Exists: true, Hash: rendered, UpdatedAt: dbState.UpdatedAt}
		}

		decision := vault.Decide(fs, ds, base)
		counts[decision.Action]++
		fmt.Printf("%-12s %s  (%s)\n", decision.Action, path, decision.Reason)

		if !*apply {
			continue
		}
		switch decision.Action {
		case vault.ActionCreate, vault.ActionUpdateDB:
			if hasFile {
				if _, err := repo.UpsertFromFilm(ctx, userID, film); err != nil {
					return err
				}
			}
		case vault.ActionExportFile:
			if dbState != nil {
				rel, hash, err := vault.WriteNote(*root, *dbState)
				if err != nil {
					return err
				}
				if err := repo.MarkSynced(ctx, rel, hash); err != nil {
					return err
				}
			}
		case vault.ActionConflict:
			conflicts = append(conflicts, path)
		}
	}

	if *exportIndex {
		entries, err := repo.ListIndex(ctx, userID)
		if err != nil {
			return err
		}
		indexPath := filepath.Join(*root, "Filmes.md")
		existing, err := os.ReadFile(indexPath)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		data, changed := vault.RenderIndex(existing, entries)
		sections := map[string]int{}
		for _, e := range entries {
			sections[e.Section]++
		}
		fmt.Printf("\níndice: %d entradas (Filmes=%d, Animações=%d), mudou=%v\n",
			len(entries), sections["Filmes"], sections["Animações"], changed)
		if changed && *apply {
			if err := vault.WriteIndexFile(indexPath, data); err != nil {
				return err
			}
			fmt.Println("índice atualizado:", indexPath)
		}
	}

	fmt.Printf("\nresumo: %d caminhos | create=%d update-db=%d export=%d conflito=%d noop=%d\n",
		len(keys), counts[vault.ActionCreate], counts[vault.ActionUpdateDB],
		counts[vault.ActionExportFile], counts[vault.ActionConflict], counts[vault.ActionNoop])
	if !*apply {
		fmt.Println("modo dry-run (use --apply para gravar)")
	}
	if len(conflicts) > 0 {
		fmt.Println("conflitos (revisar manualmente):")
		for _, c := range conflicts {
			fmt.Println("  -", c)
		}
	}
	return nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
