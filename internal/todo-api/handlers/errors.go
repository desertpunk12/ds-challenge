package handlers

import (
	"ds-test/internal/todo-api/db"

	"github.com/gofiber/fiber/v3"
)

func (h *Handler) databaseError(c fiber.Ctx, err error, message string) error {
	if db.IsBusy(err) {
		c.Set(fiber.HeaderRetryAfter, "1")
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "database is temporarily locked"})
	}
	h.Log.Error().Err(err).Msg(message)
	return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": message})
}
