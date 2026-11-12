//go:build integration

package catalog

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tiofih/PrAssisti/internal/db"
)

func TestListsAgainstPostgres(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL não definido")
	}
	if err := db.CheckTestDatabase(url); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	defer resetSequences(t, pool)

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE movies, users, genres, people, lists, tags, import_jobs RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'dono'), (2, 'outro')`); err != nil {
		t.Fatalf("insert users: %v", err)
	}

	store := NewStore(pool)
	movie, err := store.Create(ctx, 1, MovieInput{Title: "Bacurau", Kind: "filmes"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	movie2, err := store.Create(ctx, 1, MovieInput{Title: "Aquarius", Kind: "filmes"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// nome vazio é recusado
	if _, err := store.CreateList(ctx, 1, "   "); !errors.Is(err, ErrEmptyListName) {
		t.Fatalf("esperava ErrEmptyListName, veio %v", err)
	}

	listID, err := store.CreateList(ctx, 1, "Sessão da tarde")
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}

	// adiciona dois filmes, o segundo repetido não duplica
	for _, id := range []int64{movie, movie2, movie} {
		if err := store.AddToList(ctx, 1, listID, id); err != nil {
			t.Fatalf("AddToList: %v", err)
		}
	}

	list, err := store.GetList(ctx, "pt-BR", 1, listID)
	if err != nil {
		t.Fatalf("GetList: %v", err)
	}
	if len(list.Items) != 2 || list.Items[0].Title != "Bacurau" || list.Items[1].Title != "Aquarius" {
		t.Fatalf("itens = %+v (ordem de inserção)", list.Items)
	}

	lists, err := store.Lists(ctx, 1)
	if err != nil {
		t.Fatalf("Lists: %v", err)
	}
	if len(lists) != 1 || lists[0].Count != 2 {
		t.Fatalf("Lists = %+v", lists)
	}

	// outro usuário não enxerga nem mexe
	if _, err := store.GetList(ctx, "pt-BR", 2, listID); !errors.Is(err, ErrListNotFound) {
		t.Fatalf("outro usuário deveria receber ErrListNotFound, veio %v", err)
	}
	if err := store.AddToList(ctx, 2, listID, movie); !errors.Is(err, ErrListNotFound) {
		t.Fatalf("outro usuário não pode adicionar, veio %v", err)
	}

	// renomear e remover item
	if err := store.RenameList(ctx, 1, listID, "Natal"); err != nil {
		t.Fatalf("RenameList: %v", err)
	}
	if err := store.RemoveFromList(ctx, 1, listID, movie); err != nil {
		t.Fatalf("RemoveFromList: %v", err)
	}
	list, _ = store.GetList(ctx, "pt-BR", 1, listID)
	if len(list.Items) != 1 || list.Name != "Natal" {
		t.Fatalf("após remover/renomear = %+v", list)
	}

	// o filme continua na biblioteca
	if _, err := store.Get(ctx, "pt-BR", 1, movie); err != nil {
		t.Fatalf("tirar da lista não pode remover da biblioteca: %v", err)
	}

	// excluir a lista
	if err := store.DeleteList(ctx, 1, listID); err != nil {
		t.Fatalf("DeleteList: %v", err)
	}
	if _, err := store.GetList(ctx, "pt-BR", 1, listID); !errors.Is(err, ErrListNotFound) {
		t.Fatalf("lista deveria ter sumido")
	}
}
