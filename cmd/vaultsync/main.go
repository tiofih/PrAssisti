package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"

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
	listConflicts := flag.Bool("list-conflicts", false, "lista apenas os conflitos e sai")
	resolvePath := flag.String("resolve", "", "resolve o conflito de um caminho (use com --take)")
	take := flag.String("take", "", "lado que vence ao resolver: file|db")
	watchMode := flag.Bool("watch", false, "observa o vault e sincroniza ao salvar (aplica sempre)")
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

	repo := vault.NewRepository(pool)
	userID, err := repo.EnsureUser(ctx, *user)
	if err != nil {
		return err
	}

	if *watchMode {
		return watch(ctx, repo, userID, *root, *exportIndex)
	}

	byPath, keys, err := collect(*root)
	if err != nil {
		return err
	}

	if *listConflicts {
		found := 0
		for _, path := range keys {
			decision, err := decideFor(ctx, repo, userID, *root, path, byPath)
			if err != nil {
				return err
			}
			if decision.Action == vault.ActionConflict {
				found++
				fmt.Printf("conflito  %s  (%s)\n", path, decision.Reason)
			}
		}
		fmt.Printf("\ntotal de conflitos: %d\n", found)
		return nil
	}

	if *resolvePath != "" {
		return resolveConflict(ctx, repo, userID, *root, *resolvePath, *take, byPath)
	}

	_, err = syncOnce(ctx, repo, userID, *root, *apply, *exportIndex)
	return err
}

type syncResult struct {
	Paths      int
	Create     int
	UpdateDB   int
	ExportFile int
	Conflict   int
	Noop       int
	Conflicts  []string
}

