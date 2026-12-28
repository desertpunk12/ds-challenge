package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"ds-test/internal/todo-api/config"
	"ds-test/internal/todo-api/db"
	"ds-test/internal/todo-api/middlewares"
	"ds-test/internal/todo-api/repositories"
	"ds-test/internal/todo-api/routes"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/rs/zerolog"
)

func main() {
	if err := config.LoadAllConfig(); err != nil {
		fmt.Printf("failed to load config: %v\n", err)
		panic(err)
	}

	level, err := zerolog.ParseLevel(strings.ToLower(config.LOG_LEVEL))
	if err != nil {
		level = zerolog.InfoLevel
	}
	zerolog.SetGlobalLevel(level)
	logger := zerolog.New(os.Stdout).With().Timestamp().Logger()
	logInst := &logger
	shutdownSignal, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	startupCtx := shutdownSignal
	dbOptions := config.DatabaseOptions()

	if config.RUN_MIGRATIONS {
		if err := repositories.Migrate(startupCtx, dbOptions); err != nil {
			logInst.Fatal().Err(err).Msg("database migrations failed")
		}
		logInst.Info().Msg("database migrations complete")
	}
	if shutdownSignal.Err() != nil {
		logInst.Info().Msg("shutdown signal received during startup")
		return
	}

	pool, err := db.NewWithOptions(startupCtx, dbOptions)
	if err != nil {
		logInst.Fatal().Err(err).Msg("failed to initialize database")
	}
	defer func() {
		if err := pool.Close(); err != nil {
			logInst.Error().Err(err).Msg("failed to close database")
		}
	}()
	if info, err := db.GetRuntimeInfo(startupCtx, pool); err == nil {
		logInst.Info().
			Str("sqlite_version", info.SQLiteVersion).
			Str("journal_mode", info.JournalMode).
			Str("busy_timeout", info.BusyTimeout).
			Str("synchronous", info.Synchronous).
			Str("foreign_keys", info.ForeignKeys).
			Str("temp_store", info.TempStore).
			Msg("sqlite runtime configuration")
	} else {
		logInst.Warn().Err(err).Msg("failed to inspect sqlite runtime configuration")
	}
	repo := repositories.New(pool)

	app := fiber.New(fiber.Config{
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  30 * time.Second,
	})

	if !config.IS_PROD {
		app.Use(func(c fiber.Ctx) error {
			c.Set("Cache-Control", "no-store")
			return c.Next()
		})
	}

	middlewares.SetupMiddlewareRecover(app, logInst)
	app.Use(requestid.New())
	middlewares.SetupLogger(app, logInst)
	middlewares.SetupMiddlewares(app)

	routes.SetupRoutes(app, logInst, repo, pool)

	listenErrors := make(chan error, 1)
	go func() {
		listenErrors <- app.Listen(config.HTTP_ADDR, fiber.ListenConfig{ListenerNetwork: fiber.NetworkTCP})
	}()

	select {
	case err := <-listenErrors:
		if err != nil {
			logInst.Fatal().Err(err).Msg("server failed to start")
		}
	case <-shutdownSignal.Done():
		logInst.Info().Msg("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), config.SHUTDOWN_TIMEOUT)
		if err := app.ShutdownWithContext(shutdownCtx); err != nil {
			logInst.Error().Err(err).Msg("server shutdown failed")
		}
		cancel()
		logInst.Info().Msg("server shutdown complete")
	}
}
