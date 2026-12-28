package handlers

import (
	"database/sql"
	"errors"
	"mime"
	"strings"
	"unicode/utf8"

	"ds-test/internal/todo-api/repositories"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

const maxTitleLength = 500

type CreateTodoRequest struct {
	Title     string `json:"title"`
	Completed bool   `json:"completed"`
}

type UpdateTodoRequest struct {
	Title     *string `json:"title"`
	Completed *bool   `json:"completed"`
}

func jsonRequestError(c fiber.Ctx) string {
	for _, header := range c.GetReqHeaders()[fiber.HeaderContentEncoding] {
		for _, encoding := range strings.Split(header, ",") {
			encoding = strings.ToLower(strings.TrimSpace(encoding))
			if encoding != "" && encoding != "identity" {
				return "content-encoding must be identity"
			}
		}
	}

	mediaType, _, err := mime.ParseMediaType(c.Get(fiber.HeaderContentType))
	if err != nil || (mediaType != fiber.MIMEApplicationJSON && !strings.HasSuffix(mediaType, "+json")) {
		return "content-type must be application/json"
	}
	return ""
}

func (h *Handler) GetTodos(c fiber.Ctx) error {
	todos, err := h.Repo.ListTodos(c.Context())
	if err != nil {
		return h.databaseError(c, err, "failed to list todos")
	}
	if todos == nil {
		todos = []repositories.Todo{}
	}
	return c.Status(fiber.StatusOK).JSON(todos)
}

func (h *Handler) CreateTodo(c fiber.Ctx) error {
	if errMsg := jsonRequestError(c); errMsg != "" {
		return c.Status(fiber.StatusUnsupportedMediaType).JSON(fiber.Map{"error": errMsg})
	}

	if !utf8.Valid(c.Body()) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "request body must be valid UTF-8"})
	}

	var params CreateTodoRequest
	if err := c.Bind().JSON(&params); err != nil {
		h.Log.Error().Err(err).Msg("failed to bind create todo body")
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request body"})
	}

	params.Title = strings.TrimSpace(params.Title)
	if params.Title == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "title is required"})
	}
	if len(params.Title) > maxTitleLength {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "title cannot exceed 500 bytes"})
	}

	todo, err := h.Repo.CreateTodo(c.Context(), repositories.CreateTodoParams{
		ID:        uuid.NewString(),
		Title:     params.Title,
		Completed: params.Completed,
		MaxTodos:  repositories.MaxTodos,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return c.Status(fiber.StatusInsufficientStorage).JSON(fiber.Map{"error": "todo storage is full"})
	}
	if err != nil {
		return h.databaseError(c, err, "failed to create todo")
	}

	h.Log.Info().Str("id", todo.ID).Msg("todo created")
	return c.Status(fiber.StatusCreated).JSON(todo)
}

func (h *Handler) UpdateTodo(c fiber.Ctx) error {
	if errMsg := jsonRequestError(c); errMsg != "" {
		return c.Status(fiber.StatusUnsupportedMediaType).JSON(fiber.Map{"error": errMsg})
	}

	if !utf8.Valid(c.Body()) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "request body must be valid UTF-8"})
	}

	id := strings.Clone(c.Params("id"))
	var params UpdateTodoRequest
	if err := c.Bind().JSON(&params); err != nil {
		h.Log.Error().Err(err).Msg("failed to bind update todo body")
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request body"})
	}
	if params.Title == nil && params.Completed == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "title or completed is required"})
	}

	updateParams := repositories.UpdateTodoParams{ID: id}
	if params.Title != nil {
		title := strings.TrimSpace(*params.Title)
		if title == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "title cannot be empty"})
		}
		if len(title) > maxTitleLength {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "title cannot exceed 500 bytes"})
		}
		updateParams.Title = sql.NullString{String: title, Valid: true}
	}
	if params.Completed != nil {
		updateParams.Completed = sql.NullBool{Bool: *params.Completed, Valid: true}
	}

	todo, err := h.Repo.UpdateTodo(c.Context(), updateParams)
	if errors.Is(err, sql.ErrNoRows) {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "todo not found"})
	}
	if err != nil {
		return h.databaseError(c, err, "failed to update todo")
	}

	h.Log.Info().Str("id", todo.ID).Msg("todo updated")
	return c.Status(fiber.StatusOK).JSON(todo)
}

func (h *Handler) DeleteTodo(c fiber.Ctx) error {
	id := strings.Clone(c.Params("id"))
	_, err := h.Repo.DeleteTodo(c.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "todo not found"})
	}
	if err != nil {
		return h.databaseError(c, err, "failed to delete todo")
	}

	h.Log.Info().Str("id", id).Msg("todo deleted")
	return c.SendStatus(fiber.StatusNoContent)
}
