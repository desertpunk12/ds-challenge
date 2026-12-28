.PHONY: be test fmt vet build tidy sqlc test-api docker-build docker-run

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

docker-build:
	docker build -t todo-api:latest .

docker-run:
	docker run --rm -p 8080:8080 -v todo-api-data:/data todo-api:latest
