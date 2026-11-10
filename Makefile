.PHONY: test test-integration build run fmt vet tidy

test:
	go test ./...

# Banco dedicado: os testes dão TRUNCATE e não podem encostar no de dev.
TEST_DB ?= backlog_test
TEST_DB_URL ?= postgres://backlog:backlog@127.0.0.1:5432/$(TEST_DB)?sslmode=disable

test-integration:
	@docker compose exec -T db psql -U backlog -d postgres -tAc \
		"SELECT 1 FROM pg_database WHERE datname='$(TEST_DB)'" | grep -q 1 \
		|| docker compose exec -T db createdb -U backlog $(TEST_DB)
	TEST_DATABASE_URL="$(TEST_DB_URL)" go test -p 1 -tags=integration ./...

build:
	go build ./...

run:
	go run ./cmd/server

fmt:
	gofmt -w .

vet:
	go vet ./...

tidy:
	go mod tidy

backup:
	./scripts/backup.sh

restore:
	./scripts/restore.sh $(DUMP) $(VAULT_TAR)
