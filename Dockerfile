# syntax=docker/dockerfile:1

FROM golang:1.27.5-bookworm AS build

WORKDIR /src

COPY go.mod go.sum ./

RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
    -o /out/todo-api ./cmd/todo-api

FROM alpine:3.24

RUN addgroup -S -g 10001 todoapi \
    && adduser -S -D -H -u 10001 -G todoapi todoapi \
    && mkdir -p /data \
    && chown 10001:10001 /data

COPY --from=build /out/todo-api /usr/local/bin/todo-api

USER 10001:10001

ENV DATABASE_URL=/data/todos.db

EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/todo-api"]