func collect(root string) (map[string]vault.Film, []string, error) {
	films, err := vault.Load(root)
	if err != nil {
		return nil, nil, err
	}
	byPath := make(map[string]vault.Film, len(films))
	paths := make(map[string]bool, len(films))
	for _, f := range films {
		byPath[f.Path] = f
		paths[f.Path] = true
	}
	return byPath, sortedKeys(paths), nil
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func syncOnce(ctx context.Context, repo *vault.Repository, userID int64, root string, apply, exportIndex bool) (syncResult, error) {
	byPath, keys, err := collect(root)
	if err != nil {
		return syncResult{}, err
	}
	synced, err := repo.ListSyncedPaths(ctx)
	if err != nil {
		return syncResult{}, err
	}
	set := map[string]bool{}
	for _, k := range keys {
		set[k] = true
	}
	for _, p := range synced {
		set[p] = true
	}
	keys = sortedKeys(set)

	result := syncResult{Paths: len(keys)}
	for _, path := range keys {
		film, hasFile := byPath[path]
		decision, err := decideFor(ctx, repo, userID, root, path, byPath)
		if err != nil {
			return result, err
		}
		switch decision.Action {
		case vault.ActionCreate:
			result.Create++
		case vault.ActionUpdateDB:
			result.UpdateDB++
		case vault.ActionExportFile:
			result.ExportFile++
		case vault.ActionConflict:
			result.Conflict++
			result.Conflicts = append(result.Conflicts, path)
		default:
			result.Noop++
		}
		fmt.Printf("%-12s %s  (%s)\n", decision.Action, path, decision.Reason)

		if !apply {
			continue
		}
		if decision.Action == vault.ActionNoop && hasFile {
			if err := repo.BackfillContent(ctx, path, film.Content); err != nil {
				return result, err
			}
		}
		switch decision.Action {
		case vault.ActionCreate, vault.ActionUpdateDB:
			if hasFile {
				if _, err := repo.UpsertFromFilm(ctx, userID, film); err != nil {
					return result, err
				}
			}
		case vault.ActionExportFile:
			dbState, err := repo.GetByPath(ctx, path, userID)
			if err != nil {
				return result, err
			}
			if dbState != nil {
				// Nota/resenha/spoiler só existiam no arquivo: não deixa o
				// export (ex.: depois de um resync do TMDB) apagar.
				if hasFile {
					vault.PreserveReview(dbState, film)
					if err := repo.FillReview(ctx, userID, dbState.ID, film); err != nil {
						return result, err
					}
				}
				rel, hash, data, err := vault.WriteNote(root, *dbState)
				if err != nil {
					return result, err
				}
				if err := repo.MarkSynced(ctx, rel, hash, data); err != nil {
					return result, err
				}
			}
		}
	}

	if exportIndex {
		if err := exportFilmIndex(ctx, repo, userID, root, apply); err != nil {
			return result, err
		}
	}

	fmt.Printf("\nresumo: %d caminhos | create=%d update-db=%d export=%d conflito=%d noop=%d\n",
		result.Paths, result.Create, result.UpdateDB, result.ExportFile, result.Conflict, result.Noop)
	if !apply {
		fmt.Println("modo dry-run (use --apply para gravar)")
	}
	if len(result.Conflicts) > 0 {
		fmt.Println("conflitos (reverta com --list-conflicts / --resolve --take):")
		for _, c := range result.Conflicts {
			fmt.Println("  -", c)
		}
	}
	return result, nil
}

func exportFilmIndex(ctx context.Context, repo *vault.Repository, userID int64, root string, apply bool) error {
	entries, err := repo.ListIndex(ctx, userID)
	if err != nil {
		return err
	}
	indexPath := filepath.Join(root, "Filmes.md")
	existing, err := os.ReadFile(indexPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	data, changed := vault.RenderIndex(existing, entries)
	sections := map[string]int{}
	for _, e := range entries {
		sections[e.Section]++
	}
	fmt.Printf("\níndice: %d entradas, mudou=%v\n", len(entries), changed)
	if changed && apply {
		if err := vault.WriteIndexFile(indexPath, data); err != nil {
			return err
		}
		fmt.Println("índice atualizado:", indexPath)
	}
	return nil
}

func decideFor(ctx context.Context, repo *vault.Repository, userID int64, root, path string, byPath map[string]vault.Film) (vault.Decision, error) {
	film, hasFile := byPath[path]
	dbState, err := repo.GetByPath(ctx, path, userID)
	if err != nil {
		return vault.Decision{}, err
	}
	base, err := repo.GetBase(ctx, path)
	if err != nil {
		return vault.Decision{}, err
	}

	fs := vault.FileState{Exists: hasFile, Hash: film.Hash}
	if hasFile {
		if info, err := os.Stat(filepath.Join(root, path)); err == nil {
			fs.ModTime = info.ModTime()
		}
	}
	ds := vault.DBState{}
	if dbState != nil {
		rendered, err := dbState.RenderHash()
		if err != nil {
			return vault.Decision{}, err
		}
		ds = vault.DBState{Exists: true, Hash: rendered, UpdatedAt: dbState.UpdatedAt}
	}
	return vault.Decide(fs, ds, base), nil
}

func resolveConflict(ctx context.Context, repo *vault.Repository, userID int64, root, path, take string, byPath map[string]vault.Film) error {
	action, err := vault.DecisionForTake(take)
	if err != nil {
		return err
	}
	film, hasFile := byPath[path]

	switch action {
	case vault.ActionUpdateDB:
		if !hasFile {
			return fmt.Errorf("nota não encontrada no disco: %s", path)
		}
		if _, err := repo.UpsertFromFilm(ctx, userID, film); err != nil {
			return err
		}
		fmt.Printf("resolvido (arquivo venceu): %s\n", path)
	case vault.ActionExportFile:
		dbState, err := repo.GetByPath(ctx, path, userID)
		if err != nil {
			return err
		}
		if dbState == nil {
			return fmt.Errorf("registro não encontrado no banco: %s", path)
		}
		rel, hash, data, err := vault.WriteNote(root, *dbState)
		if err != nil {
			return err
		}
		if rel != path {
			return fmt.Errorf("caminho da nota mudou (%s -> %s); resolva manualmente", path, rel)
		}
		if err := repo.MarkSynced(ctx, rel, hash, data); err != nil {
			return err
		}
		fmt.Printf("resolvido (banco venceu): %s\n", path)
	case vault.ActionMerge:
		if !hasFile {
			return fmt.Errorf("nota não encontrada no disco: %s", path)
		}
		base, err := repo.GetBase(ctx, path)
		if err != nil {
			return err
		}
		if base.Content == "" {
			return fmt.Errorf("sem snapshot base para %s; use --take file|db", path)
		}
		dbState, err := repo.GetByPath(ctx, path, userID)
		if err != nil {
			return err
		}
		if dbState == nil {
			return fmt.Errorf("registro não encontrado no banco: %s", path)
		}
		fileData, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			return err
		}
		dbData, err := vault.RenderFilm(*dbState)
		if err != nil {
			return err
		}
		merged, conflicts, err := vault.MergeNotes([]byte(base.Content), fileData, dbData)
		if err != nil {
			return err
		}
		if len(conflicts) > 0 {
			return fmt.Errorf("campos em conflito: %v; resolva manualmente ou use --take file|db", conflicts)
		}
		if err := vault.WriteIndexFile(filepath.Join(root, path), merged); err != nil {
			return err
		}
		film, err := vault.ParseNote(path, merged)
		if err != nil {
			return err
		}
		if _, err := repo.UpsertFromFilm(ctx, userID, film); err != nil {
			return err
		}
		fmt.Printf("resolvido (merge por campo): %s\n", path)
	}
	return nil
}

// watch observa as notas e o índice e roda o sync (com apply) após uma pausa.
func watch(ctx context.Context, repo *vault.Repository, userID int64, root string, exportIndex bool) error {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer watcher.Close()

	notesDir := filepath.Join(root, "Filmes")
	if err := watcher.Add(notesDir); err != nil {
		return err
	}
	_ = filepath.WalkDir(notesDir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = watcher.Add(path)
		}
		return nil
	})
	_ = watcher.Add(filepath.Join(root, "Filmes.md"))

	fmt.Printf("watcher ativo em %s e Filmes.md — Ctrl+C para sair\n", notesDir)
	if _, err := syncOnce(ctx, repo, userID, root, true, exportIndex); err != nil {
		slog.Error("sync inicial", "error", err)
	}

	var timer *time.Timer
	trigger := func() {
		if timer != nil {
			timer.Stop()
		}
		timer = time.AfterFunc(2*time.Second, func() {
			if ctx.Err() != nil {
				return
			}
			if _, err := syncOnce(ctx, repo, userID, root, true, exportIndex); err != nil {
				slog.Error("sync", "error", err)
			}
		})
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-watcher.Events:
			if !ok {
				return nil
			}
			if isRelevant(ev.Name) && ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename|fsnotify.Remove) != 0 {
				trigger()
			}
		case err, ok := <-watcher.Errors:
			if !ok {
				return nil
			}
			slog.Error("watcher", "error", err)
		}
	}
}

func isRelevant(name string) bool {
	base := filepath.Base(name)
	if base == "Filmes.md" {
		return true
	}
	if strings.HasPrefix(base, ".") || strings.Contains(base, "sync-conflict") {
		return false
	}
	return strings.HasSuffix(base, ".md")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
