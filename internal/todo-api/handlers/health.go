package handlers

import (
	"ds-test/internal/todo-api/repositories"

	"github.com/gofiber/fiber/v3"
)

func (h *Handler) HealthLive(c fiber.Ctx) error {
	return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "live"})
}

func (h *Handler) HealthReady(c fiber.Ctx) error {
	if err := h.Pool.PingContext(c.Context()); err != nil {
		h.Log.Error().Err(err).Msg("database ping failed")
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "not_ready", "error": "database unreachable"})
	}

	var one int
	if err := h.Pool.QueryRowContext(c.Context(), "SELECT 1").Scan(&one); err != nil {
		h.Log.Error().Err(err).Msg("database readiness query failed")
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "not_ready", "error": "database query failed"})
	}
	complete, err := repositories.MigrationsComplete(c.Context(), h.Pool)
	if err != nil {
		h.Log.Error().Err(err).Msg("migration status check failed")
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "not_ready", "error": "migration status unavailable"})
	}
	if !complete {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "not_ready", "error": "migrations incomplete"})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "ready"})
}
