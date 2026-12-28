package routes

import (
	"database/sql"

	"ds-test/internal/todo-api/handlers"
	"ds-test/internal/todo-api/repositories"

	"github.com/gofiber/fiber/v3"
	"github.com/rs/zerolog"
)

func SetupRoutes(app *fiber.App, log *zerolog.Logger, repo repositories.Querier, pool *sql.DB) {
	h := &handlers.Handler{Log: log, Repo: repo, Pool: pool}

	app.Get("/health", h.HealthReady)
	app.Get("/health/live", h.HealthLive)
	app.Get("/health/ready", h.HealthReady)
	app.Get("/todos", h.GetTodos)
	app.Post("/todos", h.CreateTodo)
	app.Put("/todos/:id", h.UpdateTodo)
	app.Delete("/todos/:id", h.DeleteTodo)
}
