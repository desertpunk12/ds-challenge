package handlers

import (
	"database/sql"

	"ds-test/internal/todo-api/repositories"

	"github.com/rs/zerolog"
)

type Handler struct {
	Log  *zerolog.Logger
	Repo repositories.Querier
	Pool *sql.DB
}
