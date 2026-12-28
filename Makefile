.PHONY: be test fmt vet build tidy sqlc test-api

be:
	go run ./cmd/todo-api/main.go

test:
	go test ./...

integration-test:
	go test ./internal/todo-api/integration -count=1 -v

fmt:
	go fmt ./...

vet:
	go vet ./...

build:
	go build ./...

tidy:
	go mod tidy

sqlc:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.32.0 generate

test-api:
	./scripts/test-api.sh
