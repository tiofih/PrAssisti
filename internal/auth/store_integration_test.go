//go:build integration

package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/tiofih/PrAssisti/internal/db"
)

func TestStoreAuth(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL não definido")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE sessions, users RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	store := NewStore(pool)
	has, err := store.HasPassword(ctx, "alice")
	if err != nil || has {
		t.Fatalf("HasPassword antes = %v, %v", has, err)
	}

	id, err := store.EnsureUser(ctx, "alice", "segredo", true)
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}
	has, _ = store.HasPassword(ctx, "alice")
	if !has {
		t.Fatal("esperava senha definida")
	}

	if _, err := store.Authenticate(ctx, "alice", "segredo"); err != nil {
		t.Fatalf("Authenticate ok: %v", err)
	}
	if _, err := store.Authenticate(ctx, "alice", "errada"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Authenticate errada = %v", err)
	}

	token, err := store.CreateSession(ctx, id)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	uid, err := store.UserForSession(ctx, token)
	if err != nil || uid != id {
		t.Fatalf("UserForSession = %d, %v", uid, err)
	}
	if err := store.DeleteSession(ctx, token); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := store.UserForSession(ctx, token); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("após logout = %v", err)
	}
}

func TestChangePasswordAgainstPostgres(t *testing.T) {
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
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE users RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	store := NewStore(pool)
	if _, err := store.EnsureUser(ctx, "dono", "senha-antiga", true); err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	// senha curta é recusada
	if err := store.ChangePassword(ctx, 1, "senha-antiga", "curta"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("esperava ErrWeakPassword, veio %v", err)
	}
	// senha atual errada é recusada
	if err := store.ChangePassword(ctx, 1, "errada", "senha-nova-boa"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("esperava ErrInvalidCredentials, veio %v", err)
	}
	// troca válida
	if err := store.ChangePassword(ctx, 1, "senha-antiga", "senha-nova-boa"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	// a antiga não autentica mais, a nova sim
	if _, err := store.Authenticate(ctx, "dono", "senha-antiga"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("senha antiga ainda autentica")
	}
	if id, err := store.Authenticate(ctx, "dono", "senha-nova-boa"); err != nil || id != 1 {
		t.Fatalf("senha nova falhou: %v", err)
	}
}

func TestEnsureAdminPromotesExistingUser(t *testing.T) {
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
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE users RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	// usuário criado antes da coluna existir: sem admin
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, username) VALUES (1, 'dono')`); err != nil {
		t.Fatalf("insert: %v", err)
	}

	store := NewStore(pool)
	if err := store.EnsureAdmin(ctx, "dono"); err != nil {
		t.Fatalf("EnsureAdmin: %v", err)
	}
	user, err := store.User(ctx, 1)
	if err != nil {
		t.Fatalf("User: %v", err)
	}
	if !user.IsAdmin {
		t.Fatalf("usuário de bootstrap deveria virar admin")
	}
}

func TestUserManagementAgainstPostgres(t *testing.T) {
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
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE users RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	store := NewStore(pool)

	if err := store.CreateUser(ctx, "ana", "senha-boa-1", false); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	// nome repetido com senha é recusado
	if err := store.CreateUser(ctx, "ana", "outra-senha", false); !errors.Is(err, ErrUserExists) {
		t.Fatalf("esperava ErrUserExists, veio %v", err)
	}
	// senha curta e nome curto
	if err := store.CreateUser(ctx, "bia", "curta", false); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("esperava ErrWeakPassword, veio %v", err)
	}
	if err := store.CreateUser(ctx, " ", "senha-boa-1", false); !errors.Is(err, ErrInvalidUsername) {
		t.Fatalf("esperava ErrInvalidUsername, veio %v", err)
	}

	// a conta criada autentica
	id, err := store.Authenticate(ctx, "ana", "senha-boa-1")
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}

	// linha sem senha (criada pelo catálogo/sync) é adotada
	if _, err := pool.Exec(ctx, `INSERT INTO users (username) VALUES ('carla')`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := store.CreateUser(ctx, "carla", "senha-boa-2", true); err != nil {
		t.Fatalf("adoção: %v", err)
	}
	if _, err := store.Authenticate(ctx, "carla", "senha-boa-2"); err != nil {
		t.Fatalf("carla não autentica: %v", err)
	}

	// reset administrativo
	if err := store.SetPassword(ctx, id, "resetada-123"); err != nil {
		t.Fatalf("SetPassword: %v", err)
	}
	if _, err := store.Authenticate(ctx, "ana", "resetada-123"); err != nil {
		t.Fatalf("senha resetada não autentica: %v", err)
	}

	users, err := store.ListUsers(ctx)
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if len(users) != 2 || users[0].Username != "ana" || users[1].Username != "carla" {
		t.Fatalf("ListUsers = %+v", users)
	}
	if !users[1].IsAdmin {
		t.Fatalf("carla deveria ser admin")
	}
}

// Token de sessão só existe em hash no banco, e troca de senha (self-service ou
// reset administrativo) derruba tudo que estava logado.
func TestSessionsHashedAndRevoked(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL não definido")
	}
	if err := db.CheckTestDatabase(url); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE sessions, users RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	store := NewStore(pool)
	id, err := store.EnsureUser(ctx, "dono", "senha-antiga-boa", true)
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	token, err := store.CreateSession(ctx, id)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT token FROM sessions WHERE user_id = $1`, id).Scan(&stored); err != nil {
		t.Fatalf("select token: %v", err)
	}
	if stored == token {
		t.Fatal("token gravado em texto puro")
	}
	want := sha256.Sum256([]byte(token))
	if stored != fmt.Sprintf("%x", want) {
		t.Fatalf("token gravado = %q, want sha256 do token", stored)
	}

	// dois navegadores logados
	other, err := store.CreateSession(ctx, id)
	if err != nil {
		t.Fatalf("CreateSession 2: %v", err)
	}

	if err := store.ChangePassword(ctx, id, "senha-antiga-boa", "senha-nova-boa"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	for _, tk := range []string{token, other} {
		if _, err := store.UserForSession(ctx, tk); !errors.Is(err, ErrInvalidSession) {
			t.Fatalf("sessão %q sobreviveu à troca de senha: %v", tk, err)
		}
	}

	// reset administrativo também derruba
	third, err := store.CreateSession(ctx, id)
	if err != nil {
		t.Fatalf("CreateSession 3: %v", err)
	}
	if err := store.SetPassword(ctx, id, "outra-senha-boa"); err != nil {
		t.Fatalf("SetPassword: %v", err)
	}
	if _, err := store.UserForSession(ctx, third); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("sessão sobreviveu ao reset administrativo: %v", err)
	}

	// hash de custo antigo é regravado com o custo novo no login
	old, err := bcrypt.GenerateFromPassword([]byte("outra-senha-boa"), 10)
	if err != nil {
		t.Fatalf("gerar hash antigo: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, id, string(old)); err != nil {
		t.Fatalf("update hash: %v", err)
	}
	if _, err := store.Authenticate(ctx, "dono", "outra-senha-boa"); err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	var rehashed string
	if err := pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, id).Scan(&rehashed); err != nil {
		t.Fatalf("select hash: %v", err)
	}
	if cost, err := bcrypt.Cost([]byte(rehashed)); err != nil || cost != bcryptCost {
		t.Fatalf("custo após login = %d (%v), want %d", cost, err, bcryptCost)
	}
}
