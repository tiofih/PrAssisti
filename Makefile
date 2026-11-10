.PHONY: test test-integration build run fmt vet tidy

test:
	go test ./...

test-integration:
	go test -p 1 -tags=integration ./...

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
