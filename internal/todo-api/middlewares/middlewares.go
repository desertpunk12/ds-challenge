package middlewares

import (
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/compress"
	"github.com/gofiber/fiber/v3/middleware/helmet"
)

func SetupMiddlewares(app *fiber.App) {
	app.Use(helmet.New())
	app.Use(compress.New())
	SetupMiddlewareCORS(app)
}
